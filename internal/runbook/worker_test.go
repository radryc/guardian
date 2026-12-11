package runbook

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/radryc/guardian/internal/store/memory"
)

func workerTestStore(t *testing.T) *FSStore {
	t.Helper()
	return &FSStore{Dir: t.TempDir()}
}

func workerTestRunbook(t *testing.T, store *FSStore) {
	t.Helper()
	body := `
version: 1
id: rb-worker
name: Worker test
steps:
  - id: n
    action: notify
`
	if err := store.WriteFile(context.Background(), "/runbooks/rb-worker.yaml", []byte(body), ""); err != nil {
		t.Fatalf("write runbook: %v", err)
	}
}

func workerTestRequest(t *testing.T, store *FSStore, runID string) {
	t.Helper()
	req := RunRequest{RunID: runID, RunbookID: "rb-worker", Tenant: "default"}
	data, _ := json.Marshal(req)
	if err := store.WriteFile(context.Background(), "/.queues/runbook/"+runID+".json", data, ""); err != nil {
		t.Fatalf("write request: %v", err)
	}
}

func newWorker(store *FSStore) *Worker {
	return &Worker{
		Store:       store,
		Engine:      &Engine{Executor: ExecutorFunc(func(context.Context, *Run, Step) (string, error) { return "ok", nil })},
		RunbookRoot: "/runbooks",
		QueueRoot:   "/.queues/runbook",
		StateRoot:   "/.runs/runbook",
		WorkerID:    "w1",
		Lease:       time.Minute,
	}
}

func TestWorkerRunOnce(t *testing.T) {
	store := workerTestStore(t)
	workerTestRunbook(t, store)
	workerTestRequest(t, store, "run1")
	worker := newWorker(store)

	processed, err := worker.RunOnce(context.Background())
	if err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	data, err := store.ReadFile(context.Background(), "/.runs/runbook/run1.json")
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	var run Run
	if err := json.Unmarshal(data, &run); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if run.State != RunSucceeded || len(run.Results) != 1 {
		t.Fatalf("run = %+v", run)
	}
	if exists, _ := store.Stat(context.Background(), "/.queues/runbook/run1.json"); exists {
		t.Fatal("queue request was not removed")
	}
	processed, err = worker.RunOnce(context.Background())
	if err != nil || processed {
		t.Fatalf("second processed=%v err=%v", processed, err)
	}
}

func TestWorkerSkipsLiveClaim(t *testing.T) {
	store := workerTestStore(t)
	workerTestRunbook(t, store)
	workerTestRequest(t, store, "run2")
	claim, _ := json.Marshal(claimRecord{WorkerID: "other", ClaimedAt: time.Now().UTC()})
	if err := store.WriteFile(context.Background(), "/.queues/runbook/run2.claim", claim, ""); err != nil {
		t.Fatal(err)
	}
	worker := newWorker(store)
	processed, err := worker.RunOnce(context.Background())
	if err != nil || processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
}

func TestWorkerReclaimsStaleClaim(t *testing.T) {
	store := workerTestStore(t)
	workerTestRunbook(t, store)
	workerTestRequest(t, store, "run3")
	claim, _ := json.Marshal(claimRecord{WorkerID: "other", ClaimedAt: time.Now().Add(-time.Hour).UTC()})
	if err := store.WriteFile(context.Background(), "/.queues/runbook/run3.claim", claim, ""); err != nil {
		t.Fatal(err)
	}
	worker := newWorker(store)
	processed, err := worker.RunOnce(context.Background())
	if err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	state, err := store.ReadFile(context.Background(), "/.runs/runbook/run3.json")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	var run Run
	_ = json.Unmarshal(state, &run)
	if run.State != RunSucceeded {
		t.Fatalf("run = %+v", run)
	}
}

func TestWorkerMissingRunbookFailsRun(t *testing.T) {
	store := workerTestStore(t)
	req := RunRequest{RunID: "run4", RunbookID: "missing"}
	data, _ := json.Marshal(req)
	if err := store.WriteFile(context.Background(), "/.queues/runbook/run4.json", data, ""); err != nil {
		t.Fatal(err)
	}
	worker := newWorker(store)
	if processed, err := worker.RunOnce(context.Background()); err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	state, err := store.ReadFile(context.Background(), "/.runs/runbook/run4.json")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	var run Run
	_ = json.Unmarshal(state, &run)
	if run.State != RunFailed {
		t.Fatalf("run = %+v", run)
	}
}

func TestFSStoreCAS(t *testing.T) {
	store := workerTestStore(t)
	ctx := context.Background()
	if err := store.WriteFile(ctx, "/x", []byte("a"), "absent"); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile(ctx, "/x", []byte("b"), "absent"); err != ErrConflict {
		t.Fatalf("second absent write err=%v", err)
	}
	current, _ := store.ReadFile(ctx, "/x")
	if err := store.WriteFile(ctx, "/x", []byte("c"), Checksum(current)); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile(ctx, "/x", []byte("d"), Checksum(current)); err != ErrConflict {
		t.Fatalf("stale CAS err=%v", err)
	}
	if err := store.DeleteFile(ctx, "/x"); err != nil {
		t.Fatal(err)
	}
	if exists, _ := store.Stat(ctx, "/x"); exists {
		t.Fatal("file still exists")
	}
	_ = os.Remove(filepath.Join(store.Dir, "nonexistent"))
}

func TestWorkerApproveResumes(t *testing.T) {
	store := workerTestStore(t)
	body := `
version: 1
id: rb-approval
name: Approval flow
steps:
  - { id: before, action: notify }
  - { id: gate, action: approval }
  - { id: after, action: notify }
`
	if err := store.WriteFile(context.Background(), "/runbooks/rb-approval.yaml", []byte(body), ""); err != nil {
		t.Fatal(err)
	}
	worker := newWorker(store)
	request, err := worker.Submit(context.Background(), RunRequest{RunbookID: "rb-approval"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if processed, err := worker.RunOnce(context.Background()); err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	run, err := worker.LoadRun(context.Background(), request.RunID)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if run.State != RunAwaitingApproval {
		t.Fatalf("state = %s, want awaiting_approval", run.State)
	}
	run, err = worker.Approve(context.Background(), request.RunID, "alice")
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if run.State != RunSucceeded || run.ApprovedBy != "alice" {
		t.Fatalf("run = %+v", run)
	}
	if len(run.Results) != 2 {
		t.Fatalf("results = %+v", run.Results)
	}
	if _, err := worker.Approve(context.Background(), request.RunID, "bob"); err == nil {
		t.Fatal("approving a finished run should fail")
	}
}

func TestWorkerApproveRequiresApprover(t *testing.T) {
	store := workerTestStore(t)
	if _, err := newWorker(store).Approve(context.Background(), "run1", ""); err == nil {
		t.Fatal("empty approver should fail")
	}
}

func TestWorkerSubmitValidation(t *testing.T) {
	store := workerTestStore(t)
	worker := newWorker(store)
	if _, err := worker.Submit(context.Background(), RunRequest{}); err == nil {
		t.Fatal("missing runbook id should fail")
	}
	if _, err := worker.Submit(context.Background(), RunRequest{RunbookID: "rb", RunID: "../escape"}); err == nil {
		t.Fatal("path traversal run id should fail")
	}
	for _, id := range []string{"", ".", "..", "a/b", "a\\b", "bad id"} {
		if err := validRunID(id); err == nil {
			t.Fatalf("validRunID(%q) = nil", id)
		}
	}
	for _, id := range []string{"run-1", "abc_DEF.9"} {
		if err := validRunID(id); err != nil {
			t.Fatalf("validRunID(%q) = %v", id, err)
		}
	}
	if _, err := worker.LoadRun(context.Background(), "../etc/passwd"); err == nil {
		t.Fatal("load traversal should fail")
	}
}

func TestWorkerListRunbooksAndRuns(t *testing.T) {
	store := workerTestStore(t)
	workerTestRunbook(t, store)
	body := `
version: 1
id: rb-bad
name: Bad
steps: []
`
	if err := store.WriteFile(context.Background(), "/runbooks/rb-bad.yaml", []byte(body), ""); err != nil {
		t.Fatal(err)
	}
	worker := newWorker(store)
	runbooks, err := worker.ListRunbooks(context.Background())
	if err != nil {
		t.Fatalf("list runbooks: %v", err)
	}
	if len(runbooks) != 1 || runbooks[0].ID != "rb-worker" {
		t.Fatalf("runbooks = %+v", runbooks)
	}
	if _, err := worker.Submit(context.Background(), RunRequest{RunbookID: "rb-worker"}); err != nil {
		t.Fatal(err)
	}
	if processed, err := worker.RunOnce(context.Background()); err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	runs, err := worker.ListRuns(context.Background())
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	if len(runs) != 1 || runs[0].State != RunSucceeded {
		t.Fatalf("runs = %+v", runs)
	}
}

func TestManagedStoreCAS(t *testing.T) {
	ctx := context.Background()
	base := memory.New()
	store := NewManagedStore(base, base, "tester", "test")

	if err := store.WriteFile(ctx, "/.queues/runbook/r1.json", []byte("one"), "absent"); err != nil {
		t.Fatalf("absent write: %v", err)
	}
	if err := store.WriteFile(ctx, "/.queues/runbook/r1.json", []byte("two"), "absent"); !errors.Is(err, ErrConflict) {
		t.Fatalf("second absent write err = %v", err)
	}
	content, err := store.ReadFile(ctx, "/.queues/runbook/r1.json")
	if err != nil || string(content) != "one" {
		t.Fatalf("read content=%q err=%v", content, err)
	}
	if exists, err := store.Stat(ctx, "/.queues/runbook/r1.json"); err != nil || !exists {
		t.Fatalf("exists=%v err=%v", exists, err)
	}
	_, version, found, err := base.ReadFileVersioned(ctx, "/.queues/runbook/r1.json")
	if err != nil || !found {
		t.Fatalf("version found=%v err=%v", found, err)
	}
	if err := store.WriteFile(ctx, "/.queues/runbook/r1.json", []byte("three"), version.ContentSHA256); err != nil {
		t.Fatalf("hash CAS: %v", err)
	}
	if err := store.WriteFile(ctx, "/.queues/runbook/r1.json", []byte("four"), version.VersionID); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale CAS err = %v", err)
	}
	_, current, _, _ := base.ReadFileVersioned(ctx, "/.queues/runbook/r1.json")
	if err := store.WriteFile(ctx, "/.queues/runbook/r1.json", []byte("five"), current.VersionID); err != nil {
		t.Fatalf("version CAS: %v", err)
	}
	if err := store.DeleteFile(ctx, "/.queues/runbook/r1.json"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if exists, err := store.Stat(ctx, "/.queues/runbook/r1.json"); err != nil || exists {
		t.Fatalf("exists after delete=%v err=%v", exists, err)
	}
	names, err := store.ListDir(ctx, "/.queues/runbook")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(names) != 0 {
		t.Fatalf("names = %v", names)
	}
	if err := store.WriteFile(ctx, "/.queues/runbook/r2.json", []byte("x"), "not-the-version"); !errors.Is(err, ErrConflict) {
		t.Fatalf("missing expected version err = %v", err)
	}
	if err := store.WriteFile(ctx, "/.queues/runbook/r2.json", []byte("x"), "absent"); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile(ctx, "/.queues/runbook/r2.json", []byte("y"), "wrong"); !errors.Is(err, ErrConflict) {
		t.Fatalf("wrong version err = %v", err)
	}
}

func TestManagedStoreRunsWorker(t *testing.T) {
	ctx := context.Background()
	base := memory.New()
	store := NewManagedStore(base, base, "tester", "test")
	body := `
version: 1
id: rb-managed
name: Managed
steps:
  - { id: n, action: notify }
`
	if err := store.WriteFile(ctx, "/.runbooks/rb-managed.yaml", []byte(body), "absent"); err != nil {
		t.Fatal(err)
	}
	worker := &Worker{
		Store:       store,
		Engine:      &Engine{Executor: ExecutorFunc(func(context.Context, *Run, Step) (string, error) { return "ok", nil })},
		RunbookRoot: "/.runbooks",
		QueueRoot:   "/.queues/runbook",
		StateRoot:   "/.runs/runbook",
		WorkerID:    "w1",
		Lease:       time.Minute,
	}
	request, err := worker.Submit(ctx, RunRequest{RunbookID: "rb-managed"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if processed, err := worker.RunOnce(ctx); err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	run, err := worker.LoadRun(ctx, request.RunID)
	if err != nil || run.State != RunSucceeded {
		t.Fatalf("run=%+v err=%v", run, err)
	}
	if exists, _ := store.Stat(ctx, "/.queues/runbook/"+request.RunID+".json"); exists {
		t.Fatal("queue request not removed")
	}
}

func TestWorkerSubmitApprovalResumes(t *testing.T) {
	store := workerTestStore(t)
	body := `
version: 1
id: rb-approval2
name: Approval flow
steps:
  - { id: before, action: notify }
  - { id: gate, action: approval }
  - { id: after, action: notify }
`
	if err := store.WriteFile(context.Background(), "/runbooks/rb-approval2.yaml", []byte(body), ""); err != nil {
		t.Fatal(err)
	}
	worker := newWorker(store)
	request, err := worker.Submit(context.Background(), RunRequest{RunbookID: "rb-approval2"})
	if err != nil {
		t.Fatal(err)
	}
	if processed, err := worker.RunOnce(context.Background()); err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	if _, err := worker.SubmitApproval(context.Background(), request.RunID, "alice"); err != nil {
		t.Fatalf("submit approval: %v", err)
	}
	if processed, err := worker.RunOnce(context.Background()); err != nil || !processed {
		t.Fatalf("approval processed=%v err=%v", processed, err)
	}
	run, err := worker.LoadRun(context.Background(), request.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if run.State != RunSucceeded || run.ApprovedBy != "alice" {
		t.Fatalf("run=%+v", run)
	}
	if exists, _ := store.Stat(context.Background(), "/.queues/runbook/"+request.RunID+".json"); exists {
		t.Fatal("approval request not removed")
	}
	if _, err := worker.SubmitApproval(context.Background(), request.RunID, "bob"); err == nil {
		t.Fatal("approving a finished run should fail")
	}
}

func TestWorkerProductionApprovalSegregation(t *testing.T) {
	store := workerTestStore(t)
	body := `
version: 1
id: rb-prod
name: Production change
guards:
  environment: production
steps:
  - { id: gate, action: approval }
  - { id: n, action: notify }
`
	if err := store.WriteFile(context.Background(), "/runbooks/rb-prod.yaml", []byte(body), ""); err != nil {
		t.Fatal(err)
	}
	worker := newWorker(store)
	request, err := worker.Submit(context.Background(), RunRequest{RunbookID: "rb-prod", RequestedBy: "alice@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if processed, err := worker.RunOnce(context.Background()); err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	run, err := worker.LoadRun(context.Background(), request.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if run.RequestedBy != "alice@example.com" {
		t.Fatalf("requestedBy = %q", run.RequestedBy)
	}
	if _, err := worker.SubmitApproval(context.Background(), request.RunID, "alice@example.com"); err == nil {
		t.Fatal("self-approval of a production run should fail")
	}
	if _, err := worker.Approve(context.Background(), request.RunID, "alice@example.com"); err == nil {
		t.Fatal("direct self-approval should fail")
	}
	if _, err := worker.SubmitApproval(context.Background(), request.RunID, "bob@example.com"); err != nil {
		t.Fatalf("approval by another user: %v", err)
	}
	if processed, err := worker.RunOnce(context.Background()); err != nil || !processed {
		t.Fatalf("approval processed=%v err=%v", processed, err)
	}
	run, err = worker.LoadRun(context.Background(), request.RunID)
	if err != nil || run.State != RunSucceeded || run.ApprovedBy != "bob@example.com" {
		t.Fatalf("run=%+v err=%v", run, err)
	}
}

func TestWorkerStagingAllowsSelfApproval(t *testing.T) {
	store := workerTestStore(t)
	body := `
version: 1
id: rb-stage
name: Staging change
guards:
  environment: staging
steps:
  - { id: gate, action: approval }
  - { id: n, action: notify }
`
	if err := store.WriteFile(context.Background(), "/runbooks/rb-stage.yaml", []byte(body), ""); err != nil {
		t.Fatal(err)
	}
	worker := newWorker(store)
	request, err := worker.Submit(context.Background(), RunRequest{RunbookID: "rb-stage", RequestedBy: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if processed, err := worker.RunOnce(context.Background()); err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	if _, err := worker.Approve(context.Background(), request.RunID, "alice"); err != nil {
		t.Fatalf("staging self-approval should be allowed: %v", err)
	}
}

func TestWorkerDenyAndCancel(t *testing.T) {
	store := workerTestStore(t)
	body := `
version: 1
id: rb-deny
name: Deny
steps:
  - { id: gate, action: approval }
  - { id: n, action: notify }
`
	if err := store.WriteFile(context.Background(), "/runbooks/rb-deny.yaml", []byte(body), ""); err != nil {
		t.Fatal(err)
	}
	worker := newWorker(store)
	request, err := worker.Submit(context.Background(), RunRequest{RunbookID: "rb-deny"})
	if err != nil {
		t.Fatal(err)
	}
	if processed, err := worker.RunOnce(context.Background()); err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	if _, err := worker.Deny(context.Background(), request.RunID, ""); err == nil {
		t.Fatal("deny without actor should fail")
	}
	run, err := worker.Deny(context.Background(), request.RunID, "alice")
	if err != nil || run.State != RunDenied || run.DeniedBy != "alice" {
		t.Fatalf("run=%+v err=%v", run, err)
	}
	if _, err := worker.Approve(context.Background(), request.RunID, "bob"); err == nil {
		t.Fatal("approving a denied run should fail")
	}
	if _, err := worker.Cancel(context.Background(), request.RunID, "bob"); err == nil {
		t.Fatal("cancelling a denied run should fail")
	}

	// A fresh run can be cancelled while awaiting approval.
	request, err = worker.Submit(context.Background(), RunRequest{RunbookID: "rb-deny"})
	if err != nil {
		t.Fatal(err)
	}
	if processed, err := worker.RunOnce(context.Background()); err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	run, err = worker.Cancel(context.Background(), request.RunID, "carol")
	if err != nil || run.State != RunCancelled || run.CancelledBy != "carol" {
		t.Fatalf("run=%+v err=%v", run, err)
	}
}

func TestWorkerAutoApproveNonProd(t *testing.T) {
	store := workerTestStore(t)
	body := `
version: 1
id: rb-auto
name: Auto
guards:
  environment: staging
steps:
  - { id: gate, action: approval }
  - { id: n, action: notify }
`
	if err := store.WriteFile(context.Background(), "/runbooks/rb-auto.yaml", []byte(body), ""); err != nil {
		t.Fatal(err)
	}
	worker := newWorker(store)
	worker.AutoApproveNonProd = true
	request, err := worker.Submit(context.Background(), RunRequest{RunbookID: "rb-auto"})
	if err != nil {
		t.Fatal(err)
	}
	if processed, err := worker.RunOnce(context.Background()); err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	run, err := worker.LoadRun(context.Background(), request.RunID)
	if err != nil || run.State != RunSucceeded || run.ApprovedBy != "auto" {
		t.Fatalf("run=%+v err=%v", run, err)
	}

	prod := `
version: 1
id: rb-auto-prod
name: Auto prod
guards:
  environment: production
steps:
  - { id: gate, action: approval }
  - { id: n, action: notify }
`
	if err := store.WriteFile(context.Background(), "/runbooks/rb-auto-prod.yaml", []byte(prod), ""); err != nil {
		t.Fatal(err)
	}
	request, err = worker.Submit(context.Background(), RunRequest{RunbookID: "rb-auto-prod"})
	if err != nil {
		t.Fatal(err)
	}
	if processed, err := worker.RunOnce(context.Background()); err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	run, err = worker.LoadRun(context.Background(), request.RunID)
	if err != nil || run.State != RunAwaitingApproval {
		t.Fatalf("production run=%+v err=%v", run, err)
	}
}

func TestWorkerListRecentRunsIsBounded(t *testing.T) {
	store := workerTestStore(t)
	workerTestRunbook(t, store)
	worker := newWorker(store)
	ctx := context.Background()
	var ids []string
	for i := 0; i < 5; i++ {
		request, err := worker.Submit(ctx, RunRequest{RunbookID: "rb-worker"})
		if err != nil {
			t.Fatalf("submit %d: %v", i, err)
		}
		ids = append(ids, request.RunID)
		if processed, err := worker.RunOnce(ctx); err != nil || !processed {
			t.Fatalf("run %d processed=%v err=%v", i, processed, err)
		}
	}
	recent, err := worker.ListRecentRuns(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 2 {
		t.Fatalf("recent runs = %d, want 2", len(recent))
	}
	// The last two submitted runs are the newest.
	want := map[string]bool{ids[3]: true, ids[4]: true}
	for _, run := range recent {
		if !want[run.ID] {
			t.Fatalf("unexpected run %q in recent set", run.ID)
		}
	}
	all, err := worker.ListRuns(ctx)
	if err != nil || len(all) != 5 {
		t.Fatalf("all runs=%d err=%v", len(all), err)
	}
}
