package runbook

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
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
