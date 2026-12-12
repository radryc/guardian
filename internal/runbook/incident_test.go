package runbook

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIncidentNoteHook(t *testing.T) {
	var path, query, auth string
	var payload map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.Path, r.URL.RawQuery
		auth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&payload)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	hook := NewIncidentNoteHook(server.URL, "tok", server.Client())
	if hook == nil {
		t.Fatal("hook should be configured")
	}
	run := &Run{ID: "run-1", RunbookID: "rb", IncidentID: "inc-1", Tenant: "default", Partition: "payments"}
	if err := hook(context.Background(), run, "started"); err != nil {
		t.Fatal(err)
	}
	if path != "/v1/incidents/inc-1/notes" || query != "partition=payments&tenant=default" || auth != "Bearer tok" {
		t.Fatalf("path=%q query=%q auth=%q", path, query, auth)
	}
	if payload["message"] != "runbook rb (run-1): started" {
		t.Fatalf("payload = %+v", payload)
	}
	if NewIncidentNoteHook("", "", nil) != nil {
		t.Fatal("empty URL should disable the hook")
	}
}

func TestWorkerIncidentHook(t *testing.T) {
	store := workerTestStore(t)
	workerTestRunbook(t, store)
	workerTestRequest(t, store, "run-inc")
	worker := newWorker(store)
	var events []string
	worker.IncidentHook = func(_ context.Context, run *Run, event string) error {
		events = append(events, event+":"+run.IncidentID)
		return nil
	}
	// Inject the incident id into the queued request.
	req := RunRequest{RunID: "run-inc", RunbookID: "rb-worker", IncidentID: "inc-9"}
	data, _ := json.Marshal(req)
	if err := worker.Store.WriteFile(context.Background(), "/.queues/runbook/run-inc.json", data, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0] != "started:inc-9" || events[1] != "succeeded:inc-9" {
		t.Fatalf("events = %v", events)
	}
}
