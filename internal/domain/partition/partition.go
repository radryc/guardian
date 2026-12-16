package partition

import (
	targetdomain "github.com/radryc/guardian/internal/domain/target"
	policy "github.com/radryc/monofs/pkg/authz/policy"
)

type Partition struct {
	APIVersion string   `yaml:"apiVersion" json:"apiVersion"`
	Kind       string   `yaml:"kind" json:"kind"`
	Metadata   Metadata `yaml:"metadata" json:"metadata"`
	Spec       Spec     `yaml:"spec" json:"spec"`
}

type Metadata struct {
	Name   string            `yaml:"name" json:"name"`
	Labels map[string]string `yaml:"labels,omitempty" json:"labels,omitempty"`
}

type Spec struct {
	// Enabled controls whether Guardian acts on this partition definition.
	// Nil means enabled (backwards compatible). A disabled partition is
	// inventoried but never reconciled; live assets are left untouched.
	Enabled        *bool              `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	DeletionPolicy string             `yaml:"deletionPolicy" json:"deletionPolicy"`
	Reconciliation ReconciliationSpec `yaml:"reconciliation" json:"reconciliation"`
	Defaults       PartitionDefaults  `yaml:"defaults,omitempty" json:"defaults,omitempty"`
	Labels         map[string]string  `yaml:"labels,omitempty" json:"labels,omitempty"`
	// Sets names virtual sets that should contain this partition. Membership
	// is additive: existing manual memberships are preserved. Unknown sets are
	// created automatically using the reference as their display name.
	Sets []string `yaml:"sets,omitempty" json:"sets,omitempty"`
	// PrimarySet is the optional primary set for this partition. It is added to
	// Sets automatically when set.
	PrimarySet string `yaml:"primarySet,omitempty" json:"primarySet,omitempty"`
	// Quota is the partition resource envelope. Profile names refer to
	// quota_profiles in the repo-managed access policy.
	Quota *policy.Quota `yaml:"quota,omitempty" json:"quota,omitempty"`
	// Values are partition-scoped substitutions available to every intent and
	// asset. Placeholders use ${value.NAME}; intent and asset values override
	// these entries.
	Values map[string]any `yaml:"values,omitempty" json:"values,omitempty"`
}

// IsEnabled reports whether Guardian should act on this partition. The zero
// value is enabled so existing partitions keep their behavior.
func (p *Partition) IsEnabled() bool {
	if p == nil || p.Spec.Enabled == nil {
		return true
	}
	return *p.Spec.Enabled
}

type ReconciliationSpec struct {
	Mode          string `yaml:"mode" json:"mode"`
	Interval      string `yaml:"interval" json:"interval"`
	JitterPercent int    `yaml:"jitterPercent,omitempty" json:"jitterPercent,omitempty"`
}

type CapacityBinding struct {
	PoolSet             string  `yaml:"poolSet,omitempty" json:"poolSet,omitempty"`
	HomePool            string  `yaml:"homePool,omitempty" json:"homePool,omitempty"`
	Strategy            string  `yaml:"strategy,omitempty" json:"strategy,omitempty"`
	MinWarmPerSpillPool *int    `yaml:"minWarmPerSpillPool,omitempty" json:"minWarmPerSpillPool,omitempty"`
	MaxHourlySpendUSD   float64 `yaml:"maxHourlySpendUsd,omitempty" json:"maxHourlySpendUsd,omitempty"`
	VersionSkewPolicy   string  `yaml:"versionSkewPolicy,omitempty" json:"versionSkewPolicy,omitempty"`
}

// CapacityTarget is a resolved Kubernetes pool target for a Guardian
// Partition bound to an Atlas CapacityPoolSet.
type CapacityTarget struct {
	Pool        string            `yaml:"pool" json:"pool"`
	PoolSet     string            `yaml:"poolSet" json:"poolSet"`
	PusherRef   string            `yaml:"pusherRef" json:"pusherRef"`
	ClusterName string            `yaml:"clusterName" json:"clusterName"`
	Region      string            `yaml:"region,omitempty" json:"region,omitempty"`
	Cloud       string            `yaml:"cloud,omitempty" json:"cloud,omitempty"`
	Home        bool              `yaml:"home,omitempty" json:"home,omitempty"`
	OutOfSync   bool              `yaml:"outOfSync,omitempty" json:"outOfSync,omitempty"`
	Labels      map[string]string `yaml:"labels,omitempty" json:"labels,omitempty"`
	ReleaseHash string            `yaml:"releaseHash,omitempty" json:"releaseHash,omitempty"`
}

type PartitionDefaults struct {
	TargetPusher  string                 `yaml:"targetPusher,omitempty" json:"targetPusher,omitempty"`
	Target        targetdomain.Placement `yaml:"target,omitempty" json:"target,omitempty"`
	Capacity      *CapacityBinding       `yaml:"capacity,omitempty" json:"capacity,omitempty"`
	Observability ObservabilityDefaults  `yaml:"observability,omitempty" json:"observability,omitempty"`
	Probes        ProbeDefaults          `yaml:"probes,omitempty" json:"probes,omitempty"`
}

type ObservabilityDefaults struct {
	Enabled         *bool  `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	AutoInstrument  string `yaml:"autoInstrument,omitempty" json:"autoInstrument,omitempty"`
	ServiceName     string `yaml:"serviceName,omitempty" json:"serviceName,omitempty"`
	OTLPEndpoint    string `yaml:"otlpEndpoint,omitempty" json:"otlpEndpoint,omitempty"`
	CloudWatch      string `yaml:"cloudwatch,omitempty" json:"cloudwatch,omitempty"`
	Instrumentation string `yaml:"instrumentation,omitempty" json:"instrumentation,omitempty"`
}

type ProbeDefaults struct {
	Enabled       *bool    `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Interval      string   `yaml:"interval,omitempty" json:"interval,omitempty"`
	Timeout       string   `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	Retries       *int     `yaml:"retries,omitempty" json:"retries,omitempty"`
	HTTPPaths     []string `yaml:"httpPaths,omitempty" json:"httpPaths,omitempty"`
	TCPPorts      []int    `yaml:"tcpPorts,omitempty" json:"tcpPorts,omitempty"`
	MaxTargets    *int     `yaml:"maxTargets,omitempty" json:"maxTargets,omitempty"`
	AllowExternal *bool    `yaml:"allowExternal,omitempty" json:"allowExternal,omitempty"`
}
