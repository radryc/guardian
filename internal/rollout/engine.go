// Package rollout implements the progressive-delivery state machine on top of
// a traffic controller and a workload controller.
//
// The engine is deliberately independent of Guardian's reconciler and pusher
// so it can be tested with fakes and wired into the live controller in a
// later phase. It owns phase transitions, step progression, approvals,
// rollback, and recovery; the traffic controller owns Envoy Gateway route
// weights and the workload controller owns Deployments/Services.
package rollout

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/radryc/guardian/internal/rollout/traffic"
)

// Strategy is the progressive-delivery strategy.
type Strategy string

const (
	StrategyCanary    Strategy = "canary"
	StrategyBlueGreen Strategy = "blueGreen"
	StrategyRolling   Strategy = "rolling"
)

// Phase is a durable rollout phase.
type Phase string

const (
	PhasePending           Phase = "Pending"
	PhaseInitializing      Phase = "Initializing"
	PhaseWarmup            Phase = "Warmup"
	PhaseProgressing       Phase = "Progressing"
	PhasePaused            Phase = "Paused"
	PhaseProvisioningGreen Phase = "ProvisioningGreen"
	PhaseGreenReady        Phase = "GreenReady"
	PhasePreSwitchAnalysis Phase = "PreSwitchAnalysis"
	PhaseSwitching         Phase = "Switching"
	PhaseBaking            Phase = "Baking"
	PhasePromoting         Phase = "Promoting"
	PhaseRetaining         Phase = "Retaining"
	PhaseRolling           Phase = "Rolling"
	PhaseRollingBack       Phase = "RollingBack"
	PhaseRolledBack        Phase = "RolledBack"
	PhaseRollbackFailed    Phase = "RollbackFailed"
	PhaseCompleted         Phase = "Completed"
	PhaseFailed            Phase = "Failed"
)

// Terminal reports whether a phase ends the rollout.
func (p Phase) Terminal() bool {
	switch p {
	case PhaseRolledBack, PhaseRollbackFailed, PhaseCompleted, PhaseFailed:
		return true
	default:
		return false
	}
}

// Step is one canary weight step.
type Step struct {
	Weight         int
	Pause          time.Duration
	ManualApproval bool
}

// TrafficPlan identifies the Gateway API routes and optional L7 features.
type TrafficPlan struct {
	Controller    string
	Route         traffic.RouteRef
	HeaderRoute   traffic.RouteRef
	HeaderName    string
	HeaderValue   string
	ShadowPercent int
	ShadowTimeout time.Duration

	// Backend names in the Gateway route. They usually differ from the logical
	// track names (for example baseline -> checkout-api, canary ->
	// checkout-api-canary).
	BaselineBackend string
	CanaryBackend   string
	BlueBackend     string
	GreenBackend    string
}

// AnalysisPolicy controls the ACA loop.
type AnalysisQuery struct {
	Name              string
	Query             string
	MaxDeviationRatio float64
	HardCap           float64
	MinValue          float64
}

type AnalysisPolicy struct {
	Interval           time.Duration
	WarmupDelay        time.Duration
	MinSamples         int
	FailureThreshold   int
	SuccessThreshold   int
	OnMissingData      string
	InsufficientAction string
	Queries            []AnalysisQuery
	SLOGate            *SLOGatePolicy
}

// RollingPlan configures rolling deployments.
type RollingPlan struct {
	Mode              string
	MaxSurge          string
	MaxUnavailable    string
	BatchSize         int
	PauseBetweenBatch time.Duration
	AnalysisPerBatch  bool
}

// Workload identifies the Kubernetes Deployment that owns a rollout.
type Workload struct {
	Namespace  string
	Deployment string
	Container  string
	// Port is the container port exposed by the track Service.
	Port int32
	// ServicePort is the port the Gateway route targets. It defaults to 80.
	ServicePort int32
}

// Spec is a rollout request.
type Spec struct {
	Partition string
	Intent    string
	Asset     string
	Strategy  Strategy

	Workload Workload

	FromRevision string
	ToRevision   string

	Traffic  TrafficPlan
	Steps    []Step
	Analysis AnalysisPolicy
	Rolling  RollingPlan

	CanaryReplicas int
	GreenReplicas  int

	ProgressDeadline time.Duration
	WarmupDelay      time.Duration
	PostSwitchBake   time.Duration
	RetainBlueFor    time.Duration
}

// Track is one revision track (baseline/canary/blue/green).
type Track struct {
	Name          string
	Revision      string
	Deployment    string
	Service       string
	Replicas      int
	ReadyReplicas int
	Ready         bool
}

// Execution is the durable rollout record.
type Execution struct {
	Version int

	ID        string
	Partition string
	Intent    string
	Asset     string
	Strategy  Strategy
	Spec      Spec

	Phase Phase
	Step  int

	FromRevision string
	ToRevision   string
	Tracks       map[string]Track

	Weights        traffic.Weights
	FailureCount   int
	Paused         bool
	Approved       bool
	PauseUntil     time.Time
	BakeUntil      time.Time
	RetainUntil    time.Time
	RollingStarted bool
	RollingPaused  bool
	RollingUpdated int
	LastAnalysis   *AnalysisResult
	GateDecision   *GateDecision
	GateHistory    []GateDecision
	GatePaused     bool
	Evidence       []string
	Reason         string

	CreatedAt time.Time
	UpdatedAt time.Time
	Deadline  time.Time
}

// AnalysisResult is the analyzer verdict for one interval.
type AnalysisResult struct {
	Pass         bool
	Insufficient bool
	Failures     []string
	Evidence     []string
	Message      string
}

// AnalysisRequest is passed to an Analyzer.
type AnalysisRequest struct {
	Execution *Execution
	Step      int
	Now       time.Time
}

// Analyzer evaluates baseline vs candidate tracks.
type Analyzer interface {
	Analyze(ctx context.Context, req AnalysisRequest) (AnalysisResult, error)
}

// TrackRequest provisions or inspects a track.
type TrackRequest struct {
	Partition string
	Intent    string
	Asset     string
	Track     string
	Revision  string
	Replicas  int
	Labels    map[string]string
	Workload  Workload
}

// PromoteRequest promotes a candidate track to baseline.
type PromoteRequest struct {
	Partition string
	Intent    string
	Asset     string
	From      Track
	To        Track
	Workload  Workload
}

// RollingRequest starts or inspects a provider-native rolling update.
type RollingRequest struct {
	Partition      string
	Intent         string
	Asset          string
	Revision       string
	FromRevision   string
	MaxSurge       string
	MaxUnavailable string
	BatchSize      int
	Mode           string
	Workload       Workload
}

// RollingStatus reports provider-native rolling progress.
type RollingStatus struct {
	Ready            int
	Updated          int
	Total            int
	BatchesRemaining int
	Healthy          bool
	Message          string
}

// WorkloadController provisions and promotes revision tracks.
type WorkloadController interface {
	ProvisionTrack(ctx context.Context, req TrackRequest) (Track, error)
	GetTrack(ctx context.Context, req TrackRequest) (Track, error)
	Promote(ctx context.Context, req PromoteRequest) error
	DestroyTrack(ctx context.Context, req TrackRequest) error
	StartRolling(ctx context.Context, req RollingRequest) error
	GetRolling(ctx context.Context, req RollingRequest) (RollingStatus, error)
	PauseRolling(ctx context.Context, req RollingRequest) error
	ResumeRolling(ctx context.Context, req RollingRequest) error
	RollbackRolling(ctx context.Context, req RollingRequest) error
	CurrentRevision(ctx context.Context, workload Workload) (string, error)
}

// Store persists executions. Update is CAS on Execution.Version.
type Store interface {
	Create(ctx context.Context, exec *Execution) error
	Get(ctx context.Context, id string) (*Execution, error)
	Update(ctx context.Context, exec *Execution, expectedVersion int) error
	ListActive(ctx context.Context, partition, intent string) ([]*Execution, error)
}

// Engine drives executions.
type Engine struct {
	Store     Store
	Traffic   traffic.TrafficController
	Workloads WorkloadController
	Analyzer  Analyzer
	Gate      AnalysisGate
	Now       func() time.Time
}

// New creates an engine with a clock.
func New(store Store, tc traffic.TrafficController, wc WorkloadController, analyzer Analyzer) *Engine {
	return &Engine{
		Store:     store,
		Traffic:   tc,
		Workloads: wc,
		Analyzer:  analyzer,
		Now:       time.Now,
	}
}

// Start validates a spec, records it, and returns the pending execution.
func (e *Engine) Start(ctx context.Context, spec Spec) (*Execution, error) {
	if e.Store == nil || e.Workloads == nil {
		return nil, fmt.Errorf("rollout: store and workload controller are required")
	}
	if spec.Workload.Deployment == "" {
		spec.Workload.Deployment = spec.Asset
	}
	if spec.Workload.Container == "" {
		spec.Workload.Container = "app"
	}
	if spec.Traffic.BaselineBackend == "" {
		spec.Traffic.BaselineBackend = spec.Asset
	}
	if spec.Traffic.CanaryBackend == "" {
		spec.Traffic.CanaryBackend = spec.Asset + "-canary"
	}
	if spec.Traffic.BlueBackend == "" {
		spec.Traffic.BlueBackend = spec.Asset + "-blue"
	}
	if spec.Traffic.GreenBackend == "" {
		spec.Traffic.GreenBackend = spec.Asset + "-green"
	}
	if err := validateSpec(spec); err != nil {
		return nil, err
	}
	if e.Traffic != nil {
		caps, err := e.Traffic.Capabilities(ctx)
		if err != nil {
			return nil, fmt.Errorf("rollout: traffic capabilities: %w", err)
		}
		if spec.Strategy == StrategyCanary && !caps.Weighted {
			return nil, fmt.Errorf("rollout: traffic controller %s has no weighted routing", caps.Provider)
		}
		if spec.Strategy == StrategyBlueGreen && !caps.AtomicSwitch && !caps.Weighted {
			return nil, fmt.Errorf("rollout: traffic controller %s has no atomic switch", caps.Provider)
		}
		if (spec.Strategy == StrategyCanary || spec.Strategy == StrategyBlueGreen) && spec.Traffic.HeaderName != "" && !caps.HeaderRouting {
			return nil, fmt.Errorf("rollout: traffic controller %s has no header routing", caps.Provider)
		}
		if (spec.Strategy == StrategyCanary || spec.Strategy == StrategyBlueGreen) && spec.Traffic.ShadowPercent > 0 && !caps.ShadowMirroring {
			return nil, fmt.Errorf("rollout: traffic controller %s has no shadow mirroring", caps.Provider)
		}
	}
	now := e.now()
	exec := &Execution{
		Version:      1,
		ID:           newID(),
		Partition:    spec.Partition,
		Intent:       spec.Intent,
		Asset:        spec.Asset,
		Strategy:     spec.Strategy,
		Spec:         spec,
		Phase:        PhasePending,
		FromRevision: spec.FromRevision,
		ToRevision:   spec.ToRevision,
		Tracks:       map[string]Track{},
		Weights:      traffic.Weights{},
		CreatedAt:    now,
		UpdatedAt:    now,
		Deadline:     now.Add(defaultDuration(spec.ProgressDeadline, 45*time.Minute)),
	}
	if err := e.Store.Create(ctx, exec); err != nil {
		return nil, err
	}
	return cloneExecution(exec), nil
}

// Advance runs one reconcile tick. It is idempotent and safe to retry.
func (e *Engine) Advance(ctx context.Context, id string) (*Execution, error) {
	exec, err := e.Store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if exec.Phase.Terminal() {
		return cloneExecution(exec), nil
	}
	now := e.now()
	if now.After(exec.Deadline) && exec.Phase != PhaseRollingBack && exec.Phase != PhaseRetaining {
		exec.Phase = PhaseRollingBack
		exec.Reason = "progress deadline exceeded"
		return e.save(ctx, exec)
	}

	switch exec.Strategy {
	case StrategyCanary:
		return e.advanceCanary(ctx, exec, now)
	case StrategyBlueGreen:
		return e.advanceBlueGreen(ctx, exec, now)
	case StrategyRolling:
		return e.advanceRolling(ctx, exec, now)
	default:
		return nil, fmt.Errorf("rollout: unknown strategy %q", exec.Strategy)
	}
}

func (e *Engine) advanceCanary(ctx context.Context, exec *Execution, now time.Time) (*Execution, error) {
	switch exec.Phase {
	case PhasePending:
		exec.Phase = PhaseInitializing
		return e.save(ctx, exec)

	case PhaseInitializing:
		if out, handled, err := e.applyGate(ctx, exec, PhaseInitializing); handled {
			return out, err
		}
		track, err := e.Workloads.ProvisionTrack(ctx, TrackRequest{
			Partition: exec.Partition, Intent: exec.Intent, Asset: exec.Asset,
			Track: "canary", Revision: exec.ToRevision, Replicas: max(1, exec.Spec.CanaryReplicas),
			Workload: exec.Spec.Workload,
		})
		if err != nil {
			return e.saveFailure(ctx, exec, fmt.Errorf("provision canary: %w", err))
		}
		exec.Tracks["canary"] = track
		if !track.Ready {
			return e.save(ctx, exec)
		}
		exec.Tracks["baseline"] = Track{Name: "baseline", Revision: exec.FromRevision, Ready: true}
		if err := e.setWeights(ctx, exec, 0); err != nil {
			return e.saveFailure(ctx, exec, err)
		}
		if exec.Spec.Traffic.HeaderName != "" && e.Traffic != nil {
			if err := e.Traffic.SetHeaderRoute(ctx, headerRef(exec), exec.Spec.Traffic.HeaderName, exec.Spec.Traffic.HeaderValue, exec.Spec.Traffic.CanaryBackend); err != nil {
				return e.saveFailure(ctx, exec, err)
			}
		}
		if exec.Spec.Traffic.ShadowPercent > 0 && e.Traffic != nil {
			if err := e.Traffic.SetShadow(ctx, exec.Spec.Traffic.Route, exec.Spec.Traffic.ShadowPercent, exec.Spec.Traffic.CanaryBackend, exec.Spec.Traffic.ShadowTimeout); err != nil {
				return e.saveFailure(ctx, exec, err)
			}
		}
		exec.Phase = PhaseWarmup
		exec.PauseUntil = now.Add(defaultDuration(exec.Spec.WarmupDelay, 45*time.Second))
		return e.save(ctx, exec)

	case PhaseWarmup:
		if now.Before(exec.PauseUntil) {
			return e.save(ctx, exec)
		}
		exec.Phase = PhaseProgressing
		return e.save(ctx, exec)

	case PhaseProgressing:
		if exec.Paused {
			return e.save(ctx, exec)
		}
		if now.Before(exec.PauseUntil) && !exec.GatePaused {
			return e.save(ctx, exec)
		}
		if out, handled, err := e.applyGate(ctx, exec, PhaseProgressing); handled {
			return out, err
		}
		if now.Before(exec.PauseUntil) {
			return e.save(ctx, exec)
		}
		if exec.Step >= len(exec.Spec.Steps) {
			exec.Phase = PhasePromoting
			return e.save(ctx, exec)
		}
		step := exec.Spec.Steps[exec.Step]
		if err := e.setWeights(ctx, exec, step.Weight); err != nil {
			return e.saveFailure(ctx, exec, err)
		}
		if step.ManualApproval && !exec.Approved {
			exec.Phase = PhasePaused
			exec.Paused = true
			exec.Reason = "manual approval required"
			return e.save(ctx, exec)
		}
		if e.Analyzer != nil {
			res, err := e.Analyzer.Analyze(ctx, AnalysisRequest{Execution: cloneExecution(exec), Step: exec.Step, Now: now})
			if err != nil {
				exec.FailureCount++
				exec.LastAnalysis = &AnalysisResult{Message: err.Error()}
				if exec.FailureCount >= failureThreshold(exec.Spec.Analysis) {
					exec.Phase = PhaseRollingBack
					exec.Reason = "analysis error: " + err.Error()
				}
				return e.save(ctx, exec)
			}
			exec.LastAnalysis = &res
			if res.Insufficient {
				exec.Phase = PhasePaused
				exec.Paused = true
				exec.Reason = "insufficient samples"
				return e.save(ctx, exec)
			}
			if !res.Pass {
				exec.FailureCount++
				exec.Evidence = append(exec.Evidence, res.Evidence...)
				if exec.FailureCount >= failureThreshold(exec.Spec.Analysis) {
					exec.Phase = PhaseRollingBack
					exec.Reason = "analysis failed: " + res.Message
				}
				return e.save(ctx, exec)
			}
		}
		exec.FailureCount = 0
		exec.Step++
		exec.Approved = false
		exec.PauseUntil = now.Add(step.Pause)
		if exec.Step >= len(exec.Spec.Steps) {
			exec.Phase = PhasePromoting
		}
		return e.save(ctx, exec)

	case PhasePaused:
		if exec.Paused && !exec.Approved {
			return e.save(ctx, exec)
		}
		exec.Paused = false
		exec.Phase = PhaseProgressing
		return e.save(ctx, exec)

	case PhasePromoting:
		if out, handled, err := e.applyGate(ctx, exec, PhasePromoting); handled {
			return out, err
		}
		canary := exec.Tracks["canary"]
		baseline := exec.Tracks["baseline"]
		if err := e.Workloads.Promote(ctx, PromoteRequest{
			Partition: exec.Partition, Intent: exec.Intent, Asset: exec.Asset, From: canary, To: baseline,
			Workload: exec.Spec.Workload,
		}); err != nil {
			return e.saveFailure(ctx, exec, err)
		}
		_ = e.setWeights(ctx, exec, 0)
		e.clearCandidateTraffic(ctx, exec, exec.Spec.Traffic.BaselineBackend)
		_ = e.Workloads.DestroyTrack(ctx, TrackRequest{Partition: exec.Partition, Intent: exec.Intent, Asset: exec.Asset, Track: "canary", Revision: exec.FromRevision, Workload: exec.Spec.Workload})
		exec.Phase = PhaseCompleted
		exec.Reason = "canary promoted"
		return e.save(ctx, exec)

	case PhaseRollingBack:
		return e.rollbackCanary(ctx, exec)
	}
	return e.save(ctx, exec)
}

func (e *Engine) advanceBlueGreen(ctx context.Context, exec *Execution, now time.Time) (*Execution, error) {
	switch exec.Phase {
	case PhasePending:
		exec.Phase = PhaseProvisioningGreen
		return e.save(ctx, exec)

	case PhaseProvisioningGreen:
		if out, handled, err := e.applyGate(ctx, exec, PhaseProvisioningGreen); handled {
			return out, err
		}
		track, err := e.Workloads.ProvisionTrack(ctx, TrackRequest{
			Partition: exec.Partition, Intent: exec.Intent, Asset: exec.Asset,
			Track: "green", Revision: exec.ToRevision, Replicas: max(1, exec.Spec.GreenReplicas),
			Workload: exec.Spec.Workload,
		})
		if err != nil {
			return e.saveFailure(ctx, exec, fmt.Errorf("provision green: %w", err))
		}
		exec.Tracks["green"] = track
		if !track.Ready {
			return e.save(ctx, exec)
		}
		exec.Tracks["blue"] = Track{Name: "blue", Revision: exec.FromRevision, Ready: true}
		exec.Phase = PhaseGreenReady
		return e.save(ctx, exec)

	case PhaseGreenReady:
		if exec.Spec.Traffic.HeaderName != "" && e.Traffic != nil {
			if err := e.Traffic.SetHeaderRoute(ctx, headerRef(exec), exec.Spec.Traffic.HeaderName, exec.Spec.Traffic.HeaderValue, exec.Spec.Traffic.GreenBackend); err != nil {
				return e.saveFailure(ctx, exec, err)
			}
		}
		if exec.Spec.Traffic.ShadowPercent > 0 && e.Traffic != nil {
			if err := e.Traffic.SetShadow(ctx, exec.Spec.Traffic.Route, exec.Spec.Traffic.ShadowPercent, exec.Spec.Traffic.GreenBackend, exec.Spec.Traffic.ShadowTimeout); err != nil {
				return e.saveFailure(ctx, exec, err)
			}
		}
		exec.Phase = PhasePreSwitchAnalysis
		return e.save(ctx, exec)

	case PhasePreSwitchAnalysis:
		if out, handled, err := e.applyGate(ctx, exec, PhasePreSwitchAnalysis); handled {
			return out, err
		}
		if e.Analyzer != nil {
			res, err := e.Analyzer.Analyze(ctx, AnalysisRequest{Execution: cloneExecution(exec), Now: now})
			if err != nil || !res.Pass || res.Insufficient {
				exec.Phase = PhaseRollingBack
				exec.Reason = "pre-switch analysis failed"
				return e.save(ctx, exec)
			}
		}
		exec.Phase = PhaseSwitching
		return e.save(ctx, exec)

	case PhaseSwitching:
		if e.Traffic != nil {
			if err := e.Traffic.Switch(ctx, exec.Spec.Traffic.Route, exec.Spec.Traffic.BlueBackend, exec.Spec.Traffic.GreenBackend); err != nil {
				return e.saveFailure(ctx, exec, err)
			}
		}
		exec.Phase = PhaseBaking
		exec.BakeUntil = now.Add(defaultDuration(exec.Spec.PostSwitchBake, 10*time.Minute))
		return e.save(ctx, exec)

	case PhaseBaking:
		if now.Before(exec.BakeUntil) {
			return e.save(ctx, exec)
		}
		if e.Analyzer != nil {
			res, err := e.Analyzer.Analyze(ctx, AnalysisRequest{Execution: cloneExecution(exec), Now: now})
			if err != nil || !res.Pass {
				exec.Phase = PhaseRollingBack
				exec.Reason = "post-switch bake failed"
				return e.save(ctx, exec)
			}
		}
		exec.Phase = PhasePromoting
		return e.save(ctx, exec)

	case PhasePromoting:
		if out, handled, err := e.applyGate(ctx, exec, PhasePromoting); handled {
			return out, err
		}
		green := exec.Tracks["green"]
		blue := exec.Tracks["blue"]
		if err := e.Workloads.Promote(ctx, PromoteRequest{
			Partition: exec.Partition, Intent: exec.Intent, Asset: exec.Asset, From: green, To: blue,
			Workload: exec.Spec.Workload,
		}); err != nil {
			return e.saveFailure(ctx, exec, err)
		}
		// The promoted baseline is the blue Deployment. Move traffic back to it
		// before deleting the now-redundant green track; keeping green live
		// would otherwise leave the route pointing at a Service we are about
		// to reap.
		if e.Traffic != nil {
			if err := e.Traffic.Switch(ctx, exec.Spec.Traffic.Route, exec.Spec.Traffic.GreenBackend, exec.Spec.Traffic.BlueBackend); err != nil {
				return e.saveFailure(ctx, exec, err)
			}
		}
		e.clearCandidateTraffic(ctx, exec, exec.Spec.Traffic.BlueBackend)
		exec.Phase = PhaseRetaining
		exec.RetainUntil = now.Add(exec.Spec.RetainBlueFor)
		return e.save(ctx, exec)

	case PhaseRetaining:
		if now.Before(exec.RetainUntil) {
			return e.save(ctx, exec)
		}
		if err := e.Workloads.DestroyTrack(ctx, TrackRequest{
			Partition: exec.Partition, Intent: exec.Intent, Asset: exec.Asset,
			Track: "green", Revision: exec.FromRevision, Workload: exec.Spec.Workload,
		}); err != nil {
			// Promotion already succeeded; keep retrying cleanup instead of
			// reporting the rollout as rolled back.
			exec.Reason = "cleanup green: " + err.Error()
			return e.save(ctx, exec)
		}
		exec.Phase = PhaseCompleted
		exec.Reason = "green promoted"
		return e.save(ctx, exec)

	case PhaseRollingBack:
		if e.Traffic != nil {
			_ = e.Traffic.Switch(ctx, exec.Spec.Traffic.Route, exec.Spec.Traffic.GreenBackend, exec.Spec.Traffic.BlueBackend)
			e.clearCandidateTraffic(ctx, exec, exec.Spec.Traffic.BlueBackend)
		}
		_ = e.Workloads.DestroyTrack(ctx, TrackRequest{Partition: exec.Partition, Intent: exec.Intent, Asset: exec.Asset, Track: "green", Revision: exec.ToRevision, Workload: exec.Spec.Workload})
		exec.Phase = PhaseRolledBack
		exec.Reason = "switch back to blue"
		return e.save(ctx, exec)
	}
	return e.save(ctx, exec)
}

func (e *Engine) advanceRolling(ctx context.Context, exec *Execution, now time.Time) (*Execution, error) {
	req := RollingRequest{
		Partition: exec.Partition, Intent: exec.Intent, Asset: exec.Asset,
		Revision: exec.ToRevision, FromRevision: exec.FromRevision, MaxSurge: exec.Spec.Rolling.MaxSurge,
		MaxUnavailable: exec.Spec.Rolling.MaxUnavailable, BatchSize: exec.Spec.Rolling.BatchSize,
		Mode: exec.Spec.Rolling.Mode, Workload: exec.Spec.Workload,
	}
	switch exec.Phase {
	case PhasePending:
		exec.Phase = PhaseRolling
		return e.save(ctx, exec)

	case PhaseRolling:
		if out, handled, err := e.applyGate(ctx, exec, PhaseRolling); handled {
			return out, err
		}
		if !exec.RollingStarted {
			if err := e.Workloads.StartRolling(ctx, req); err != nil {
				return e.saveFailure(ctx, exec, err)
			}
			exec.RollingStarted = true
			exec.RollingPaused = strings.EqualFold(strings.TrimSpace(exec.Spec.Rolling.Mode), "guarded")
			return e.save(ctx, exec)
		}
		guarded := strings.EqualFold(strings.TrimSpace(exec.Spec.Rolling.Mode), "guarded")
		if guarded {
			// The guarded adapter starts the Deployment paused. Each pass
			// resumes exactly one wave, pauses it again after updatedReplicas
			// advances, and runs ACA before the next wave is released.
			if exec.RollingPaused {
				if err := e.Workloads.ResumeRolling(ctx, req); err != nil {
					return e.saveFailure(ctx, exec, err)
				}
				exec.RollingPaused = false
				return e.save(ctx, exec)
			}
			status, err := e.Workloads.GetRolling(ctx, req)
			if err != nil {
				return e.saveFailure(ctx, exec, err)
			}
			if status.Updated > exec.RollingUpdated {
				if err := e.Workloads.PauseRolling(ctx, req); err != nil {
					return e.saveFailure(ctx, exec, err)
				}
				exec.RollingPaused = true
				if exec.Spec.Rolling.AnalysisPerBatch && e.Analyzer != nil {
					res, err := e.Analyzer.Analyze(ctx, AnalysisRequest{Execution: cloneExecution(exec), Now: now})
					if err != nil || !res.Pass {
						exec.Phase = PhaseRollingBack
						exec.Reason = "rolling batch analysis failed"
						return e.save(ctx, exec)
					}
				}
				exec.RollingUpdated = status.Updated
			}
			if status.Healthy && status.BatchesRemaining == 0 && status.Updated >= status.Total && status.Total > 0 {
				exec.Phase = PhaseCompleted
				exec.Reason = "rolling update completed"
			}
			return e.save(ctx, exec)
		}
		status, err := e.Workloads.GetRolling(ctx, req)
		if err != nil {
			return e.saveFailure(ctx, exec, err)
		}
		if exec.Spec.Rolling.AnalysisPerBatch && e.Analyzer != nil && status.Healthy {
			res, err := e.Analyzer.Analyze(ctx, AnalysisRequest{Execution: cloneExecution(exec), Now: now})
			if err != nil || !res.Pass {
				exec.Phase = PhaseRollingBack
				exec.Reason = "rolling batch analysis failed"
				return e.save(ctx, exec)
			}
		}
		if status.Healthy && status.BatchesRemaining == 0 && status.Updated >= status.Total && status.Total > 0 {
			exec.Phase = PhaseCompleted
			exec.Reason = "rolling update completed"
		}
		return e.save(ctx, exec)

	case PhaseRollingBack:
		if err := e.Workloads.RollbackRolling(ctx, req); err != nil {
			exec.Phase = PhaseRollbackFailed
			exec.Reason = "rolling rollback failed: " + err.Error()
			return e.save(ctx, exec)
		}
		exec.Phase = PhaseRolledBack
		exec.Reason = "rolling update rolled back"
		return e.save(ctx, exec)
	}
	return e.save(ctx, exec)
}

func (e *Engine) rollbackCanary(ctx context.Context, exec *Execution) (*Execution, error) {
	if e.Traffic != nil {
		_ = e.setWeights(ctx, exec, 0)
		e.clearCandidateTraffic(ctx, exec, exec.Spec.Traffic.BaselineBackend)
	}
	if err := e.Workloads.DestroyTrack(ctx, TrackRequest{
		Partition: exec.Partition, Intent: exec.Intent, Asset: exec.Asset,
		Track: "canary", Revision: exec.ToRevision, Workload: exec.Spec.Workload,
	}); err != nil {
		exec.Phase = PhaseRollbackFailed
		exec.Reason = "canary rollback failed: " + err.Error()
		return e.save(ctx, exec)
	}
	exec.Phase = PhaseRolledBack
	exec.Reason = "canary rolled back"
	return e.save(ctx, exec)
}

func (e *Engine) setWeights(ctx context.Context, exec *Execution, canary int) error {
	baseline := exec.Spec.Traffic.BaselineBackend
	candidate := exec.Spec.Traffic.CanaryBackend
	exec.Weights = traffic.Weights{baseline: 100 - canary, candidate: canary}
	if e.Traffic == nil {
		return nil
	}
	return e.Traffic.SetWeights(ctx, exec.Spec.Traffic.Route, exec.Weights)
}

// Approve releases a manual gate.
func (e *Engine) Approve(ctx context.Context, id, actor string) (*Execution, error) {
	exec, err := e.Store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if exec.Phase != PhasePaused {
		return nil, fmt.Errorf("rollout: %s is not paused", id)
	}
	exec.Approved = true
	exec.Paused = false
	exec.Reason = "approved by " + actor
	exec.Phase = PhaseProgressing
	return e.save(ctx, exec)
}

// Pause stops progression at the current weight.
func (e *Engine) Pause(ctx context.Context, id, actor, reason string) (*Execution, error) {
	exec, err := e.Store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if exec.Phase.Terminal() {
		return nil, fmt.Errorf("rollout: %s is terminal", id)
	}
	exec.Paused = true
	exec.Phase = PhasePaused
	exec.Reason = reason
	return e.save(ctx, exec)
}

// Resume resumes a paused rollout.
func (e *Engine) Resume(ctx context.Context, id, actor string) (*Execution, error) {
	exec, err := e.Store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if exec.Phase != PhasePaused {
		return nil, fmt.Errorf("rollout: %s is not paused", id)
	}
	exec.Paused = false
	exec.Approved = false
	exec.Phase = PhaseProgressing
	exec.Reason = "resumed by " + actor
	return e.save(ctx, exec)
}

// Abort moves a rollout to rollback.
func (e *Engine) Abort(ctx context.Context, id, actor, reason string) (*Execution, error) {
	exec, err := e.Store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if exec.Phase.Terminal() {
		return nil, fmt.Errorf("rollout: %s is terminal", id)
	}
	exec.Phase = PhaseRollingBack
	exec.Reason = fmt.Sprintf("aborted by %s: %s", actor, reason)
	return e.save(ctx, exec)
}

// Active returns non-terminal executions for a partition/intent.
func (e *Engine) Active(ctx context.Context, partition, intent string) ([]*Execution, error) {
	return e.Store.ListActive(ctx, partition, intent)
}

func (e *Engine) save(ctx context.Context, exec *Execution) (*Execution, error) {
	exec.UpdatedAt = e.now()
	expected := exec.Version
	if err := e.Store.Update(ctx, exec, expected); err != nil {
		return nil, err
	}
	exec.Version = expected + 1
	return cloneExecution(exec), nil
}

func (e *Engine) saveFailure(ctx context.Context, exec *Execution, err error) (*Execution, error) {
	exec.FailureCount++
	exec.Reason = err.Error()
	if exec.FailureCount >= failureThreshold(exec.Spec.Analysis) {
		exec.Phase = PhaseRollingBack
	}
	return e.save(ctx, exec)
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func validateSpec(spec Spec) error {
	if spec.Partition == "" || spec.Intent == "" || spec.Asset == "" {
		return fmt.Errorf("rollout: partition, intent and asset are required")
	}
	switch spec.Strategy {
	case StrategyCanary:
		if len(spec.Steps) == 0 {
			return fmt.Errorf("rollout: canary requires at least one step")
		}
		last := spec.Steps[len(spec.Steps)-1].Weight
		if last != 100 {
			return fmt.Errorf("rollout: final canary weight must be 100 (got %d)", last)
		}
		for i := 1; i < len(spec.Steps); i++ {
			if spec.Steps[i].Weight < spec.Steps[i-1].Weight {
				return fmt.Errorf("rollout: canary weights must be non-decreasing")
			}
		}
	case StrategyBlueGreen:
		if spec.GreenReplicas < 0 {
			return fmt.Errorf("rollout: green replicas must be >= 0")
		}
	case StrategyRolling:
		if spec.Rolling.MaxSurge == "" && spec.Rolling.MaxUnavailable == "" {
			return fmt.Errorf("rollout: rolling requires maxSurge or maxUnavailable")
		}
	default:
		return fmt.Errorf("rollout: strategy must be canary, blueGreen or rolling")
	}
	return nil
}

// clearCandidateTraffic resets the header and mirror filters so requests are
// no longer pinned or mirrored to a candidate backend that is being removed.
func (e *Engine) clearCandidateTraffic(ctx context.Context, exec *Execution, backend string) {
	if e.Traffic == nil || backend == "" {
		return
	}
	if exec.Spec.Traffic.HeaderName != "" && exec.Spec.Traffic.HeaderValue != "" {
		_ = e.Traffic.SetHeaderRoute(ctx, headerRef(exec), exec.Spec.Traffic.HeaderName, exec.Spec.Traffic.HeaderValue, backend)
	}
	if exec.Spec.Traffic.ShadowPercent > 0 {
		_ = e.Traffic.SetShadow(ctx, exec.Spec.Traffic.Route, 0, backend, 0)
	}
}

func headerRef(exec *Execution) traffic.RouteRef {
	if exec.Spec.Traffic.HeaderRoute.Name != "" {
		return exec.Spec.Traffic.HeaderRoute
	}
	return exec.Spec.Traffic.Route
}

func failureThreshold(p AnalysisPolicy) int {
	if p.FailureThreshold <= 0 {
		return 1
	}
	return p.FailureThreshold
}

func defaultDuration(value, fallback time.Duration) time.Duration {
	if value > 0 {
		return value
	}
	return fallback
}

func newID() string {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("ro-%d", time.Now().UnixNano())
	}
	return "ro-" + hex.EncodeToString(buf[:])
}

func cloneExecution(exec *Execution) *Execution {
	if exec == nil {
		return nil
	}
	out := *exec
	if exec.Tracks != nil {
		out.Tracks = make(map[string]Track, len(exec.Tracks))
		for k, v := range exec.Tracks {
			out.Tracks[k] = v
		}
	}
	if exec.Weights != nil {
		out.Weights = make(traffic.Weights, len(exec.Weights))
		for k, v := range exec.Weights {
			out.Weights[k] = v
		}
	}
	if exec.LastAnalysis != nil {
		a := *exec.LastAnalysis
		out.LastAnalysis = &a
	}
	if exec.GateDecision != nil {
		d := *exec.GateDecision
		out.GateDecision = &d
	}
	out.GateHistory = append([]GateDecision(nil), exec.GateHistory...)
	out.Evidence = append([]string(nil), exec.Evidence...)
	out.Spec.Steps = append([]Step(nil), exec.Spec.Steps...)
	return &out
}

// ErrNotFound is returned by stores.
var ErrNotFound = errors.New("rollout: not found")

// ErrWorkloadNotFound indicates the baseline workload does not exist yet.
var ErrWorkloadNotFound = errors.New("rollout: workload not found")
