// Package chaos implements the ChaosExperiment model, validation, and guard
// evaluation used by the Guardian chaos worker.
package chaos

import (
	"fmt"
	"strings"
	"time"
)

// FaultType is a supported injected fault.
type FaultType string

const (
	FaultPodKill      FaultType = "pod-kill"
	FaultPodFailure   FaultType = "pod-failure"
	FaultNetworkDelay FaultType = "network-delay"
	FaultNetworkLoss  FaultType = "network-loss"
	FaultCPUStress    FaultType = "cpu-stress"
	FaultMemoryStress FaultType = "memory-stress"
	FaultHTTPAbort    FaultType = "http-abort"
)

// ProtectedTargets are never eligible for fault injection.
var ProtectedTargets = []string{"guardian-system", "monofs", "doctor", "kube-system"}

// Target selects the blast radius.
type Target struct {
	Kind        string            `json:"kind,omitempty" yaml:"kind,omitempty"` // intent|selector
	Name        string            `json:"name,omitempty" yaml:"name,omitempty"`
	Labels      map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	MaxAffected int               `json:"maxAffected" yaml:"maxAffected"`
}

// Fault describes the injected failure.
type Fault struct {
	Type       FaultType         `json:"type" yaml:"type"`
	Duration   string            `json:"duration" yaml:"duration"`
	Parameters map[string]string `json:"parameters,omitempty" yaml:"parameters,omitempty"`
}

// SteadyState is a hypothesis check.
type SteadyState struct {
	Kind   string            `json:"kind" yaml:"kind"` // probe|slo|query
	Probe  string            `json:"probe,omitempty" yaml:"probe,omitempty"`
	SLO    string            `json:"slo,omitempty" yaml:"slo,omitempty"`
	Query  string            `json:"query,omitempty" yaml:"query,omitempty"`
	Expect map[string]string `json:"expect,omitempty" yaml:"expect,omitempty"`
}

// Guards are explicit blast-radius limits.
type Guards struct {
	Environment string   `json:"environment,omitempty" yaml:"environment,omitempty"` // staging|production
	MaxDuration string   `json:"maxDuration,omitempty" yaml:"maxDuration,omitempty"`
	Exclude     []string `json:"exclude,omitempty" yaml:"exclude,omitempty"`
	// AbortOn lists guard conditions (slo:fast_burn, probe:failures>=3).
	AbortOn []string `json:"abortOn,omitempty" yaml:"abortOn,omitempty"`
}

// Experiment is one chaos experiment.
type Experiment struct {
	Version     int           `json:"version" yaml:"version"`
	ID          string        `json:"id" yaml:"id"`
	Name        string        `json:"name" yaml:"name"`
	Tenant      string        `json:"tenant,omitempty" yaml:"tenant,omitempty"`
	Partition   string        `json:"partition" yaml:"partition"`
	Target      Target        `json:"target" yaml:"target"`
	Fault       Fault         `json:"fault" yaml:"fault"`
	SteadyState []SteadyState `json:"steadyState,omitempty" yaml:"steadyState,omitempty"`
	Guards      Guards        `json:"guards,omitempty" yaml:"guards,omitempty"`
	Approval    string        `json:"approval,omitempty" yaml:"approval,omitempty"` // required|auto
}

func validFault(t FaultType) bool {
	switch t {
	case FaultPodKill, FaultPodFailure, FaultNetworkDelay, FaultNetworkLoss, FaultCPUStress, FaultMemoryStress, FaultHTTPAbort:
		return true
	}
	return false
}

// Validate checks an experiment and its blast-radius rules.
func (e *Experiment) Validate() error {
	if e.Version == 0 {
		e.Version = 1
	}
	if strings.TrimSpace(e.ID) == "" {
		return fmt.Errorf("chaos: id is required")
	}
	if strings.TrimSpace(e.Name) == "" {
		return fmt.Errorf("chaos: %q name is required", e.ID)
	}
	if strings.TrimSpace(e.Partition) == "" {
		return fmt.Errorf("chaos: %q partition is required", e.ID)
	}
	if !validFault(e.Fault.Type) {
		return fmt.Errorf("chaos: %q has invalid fault type %q", e.ID, e.Fault.Type)
	}
	duration, err := time.ParseDuration(strings.TrimSpace(e.Fault.Duration))
	if err != nil || duration <= 0 {
		return fmt.Errorf("chaos: %q fault duration %q is invalid", e.ID, e.Fault.Duration)
	}
	if e.Target.MaxAffected < 1 {
		return fmt.Errorf("chaos: %q target maxAffected must be at least 1", e.ID)
	}
	for _, protected := range ProtectedTargets {
		if e.Target.Name == protected || e.Target.Labels["app"] == protected {
			return fmt.Errorf("chaos: %q targets protected %q", e.ID, protected)
		}
	}
	for _, excluded := range e.Guards.Exclude {
		if e.Target.Name == excluded {
			return fmt.Errorf("chaos: %q targets excluded %q", e.ID, excluded)
		}
	}
	switch e.Guards.Environment {
	case "", "staging", "production":
	default:
		return fmt.Errorf("chaos: %q has invalid environment %q", e.ID, e.Guards.Environment)
	}
	if e.Guards.Environment == "production" && e.Approval != "required" {
		return fmt.Errorf("chaos: %q production experiments require approval: required", e.ID)
	}
	if strings.TrimSpace(e.Guards.MaxDuration) != "" {
		max, err := time.ParseDuration(e.Guards.MaxDuration)
		if err != nil || max <= 0 || max < duration {
			return fmt.Errorf("chaos: %q maxDuration must be at least the fault duration", e.ID)
		}
	}
	for i, ss := range e.SteadyState {
		if err := ss.Validate(); err != nil {
			return fmt.Errorf("chaos: steadyState[%d]: %w", i, err)
		}
	}
	return nil
}

// Validate checks one steady-state check.
func (s SteadyState) Validate() error {
	switch s.Kind {
	case "probe":
		if strings.TrimSpace(s.Probe) == "" {
			return fmt.Errorf("probe steady-state requires a probe")
		}
	case "slo":
		if strings.TrimSpace(s.SLO) == "" {
			return fmt.Errorf("slo steady-state requires an slo")
		}
	case "query":
		if strings.TrimSpace(s.Query) == "" {
			return fmt.Errorf("query steady-state requires a query")
		}
	default:
		return fmt.Errorf("invalid steady-state kind %q (probe|slo|query)", s.Kind)
	}
	return nil
}

// Observations is the live guard input during a run.
type Observations struct {
	SLOFastBurn   bool
	ProbeFailures int
	ErrorRate     float64
	AbortedByUser bool
}

// ShouldAbort reports whether a guard has tripped.
func ShouldAbort(guards Guards, obs Observations) bool {
	if obs.AbortedByUser {
		return true
	}
	if obs.SLOFastBurn {
		return true
	}
	if obs.ProbeFailures >= 3 {
		return true
	}
	if obs.ErrorRate > 0.5 {
		return true
	}
	return false
}
