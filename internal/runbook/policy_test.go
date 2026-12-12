package runbook

import (
	"context"
	"testing"
)

func TestAutoApprovePolicy(t *testing.T) {
	policy, err := ParseAutoApprovePolicy([]byte("enabled: true\npartitions: [staging, dev]\nrunbooks: [restart-api, ' * ']\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !policy.Allows("staging", "restart-api") {
		t.Fatal("staging/restart-api should be allowed")
	}
	if !policy.Allows("dev", "anything") {
		t.Fatal("* runbooks should match")
	}
	if policy.Allows("payments", "restart-api") {
		t.Fatal("payments should not be allowed")
	}
	disabled, _ := ParseAutoApprovePolicy([]byte("enabled: false\n"))
	if disabled.Allows("staging", "restart-api") {
		t.Fatal("disabled policy should deny")
	}
	if _, err := ParseAutoApprovePolicy([]byte("enabled: [oops")); err == nil {
		t.Fatal("malformed policy should fail")
	}
}

func TestWorkerAutoApproveFromPolicy(t *testing.T) {
	store := workerTestStore(t)
	body := `
version: 1
id: rb-auto
name: Auto approval
partition: staging
guards: { environment: staging }
steps:
  - { id: gate, action: approval }
  - { id: after, action: notify }
`
	if err := store.WriteFile(context.Background(), "/runbooks/rb-auto.yaml", []byte(body), ""); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile(context.Background(), "/runbooks/policy.yaml",
		[]byte("enabled: true\npartitions: [staging]\n"), ""); err != nil {
		t.Fatal(err)
	}
	worker := newWorker(store)
	request, err := worker.Submit(context.Background(), RunRequest{RunbookID: "rb-auto", Partition: "staging"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	run, err := worker.LoadRun(context.Background(), request.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if run.State != RunSucceeded || run.ApprovedBy != "auto" {
		t.Fatalf("run = %+v", run)
	}

	// A malformed policy fails closed even when the legacy flag is set.
	worker.AutoApproveNonProd = true
	if err := store.WriteFile(context.Background(), "/runbooks/policy.yaml", []byte("enabled: [oops"), ""); err != nil {
		t.Fatal(err)
	}
	second, err := worker.Submit(context.Background(), RunRequest{RunbookID: "rb-auto", Partition: "staging"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	run, err = worker.LoadRun(context.Background(), second.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if run.State != RunAwaitingApproval {
		t.Fatalf("malformed policy should gate, got %s", run.State)
	}
}

func TestWorkerAutoApproveProductionNever(t *testing.T) {
	store := workerTestStore(t)
	body := `
version: 1
id: rb-prod
name: Prod
partition: staging
guards: { environment: production }
steps:
  - { id: gate, action: approval }
`
	if err := store.WriteFile(context.Background(), "/runbooks/rb-prod.yaml", []byte(body), ""); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile(context.Background(), "/runbooks/policy.yaml",
		[]byte("enabled: true\n"), ""); err != nil {
		t.Fatal(err)
	}
	worker := newWorker(store)
	worker.AutoApproveNonProd = true
	request, err := worker.Submit(context.Background(), RunRequest{RunbookID: "rb-prod", Partition: "staging"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	run, err := worker.LoadRun(context.Background(), request.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if run.State != RunAwaitingApproval {
		t.Fatalf("production run auto-approved: %+v", run)
	}
}
