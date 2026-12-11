// Package runbook implements the runbook object model, validation, and the
// execution state machine used by the Guardian runbook worker.
package runbook

import (
	"fmt"
	"strings"
	"time"
)

// Parameter is a typed runbook input.
type Parameter struct {
	Name     string   `json:"name" yaml:"name"`
	Type     string   `json:"type" yaml:"type"` // string|enum|int|bool
	Required bool     `json:"required,omitempty" yaml:"required,omitempty"`
	Default  string   `json:"default,omitempty" yaml:"default,omitempty"`
	Values   []string `json:"values,omitempty" yaml:"values,omitempty"`
}

// Match selects the alerts/partitions a runbook applies to.
type Match struct {
	Partitions []string `json:"partitions,omitempty" yaml:"partitions,omitempty"`
	Alerts     []string `json:"alerts,omitempty" yaml:"alerts,omitempty"`
}

// Guards are blast-radius controls.
type Guards struct {
	Environment   string `json:"environment,omitempty" yaml:"environment,omitempty"` // production|staging
	MaxConcurrent int    `json:"maxConcurrent,omitempty" yaml:"maxConcurrent,omitempty"`
	Window        string `json:"window,omitempty" yaml:"window,omitempty"`
}

// Step is one typed action.
type Step struct {
	ID              string            `json:"id" yaml:"id"`
	Action          string            `json:"action" yaml:"action"`
	With            map[string]string `json:"with,omitempty" yaml:"with,omitempty"`
	Expect          map[string]string `json:"expect,omitempty" yaml:"expect,omitempty"`
	Retry           int               `json:"retry,omitempty" yaml:"retry,omitempty"`
	Timeout         string            `json:"timeout,omitempty" yaml:"timeout,omitempty"`
	ContinueOnError bool              `json:"continueOnError,omitempty" yaml:"continueOnError,omitempty"`
	OnFailure       []Step            `json:"onFailure,omitempty" yaml:"onFailure,omitempty"`
}

// Runbook is the versioned procedure definition.
type Runbook struct {
	Version     int         `json:"version" yaml:"version"`
	ID          string      `json:"id" yaml:"id"`
	Name        string      `json:"name" yaml:"name"`
	Description string      `json:"description,omitempty" yaml:"description,omitempty"`
	Tenant      string      `json:"tenant,omitempty" yaml:"tenant,omitempty"`
	Partition   string      `json:"partition,omitempty" yaml:"partition,omitempty"`
	Match       Match       `json:"match,omitempty" yaml:"match,omitempty"`
	Parameters  []Parameter `json:"parameters,omitempty" yaml:"parameters,omitempty"`
	Guards      Guards      `json:"guards,omitempty" yaml:"guards,omitempty"`
	Steps       []Step      `json:"steps" yaml:"steps"`
}

// Validate checks a runbook definition.
func (r *Runbook) Validate() error {
	if r.Version == 0 {
		r.Version = 1
	}
	if strings.TrimSpace(r.ID) == "" {
		return fmt.Errorf("runbook: id is required")
	}
	if strings.TrimSpace(r.Name) == "" {
		return fmt.Errorf("runbook: %q name is required", r.ID)
	}
	if len(r.Steps) == 0 {
		return fmt.Errorf("runbook: %q requires at least one step", r.ID)
	}
	paramNames := map[string]struct{}{}
	for i, p := range r.Parameters {
		if strings.TrimSpace(p.Name) == "" {
			return fmt.Errorf("runbook: parameter[%d] has no name", i)
		}
		if _, ok := paramNames[p.Name]; ok {
			return fmt.Errorf("runbook: duplicate parameter %q", p.Name)
		}
		paramNames[p.Name] = struct{}{}
		switch p.Type {
		case "", "string", "enum", "int", "bool":
		default:
			return fmt.Errorf("runbook: parameter %q has invalid type %q", p.Name, p.Type)
		}
		if p.Type == "enum" && len(p.Values) == 0 {
			return fmt.Errorf("runbook: enum parameter %q has no values", p.Name)
		}
	}
	seen := map[string]struct{}{}
	for i := range r.Steps {
		if err := r.Steps[i].Validate(); err != nil {
			return fmt.Errorf("runbook: step[%d]: %w", i, err)
		}
		if _, ok := seen[r.Steps[i].ID]; ok {
			return fmt.Errorf("runbook: duplicate step id %q", r.Steps[i].ID)
		}
		seen[r.Steps[i].ID] = struct{}{}
	}
	return nil
}

// Validate checks one step (and its compensation steps).
func (s *Step) Validate() error {
	if strings.TrimSpace(s.ID) == "" {
		return fmt.Errorf("step id is required")
	}
	if strings.TrimSpace(s.Action) == "" {
		return fmt.Errorf("step %q action is required", s.ID)
	}
	if s.Retry < 0 {
		return fmt.Errorf("step %q retry must not be negative", s.ID)
	}
	if strings.TrimSpace(s.Timeout) != "" {
		if _, err := time.ParseDuration(s.Timeout); err != nil {
			return fmt.Errorf("step %q timeout: %w", s.ID, err)
		}
	}
	for i := range s.OnFailure {
		if err := s.OnFailure[i].Validate(); err != nil {
			return fmt.Errorf("step %q onFailure[%d]: %w", s.ID, i, err)
		}
	}
	return nil
}

// ResolveParameters validates and fills the run parameters.
func (r *Runbook) ResolveParameters(params map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(params))
	for k, v := range params {
		out[k] = v
	}
	for _, p := range r.Parameters {
		value, ok := out[p.Name]
		if !ok || strings.TrimSpace(value) == "" {
			if p.Required && strings.TrimSpace(p.Default) == "" {
				return nil, fmt.Errorf("runbook: parameter %q is required", p.Name)
			}
			if p.Default != "" {
				out[p.Name] = p.Default
			}
			continue
		}
		if p.Type == "enum" && !contains(p.Values, value) {
			return nil, fmt.Errorf("runbook: parameter %q value %q is not allowed", p.Name, value)
		}
	}
	return out, nil
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
