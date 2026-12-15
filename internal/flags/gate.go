// Package flags holds Guardian's feature-flag client and SLO rollout gate.
package flags

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/radryc/guardian/internal/rollout"
)

// DoctorSLOGate reads Sentinel SLO status and converts it into a rollout gate
// decision. Any upstream failure is returned as an error so the rollout engine
// fails closed (holds) instead of promoting on unknown health.
type DoctorSLOGate struct {
	BaseURL    string
	Token      string
	Tenant     string
	HTTPClient *http.Client
}

// NewDoctorSLOGate creates a gate pointed at doctor-query / doctor-sentinel.
func NewDoctorSLOGate(baseURL, token, tenant string, client *http.Client) *DoctorSLOGate {
	if strings.TrimSpace(tenant) == "" {
		tenant = "default"
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &DoctorSLOGate{
		BaseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Token:      strings.TrimSpace(token),
		Tenant:     tenant,
		HTTPClient: client,
	}
}

type sloListResponse struct {
	SLOs []struct {
		SLO struct {
			ID string `json:"id"`
		} `json:"slo"`
	} `json:"slos"`
}

type sloViewResponse struct {
	SLO struct {
		ID string `json:"id"`
	} `json:"slo"`
	Status *struct {
		State  string  `json:"state"`
		Error  string  `json:"error"`
		SLI    float64 `json:"sli"`
		Budget float64 `json:"budgetRemaining"`
	} `json:"status"`
}

// Evaluate resolves the rollout partition SLO and returns a gate decision.
func (g *DoctorSLOGate) Evaluate(ctx context.Context, req rollout.GateRequest) (rollout.GateDecision, error) {
	if g.BaseURL == "" {
		return rollout.GateDecision{}, fmt.Errorf("flags gate: Doctor SLO URL is required")
	}
	partition := ""
	if req.Execution != nil {
		partition = req.Execution.Partition
	}
	sloID := strings.TrimSpace(req.Policy.SLOID)
	if sloID == "" {
		var err error
		sloID, err = g.firstPartitionSLO(ctx, partition)
		if err != nil {
			return rollout.GateDecision{}, err
		}
		if sloID == "" {
			if req.Policy.RequireSLO {
				return decisionFor("no_data", req, "", "no SLO found for partition"), nil
			}
			dec := decisionFor("healthy", req, "", "no SLO found for partition; proceeding without a gate")
			dec.State = "no_slo"
			dec.Action = rollout.GateProceed
			dec.Warning = true
			return dec, nil
		}
	}
	view, err := g.getSLO(ctx, partition, sloID)
	if err != nil {
		return rollout.GateDecision{}, err
	}
	state := "no_data"
	message := ""
	if view.Status != nil {
		state = strings.TrimSpace(view.Status.State)
		message = view.Status.Error
	}
	dec := decisionFor(state, req, sloID, message)
	return dec, nil
}

func (g *DoctorSLOGate) firstPartitionSLO(ctx context.Context, partition string) (string, error) {
	endpoint := g.BaseURL + "/v1/slos?tenant=" + url.QueryEscape(g.Tenant) + "&partition=" + url.QueryEscape(partition)
	var list sloListResponse
	if err := g.getJSON(ctx, endpoint, &list); err != nil {
		return "", err
	}
	if len(list.SLOs) == 0 {
		return "", nil
	}
	return list.SLOs[0].SLO.ID, nil
}

func (g *DoctorSLOGate) getSLO(ctx context.Context, partition, id string) (sloViewResponse, error) {
	endpoint := g.BaseURL + "/v1/slos/" + url.PathEscape(id) + "?tenant=" + url.QueryEscape(g.Tenant) + "&partition=" + url.QueryEscape(partition)
	var view sloViewResponse
	if err := g.getJSON(ctx, endpoint, &view); err != nil {
		return sloViewResponse{}, err
	}
	return view, nil
}

func (g *DoctorSLOGate) getJSON(ctx context.Context, endpoint string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if g.Token != "" {
		req.Header.Set("Authorization", "Bearer "+g.Token)
	}
	resp, err := g.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("flags gate: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("flags gate: Doctor returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("flags gate: decode SLO response: %w", err)
	}
	return nil
}

func decisionFor(state string, req rollout.GateRequest, sloID, message string) rollout.GateDecision {
	action, warning := GateActionForState(state)
	mode := strings.ToLower(strings.TrimSpace(req.Policy.Mode))
	if mode == "" {
		mode = "observe"
	}
	checkedAt := req.Now
	if checkedAt.IsZero() {
		checkedAt = time.Now().UTC()
	}
	if message == "" {
		message = "SLO state is " + state
	}
	return rollout.GateDecision{
		Action:    action,
		State:     strings.ToLower(strings.TrimSpace(state)),
		Mode:      mode,
		SLOID:     sloID,
		Message:   message,
		Warning:   warning,
		CheckedAt: checkedAt,
	}
}

// GateActionForState maps a Sentinel SLO state to a gate action:
// healthy/slow_burn proceed (slow_burn warns), fast_burn pauses, exhausted and
// error abort, no_data/paused/unknown hold.
func GateActionForState(state string) (action string, warning bool) {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "healthy":
		return rollout.GateProceed, false
	case "slow_burn":
		return rollout.GateProceed, true
	case "fast_burn":
		return rollout.GatePause, false
	case "exhausted", "error":
		return rollout.GateAbort, false
	default:
		return rollout.GateHold, false
	}
}
