package chaos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RunStatus is the outcome of one experiment run.
type RunStatus string

const (
	RunSucceeded RunStatus = "succeeded"
	RunAborted   RunStatus = "aborted"
	RunFailed    RunStatus = "failed"
)

// CheckResult is one steady-state probe observation.
type CheckResult struct {
	Kind      string    `json:"kind"`
	Target    string    `json:"target"`
	OK        bool      `json:"ok"`
	Detail    string    `json:"detail,omitempty"`
	CheckedAt time.Time `json:"checkedAt"`
}

// RunRecord is the durable evidence for one experiment run.
type RunRecord struct {
	Version      int           `json:"version"`
	ExperimentID string        `json:"experimentId"`
	Partition    string        `json:"partition,omitempty"`
	Status       RunStatus     `json:"status"`
	StartedAt    time.Time     `json:"startedAt"`
	EndedAt      time.Time     `json:"endedAt,omitempty"`
	AbortedBy    string        `json:"abortedBy,omitempty"`
	Error        string        `json:"error,omitempty"`
	SteadyState  []CheckResult `json:"steadyState,omitempty"`
	Recovery     []CheckResult `json:"recovery,omitempty"`
}

// Runner executes one experiment: steady-state snapshot, apply, poll, abort on
// guard breach, delete, verify recovery, and write the run record.
type Runner struct {
	// Apply and Remove install/reap the Chaos Mesh CRD.
	Apply  func(ctx context.Context, manifest []byte) error
	Remove func(ctx context.Context, manifest []byte) error
	// Probe checks one steady-state target. A nil Probe skips probing.
	Probe func(ctx context.Context, check SteadyState) CheckResult
	// ReportDir, when set, receives <experiment>-<run>.json.
	ReportDir string
	// PollInterval defaults to 10s.
	PollInterval time.Duration
	// RecoveryTimeout bounds how long a delete waits for probes to pass.
	RecoveryTimeout time.Duration
	// Sleep is injectable for tests.
	Sleep func(ctx context.Context, d time.Duration) error
	// Now is injectable for tests.
	Now func() time.Time
	// Abort receives external cancellations (for example an operator abort).
	Abort func() bool
	// Approval and ApprovalSecret authorize experiments that require it.
	Approval       *Approval
	ApprovalSecret string
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now().UTC()
	}
	return time.Now().UTC()
}

func (r *Runner) pollInterval() time.Duration {
	if r.PollInterval > 0 {
		return r.PollInterval
	}
	return 10 * time.Second
}

func (r *Runner) recoveryTimeout() time.Duration {
	if r.RecoveryTimeout > 0 {
		return r.RecoveryTimeout
	}
	return 2 * time.Minute
}

func (r *Runner) sleep(ctx context.Context, d time.Duration) error {
	if r.Sleep != nil {
		return r.Sleep(ctx, d)
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Run executes the experiment and always reaps the CRD and writes a record.
func (r *Runner) Run(ctx context.Context, exp Experiment) (RunRecord, error) {
	if err := exp.Validate(); err != nil {
		return RunRecord{}, err
	}
	if RequiresApproval(exp) {
		if err := VerifyApproval(r.ApprovalSecret, exp, r.Approval, r.now()); err != nil {
			return RunRecord{}, err
		}
	}
	if r.Apply == nil || r.Remove == nil {
		return RunRecord{}, errors.New("chaos: runner requires apply and remove")
	}
	manifest, err := ChaosMeshManifest(exp)
	if err != nil {
		return RunRecord{}, err
	}
	record := RunRecord{
		Version: 1, ExperimentID: exp.ID, Partition: exp.Partition,
		Status: RunSucceeded, StartedAt: r.now(),
	}
	record.SteadyState = r.checkAll(ctx, exp)
	for _, check := range record.SteadyState {
		if !check.OK {
			record.Status = RunAborted
			record.AbortedBy = "steady-state"
			record.EndedAt = r.now()
			writeRecord(record, r.ReportDir)
			return record, fmt.Errorf("chaos: steady state failed before start")
		}
	}
	if err := r.Apply(ctx, manifest); err != nil {
		record.Status = RunFailed
		record.Error = err.Error()
		record.EndedAt = r.now()
		writeRecord(record, r.ReportDir)
		return record, err
	}

	duration, _ := time.ParseDuration(exp.Fault.Duration)
	deadline := r.now().Add(duration)
	failures := 0
	for {
		if r.Abort != nil && r.Abort() {
			record.Status = RunAborted
			record.AbortedBy = "operator"
			break
		}
		remaining := deadline.Sub(r.now())
		if remaining <= 0 {
			break
		}
		wait := r.pollInterval()
		if remaining < wait {
			wait = remaining
		}
		if err := r.sleep(ctx, wait); err != nil {
			record.Status = RunAborted
			record.AbortedBy = "context"
			break
		}
		checks := r.checkAll(ctx, exp)
		record.SteadyState = append(record.SteadyState, checks...)
		for _, check := range checks {
			if check.OK {
				failures = 0
				continue
			}
			failures++
		}
		if failures >= abortThreshold(exp.Guards) {
			record.Status = RunAborted
			record.AbortedBy = "guard"
			break
		}
	}

	if err := r.Remove(ctx, manifest); err != nil && record.Status != RunAborted {
		record.Status = RunFailed
		record.Error = err.Error()
	}
	record.Recovery = r.awaitRecovery(ctx, exp)
	for _, check := range record.Recovery {
		if !check.OK && record.Status == RunSucceeded {
			record.Status = RunFailed
			record.Error = "steady state did not recover"
		}
	}
	record.EndedAt = r.now()
	writeRecord(record, r.ReportDir)
	if record.Status == RunFailed {
		return record, fmt.Errorf("chaos: %s", strings.TrimSpace(record.Error))
	}
	return record, nil
}

func (r *Runner) checkAll(ctx context.Context, exp Experiment) []CheckResult {
	if r.Probe == nil {
		return nil
	}
	out := make([]CheckResult, 0, len(exp.SteadyState))
	for _, check := range exp.SteadyState {
		result := r.Probe(ctx, check)
		if result.CheckedAt.IsZero() {
			result.CheckedAt = r.now()
		}
		out = append(out, result)
	}
	return out
}

func (r *Runner) awaitRecovery(ctx context.Context, exp Experiment) []CheckResult {
	if r.Probe == nil || len(exp.SteadyState) == 0 {
		return nil
	}
	deadline := r.now().Add(r.recoveryTimeout())
	var last []CheckResult
	for {
		last = r.checkAll(ctx, exp)
		allOK := true
		for _, check := range last {
			if !check.OK {
				allOK = false
				break
			}
		}
		if allOK || r.now().After(deadline) {
			return last
		}
		if err := r.sleep(ctx, r.pollInterval()); err != nil {
			return last
		}
	}
}

// abortThreshold reads `probe:failures>=N` from guards.abortOn; the default is
// three consecutive failed polls.
func abortThreshold(guards Guards) int {
	for _, rule := range guards.AbortOn {
		rule = strings.TrimSpace(rule)
		if !strings.HasPrefix(rule, "probe:failures>=") {
			continue
		}
		var value int
		if _, err := fmt.Sscanf(rule, "probe:failures>=%d", &value); err == nil && value > 0 {
			return value
		}
	}
	return 3
}

func writeRecord(record RunRecord, dir string) {
	if strings.TrimSpace(dir) == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return
	}
	name := fmt.Sprintf("%s-%d.json", record.ExperimentID, record.StartedAt.UnixNano())
	_ = os.WriteFile(filepath.Join(dir, name), append(data, '\n'), 0o600)
}

// LoadRecord reads a run record from disk.
func LoadRecord(path string) (RunRecord, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return RunRecord{}, err
	}
	var record RunRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return RunRecord{}, err
	}
	return record, nil
}
