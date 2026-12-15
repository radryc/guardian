package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/radryc/guardian/flags/provider"
)

const flagsRequestTimeout = 5 * time.Second

// FlagsResponse is the Guardian UI/Agent view of flags for one partition.
type FlagsResponse struct {
	Configured  bool             `json:"configured"`
	Enabled     bool             `json:"enabled"`
	Version     int64            `json:"version,omitempty"`
	Tenant      string           `json:"tenant"`
	Partition   string           `json:"partition"`
	Flags       []map[string]any `json:"flags"`
	GeneratedAt string           `json:"generatedAt,omitempty"`
	Warning     string           `json:"warning,omitempty"`
}

// handleFlags returns the strata-flags snapshot for a partition. Guardian only
// reads flags; mutations stay in the service-owned API.
// GET /api/flags?tenant=&partition=
func (s *Server) handleFlags(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeMethodNotAllowed(w, http.MethodGet)
		return
	}
	partition := strings.TrimSpace(r.URL.Query().Get("partition"))
	if partition == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("partition is required"))
		return
	}
	if !s.canSeePartition(r.Context(), partition) {
		http.NotFound(w, r)
		return
	}
	tenant := s.flagsTenantFor(r.URL.Query().Get("tenant"))
	response := FlagsResponse{
		Configured: s.flagsServiceURL != "",
		Enabled:    s.featureFlagsEnabled && s.flagsServiceURL != "",
		Tenant:     tenant,
		Partition:  partition,
		Flags:      []map[string]any{},
	}
	if !response.Enabled {
		if !s.featureFlagsEnabled {
			response.Warning = "feature flags are disabled (GUARDIAN_FEATURE_FLAGS_ENABLED=false)"
		} else {
			response.Warning = "strata-flags URL is not configured (STRATA_FLAGS_URL)"
		}
		writeJSON(w, http.StatusOK, response)
		return
	}
	snapshot, err := s.fetchFlagsSnapshot(r.Context(), tenant, partition)
	if err != nil {
		writeError(w, http.StatusBadGateway, fmt.Errorf("flags service: %w", err))
		return
	}
	response.Version = snapshot.Version
	response.Flags = snapshot.Flags
	if response.Flags == nil {
		response.Flags = []map[string]any{}
	}
	response.GeneratedAt = snapshot.GeneratedAt
	writeJSON(w, http.StatusOK, response)
}

// handleFlagsEvaluate proxies a read-only flag evaluation. Unknown flags and
// disabled/absent service configurations return the caller default.
// GET /api/flags/evaluate?flagKey=&partition=&tenant=&context=<json>&defaultValue=
func (s *Server) handleFlagsEvaluate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeMethodNotAllowed(w, http.MethodGet)
		return
	}
	query := r.URL.Query()
	flagKey := strings.TrimSpace(query.Get("flagKey"))
	if flagKey == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("flagKey is required"))
		return
	}
	partition := strings.TrimSpace(query.Get("partition"))
	if partition == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("partition is required"))
		return
	}
	if !s.canSeePartition(r.Context(), partition) {
		http.NotFound(w, r)
		return
	}
	tenant := s.flagsTenantFor(query.Get("tenant"))
	defaultValue := parseFlagDefaultValue(query.Get("defaultValue"))

	attributes := map[string]any{}
	if raw := strings.TrimSpace(query.Get("context")); raw != "" {
		if err := json.Unmarshal([]byte(raw), &attributes); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("context must be a JSON object: %w", err))
			return
		}
	}
	result := provider.Result{
		FlagKey: flagKey,
		Value:   defaultValue,
		Reason:  provider.ReasonDefault,
	}
	if !s.featureFlagsEnabled {
		result.Warning = "feature flags are disabled"
		writeJSON(w, http.StatusOK, result)
		return
	}
	if s.flagsServiceURL == "" {
		result.Warning = "flags service is not configured"
		writeJSON(w, http.StatusOK, result)
		return
	}
	remote, err := s.evaluateRemoteFlag(r.Context(), flagKey, tenant, partition, attributes, defaultValue)
	if err != nil {
		result.Warning = "flags service unavailable: " + err.Error()
		writeJSON(w, http.StatusOK, result)
		return
	}
	writeJSON(w, http.StatusOK, remote)
}

func (s *Server) flagsTenantFor(raw string) string {
	if tenant := strings.TrimSpace(raw); tenant != "" {
		return tenant
	}
	if s.flagsTenant != "" {
		return s.flagsTenant
	}
	return "default"
}

func parseFlagDefaultValue(raw string) any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
		return parsed
	}
	return raw
}

type flagsSnapshotEnvelope struct {
	Version     int64            `json:"version"`
	Flags       []map[string]any `json:"flags"`
	GeneratedAt string           `json:"generatedAt"`
}

func (s *Server) fetchFlagsSnapshot(ctx context.Context, tenant, partition string) (flagsSnapshotEnvelope, error) {
	u, err := url.Parse(s.flagsServiceURL + "/v1/flags")
	if err != nil {
		return flagsSnapshotEnvelope{}, err
	}
	query := u.Query()
	query.Set("tenant", tenant)
	query.Set("partition", partition)
	u.RawQuery = query.Encode()

	reqCtx, cancel := context.WithTimeout(ctx, flagsRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return flagsSnapshotEnvelope{}, err
	}
	req.Header.Set("Accept", "application/json")
	s.authorizeFlagsRequest(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return flagsSnapshotEnvelope{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return flagsSnapshotEnvelope{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return flagsSnapshotEnvelope{}, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var snapshot flagsSnapshotEnvelope
	if err := json.Unmarshal(body, &snapshot); err != nil {
		return flagsSnapshotEnvelope{}, fmt.Errorf("decode flags snapshot: %w", err)
	}
	return snapshot, nil
}

func (s *Server) evaluateRemoteFlag(ctx context.Context, flagKey, tenant, partition string, attributes map[string]any, defaultValue any) (provider.Result, error) {
	payload, err := json.Marshal(map[string]any{
		"flagKey":      flagKey,
		"tenant":       tenant,
		"partition":    partition,
		"context":      attributes,
		"defaultValue": defaultValue,
	})
	if err != nil {
		return provider.Result{}, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, flagsRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, s.flagsServiceURL+"/v1/evaluate", bytes.NewReader(payload))
	if err != nil {
		return provider.Result{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	s.authorizeFlagsRequest(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return provider.Result{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return provider.Result{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return provider.Result{}, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var result provider.Result
	if err := json.Unmarshal(body, &result); err != nil {
		return provider.Result{}, fmt.Errorf("decode evaluation: %w", err)
	}
	return result, nil
}

func (s *Server) authorizeFlagsRequest(req *http.Request) {
	if s.flagsServiceToken != "" {
		req.Header.Set("Authorization", "Bearer "+s.flagsServiceToken)
	}
}
