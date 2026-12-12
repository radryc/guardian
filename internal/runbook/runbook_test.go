package runbook

import (
	"context"
	"errors"
	"testing"
)

func testRunbook() Runbook {
	return Runbook{
		ID: "restart-api", Name: "Restart API",
		Parameters: []Parameter{{Name: "reason", Type: "string", Required: true}},
		Steps: []Step{
			{ID: "preflight", Action: "doctor.query"},
			{ID: "restart", Action: "guardian.reconcile"},
			{ID: "verify", Action: "probe.run"},
		},
	}
}

func TestValidate(t *testing.T) {
	rb := testRunbook()
	if err := rb.Validate(); err != nil {
		t.Fatalf("valid runbook rejected: %v", err)
	}
	cases := []Runbook{
		{Name: "x", Steps: []Step{{ID: "s", Action: "a"}}},
		{ID: "x", Steps: []Step{{ID: "s", Action: "a"}}},
		{ID: "x", Name: "x"},
		{ID: "x", Name: "x", Parameters: []Parameter{{Name: "p", Type: "enum"}}, Steps: []Step{{ID: "s", Action: "a"}}},
		{ID: "x", Name: "x", Steps: []Step{{ID: "s"}, {ID: "s", Action: "a"}}},
		{ID: "x", Name: "x", Steps: []Step{{ID: "s", Action: "a", Retry: -1}}},
	}
	for i, c := range cases {
		if err := c.Validate(); err == nil {
			t.Fatalf("case %d: expected an error", i)
		}
	}
}

func TestResolveParameters(t *testing.T) {
	rb := Runbook{Parameters: []Parameter{
		{Name: "reason", Type: "string", Required: true},
		{Name: "namespace", Type: "enum", Values: []string{"api"}, Default: "api"},
	}}
	got, err := rb.ResolveParameters(map[string]string{"reason": "deploy"})
	if err != nil || got["namespace"] != "api" {
		t.Fatalf("resolve = %+v,%v", got, err)
	}
	if _, err := rb.ResolveParameters(nil); err == nil {
		t.Fatal("missing required parameter should fail")
	}
	if _, err := rb.ResolveParameters(map[string]string{"reason": "x", "namespace": "other"}); err == nil {
		t.Fatal("invalid enum value should fail")
	}
}

func TestEngineSucceeds(t *testing.T) {
	ctx := context.Background()
	e := &Engine{Executor: ExecutorFunc(func(context.Context, *Run, Step) (string, error) { return "ok", nil })}
	run, err := e.Start(ctx, testRunbook(), map[string]string{"reason": "x"})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if run.State != RunSucceeded || len(run.Results) != 3 {
		t.Fatalf("run = %+v", run)
	}
}

func TestEngineApproval(t *testing.T) {
	ctx := context.Background()
	rb := testRunbook()
	rb.Steps = append(rb.Steps[:2], append([]Step{{ID: "approve", Action: "approval"}}, rb.Steps[2:]...)...)
	e := &Engine{Executor: ExecutorFunc(func(context.Context, *Run, Step) (string, error) { return "ok", nil })}
	run, err := e.Start(ctx, rb, map[string]string{"reason": "x"})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if run.State != RunAwaitingApproval {
		t.Fatalf("state = %q, want awaiting_approval", run.State)
	}
	if err := e.Approve(ctx, rb, run, "alice"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if run.State != RunSucceeded || run.ApprovedBy != "alice" {
		t.Fatalf("run = %+v", run)
	}
}

func TestEngineFailureAndCompensation(t *testing.T) {
	ctx := context.Background()
	rb := Runbook{
		ID: "x", Name: "x",
		Steps: []Step{
			{ID: "s1", Action: "a", OnFailure: []Step{{ID: "cleanup", Action: "a"}}},
			{ID: "s2", Action: "b"},
		},
	}
	e := &Engine{Executor: ExecutorFunc(func(_ context.Context, _ *Run, step Step) (string, error) {
		if step.ID == "s1" {
			return "", errors.New("boom")
		}
		return "ok", nil
	})}
	run, err := e.Start(ctx, rb, nil)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if run.State != RunFailed {
		t.Fatalf("state = %q, want failed", run.State)
	}
	found := false
	for _, r := range run.Results {
		if r.StepID == "cleanup" {
			found = true
		}
	}
	if !found {
		t.Fatal("compensation step did not run")
	}
}

func TestEngineContinueOnError(t *testing.T) {
	ctx := context.Background()
	rb := Runbook{
		ID: "x", Name: "x",
		Steps: []Step{
			{ID: "s1", Action: "a", ContinueOnError: true},
			{ID: "s2", Action: "b"},
		},
	}
	e := &Engine{Executor: ExecutorFunc(func(_ context.Context, _ *Run, step Step) (string, error) {
		if step.ID == "s1" {
			return "", errors.New("boom")
		}
		return "ok", nil
	})}
	run, _ := e.Start(ctx, rb, nil)
	if run.State != RunSucceeded {
		t.Fatalf("state = %q, want succeeded", run.State)
	}
}

func TestEngineRetry(t *testing.T) {
	ctx := context.Background()
	rb := Runbook{ID: "x", Name: "x", Steps: []Step{{ID: "s1", Action: "a", Retry: 2}}}
	attempts := 0
	e := &Engine{Executor: ExecutorFunc(func(context.Context, *Run, Step) (string, error) {
		attempts++
		if attempts < 3 {
			return "", errors.New("transient")
		}
		return "ok", nil
	})}
	run, _ := e.Start(ctx, rb, nil)
	if run.State != RunSucceeded {
		t.Fatalf("state = %q", run.State)
	}
	if attempts != 3 {
		t.Fatalf("attempts = %d, want 3", attempts)
	}
}

func TestEngineCancel(t *testing.T) {
	ctx := context.Background()
	e := &Engine{Executor: ExecutorFunc(func(context.Context, *Run, Step) (string, error) { return "ok", nil })}
	rb := testRunbook()
	rb.Steps = []Step{{ID: "approve", Action: "approval"}}
	run, _ := e.Start(ctx, rb, map[string]string{"reason": "x"})
	e.Cancel(run, "bob")
	if run.State != RunCancelled || run.CancelledBy != "bob" {
		t.Fatalf("run = %+v", run)
	}
}

func BenchmarkEngineStart(b *testing.B) {
	e := &Engine{Executor: ExecutorFunc(func(context.Context, *Run, Step) (string, error) { return "ok", nil })}
	rb := testRunbook()
	params := map[string]string{"reason": "x"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Start(context.Background(), rb, params); err != nil {
			b.Fatal(err)
		}
	}
}

func TestEngineEdges(t *testing.T) {
	ctx := context.Background()
	if _, err := (&Engine{}).Start(ctx, Runbook{}, nil); err == nil {
		t.Fatal("expected a validation error")
	}
	rb := testRunbook()
	if _, err := (&Engine{}).Start(ctx, rb, nil); err == nil {
		t.Fatal("expected a parameter error")
	}
	run, err := (&Engine{}).Start(ctx, rb, map[string]string{"reason": "x"})
	if err != nil || run.State != RunSucceeded {
		t.Fatalf("nil executor = %+v,%v", run, err)
	}
	if err := (&Engine{}).Approve(ctx, rb, &Run{State: RunSucceeded}, "a"); err == nil {
		t.Fatal("expected a not-awaiting-approval error")
	}
	if err := (&Step{ID: "s", Action: "a", Timeout: "bogus"}).Validate(); err == nil {
		t.Fatal("expected a timeout error")
	}
}

func TestApprovalBindsParametersAndStep(t *testing.T) {
	ctx := context.Background()
	rb := testRunbook()
	rb.Steps = append([]Step{{ID: "approve", Action: "approval"}}, rb.Steps...)
	e := &Engine{Executor: ExecutorFunc(func(context.Context, *Run, Step) (string, error) { return "ok", nil })}
	run, err := e.Start(ctx, rb, map[string]string{"reason": "original"})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if run.State != RunAwaitingApproval || run.ApprovalHash == "" || run.ApprovalStep != 1 {
		t.Fatalf("run = %+v", run)
	}

	tampered := *run
	tampered.Parameters = map[string]string{"reason": "changed"}
	if err := e.Approve(ctx, rb, &tampered, "alice"); err == nil {
		t.Fatal("approval should reject changed parameters")
	}

	wrongStep := *run
	wrongStep.CurrentStep = 2
	if err := e.Approve(ctx, rb, &wrongStep, "alice"); err == nil {
		t.Fatal("approval should reject a moved cursor")
	}

	if err := e.Approve(ctx, rb, run, "alice"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if run.State != RunSucceeded {
		t.Fatalf("run = %+v", run)
	}
}

func TestParametersHashStable(t *testing.T) {
	first := ParametersHash(map[string]string{"a": "1", "b": "2"})
	second := ParametersHash(map[string]string{"b": "2", "a": "1"})
	if first != second {
		t.Fatalf("hash depends on map order: %s vs %s", first, second)
	}
	if first == ParametersHash(map[string]string{"a": "1", "b": "3"}) {
		t.Fatal("hash should change with values")
	}
}
