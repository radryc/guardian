package runbook

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// AutoApprovePolicy is the optional `/.runbooks/policy.yaml` document that
// decides which non-production runs skip the manual approval gate.
//
//	enabled: true
//	partitions: [staging, dev]
//	runbooks: [restart-api]
//
// Empty partitions/runbooks match everything. Production runbooks are never
// auto-approved regardless of this document.
type AutoApprovePolicy struct {
	Enabled    bool     `json:"enabled" yaml:"enabled"`
	Partitions []string `json:"partitions,omitempty" yaml:"partitions,omitempty"`
	Runbooks   []string `json:"runbooks,omitempty" yaml:"runbooks,omitempty"`
}

// ParseAutoApprovePolicy decodes and normalizes the policy document.
func ParseAutoApprovePolicy(data []byte) (AutoApprovePolicy, error) {
	var policy AutoApprovePolicy
	if err := yaml.Unmarshal(data, &policy); err != nil {
		return AutoApprovePolicy{}, fmt.Errorf("runbook: decode auto-approval policy: %w", err)
	}
	policy.Partitions = normalizePolicyList(policy.Partitions)
	policy.Runbooks = normalizePolicyList(policy.Runbooks)
	return policy, nil
}

// Allows reports whether the policy auto-approves this partition/runbook pair.
func (p AutoApprovePolicy) Allows(partition, runbook string) bool {
	if !p.Enabled {
		return false
	}
	return matchesPolicyList(p.Partitions, partition) && matchesPolicyList(p.Runbooks, runbook)
}

func normalizePolicyList(values []string) []string {
	var out []string
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func matchesPolicyList(list []string, value string) bool {
	if len(list) == 0 {
		return true
	}
	value = strings.TrimSpace(value)
	for _, candidate := range list {
		if candidate == "*" || strings.EqualFold(candidate, value) {
			return true
		}
	}
	return false
}
