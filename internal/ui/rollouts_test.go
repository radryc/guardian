package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/radryc/guardian/internal/rollout"
	"github.com/radryc/guardian/internal/store/memory"
)

func newRolloutAPITestServer(t *testing.T) (*Server, *rollout.KVSStore, string) {
	t.Helper()
	store := memory.New()
	kvs, err := rollout.NewKVSStore(store, store)
	if err != nil {
		t.Fatal(err)
	}
	exec := &rollout.Execution{
		ID:        "ro-api-test",
		Partition: "demo",
		Intent:    "api",
		Asset:     "checkout",
		Strategy:  rollout.StrategyCanary,
		Phase:     rollout.PhaseProgressing,
		CreatedAt: time.Now().UTC(),
	}
	if err := kvs.Create(context.Background(), exec); err != nil {
		t.Fatal(err)
	}
	srv, err := New(Options{AllowUnpolicedMutations: true, Store: store, PrincipalID: "ui-test"})
	if err != nil {
		t.Fatal(err)
	}
	return srv, kvs, exec.ID
}

func TestRolloutAPIListAndGet(t *testing.T) {
	srv, _, id := newRolloutAPITestServer(t)

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/rollouts?all=true", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d body=%s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Rollouts []*rollout.Execution `json:"rollouts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Rollouts) != 1 || listed.Rollouts[0].ID != id {
		t.Fatalf("rollouts = %+v", listed.Rollouts)
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/rollouts/"+id, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d body=%s", rec.Code, rec.Body.String())
	}
	var fetched rollout.Execution
	if err := json.Unmarshal(rec.Body.Bytes(), &fetched); err != nil {
		t.Fatal(err)
	}
	if fetched.ID != id || fetched.Partition != "demo" {
		t.Fatalf("fetched = %+v", fetched)
	}
}

func TestRolloutAPIActions(t *testing.T) {
	srv, kvs, id := newRolloutAPITestServer(t)
	ctx := context.Background()

	post := func(action, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/rollouts/"+id+"/"+action, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		srv.ServeHTTP(rec, req)
		return rec
	}

	if rec := post("pause", `{"reason":"freeze"}`); rec.Code != http.StatusOK {
		t.Fatalf("pause status = %d body=%s", rec.Code, rec.Body.String())
	}
	exec, _ := kvs.Get(ctx, id)
	if exec.Phase != rollout.PhasePaused || !exec.Paused {
		t.Fatalf("after pause = %+v", exec)
	}

	if rec := post("approve", `{}`); rec.Code != http.StatusOK {
		t.Fatalf("approve status = %d body=%s", rec.Code, rec.Body.String())
	}
	exec, _ = kvs.Get(ctx, id)
	if exec.Phase != rollout.PhaseProgressing || !exec.Approved {
		t.Fatalf("after approve = %+v", exec)
	}

	if rec := post("abort", `{"reason":"regression"}`); rec.Code != http.StatusOK {
		t.Fatalf("abort status = %d body=%s", rec.Code, rec.Body.String())
	}
	exec, _ = kvs.Get(ctx, id)
	if exec.Phase != rollout.PhaseRollingBack {
		t.Fatalf("after abort = %+v", exec)
	}

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/rollouts/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing status = %d", rec.Code)
	}

	// Active executions cannot be deleted; terminal records can.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/rollouts/"+id, nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("active delete status = %d body=%s", rec.Code, rec.Body.String())
	}
	exec.Phase = rollout.PhaseRolledBack
	if err := kvs.Update(ctx, exec, exec.Version); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/rollouts/"+id, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("terminal delete status = %d body=%s", rec.Code, rec.Body.String())
	}
	if _, err := kvs.Get(ctx, id); err == nil {
		t.Fatal("execution still present after delete")
	}
}
