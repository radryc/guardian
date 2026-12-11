package runbook

import (
	"context"
	"fmt"
	"time"
)

// RunState is the lifecycle of one runbook run.
type RunState string

const (
	RunQueued           RunState = "queued"
	RunRunning          RunState = "running"
	RunAwaitingApproval RunState = "awaiting_approval"
	RunSucceeded        RunState = "succeeded"
	RunFailed           RunState = "failed"
	RunCancelled        RunState = "cancelled"
	RunDenied           RunState = "denied"
	RunTimedOut         RunState = "timed_out"
)

// StepResult records one executed step.
type StepResult struct {
	StepID    string    `json:"stepId"`
	State     string    `json:"state"` // succeeded|failed|skipped
	Output    string    `json:"output,omitempty"`
	Error     string    `json:"error,omitempty"`
	Attempts  int       `json:"attempts,omitempty"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt"`
}

// Run is the durable state of one run.
type Run struct {
	Version     int               `json:"version"`
	ID          string            `json:"id"`
	RunbookID   string            `json:"runbookId"`
	Tenant      string            `json:"tenant,omitempty"`
	Partition   string            `json:"partition,omitempty"`
	State       RunState          `json:"state"`
	CurrentStep int               `json:"currentStep"`
	Parameters  map[string]string `json:"parameters,omitempty"`
	Results     []StepResult      `json:"results,omitempty"`
	RequestedBy string            `json:"requestedBy,omitempty"`
	ApprovedBy  string            `json:"approvedBy,omitempty"`
	DeniedBy    string            `json:"deniedBy,omitempty"`
	CancelledBy string            `json:"cancelledBy,omitempty"`
	CreatedAt   time.Time         `json:"createdAt"`
	UpdatedAt   time.Time         `json:"updatedAt"`
}

// Executor performs one typed action.
type Executor interface {
	ExecuteStep(ctx context.Context, run *Run, step Step) (string, error)
}

// ExecutorFunc adapts a function to Executor.
type ExecutorFunc func(ctx context.Context, run *Run, step Step) (string, error)

// ExecuteStep implements Executor.
func (f ExecutorFunc) ExecuteStep(ctx context.Context, run *Run, step Step) (string, error) {
	return f(ctx, run, step)
}

// Engine executes runbooks.
type Engine struct {
	Executor Executor
	Now      func() time.Time
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

func (e *Engine) newID() string {
	return fmt.Sprintf("run-%d", e.now().UnixNano())
}

// Start validates the runbook and parameters and executes until completion or
// an approval gate.
func (e *Engine) Start(ctx context.Context, rb Runbook, params map[string]string) (*Run, error) {
	if err := rb.Validate(); err != nil {
		return nil, err
	}
	resolved, err := rb.ResolveParameters(params)
	if err != nil {
		return nil, err
	}
	now := e.now()
	run := &Run{
		Version: 1, ID: e.newID(), RunbookID: rb.ID,
		Tenant: rb.Tenant, Partition: rb.Partition,
		State: RunRunning, Parameters: resolved, CreatedAt: now, UpdatedAt: now,
	}
	if err := e.advance(ctx, &rb, run); err != nil {
		return run, err
	}
	return run, nil
}

// Approve releases a run waiting at an approval step.
func (e *Engine) Approve(ctx context.Context, rb Runbook, run *Run, approver string) error {
	if run.State != RunAwaitingApproval {
		return fmt.Errorf("runbook: run is not awaiting approval")
	}
	run.ApprovedBy = approver
	run.CurrentStep++ // skip the approval step
	run.State = RunRunning
	run.UpdatedAt = e.now()
	return e.advance(ctx, &rb, run)
}

// Cancel stops a run.
func (e *Engine) Cancel(run *Run, actor string) {
	run.State = RunCancelled
	run.CancelledBy = actor
	run.UpdatedAt = e.now()
}

// Deny rejects a run waiting at an approval gate.
func (e *Engine) Deny(run *Run, actor string) error {
	if run.State != RunAwaitingApproval {
		return fmt.Errorf("runbook: run is not awaiting approval")
	}
	run.State = RunDenied
	run.DeniedBy = actor
	run.UpdatedAt = e.now()
	return nil
}

func (e *Engine) advance(ctx context.Context, rb *Runbook, run *Run) error {
	for run.CurrentStep < len(rb.Steps) {
		step := rb.Steps[run.CurrentStep]
		if step.Action == "approval" {
			run.State = RunAwaitingApproval
			run.UpdatedAt = e.now()
			return nil
		}
		result, err := e.executeStep(ctx, run, step)
		run.Results = append(run.Results, result)
		run.CurrentStep++
		if err != nil && !step.ContinueOnError {
			// Run compensation steps before failing.
			for _, compensation := range step.OnFailure {
				compResult, _ := e.executeStep(ctx, run, compensation)
				run.Results = append(run.Results, compResult)
			}
			run.State = RunFailed
			run.UpdatedAt = e.now()
			return nil
		}
	}
	run.State = RunSucceeded
	run.UpdatedAt = e.now()
	return nil
}

func (e *Engine) executeStep(ctx context.Context, run *Run, step Step) (StepResult, error) {
	result := StepResult{StepID: step.ID, StartedAt: e.now()}
	if e.Executor == nil {
		result.State = "skipped"
		result.EndedAt = e.now()
		return result, nil
	}
	attempts := step.Retry + 1
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		result.Attempts++
		output, err := e.Executor.ExecuteStep(ctx, run, step)
		result.Output = output
		if err == nil {
			result.State = "succeeded"
			result.EndedAt = e.now()
			return result, nil
		}
		lastErr = err
		result.Error = err.Error()
	}
	result.State = "failed"
	result.EndedAt = e.now()
	return result, lastErr
}
