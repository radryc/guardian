package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	runbookpkg "github.com/radryc/guardian/internal/runbook"
	coreauthz "github.com/radryc/monofs/pkg/authz"
)

// RunbooksResponse is the library and recent-run view used by the UI panel.
type RunbooksResponse struct {
	GeneratedAt time.Time            `json:"generatedAt"`
	Runbooks    []runbookpkg.Runbook `json:"runbooks"`
	Runs        []runbookpkg.Run     `json:"runs"`
	Warnings    []string             `json:"warnings,omitempty"`
}

type runbookRunRequest struct {
	Tenant     string            `json:"tenant,omitempty"`
	Partition  string            `json:"partition,omitempty"`
	Parameters map[string]string `json:"parameters,omitempty"`
}

type runbookApproveRequest struct {
	Approver string `json:"approver,omitempty"`
}

const (
	maxRunbookRuns   = 50
	runbooksCacheTTL = 5 * time.Second
)

func (s *Server) handleRunbooks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, http.MethodGet)
		return
	}
	if s.runbooks == nil {
		writeError(w, http.StatusServiceUnavailable, errors.New("runbooks are not configured"))
		return
	}
	now := time.Now()
	s.runbooksMu.Lock()
	if s.runbooksCache != nil && now.Sub(s.runbooksCacheAt) < runbooksCacheTTL {
		cached := *s.runbooksCache
		s.runbooksMu.Unlock()
		writeJSON(w, http.StatusOK, cached)
		return
	}
	s.runbooksMu.Unlock()
	ctx := r.Context()
	runbooks, err := s.runbooks.ListRunbooks(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("list runbooks: %w", err))
		return
	}
	runs, err := s.runbooks.ListRecentRuns(ctx, maxRunbookRuns)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("list runs: %w", err))
		return
	}
	visible, err := s.visiblePartitionSet(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	resp := RunbooksResponse{
		GeneratedAt: time.Now().UTC(),
		Runbooks:    make([]runbookpkg.Runbook, 0, len(runbooks)),
		Runs:        make([]runbookpkg.Run, 0, len(runs)),
	}
	for _, rb := range runbooks {
		if !runbookVisible(rb, visible) {
			continue
		}
		resp.Runbooks = append(resp.Runbooks, rb)
	}
	for _, run := range runs {
		if run.Partition != "" && !visible[run.Partition] {
			continue
		}
		resp.Runs = append(resp.Runs, run)
	}
	s.runbooksMu.Lock()
	s.runbooksCache = &resp
	s.runbooksCacheAt = now
	s.runbooksMu.Unlock()
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) invalidateRunbooksCache() {
	s.runbooksMu.Lock()
	s.runbooksCache = nil
	s.runbooksMu.Unlock()
}

func (s *Server) handleRunbookRoute(w http.ResponseWriter, r *http.Request) {
	if s.runbooks == nil {
		writeError(w, http.StatusServiceUnavailable, errors.New("runbooks are not configured"))
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/runbooks/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	if parts[0] == "match" {
		s.handleRunbookMatch(w, r)
		return
	}
	if parts[0] == "runs" {
		if len(parts) < 2 || parts[1] == "" {
			http.NotFound(w, r)
			return
		}
		runID := parts[1]
		switch {
		case len(parts) == 2 && r.Method == http.MethodGet:
			s.handleRunbookRunGet(w, r, runID)
		case len(parts) == 3 && parts[2] == "approve" && r.Method == http.MethodPost:
			s.handleRunbookRunApprove(w, r, runID)
		case len(parts) == 3 && parts[2] == "deny" && r.Method == http.MethodPost:
			s.handleRunbookRunStop(w, r, runID, "deny")
		case len(parts) == 3 && parts[2] == "cancel" && r.Method == http.MethodPost:
			s.handleRunbookRunStop(w, r, runID, "cancel")
		default:
			http.NotFound(w, r)
		}
		return
	}
	runbookID := parts[0]
	switch {
	case len(parts) == 1 && r.Method == http.MethodGet:
		s.handleRunbookGet(w, r, runbookID)
	case len(parts) == 2 && parts[1] == "run" && r.Method == http.MethodPost:
		s.handleRunbookRun(w, r, runbookID)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) handleRunbookMatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, http.MethodGet)
		return
	}
	runbooks, err := s.runbooks.ListRunbooks(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("list runbooks: %w", err))
		return
	}
	visible, err := s.visiblePartitionSet(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	partition := strings.TrimSpace(r.URL.Query().Get("partition"))
	var alerts []string
	for _, alert := range r.URL.Query()["alert"] {
		if alert = strings.TrimSpace(alert); alert != "" {
			alerts = append(alerts, alert)
		}
	}
	matched := make([]runbookpkg.Runbook, 0)
	for _, rb := range runbookpkg.MatchRunbooks(runbooks, partition, alerts) {
		if runbookVisible(rb, visible) {
			matched = append(matched, rb)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"runbooks": matched})
}

func (s *Server) handleRunbookGet(w http.ResponseWriter, r *http.Request, runbookID string) {
	rb, err := s.runbooks.LoadRunbook(r.Context(), runbookID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		writeError(w, http.StatusNotFound, err)
		return
	}
	visible, err := s.visiblePartitionSet(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if !runbookVisible(*rb, visible) {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, rb)
}

func (s *Server) handleRunbookRun(w http.ResponseWriter, r *http.Request, runbookID string) {
	rb, err := s.runbooks.LoadRunbook(r.Context(), runbookID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if !s.requestHasInternalToken(r) && !s.canRunRunbook(r.Context(), rb.Partition) {
		writeError(w, http.StatusForbidden, errors.New("not allowed to run this runbook"))
		return
	}
	var req runbookRunRequest
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			// An empty body is valid: use the runbook defaults.
			writeError(w, http.StatusBadRequest, fmt.Errorf("decode run request: %w", err))
			return
		}
	}
	partition := strings.TrimSpace(req.Partition)
	if partition == "" {
		partition = rb.Partition
	}
	if partition != "" && partition != rb.Partition && !s.requestHasInternalToken(r) && !s.canRunRunbook(r.Context(), partition) {
		writeError(w, http.StatusForbidden, errors.New("not allowed to run this runbook for that partition"))
		return
	}
	request, err := s.runbooks.Submit(r.Context(), runbookpkg.RunRequest{
		RunbookID:   rb.ID,
		Tenant:      firstNonEmpty(req.Tenant, rb.Tenant, "default"),
		Partition:   partition,
		Parameters:  req.Parameters,
		RequestedBy: requestPrincipal(r),
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.invalidateRunbooksCache()
	writeJSON(w, http.StatusAccepted, request)
}

func (s *Server) handleRunbookRunGet(w http.ResponseWriter, r *http.Request, runID string) {
	run, err := s.runbooks.LoadRun(r.Context(), runID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		writeError(w, http.StatusNotFound, err)
		return
	}
	visible, err := s.visiblePartitionSet(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if run.Partition != "" && !visible[run.Partition] {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleRunbookRunApprove(w http.ResponseWriter, r *http.Request, runID string) {
	run, err := s.runbooks.LoadRun(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if !s.requestHasInternalToken(r) && !s.canRunRunbook(r.Context(), run.Partition) {
		writeError(w, http.StatusForbidden, errors.New("not allowed to approve this run"))
		return
	}
	var req runbookApproveRequest
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, fmt.Errorf("decode approval: %w", err))
			return
		}
	}
	approver := strings.TrimSpace(req.Approver)
	if approver == "" {
		approver = requestPrincipal(r)
	}
	if approver == "" {
		writeError(w, http.StatusBadRequest, errors.New("approver identity is required"))
		return
	}
	request, err := s.runbooks.SubmitApproval(r.Context(), runID, approver)
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	s.invalidateRunbooksCache()
	writeJSON(w, http.StatusAccepted, request)
}

func (s *Server) handleRunbookRunStop(w http.ResponseWriter, r *http.Request, runID, action string) {
	run, err := s.runbooks.LoadRun(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if !s.requestHasInternalToken(r) && !s.canRunRunbook(r.Context(), run.Partition) {
		writeError(w, http.StatusForbidden, fmt.Errorf("not allowed to %s this run", action))
		return
	}
	var req runbookApproveRequest
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, fmt.Errorf("decode %s: %w", action, err))
			return
		}
	}
	actor := strings.TrimSpace(req.Approver)
	if actor == "" {
		actor = requestPrincipal(r)
	}
	if actor == "" {
		actor = "ui"
	}
	if action == "deny" {
		run, err = s.runbooks.Deny(r.Context(), runID, actor)
	} else {
		run, err = s.runbooks.Cancel(r.Context(), runID, actor)
	}
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	s.invalidateRunbooksCache()
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) canRunRunbook(ctx context.Context, partition string) bool {
	if s.access == nil {
		return s.allowUnpolicedMutations
	}
	if !s.access.Enforcing() {
		return s.allowUnpolicedMutations
	}
	if partition != "" {
		return s.access.CanModify(ctx, partition)
	}
	return s.access.CanModifyAny(ctx)
}

func runbookVisible(rb runbookpkg.Runbook, visible map[string]bool) bool {
	if rb.Partition == "" {
		return true
	}
	return visible[rb.Partition]
}

func requestPrincipal(r *http.Request) string {
	id, ok := coreauthz.IdentityFromContext(r.Context())
	if !ok {
		return ""
	}
	if strings.TrimSpace(id.Email) != "" {
		return strings.TrimSpace(id.Email)
	}
	return strings.TrimSpace(id.Subject)
}
