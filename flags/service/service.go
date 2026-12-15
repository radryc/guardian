// Package service implements the strata-flags HTTP API, SSE snapshot stream,
// and audit-backed mutations over a feature flag store.
package service

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/radryc/guardian/flags/native"
	"github.com/radryc/guardian/flags/provider"
)

// Store is the durable flag store contract.
type Store interface {
	List(ctx context.Context, tenant, partition string) ([]provider.Flag, error)
	Get(ctx context.Context, tenant, partition, key string) (provider.Flag, error)
	Put(ctx context.Context, tenant, partition string, flag provider.Flag, expectedVersion *int, actor, reason string) (provider.Flag, error)
	Kill(ctx context.Context, tenant, partition, key string, enabled bool, actor, reason string) (provider.Flag, error)
}

// Snapshot is an SSE/poll payload.
type Snapshot struct {
	Version     int64           `json:"version"`
	Tenant      string          `json:"tenant"`
	Partition   string          `json:"partition"`
	Flags       []provider.Flag `json:"flags"`
	GeneratedAt time.Time       `json:"generatedAt"`
}

type subscriber struct {
	tenant    string
	partition string
	ch        chan Snapshot
}

// Service serves flag definitions and evaluation.
type Service struct {
	store     Store
	token     string
	mu        sync.Mutex
	version   int64
	subs      map[*subscriber]struct{}
	unknown   atomic.Uint64
	mutations atomic.Uint64
	now       func() time.Time
}

// New creates a flag service over a store. token is optional; when set it is
// required as a Bearer token on mutations.
func New(store Store, token string) *Service {
	return &Service{
		store: store, token: strings.TrimSpace(token),
		subs: map[*subscriber]struct{}{},
		now:  time.Now,
	}
}

// Handler returns the HTTP API handler.
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /metrics", s.handleMetrics)
	mux.HandleFunc("GET /v1/flags", s.handleList)
	mux.HandleFunc("GET /v1/flags/stream", s.handleStream)
	mux.HandleFunc("GET /v1/flags/{key}", s.handleGet)
	mux.HandleFunc("PUT /v1/flags/{key}", s.handlePut)
	mux.HandleFunc("POST /v1/flags/{key}/kill", s.handleKill)
	mux.HandleFunc("POST /v1/evaluate", s.handleEvaluate)
	return mux
}

func (s *Service) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "strata-flags"})
}

func (s *Service) handleMetrics(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	_, _ = fmt.Fprintf(w, "# HELP flags_unknown_total Evaluations for unknown flags.\n# TYPE flags_unknown_total counter\nflags_unknown_total %d\n", s.unknown.Load())
	_, _ = fmt.Fprintf(w, "# HELP flags_mutations_total Flag mutations (put/kill).\n# TYPE flags_mutations_total counter\nflags_mutations_total %d\n", s.mutations.Load())
	s.mu.Lock()
	subs := len(s.subs)
	s.mu.Unlock()
	_, _ = fmt.Fprintf(w, "# HELP flags_stream_subscribers Active SSE stream subscribers.\n# TYPE flags_stream_subscribers gauge\nflags_stream_subscribers %d\n", subs)
}

func tenantPartition(r *http.Request) (string, string) {
	tenant := strings.TrimSpace(r.URL.Query().Get("tenant"))
	if tenant == "" {
		tenant = "default"
	}
	partition := strings.TrimSpace(r.URL.Query().Get("partition"))
	if partition == "" {
		partition = "default"
	}
	return tenant, partition
}

func (s *Service) authorized(r *http.Request) bool {
	if s.token == "" {
		return true
	}
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	provided := ""
	if len(auth) > len("Bearer ") && strings.EqualFold(auth[:len("Bearer ")], "Bearer ") {
		provided = strings.TrimSpace(auth[len("Bearer "):])
	}
	if provided == "" {
		provided = strings.TrimSpace(r.Header.Get("X-Admin-Token"))
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(s.token)) == 1
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) {
	tenant, partition := tenantPartition(r)
	flags, err := s.store.List(r.Context(), tenant, partition)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, Snapshot{
		Version: s.currentVersion(), Tenant: tenant, Partition: partition,
		Flags: flags, GeneratedAt: s.now().UTC(),
	})
}

func (s *Service) handleGet(w http.ResponseWriter, r *http.Request) {
	tenant, partition := tenantPartition(r)
	flag, err := s.store.Get(r.Context(), tenant, partition, r.PathValue("key"))
	if errors.Is(err, native.ErrNotFound) {
		writeError(w, http.StatusNotFound, "flag not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"flag": flag})
}

func (s *Service) handlePut(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	tenant, partition := tenantPartition(r)
	var flag provider.Flag
	if err := decodeJSON(r, &flag); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	flag.Key = strings.TrimSpace(r.PathValue("key"))
	var expected *int
	if raw := strings.TrimSpace(r.URL.Query().Get("expectedVersion")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "expectedVersion must be an integer")
			return
		}
		expected = &parsed
	}
	saved, err := s.store.Put(r.Context(), tenant, partition, flag, expected, r.Header.Get("X-Actor"), r.URL.Query().Get("reason"))
	if err != nil {
		if errors.Is(err, native.ErrConflict) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.mutations.Add(1)
	s.publish(r.Context(), tenant, partition)
	writeJSON(w, http.StatusOK, map[string]any{"flag": saved})
}

func (s *Service) handleKill(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	tenant, partition := tenantPartition(r)
	var body struct {
		Enabled *bool  `json:"enabled"`
		Actor   string `json:"actor"`
		Reason  string `json:"reason"`
	}
	if r.Body != nil {
		if err := decodeJSON(r, &body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	actor := strings.TrimSpace(body.Actor)
	if actor == "" {
		actor = r.Header.Get("X-Actor")
	}
	flag, err := s.store.Kill(r.Context(), tenant, partition, r.PathValue("key"), enabled, actor, body.Reason)
	if errors.Is(err, native.ErrNotFound) {
		writeError(w, http.StatusNotFound, "flag not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.mutations.Add(1)
	s.publish(r.Context(), tenant, partition)
	writeJSON(w, http.StatusOK, map[string]any{"flag": flag})
}

func (s *Service) handleEvaluate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FlagKey      string         `json:"flagKey"`
		Tenant       string         `json:"tenant"`
		Partition    string         `json:"partition"`
		Context      map[string]any `json:"context"`
		DefaultValue any            `json:"defaultValue"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	body.FlagKey = strings.TrimSpace(body.FlagKey)
	if body.FlagKey == "" {
		writeError(w, http.StatusBadRequest, "flagKey is required")
		return
	}
	tenant := strings.TrimSpace(body.Tenant)
	if tenant == "" {
		tenant = "default"
	}
	partition := strings.TrimSpace(body.Partition)
	if partition == "" {
		partition = "default"
	}
	evalCtx := provider.EvalContext{Tenant: tenant, Partition: partition, Attributes: body.Context}
	flag, err := s.store.Get(r.Context(), tenant, partition, body.FlagKey)
	if errors.Is(err, native.ErrNotFound) {
		s.unknown.Add(1)
		writeJSON(w, http.StatusOK, provider.Result{
			FlagKey: body.FlagKey, Value: body.DefaultValue, Reason: provider.ReasonDefault,
		})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusOK, provider.Result{
			FlagKey: body.FlagKey, Value: body.DefaultValue, Reason: provider.ReasonDefault,
			Warning: err.Error(),
		})
		return
	}
	result, err := provider.EvaluateFlag(flag, evalCtx, body.DefaultValue)
	if err != nil {
		writeJSON(w, http.StatusOK, provider.Result{
			FlagKey: body.FlagKey, Value: body.DefaultValue, Reason: provider.ReasonDefault,
			Warning: err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Service) handleStream(w http.ResponseWriter, r *http.Request) {
	tenant, partition := tenantPartition(r)
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	flags, err := s.store.List(r.Context(), tenant, partition)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sub := &subscriber{tenant: tenant, partition: partition, ch: make(chan Snapshot, 8)}
	s.mu.Lock()
	s.subs[sub] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.subs, sub)
		s.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	initial := Snapshot{Version: s.currentVersion(), Tenant: tenant, Partition: partition, Flags: flags, GeneratedAt: s.now().UTC()}
	if err := writeSSE(w, initial); err != nil {
		return
	}
	flusher.Flush()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case snap := <-sub.ch:
			if err := writeSSE(w, snap); err != nil {
				return
			}
			flusher.Flush()
		case <-ticker.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeSSE(w io.Writer, snap Snapshot) error {
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", data)
	return err
}

func (s *Service) currentVersion() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.version
}

func (s *Service) publish(ctx context.Context, tenant, partition string) {
	flags, err := s.store.List(ctx, tenant, partition)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.version++
	version := s.version
	snap := Snapshot{Version: version, Tenant: tenant, Partition: partition, Flags: flags, GeneratedAt: s.now().UTC()}
	for sub := range s.subs {
		if sub.tenant != tenant || sub.partition != partition {
			continue
		}
		select {
		case sub.ch <- snap:
		default:
		}
	}
	s.mu.Unlock()
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": http.StatusText(status), "message": message}})
}
