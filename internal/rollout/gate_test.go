package rollout

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeGate struct {
	mu        sync.Mutex
	decisions []GateDecision
	err       error
	calls     int
	phases    []Phase
}

func (f *fakeGate) Evaluate(_ context.Context, req GateRequest) (GateDecision, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.phases = append(f.phases, req.Phase)
	if f.err != nil {
		return GateDecision{}, f.err
	}
	if len(f.decisions) == 0 {
		return GateDecision{Action: GateProceed, State: "healthy", Mode: req.Policy.Mode}, nil
	}
	dec := f.decisions[0]
	f.decisions = f.decisions[1:]
	if dec.Mode == "" {
		dec.Mode = req.Policy.Mode
	}
	return dec, nil
}

func gateSpec(mode string) Spec {
	spec := canarySpec()
	spec.Analysis.SLOGate = &SLOGatePolicy{SLOID: "slo-checkout", Mode: mode}
	return spec
}

func TestCanarySLOGateFastBurnPausesAndResumes(t *testing.T) {
	store := NewMemoryStore()
	tc := newFakeTraffic()
	wc := newFakeWorkloads()
	engine := New(store, tc, wc, &fakeAnalyzer{})
	clock := newTestClock()
	engine.Now = clock.Now
	gate := &fakeGate{decisions: []GateDecision{
		{Action: GateProceed, State: "healthy"},
		{Action: GateProceed, State: "healthy"},
		{Action: GatePause, State: "fast_burn", Message: "fast burn budget"},
		{Action: GateProceed, State: "healthy"},
		{Action: GateProceed, State: "healthy"},
		{Action: GateProceed, State: "healthy"},
		{Action: GateProceed, State: "healthy"},
		{Action: GateProceed, State: "healthy"},
		{Action: GateProceed, State: "healthy"},
		{Action: GateProceed, State: "healthy"},
		{Action: GateProceed, State: "healthy"},
		{Action: GateProceed, State: "healthy"},
	}}
	engine.Gate = gate
	exec, err := engine.Start(context.Background(), gateSpec("enforce"))
	if err != nil {
		t.Fatal(err)
	}
	// Advance until the first weight (10%) is applied.
	var atStep int
	for i := 0; i < 100; i++ {
		clock.Tick()
		exec, err = engine.Advance(context.Background(), exec.ID)
		if err != nil {
			t.Fatalf("advance: %v", err)
		}
		if exec.Phase == PhaseProgressing && exec.Step == 1 && len(tc.weights) > 0 {
			atStep = 1
			break
		}
	}
	if atStep != 1 {
		t.Fatalf("never reached first weight: phase=%s step=%d weights=%v", exec.Phase, exec.Step, tc.weights)
	}
	lastCanaryWeight := func() int {
		tc.mu.Lock()
		defer tc.mu.Unlock()
		last := 0
		if len(tc.weights) > 0 {
			last = tc.weights[len(tc.weights)-1]["checkout-api-canary"]
		}
		return last
	}
	if got := lastCanaryWeight(); got != 10 {
		t.Fatalf("first weight = %d, want 10", got)
	}
	// Next tick hits fast_burn and must pause at 10%.
	clock.Tick()
	exec, err = engine.Advance(context.Background(), exec.ID)
	if err != nil {
		t.Fatalf("advance pause: %v", err)
	}
	if !exec.GatePaused || exec.Phase != PhaseProgressing || exec.Step != 1 {
		t.Fatalf("expected gate hold: phase=%s step=%d gatePaused=%v reason=%q", exec.Phase, exec.Step, exec.GatePaused, exec.Reason)
	}
	if got := lastCanaryWeight(); got != 10 {
		t.Fatalf("paused weight changed to %d", got)
	}
	if exec.GateDecision == nil || exec.GateDecision.Action != GatePause || exec.GateDecision.State != "fast_burn" || !exec.GateDecision.Enforced {
		t.Fatalf("gate decision = %+v", exec.GateDecision)
	}
	if !strings.Contains(exec.Reason, "slo gate") || !strings.Contains(exec.Reason, "fast_burn") {
		t.Fatalf("reason = %q", exec.Reason)
	}
	foundPause := false
	for _, h := range exec.GateHistory {
		if h.Action == GatePause && h.State == "fast_burn" {
			foundPause = true
		}
	}
	if !foundPause {
		t.Fatalf("gate history missing pause: %+v", exec.GateHistory)
	}
	// Recovery lets the rollout finish.
	exec = advanceUntil(t, engine, clock, exec.ID, PhaseCompleted)
	if exec.Reason != "canary promoted" || len(wc.promoted) != 1 || exec.GatePaused {
		t.Fatalf("completion = phase=%s reason=%q promoted=%v gatePaused=%v", exec.Phase, exec.Reason, wc.promoted, exec.GatePaused)
	}
	if len(tc.weights) < 4 {
		t.Fatalf("weights = %v", tc.weights)
	}
}

func TestCanarySLOGateAbortRollsBack(t *testing.T) {
	store := NewMemoryStore()
	tc := newFakeTraffic()
	wc := newFakeWorkloads()
	engine := New(store, tc, wc, &fakeAnalyzer{})
	clock := newTestClock()
	engine.Now = clock.Now
	engine.Gate = &fakeGate{decisions: []GateDecision{
		{Action: GateProceed, State: "healthy"},
		{Action: GateAbort, State: "exhausted", Message: "error budget exhausted"},
	}}
	exec, err := engine.Start(context.Background(), gateSpec("enforce"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && !exec.Phase.Terminal(); i++ {
		clock.Tick()
		exec, err = engine.Advance(context.Background(), exec.ID)
		if err != nil {
			t.Fatalf("advance: %v", err)
		}
	}
	if exec.Phase != PhaseRolledBack {
		t.Fatalf("phase = %s, want RolledBack (reason %q)", exec.Phase, exec.Reason)
	}
	if len(wc.promoted) != 0 {
		t.Fatalf("promoted on abort: %v", wc.promoted)
	}
	if len(wc.destroyed) == 0 {
		t.Fatal("canary track was not destroyed on abort")
	}
	if exec.GateDecision == nil || exec.GateDecision.Action != GateAbort || exec.GateDecision.State != "exhausted" {
		t.Fatalf("decision=%+v reason=%q", exec.GateDecision, exec.Reason)
	}
}

func TestCanarySLOGateFailureAndMissingGate(t *testing.T) {
	store := NewMemoryStore()
	wc := newFakeWorkloads()
	engine := New(store, newFakeTraffic(), wc, &fakeAnalyzer{})
	clock := newTestClock()
	engine.Now = clock.Now
	gate := &fakeGate{err: errors.New("doctor unavailable")}
	engine.Gate = gate
	exec, err := engine.Start(context.Background(), gateSpec("enforce"))
	if err != nil {
		t.Fatal(err)
	}
	// Pending -> Initializing, then gate error holds before provisioning.
	clock.Tick()
	if _, err := engine.Advance(context.Background(), exec.ID); err != nil {
		t.Fatal(err)
	}
	clock.Tick()
	exec, err = engine.Advance(context.Background(), exec.ID)
	if err != nil {
		t.Fatalf("gate error should hold, not fail: %v", err)
	}
	if !exec.GatePaused || exec.Phase != PhaseInitializing || len(wc.tracks) != 0 {
		t.Fatalf("after gate error: phase=%s gatePaused=%v tracks=%v", exec.Phase, exec.GatePaused, wc.tracks)
	}
	if exec.GateDecision == nil || exec.GateDecision.Action != GateHold || exec.GateDecision.State != "unavailable" || !strings.Contains(exec.GateDecision.Message, "doctor unavailable") {
		t.Fatalf("gate decision = %+v", exec.GateDecision)
	}
	// Recovering lets it proceed.
	gate.err = nil
	exec = advanceUntil(t, engine, clock, exec.ID, PhaseCompleted)
	if exec.Reason != "canary promoted" {
		t.Fatalf("recovered reason = %q", exec.Reason)
	}

	// Gate not wired (feature disabled): legacy rollout completes regardless.
	engine2 := New(NewMemoryStore(), newFakeTraffic(), newFakeWorkloads(), &fakeAnalyzer{})
	clock2 := newTestClock()
	engine2.Now = clock2.Now
	exec2, err := engine2.Start(context.Background(), gateSpec("enforce"))
	if err != nil {
		t.Fatal(err)
	}
	exec2 = advanceUntil(t, engine2, clock2, exec2.ID, PhaseCompleted)
	if exec2.Reason != "canary promoted" || exec2.GateDecision != nil {
		t.Fatalf("disabled gate changed rollout: %+v", exec2)
	}
}

func TestCanarySLOGateObserveAndSlowBurnWarning(t *testing.T) {
	store := NewMemoryStore()
	engine := New(store, newFakeTraffic(), newFakeWorkloads(), &fakeAnalyzer{})
	clock := newTestClock()
	engine.Now = clock.Now
	engine.Gate = &fakeGate{decisions: []GateDecision{
		{Action: GateProceed, State: "slow_burn", Warning: true, Message: "slow burn is elevated"},
		{Action: GateAbort, State: "exhausted", Message: "would abort"},
	}}
	exec, err := engine.Start(context.Background(), gateSpec("observe"))
	if err != nil {
		t.Fatal(err)
	}
	// Observe mode records the would-be abort but continues to completion.
	exec = advanceUntil(t, engine, clock, exec.ID, PhaseCompleted)
	if exec.Reason != "canary promoted" {
		t.Fatalf("observe mode did not complete: %q", exec.Reason)
	}
	if len(exec.GateHistory) < 2 {
		t.Fatalf("gate history = %+v", exec.GateHistory)
	}
	foundAbort := false
	for _, dec := range exec.GateHistory {
		if dec.Enforced {
			t.Fatalf("observe decision marked enforced: %+v", dec)
		}
		if dec.Action == GateAbort && dec.State == "exhausted" {
			foundAbort = true
		}
	}
	if !foundAbort {
		t.Fatalf("observe did not record would-be abort: %+v", exec.GateHistory)
	}
	hasWarning := false
	for _, ev := range exec.Evidence {
		if strings.Contains(ev, "slow burn is elevated") {
			hasWarning = true
		}
	}
	if !hasWarning {
		t.Fatalf("slow burn warning missing from evidence: %v", exec.Evidence)
	}
}

func TestCanarySLOGateExhaustedAndBlueGreenGate(t *testing.T) {
	store := NewMemoryStore()
	engine := New(store, newFakeTraffic(), newFakeWorkloads(), &fakeAnalyzer{})
	clock := newTestClock()
	engine.Now = clock.Now
	engine.Gate = &fakeGate{decisions: []GateDecision{{Action: GateAbort, State: "error", Message: "SLO error"}}}
	exec, err := engine.Start(context.Background(), gateSpec("enforce"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && !exec.Phase.Terminal(); i++ {
		clock.Tick()
		exec, err = engine.Advance(context.Background(), exec.ID)
		if err != nil {
			t.Fatalf("advance: %v", err)
		}
	}
	if exec.Phase != PhaseFailed && exec.Phase != PhaseRolledBack {
		t.Fatalf("gate error state phase = %s", exec.Phase)
	}

	// Blue/green gate is checked before provisioning green.
	bgSpec := blueGreenSpec()
	bgSpec.Analysis.SLOGate = &SLOGatePolicy{SLOID: "slo-bg", Mode: "enforce"}
	bgEngine := New(NewMemoryStore(), newFakeTraffic(), newFakeWorkloads(), &fakeAnalyzer{})
	bgClock := newTestClock()
	bgEngine.Now = bgClock.Now
	bgEngine.Gate = &fakeGate{decisions: []GateDecision{{Action: GateAbort, State: "exhausted"}}}
	bgExec, err := bgEngine.Start(context.Background(), bgSpec)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && !bgExec.Phase.Terminal(); i++ {
		bgClock.Tick()
		bgExec, err = bgEngine.Advance(context.Background(), bgExec.ID)
		if err != nil {
			t.Fatalf("bg advance: %v", err)
		}
	}
	if bgExec.Phase != PhaseRolledBack || bgExec.GateDecision == nil || bgExec.GateDecision.Action != GateAbort {
		t.Fatalf("bg gate abort = phase %s decision %+v", bgExec.Phase, bgExec.GateDecision)
	}
}

func TestParseSLOGateAndClone(t *testing.T) {
	cfg := map[string]any{
		"strategy": "canary",
		"canary":   map[string]any{"steps": []any{map[string]any{"setWeight": 100}}},
		"analysis": map[string]any{
			"sloGate": map[string]any{"sloId": "slo-1", "mode": "enforce", "requireSLO": true},
		},
	}
	spec, err := ParseSpec("prod", "checkout", "api", cfg, Workload{}, "old", "new")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if spec.Analysis.SLOGate == nil || spec.Analysis.SLOGate.SLOID != "slo-1" || spec.Analysis.SLOGate.Mode != "enforce" || !spec.Analysis.SLOGate.RequireSLO {
		t.Fatalf("slo gate = %+v", spec.Analysis.SLOGate)
	}
	// Default mode is observe.
	cfg["analysis"] = map[string]any{"sloGate": map[string]any{"sloId": "slo-2"}}
	spec, err = ParseSpec("prod", "checkout", "api", cfg, Workload{}, "old", "new")
	if err != nil || spec.Analysis.SLOGate.Mode != "observe" {
		t.Fatalf("default mode = %+v, %v", spec.Analysis.SLOGate, err)
	}
	exec := &Execution{Spec: spec, GateDecision: &GateDecision{Action: GatePause, State: "fast_burn"}, GateHistory: []GateDecision{{Action: GatePause}}}
	cloned := cloneExecution(exec)
	cloned.GateDecision.Action = GateAbort
	cloned.GateHistory[0].Action = GateAbort
	if exec.GateDecision.Action != GatePause || exec.GateHistory[0].Action != GatePause {
		t.Fatal("clone mutated original gate fields")
	}
	// Recent history is bounded to 100 entries.
	engine := &Engine{Now: func() time.Time { return time.Unix(1, 0) }}
	exec.Spec.Analysis.SLOGate = &SLOGatePolicy{Mode: "observe"}
	engine.Gate = &fakeGate{}
	for i := 0; i < 105; i++ {
		engine.evaluateGate(context.Background(), exec, PhaseProgressing)
	}
	if len(exec.GateHistory) != 100 {
		t.Fatalf("gate history len = %d", len(exec.GateHistory))
	}
}
