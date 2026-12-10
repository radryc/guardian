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

	"github.com/radryc/guardian/internal/rollout"
	coreauthz "github.com/radryc/monofs/pkg/authz"
)

type rolloutActionRequest struct {
	Actor  string `json:"actor"`
	Reason string `json:"reason"`
}

// handleRollouts lists automatic rollout executions from the Guardian store.
// GET /api/rollouts?active=false&partition=...&intent=...
func (s *Server) handleRollouts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, http.MethodGet)
		return
	}
	store, err := rollout.NewKVSStore(s.store, s.store)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	partition := strings.TrimSpace(r.URL.Query().Get("partition"))
	intent := strings.TrimSpace(r.URL.Query().Get("intent"))
	includeTerminal := false
	if raw := strings.TrimSpace(r.URL.Query().Get("active")); raw != "" {
		includeTerminal = strings.EqualFold(raw, "false") || strings.EqualFold(raw, "all")
	} else if raw := strings.TrimSpace(r.URL.Query().Get("all")); raw != "" {
		includeTerminal = strings.EqualFold(raw, "true") || strings.EqualFold(raw, "1")
	}
	var execs []*rollout.Execution
	if includeTerminal {
		execs, err = store.ListAll(r.Context(), partition, intent)
	} else {
		execs, err = store.ListActive(r.Context(), partition, intent)
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSON(w, http.StatusOK, map[string]any{"rollouts": []any{}})
			return
		}
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	filtered := make([]*rollout.Execution, 0, len(execs))
	for _, exec := range execs {
		if s.canSeePartition(r.Context(), exec.Partition) {
			filtered = append(filtered, exec)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"rollouts": filtered})
}

// handleRolloutRoute reads one execution or applies an operator action.
// GET /api/rollouts/{id}
// POST /api/rollouts/{id}/{approve|abort|pause|resume}
func (s *Server) handleRolloutRoute(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/rollouts/"), "/")
	if trimmed == "" {
		http.NotFound(w, r)
		return
	}
	parts := strings.Split(trimmed, "/")
	id := strings.TrimSpace(parts[0])
	if id == "" || strings.ContainsAny(id, "\\/") {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid rollout id"))
		return
	}
	store, err := rollout.NewKVSStore(s.store, s.store)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	exec, err := store.Get(r.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, rollout.ErrNotFound) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	if !s.canSeePartition(r.Context(), exec.Partition) {
		http.NotFound(w, r)
		return
	}

	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, exec)
		case http.MethodDelete:
			if !exec.Phase.Terminal() {
				writeError(w, http.StatusConflict, fmt.Errorf("rollout %s is active; abort it before deleting", id))
				return
			}
			if err := store.Delete(r.Context(), id); err != nil {
				writeError(w, http.StatusInternalServerError, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
		default:
			writeMethodNotAllowed(w, http.MethodGet, http.MethodDelete)
		}
		return
	}
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, http.MethodPost)
		return
	}
	action := strings.ToLower(strings.TrimSpace(parts[1]))
	var body rolloutActionRequest
	if r.Body != nil {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, fmt.Errorf("decode request: %w", err))
			return
		}
	}
	actor := rolloutActionActor(r.Context(), body.Actor)
	engine := &rollout.Engine{Store: store}
	switch action {
	case "approve":
		exec, err = engine.Approve(r.Context(), id, actor)
	case "abort":
		exec, err = engine.Abort(r.Context(), id, actor, body.Reason)
	case "pause":
		exec, err = engine.Pause(r.Context(), id, actor, body.Reason)
	case "resume":
		exec, err = engine.Resume(r.Context(), id, actor)
	default:
		writeError(w, http.StatusNotFound, fmt.Errorf("unknown rollout action %q", action))
		return
	}
	if err != nil {
		status := http.StatusConflict
		if errors.Is(err, rollout.ErrNotFound) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, exec)
}

func rolloutActionActor(ctx context.Context, fallback string) string {
	if id, found := coreauthz.IdentityFromContext(ctx); found {
		if email := strings.TrimSpace(id.Email); email != "" {
			return email
		}
		if subject := strings.TrimSpace(id.Subject); subject != "" {
			return subject
		}
		if clientID := strings.TrimSpace(id.ClientID); clientID != "" {
			return clientID
		}
	}
	fallback = strings.TrimSpace(fallback)
	if fallback == "" {
		return "guardian-operator"
	}
	return fallback
}

// authorizeRolloutMutation scopes approve/abort/pause/resume to the partition
// that owns the execution. The central guard runs before the handler, so it
// must resolve the rollout id itself.
func (s *Server) authorizeRolloutMutation(r *http.Request) bool {
	if s.access == nil {
		return s.allowUnpolicedMutations
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/rollouts/"), "/")
	if index := strings.IndexByte(id, '/'); index >= 0 {
		id = id[:index]
	}
	if id != "" {
		if store, err := rollout.NewKVSStore(s.store, s.store); err == nil {
			if exec, getErr := store.Get(r.Context(), id); getErr == nil {
				return s.access.CanModify(r.Context(), exec.Partition)
			}
		}
	}
	return s.access.IsAdmin(r.Context())
}
