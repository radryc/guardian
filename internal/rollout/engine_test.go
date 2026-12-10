package rollout

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/radryc/guardian/internal/rollout/traffic"
)

type fakeTraffic struct {
	mu       sync.Mutex
	weights  []traffic.Weights
	headers  []string
	shadows  []int
	switches []string
	cap      traffic.Capabilities
}

func newFakeTraffic() *fakeTraffic {
	return &fakeTraffic{cap: traffic.Capabilities{
		Weighted: true, HeaderRouting: true, ShadowMirroring: true,
		AtomicSwitch: true, PerRequest: true, Provider: "fake-envoy",
	}}
}

func (f *fakeTraffic) Capabilities(context.Context) (traffic.Capabilities, error) {
	return f.cap, nil
}
func (f *fakeTraffic) Prepare(context.Context, traffic.RouteRef, []string) error { return nil }
func (f *fakeTraffic) SetWeights(_ context.Context, _ traffic.RouteRef, weights traffic.Weights) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	copied := traffic.Weights{}
	for k, v := range weights {
		copied[k] = v
	}
	f.weights = append(f.weights, copied)
	return nil
}
func (f *fakeTraffic) SetHeaderRoute(_ context.Context, _ traffic.RouteRef, header, value, backend string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.headers = append(f.headers, header+"="+value+":"+backend)
	return nil
}
func (f *fakeTraffic) SetShadow(_ context.Context, _ traffic.RouteRef, percent int, _ string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.shadows = append(f.shadows, percent)
	return nil
}
func (f *fakeTraffic) Switch(_ context.Context, _ traffic.RouteRef, from, to string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.switches = append(f.switches, from+"->"+to)
	f.weights = append(f.weights, traffic.Weights{from: 0, to: 100})
	return nil
}
func (f *fakeTraffic) Drain(context.Context, traffic.RouteRef, string, time.Duration) error {
	return nil
}
func (f *fakeTraffic) Snapshot(context.Context, traffic.RouteRef) (traffic.Weights, error) {
	return traffic.Weights{}, nil
}
func (f *fakeTraffic) Rollback(context.Context, traffic.RouteRef, traffic.Weights) error {
	return nil
}

type fakeWorkloads struct {
	mu          sync.Mutex
	tracks      map[string]Track
	promoted    []string
	destroyed   []string
	rolling     []RollingStatus
	started     bool
	rollback    bool
	paused      bool
	pauseCalls  int
	resumeCalls int
}

func newFakeWorkloads() *fakeWorkloads {
	return &fakeWorkloads{tracks: map[string]Track{}}
}

func (f *fakeWorkloads) ProvisionTrack(_ context.Context, req TrackRequest) (Track, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	track := Track{Name: req.Track, Revision: req.Revision, Replicas: req.Replicas, ReadyReplicas: req.Replicas, Ready: true}
	f.tracks[req.Track] = track
	return track, nil
}
func (f *fakeWorkloads) GetTrack(_ context.Context, req TrackRequest) (Track, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tracks[req.Track], nil
}
func (f *fakeWorkloads) Promote(_ context.Context, req PromoteRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.promoted = append(f.promoted, req.From.Name+"->"+req.To.Name)
	return nil
}
func (f *fakeWorkloads) DestroyTrack(_ context.Context, req TrackRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.destroyed = append(f.destroyed, req.Track)
	delete(f.tracks, req.Track)
	return nil
}
func (f *fakeWorkloads) StartRolling(context.Context, RollingRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = true
	return nil
}
func (f *fakeWorkloads) GetRolling(context.Context, RollingRequest) (RollingStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.rolling) == 0 {
		return RollingStatus{Healthy: true, Updated: 2, Total: 2}, nil
	}
	status := f.rolling[0]
	f.rolling = f.rolling[1:]
	return status, nil
}
func (f *fakeWorkloads) CurrentRevision(context.Context, Workload) (string, error) {
	return "old", nil
}
func (f *fakeWorkloads) RollbackRolling(context.Context, RollingRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rollback = true
	return nil
}
func (f *fakeWorkloads) PauseRolling(context.Context, RollingRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paused = true
	f.pauseCalls++
	return nil
}
func (f *fakeWorkloads) ResumeRolling(context.Context, RollingRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paused = false
	f.resumeCalls++
	return nil
}

type testClock struct {
	t time.Time
}

func newTestClock() *testClock      { return &testClock{t: time.Unix(1_700_000_000, 0)} }
func (c *testClock) Now() time.Time { return c.t }
func (c *testClock) Tick()          { c.t = c.t.Add(time.Second) }

type fakeAnalyzer struct {
	mu      sync.Mutex
	results []AnalysisResult
	err     error
}

func (f *fakeAnalyzer) Analyze(context.Context, AnalysisRequest) (AnalysisResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return AnalysisResult{}, f.err
	}
	if len(f.results) == 0 {
		return AnalysisResult{Pass: true}, nil
	}
	result := f.results[0]
	f.results = f.results[1:]
	return result, nil
}

func canarySpec() Spec {
	return Spec{
		Partition: "prod", Intent: "checkout", Asset: "checkout-api",
		Strategy: StrategyCanary, FromRevision: "old", ToRevision: "new",
		Traffic: trafficPlan(),
		Steps: []Step{
			{Weight: 10},
			{Weight: 50},
			{Weight: 100},
		},
		Analysis:         AnalysisPolicy{FailureThreshold: 2},
		CanaryReplicas:   1,
		ProgressDeadline: time.Hour,
	}
}

func blueGreenSpec() Spec {
	return Spec{
		Partition: "prod", Intent: "checkout", Asset: "checkout-bg",
		Strategy: StrategyBlueGreen, FromRevision: "old", ToRevision: "new",
		Traffic:        trafficPlan(),
		GreenReplicas:  2,
		PostSwitchBake: 1 * time.Second,
		Analysis:       AnalysisPolicy{FailureThreshold: 2},
	}
}

func rollingSpec() Spec {
	return Spec{
		Partition: "prod", Intent: "checkout", Asset: "checkout-roll",
		Strategy: StrategyRolling, FromRevision: "old", ToRevision: "new",
		Rolling:  RollingPlan{Mode: "provider", MaxSurge: "25%", MaxUnavailable: "0", BatchSize: 1},
		Analysis: AnalysisPolicy{FailureThreshold: 2},
	}
}

func trafficPlan() TrafficPlan {
	return TrafficPlan{
		Controller:  "envoy-gateway",
		Route:       traffic.RouteRef{Kind: traffic.HTTPRouteKind, Namespace: "prod", Name: "checkout", RuleIndex: 1},
		HeaderRoute: traffic.RouteRef{Kind: traffic.HTTPRouteKind, Namespace: "prod", Name: "checkout", RuleIndex: 0},
		HeaderName:  "X-Strata-Track", HeaderValue: "canary",
		ShadowPercent: 5, ShadowTimeout: 250 * time.Millisecond,
	}
}

func advanceUntil(t *testing.T, engine *Engine, clock *testClock, id string, phase Phase) *Execution {
	t.Helper()
	last := Phase("")
	for i := 0; i < 100; i++ {
		clock.Tick()
		exec, err := engine.Advance(context.Background(), id)
		if err != nil {
			t.Fatalf("advance: %v", err)
		}
		last = exec.Phase
		if exec.Phase == phase {
			return exec
		}
		if exec.Phase.Terminal() && exec.Phase != phase {
			t.Fatalf("terminal phase %s, want %s (reason: %s)", exec.Phase, phase, exec.Reason)
		}
	}
	if exec, err := engine.Store.Get(context.Background(), id); err == nil {
		t.Fatalf("did not reach phase %s (last %s reason=%q step=%d failures=%d tracks=%+v)", phase, last, exec.Reason, exec.Step, exec.FailureCount, exec.Tracks)
	}
	t.Fatalf("did not reach phase %s (last %s)", phase, last)
	return nil
}

func TestCanaryCompletes(t *testing.T) {
	store := NewMemoryStore()
	tc := newFakeTraffic()
	wc := newFakeWorkloads()
	engine := New(store, tc, wc, &fakeAnalyzer{})
	clock := newTestClock()
	engine.Now = clock.Now

	exec, err := engine.Start(context.Background(), canarySpec())
	if err != nil {
		t.Fatal(err)
	}
	exec = advanceUntil(t, engine, clock, exec.ID, PhaseCompleted)
	if exec.Reason != "canary promoted" {
		t.Fatalf("reason = %q", exec.Reason)
	}
	if len(tc.weights) < 3 {
		t.Fatalf("weights = %+v", tc.weights)
	}
	if len(wc.promoted) != 1 {
		t.Fatalf("promoted = %+v", wc.promoted)
	}
	foundCanaryZero := false
	for _, weights := range tc.weights {
		if weights["checkout-api-canary"] == 0 && weights["checkout-api"] == 100 {
			foundCanaryZero = true
		}
	}
	if !foundCanaryZero {
		t.Fatalf("expected a baseline=100/canary=0 weight, got %+v", tc.weights)
	}
	if len(tc.headers) == 0 || len(tc.shadows) == 0 {
		t.Fatalf("header/shadow not applied: headers=%v shadows=%v", tc.headers, tc.shadows)
	}
}

func TestCanaryRollbackOnAnalysisFailure(t *testing.T) {
	store := NewMemoryStore()
	tc := newFakeTraffic()
	wc := newFakeWorkloads()
	analyzer := &fakeAnalyzer{results: []AnalysisResult{
		{Pass: false, Message: "error rate"},
		{Pass: false, Message: "error rate"},
	}}
	engine := New(store, tc, wc, analyzer)
	clock := newTestClock()
	engine.Now = clock.Now

	exec, err := engine.Start(context.Background(), canarySpec())
	if err != nil {
		t.Fatal(err)
	}
	exec = advanceUntil(t, engine, clock, exec.ID, PhaseRolledBack)
	if exec.Reason != "canary rolled back" {
		t.Fatalf("reason = %q", exec.Reason)
	}
	if len(wc.destroyed) == 0 {
		t.Fatal("canary was not destroyed")
	}
}

func TestCanaryManualApproval(t *testing.T) {
	store := NewMemoryStore()
	engine := New(store, newFakeTraffic(), newFakeWorkloads(), &fakeAnalyzer{})
	clock := newTestClock()
	engine.Now = clock.Now

	spec := canarySpec()
	spec.Steps[0].ManualApproval = true
	exec, err := engine.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	exec = advanceUntil(t, engine, clock, exec.ID, PhasePaused)
	if exec.Reason != "manual approval required" {
		t.Fatalf("reason = %q", exec.Reason)
	}
	exec, err = engine.Approve(context.Background(), exec.ID, "release-manager")
	if err != nil {
		t.Fatal(err)
	}
	if exec.Phase != PhaseProgressing {
		t.Fatalf("phase = %s", exec.Phase)
	}
	advanceUntil(t, engine, clock, exec.ID, PhaseCompleted)
}

func TestBlueGreenCompletes(t *testing.T) {
	store := NewMemoryStore()
	tc := newFakeTraffic()
	wc := newFakeWorkloads()
	engine := New(store, tc, wc, &fakeAnalyzer{})
	clock := newTestClock()
	engine.Now = clock.Now

	exec, err := engine.Start(context.Background(), blueGreenSpec())
	if err != nil {
		t.Fatal(err)
	}
	exec = advanceUntil(t, engine, clock, exec.ID, PhaseBaking)
	exec = advanceUntil(t, engine, clock, exec.ID, PhaseCompleted)
	if len(tc.switches) != 2 ||
		tc.switches[0] != "checkout-bg-blue->checkout-bg-green" ||
		tc.switches[1] != "checkout-bg-green->checkout-bg-blue" {
		t.Fatalf("switches = %v", tc.switches)
	}
	if len(wc.promoted) != 1 {
		t.Fatalf("promoted = %+v", wc.promoted)
	}
}

func TestBlueGreenRetainsGreenBeforeCleanup(t *testing.T) {
	store := NewMemoryStore()
	tc := newFakeTraffic()
	wc := newFakeWorkloads()
	engine := New(store, tc, wc, &fakeAnalyzer{})
	clock := newTestClock()
	engine.Now = clock.Now

	spec := blueGreenSpec()
	spec.RetainBlueFor = time.Minute
	exec, err := engine.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	exec = advanceUntil(t, engine, clock, exec.ID, PhaseRetaining)
	for _, track := range wc.destroyed {
		if track == "green" {
			t.Fatalf("green destroyed before retention elapsed: %v", wc.destroyed)
		}
	}
	clock.t = clock.t.Add(2 * time.Minute)
	exec = advanceUntil(t, engine, clock, exec.ID, PhaseCompleted)
	found := false
	for _, track := range wc.destroyed {
		if track == "green" {
			found = true
		}
	}
	if !found {
		t.Fatalf("green was not cleaned up: %v", wc.destroyed)
	}
}

func TestBlueGreenRollbackOnPreSwitchFailure(t *testing.T) {
	store := NewMemoryStore()
	tc := newFakeTraffic()
	wc := newFakeWorkloads()
	engine := New(store, tc, wc, &fakeAnalyzer{results: []AnalysisResult{{Pass: false, Message: "green unhealthy"}}})
	clock := newTestClock()
	engine.Now = clock.Now

	exec, err := engine.Start(context.Background(), blueGreenSpec())
	if err != nil {
		t.Fatal(err)
	}
	exec = advanceUntil(t, engine, clock, exec.ID, PhaseRolledBack)
	if len(tc.switches) != 1 || tc.switches[0] != "checkout-bg-green->checkout-bg-blue" {
		t.Fatalf("switches = %v", tc.switches)
	}
	if len(wc.destroyed) == 0 || wc.destroyed[0] != "green" {
		t.Fatalf("destroyed = %v", wc.destroyed)
	}
}

func TestRollingCompletes(t *testing.T) {
	store := NewMemoryStore()
	wc := newFakeWorkloads()
	wc.rolling = []RollingStatus{
		{Healthy: true, Updated: 1, Total: 2, BatchesRemaining: 1},
		{Healthy: true, Updated: 2, Total: 2, BatchesRemaining: 0},
	}
	engine := New(store, nil, wc, nil)
	clock := newTestClock()
	engine.Now = clock.Now

	exec, err := engine.Start(context.Background(), rollingSpec())
	if err != nil {
		t.Fatal(err)
	}
	exec = advanceUntil(t, engine, clock, exec.ID, PhaseCompleted)
	if !wc.started {
		t.Fatal("rolling update was not started")
	}
	if exec.Reason != "rolling update completed" {
		t.Fatalf("reason = %q", exec.Reason)
	}
}

func TestGuardedRollingAnalyzesEachWave(t *testing.T) {
	store := NewMemoryStore()
	wc := newFakeWorkloads()
	wc.rolling = []RollingStatus{
		{Healthy: false, Updated: 1, Total: 3, BatchesRemaining: 2},
		{Healthy: false, Updated: 2, Total: 3, BatchesRemaining: 1},
		{Healthy: true, Updated: 3, Total: 3, BatchesRemaining: 0},
	}
	analyzer := &fakeAnalyzer{results: []AnalysisResult{{Pass: true}, {Pass: true}, {Pass: true}}}
	engine := New(store, nil, wc, analyzer)
	clock := newTestClock()
	engine.Now = clock.Now

	spec := rollingSpec()
	spec.Rolling.Mode = "guarded"
	spec.Rolling.AnalysisPerBatch = true
	spec.Rolling.BatchSize = 1
	exec, err := engine.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	exec = advanceUntil(t, engine, clock, exec.ID, PhaseCompleted)
	if exec.RollingUpdated != 3 {
		t.Fatalf("rolling updated = %d", exec.RollingUpdated)
	}
	if len(analyzer.results) != 0 {
		t.Fatalf("expected every wave to be analyzed, %d results left", len(analyzer.results))
	}
	if wc.pauseCalls != 3 || wc.resumeCalls != 3 {
		t.Fatalf("guarded pause/resume = %d/%d, want 3/3", wc.pauseCalls, wc.resumeCalls)
	}
}

func TestGuardedRollingRollsBackOnWaveFailure(t *testing.T) {
	store := NewMemoryStore()
	wc := newFakeWorkloads()
	wc.rolling = []RollingStatus{{Healthy: false, Updated: 1, Total: 3, BatchesRemaining: 2}}
	analyzer := &fakeAnalyzer{results: []AnalysisResult{{Pass: false, Message: "wave unhealthy"}}}
	engine := New(store, nil, wc, analyzer)
	clock := newTestClock()
	engine.Now = clock.Now

	spec := rollingSpec()
	spec.Rolling.Mode = "guarded"
	spec.Rolling.AnalysisPerBatch = true
	spec.Rolling.BatchSize = 1
	exec, err := engine.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	exec = advanceUntil(t, engine, clock, exec.ID, PhaseRolledBack)
	if !wc.rollback {
		t.Fatal("expected rollback after failed wave")
	}
}

func TestRollingAbortRollsBack(t *testing.T) {
	store := NewMemoryStore()
	wc := newFakeWorkloads()
	wc.rolling = []RollingStatus{{Healthy: true, Updated: 1, Total: 2, BatchesRemaining: 1}}
	engine := New(store, nil, wc, nil)
	clock := newTestClock()
	engine.Now = clock.Now

	exec, err := engine.Start(context.Background(), rollingSpec())
	if err != nil {
		t.Fatal(err)
	}
	exec, err = engine.Advance(context.Background(), exec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Abort(context.Background(), exec.ID, "operator", "bad batch"); err != nil {
		t.Fatal(err)
	}
	exec = advanceUntil(t, engine, clock, exec.ID, PhaseRolledBack)
	if !wc.rollback {
		t.Fatal("rolling rollback was not invoked")
	}
}

func TestRecoveryAndPauseResume(t *testing.T) {
	store := NewMemoryStore()
	engine := New(store, newFakeTraffic(), newFakeWorkloads(), &fakeAnalyzer{})
	clock := newTestClock()
	engine.Now = clock.Now
	exec, err := engine.Start(context.Background(), canarySpec())
	if err != nil {
		t.Fatal(err)
	}
	advanceUntil(t, engine, clock, exec.ID, PhaseProgressing)

	active, err := engine.Active(context.Background(), "prod", "checkout")
	if err != nil || len(active) != 1 {
		t.Fatalf("active = %v, %v", active, err)
	}
	if _, err := engine.Pause(context.Background(), exec.ID, "operator", "hold"); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Resume(context.Background(), exec.ID, "operator"); err != nil {
		t.Fatal(err)
	}

	// A new engine instance with the same store must continue the rollout.
	engine2 := New(store, newFakeTraffic(), newFakeWorkloads(), &fakeAnalyzer{})
	clock2 := newTestClock()
	clock2.t = clock2.t.Add(100 * time.Second)
	engine2.Now = clock2.Now
	advanceUntil(t, engine2, clock2, exec.ID, PhaseCompleted)
}
