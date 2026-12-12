package chaos

import (
	"context"
	"os"
	"testing"
	"time"
)

type fakeClock struct{ at time.Time }

func (c *fakeClock) now() time.Time { return c.at }
func (c *fakeClock) sleep(_ context.Context, d time.Duration) error {
	c.at = c.at.Add(d)
	return nil
}

func workerExperiment() Experiment {
	return Experiment{
		Version: 1, ID: "exp-worker", Name: "Worker", Tenant: "default", Partition: "payments",
		Target: Target{Kind: "selector", Labels: map[string]string{"app": "api", "namespace": "payments"}, MaxAffected: 1},
		Fault:  Fault{Type: FaultPodKill, Duration: "30s", Parameters: map[string]string{}},
		SteadyState: []SteadyState{
			{Kind: "probe", Probe: "http://api/healthz"},
		},
		Guards: Guards{Environment: "staging", AbortOn: []string{"probe:failures>=3"}},
	}
}

func TestRunnerSucceedsAndWritesRecord(t *testing.T) {
	clock := &fakeClock{at: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)}
	dir := t.TempDir()
	var applied, removed bool
	runner := &Runner{
		Apply:  func(context.Context, []byte) error { applied = true; return nil },
		Remove: func(context.Context, []byte) error { removed = true; return nil },
		Probe: func(context.Context, SteadyState) CheckResult {
			return CheckResult{Kind: "probe", OK: true, Target: "api"}
		},
		ReportDir:    dir,
		PollInterval: 10 * time.Second,
		Now:          clock.now,
		Sleep:        clock.sleep,
	}
	record, err := runner.Run(context.Background(), workerExperiment())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !applied || !removed {
		t.Fatalf("applied=%v removed=%v", applied, removed)
	}
	if record.Status != RunSucceeded || record.EndedAt.IsZero() {
		t.Fatalf("record = %+v", record)
	}
	if len(record.SteadyState) < 2 {
		t.Fatalf("expected steady-state samples, got %d", len(record.SteadyState))
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("records = %v err=%v", entries, err)
	}
	loaded, err := LoadRecord(dir + "/" + entries[0].Name())
	if err != nil || loaded.ExperimentID != "exp-worker" {
		t.Fatalf("loaded = %+v err=%v", loaded, err)
	}
}

func TestRunnerAbortsOnGuard(t *testing.T) {
	clock := &fakeClock{at: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)}
	var failAfter int
	runner := &Runner{
		Apply:  func(context.Context, []byte) error { failAfter = 1; return nil },
		Remove: func(context.Context, []byte) error { failAfter = 0; return nil },
		Probe: func(context.Context, SteadyState) CheckResult {
			return CheckResult{Kind: "probe", OK: failAfter == 0}
		},
		PollInterval: 10 * time.Second,
		Now:          clock.now,
		Sleep:        clock.sleep,
	}
	record, err := runner.Run(context.Background(), workerExperiment())
	if err != nil {
		t.Fatalf("aborted run returned error: %v", err)
	}
	if record.Status != RunAborted || record.AbortedBy != "guard" {
		t.Fatalf("record = %+v", record)
	}
}

func TestRunnerOperatorAbortAndRecovery(t *testing.T) {
	clock := &fakeClock{at: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)}
	var failures int
	runner := &Runner{
		Apply:  func(context.Context, []byte) error { failures = 4; return nil },
		Remove: func(context.Context, []byte) error { failures = 0; return nil },
		Probe: func(context.Context, SteadyState) CheckResult {
			return CheckResult{Kind: "probe", OK: failures == 0}
		},
		PollInterval: 10 * time.Second,
		// Abort immediately, then recovery probes succeed after Remove.
		Abort: func() bool { return true },
		Now:   clock.now,
		Sleep: clock.sleep,
	}
	record, err := runner.Run(context.Background(), workerExperiment())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if record.Status != RunAborted || record.AbortedBy != "operator" {
		t.Fatalf("record = %+v", record)
	}
	if len(record.Recovery) == 0 || !record.Recovery[0].OK {
		t.Fatalf("recovery = %+v", record.Recovery)
	}
}

func TestAbortThreshold(t *testing.T) {
	if got := abortThreshold(Guards{}); got != 3 {
		t.Fatalf("default = %d", got)
	}
	if got := abortThreshold(Guards{AbortOn: []string{"slo:fast_burn", "probe:failures>=5"}}); got != 5 {
		t.Fatalf("explicit = %d", got)
	}
}
