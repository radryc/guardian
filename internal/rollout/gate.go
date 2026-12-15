package rollout

import (
	"context"
	"strings"
	"time"
)

// SLO gate actions.
const (
	GateProceed = "proceed"
	GatePause   = "pause"
	GateAbort   = "abort"
	GateHold    = "hold"
)

// SLOGatePolicy configures the error-budget release gate for a rollout.
type SLOGatePolicy struct {
	SLOID      string
	Mode       string // observe | enforce
	RequireSLO bool
}

// GateDecision is the durable verdict from an AnalysisGate.
type GateDecision struct {
	Action    string    `json:"action"`
	State     string    `json:"state,omitempty"`
	Mode      string    `json:"mode,omitempty"`
	SLOID     string    `json:"sloId,omitempty"`
	Message   string    `json:"message,omitempty"`
	Warning   bool      `json:"warning,omitempty"`
	Enforced  bool      `json:"enforced,omitempty"`
	CheckedAt time.Time `json:"checkedAt"`
}

// GateRequest is passed to an AnalysisGate before provisioning, at each
// weight step, and at promotion.
type GateRequest struct {
	Execution *Execution
	Phase     Phase
	Step      int
	Policy    SLOGatePolicy
	Now       time.Time
}

// AnalysisGate evaluates the SLO gate for a rollout.
type AnalysisGate interface {
	Evaluate(ctx context.Context, req GateRequest) (GateDecision, error)
}

func (e *Engine) evaluateGate(ctx context.Context, exec *Execution, phase Phase) *GateDecision {
	policy := exec.Spec.Analysis.SLOGate
	if policy == nil {
		return nil
	}
	mode := strings.ToLower(strings.TrimSpace(policy.Mode))
	if mode == "" {
		mode = "observe"
	}
	effective := *policy
	effective.Mode = mode
	now := e.now()
	req := GateRequest{
		Execution: cloneExecution(exec),
		Phase:     phase,
		Step:      exec.Step,
		Policy:    effective,
		Now:       now,
	}
	if e.Gate == nil {
		// No gate is wired (feature flags disabled): keep legacy rollout behavior.
		return nil
	}
	var dec GateDecision
	if result, err := e.Gate.Evaluate(ctx, req); err != nil {
		dec = GateDecision{
			Action: GateHold, State: "unavailable", Message: err.Error(),
			SLOID: effective.SLOID, CheckedAt: now,
		}
	} else {
		dec = result
	}
	if dec.Mode == "" {
		dec.Mode = mode
	}
	if dec.SLOID == "" {
		dec.SLOID = effective.SLOID
	}
	if dec.CheckedAt.IsZero() {
		dec.CheckedAt = now
	}
	switch dec.Action {
	case GateProceed, GatePause, GateAbort, GateHold:
	default:
		dec.Action = GateHold
		dec.Message = "unknown gate action: " + dec.Action
	}
	dec.Enforced = strings.EqualFold(mode, "enforce")
	if dec.Warning && dec.Message != "" {
		exec.Evidence = append(exec.Evidence, "slo gate warning: "+dec.Message)
	}
	copyDec := dec
	exec.GateDecision = &copyDec
	exec.GateHistory = append(exec.GateHistory, copyDec)
	if len(exec.GateHistory) > 100 {
		exec.GateHistory = exec.GateHistory[len(exec.GateHistory)-100:]
	}
	return &copyDec
}

func gateOutcome(dec *GateDecision) string {
	if dec == nil || !dec.Enforced {
		return GateProceed
	}
	switch dec.Action {
	case GateAbort:
		return GateAbort
	case GatePause, GateHold:
		return GateHold
	default:
		return GateProceed
	}
}

func gateReason(dec *GateDecision) string {
	if dec == nil {
		return "slo gate"
	}
	parts := []string{"slo gate", "state=" + dec.State, "action=" + dec.Action}
	if dec.Message != "" {
		parts = append(parts, dec.Message)
	}
	return strings.Join(parts, " ")
}

// applyGate holds or aborts a phase when an enforced gate says so. It returns
// handled=true with the saved execution when the caller should return it.
func (e *Engine) applyGate(ctx context.Context, exec *Execution, phase Phase) (*Execution, bool, error) {
	dec := e.evaluateGate(ctx, exec, phase)
	switch gateOutcome(dec) {
	case GateProceed:
		exec.GatePaused = false
		return nil, false, nil
	case GateAbort:
		exec.GatePaused = false
		exec.Phase = PhaseRollingBack
		exec.Reason = gateReason(dec)
		out, err := e.save(ctx, exec)
		return out, true, err
	default:
		exec.GatePaused = true
		exec.Reason = gateReason(dec)
		out, err := e.save(ctx, exec)
		return out, true, err
	}
}
