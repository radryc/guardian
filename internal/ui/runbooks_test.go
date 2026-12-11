package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/radryc/guardian/pkg/guardianapi"
)

func seedRunbook(t *testing.T, store guardianapi.Store, name, body string) {
	t.Helper()
	if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{
		Writes:  []guardianapi.PathWrite{{LogicalPath: "/.runbooks/" + name, Content: []byte(body)}},
		Context: guardianapi.MutationContext{PrincipalID: "test"},
	}); err != nil {
		t.Fatalf("seed runbook: %v", err)
	}
}

const uiRunbookBody = `
version: 1
id: ui-runbook
name: UI runbook
steps:
  - { id: n, action: notify, with: { message: hello } }
`

const uiApprovalRunbookBody = `
version: 1
id: ui-approval
name: UI approval
steps:
  - { id: n1, action: notify }
  - { id: gate, action: approval }
  - { id: n2, action: notify }
`

func TestRunbooksAPIListAndRun(t *testing.T) {
	srv, store := newRegistryTestServer(t)
	seedRunbook(t, store, "ui-runbook.yaml", uiRunbookBody)

	rec := registryRequest(t, srv, http.MethodGet, "/api/runbooks", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"id": "ui-runbook"`) {
		t.Fatalf("list body = %s", rec.Body.String())
	}

	rec = registryRequest(t, srv, http.MethodPost, "/api/runbooks/ui-runbook/run", map[string]any{
		"parameters": map[string]string{"env": "staging"},
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("run: %d %s", rec.Code, rec.Body.String())
	}
	var request struct {
		RunID string `json:"runId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &request); err != nil {
		t.Fatalf("decode request: %v", err)
	}
	if request.RunID == "" {
		t.Fatalf("run id missing: %s", rec.Body.String())
	}
	if processed, err := srv.runbooks.RunOnce(context.Background()); err != nil || !processed {
		t.Fatalf("worker processed=%v err=%v", processed, err)
	}

	rec = registryRequest(t, srv, http.MethodGet, "/api/runbooks/runs/"+request.RunID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get run: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"state": "succeeded"`) {
		t.Fatalf("run body = %s", rec.Body.String())
	}
	rec = registryRequest(t, srv, http.MethodGet, "/api/runbooks", nil)
	if !strings.Contains(rec.Body.String(), request.RunID) {
		t.Fatalf("list runs body = %s", rec.Body.String())
	}
}

func TestRunbooksAPIApprove(t *testing.T) {
	srv, store := newRegistryTestServer(t)
	seedRunbook(t, store, "ui-approval.yaml", uiApprovalRunbookBody)
	rec := registryRequest(t, srv, http.MethodPost, "/api/runbooks/ui-approval/run", nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("run: %d %s", rec.Code, rec.Body.String())
	}
	var request struct {
		RunID string `json:"runId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &request)
	if processed, err := srv.runbooks.RunOnce(context.Background()); err != nil || !processed {
		t.Fatalf("worker processed=%v err=%v", processed, err)
	}
	rec = registryRequest(t, srv, http.MethodPost, "/api/runbooks/runs/"+request.RunID+"/approve", map[string]any{"approver": "alice"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body.String())
	}
	if processed, err := srv.runbooks.RunOnce(context.Background()); err != nil || !processed {
		t.Fatalf("approval worker processed=%v err=%v", processed, err)
	}
	rec = registryRequest(t, srv, http.MethodGet, "/api/runbooks/runs/"+request.RunID, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state": "succeeded"`) {
		t.Fatalf("run after approve: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"approvedBy": "alice"`) {
		t.Fatalf("approvedBy missing: %s", rec.Body.String())
	}
	// Approving again is a conflict.
	rec = registryRequest(t, srv, http.MethodPost, "/api/runbooks/runs/"+request.RunID+"/approve", map[string]any{"approver": "bob"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("second approve: %d %s", rec.Code, rec.Body.String())
	}
}

func TestRunbooksAPINotFound(t *testing.T) {
	srv, _ := newRegistryTestServer(t)
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/runbooks/missing"},
		{http.MethodGet, "/api/runbooks/runs/run-missing"},
		{http.MethodGet, "/api/runbooks/runs/..%2Fescape"},
		{http.MethodGet, "/api/runbooks/runs"},
	} {
		rec := registryRequest(t, srv, tc.method, tc.path, nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s %s = %d %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
	rec := registryRequest(t, srv, http.MethodDelete, "/api/runbooks", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("delete = %d", rec.Code)
	}
	rec = registryRequest(t, srv, http.MethodPost, "/api/runbooks/missing/run", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("run missing = %d %s", rec.Code, rec.Body.String())
	}
}

func TestRunbooksAPIDenyAndCancel(t *testing.T) {
	srv, store := newRegistryTestServer(t)
	seedRunbook(t, store, "ui-approval.yaml", uiApprovalRunbookBody)
	submit := func() string {
		rec := registryRequest(t, srv, http.MethodPost, "/api/runbooks/ui-approval/run", nil)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("run: %d %s", rec.Code, rec.Body.String())
		}
		var request struct {
			RunID string `json:"runId"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &request)
		if processed, err := srv.runbooks.RunOnce(context.Background()); err != nil || !processed {
			t.Fatalf("worker processed=%v err=%v", processed, err)
		}
		return request.RunID
	}

	runID := submit()
	rec := registryRequest(t, srv, http.MethodPost, "/api/runbooks/runs/"+runID+"/deny", map[string]any{"approver": "alice"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state": "denied"`) {
		t.Fatalf("deny: %d %s", rec.Code, rec.Body.String())
	}
	rec = registryRequest(t, srv, http.MethodPost, "/api/runbooks/runs/"+runID+"/approve", map[string]any{"approver": "bob"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("approve denied run: %d %s", rec.Code, rec.Body.String())
	}

	runID = submit()
	rec = registryRequest(t, srv, http.MethodPost, "/api/runbooks/runs/"+runID+"/cancel", map[string]any{"approver": "bob"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state": "cancelled"`) {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body.String())
	}
	rec = registryRequest(t, srv, http.MethodPost, "/api/runbooks/runs/"+runID+"/cancel", map[string]any{"approver": "bob"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("second cancel: %d %s", rec.Code, rec.Body.String())
	}
}
