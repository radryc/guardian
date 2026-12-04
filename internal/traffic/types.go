// Package traffic builds a read-only, provider-neutral inventory of load
// balancers from Guardian partition state and observed inventories.
package traffic

import (
	"strings"
	"time"
)

// Provider identifies where a load balancer lives.
type Provider string

const (
	ProviderAWS        Provider = "aws"
	ProviderGCP        Provider = "gcp"
	ProviderKubernetes Provider = "kubernetes"
	ProviderDocker     Provider = "docker"
	ProviderLBEdge     Provider = "lb-edge"
	ProviderUnknown    Provider = "unknown"
)

// Kind is the normalized load-balancer flavour.
type Kind string

const (
	KindALB        Kind = "alb"
	KindNLB        Kind = "nlb"
	KindHTTPLB     Kind = "http-lb"
	KindK8sService Kind = "k8s-service"
	KindEdgeRoute  Kind = "edge-route"
	KindUnknown    Kind = "unknown"
)

// Source records how a record entered the inventory.
type Source string

const (
	SourceManaged  Source = "managed"
	SourceObserved Source = "observed"
	SourceScan     Source = "scan"
	SourceRegistry Source = "registry"
)

// Listener is one inbound listener on a load balancer.
type Listener struct {
	Name     string `json:"name,omitempty"`
	Protocol string `json:"protocol,omitempty"`
	Port     int32  `json:"port,omitempty"`
	TLS      bool   `json:"tls,omitempty"`
}

// Backend is one target known to the load balancer. Phase 0 only knows the
// declared target name for managed assets; provider inventory fills the rest.
type Backend struct {
	Target string `json:"target"`
	State  string `json:"state,omitempty"`
}

// Record is one load balancer in the unified inventory.
type Record struct {
	ID        string            `json:"id"`
	Provider  Provider          `json:"provider"`
	Kind      Kind              `json:"kind"`
	Source    Source            `json:"source"`
	Scope     string            `json:"scope,omitempty"`
	Location  string            `json:"location,omitempty"`
	Name      string            `json:"name"`
	Status    string            `json:"status"`
	Detail    string            `json:"detail,omitempty"`
	Endpoint  string            `json:"endpoint,omitempty"`
	Listeners []Listener        `json:"listeners,omitempty"`
	Backends  []Backend         `json:"backends,omitempty"`
	Partition string            `json:"partition,omitempty"`
	Intent    string            `json:"intent,omitempty"`
	Asset     string            `json:"asset,omitempty"`
	Links     map[string]string `json:"links,omitempty"`
	UpdatedAt *time.Time        `json:"updatedAt,omitempty"`
	Evidence  string            `json:"evidence,omitempty"`

	// Identity is the provider physical identity used for dedupe (ARN,
	// selfLink, physical ID). It is intentionally not serialized.
	Identity string `json:"-"`
}

// SourceStatus reports whether one inventory source was read and how many
// records it contributed after filtering.
type SourceStatus struct {
	Source string `json:"source"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Count  int    `json:"count"`
}

// Inventory is the response shape for the API and CLI.
type Inventory struct {
	GeneratedAt time.Time      `json:"generatedAt"`
	Records     []Record       `json:"records"`
	Sources     []SourceStatus `json:"sources"`
	Errors      []string       `json:"errors,omitempty"`
}

// Options narrows the inventory. Empty slices and fields mean "no filter".
type Options struct {
	Providers  []Provider
	Sources    []Source
	Partitions []string
	Query      string
	// Allow, when set, restricts the scan to partitions the caller may see.
	// It is applied before reading partition data so hidden partitions are not
	// loaded (and their names do not appear in errors).
	Allow func(partition string) bool
	// Edge enables the lb-edge registry provider. Nil disables it.
	Edge *EdgeConfig
	// Now overrides the clock in tests.
	Now func() time.Time
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now().UTC()
	}
	return time.Now().UTC()
}

// Recount rebuilds Sources from the current record set after a caller has
// filtered Records.
func (inv *Inventory) Recount() {
	inv.Sources = CountSources(inv.Records)
}

// CountSources returns one status entry per known source, including zero
// counts, so consumers can distinguish "not applicable" from "not read".
func CountSources(records []Record) []SourceStatus {
	order := []Source{SourceManaged, SourceObserved, SourceRegistry, SourceScan}
	counts := make(map[Source]int, len(records))
	for _, record := range records {
		counts[record.Source]++
	}
	out := make([]SourceStatus, 0, len(order))
	for _, source := range order {
		out = append(out, SourceStatus{
			Source: string(source),
			OK:     true,
			Count:  counts[source],
		})
	}
	return out
}

// ParseProviders normalizes a list of provider filters. Unknown values are
// kept as ProviderUnknown so an explicit typo filters everything out rather
// than silently widening the query.
func ParseProviders(values []string) []Provider {
	out := make([]Provider, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		out = append(out, normalizeProvider(value))
	}
	return out
}

// ParseSources normalizes a list of source filters.
func ParseSources(values []string) []Source {
	out := make([]Source, 0, len(values))
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" {
			continue
		}
		out = append(out, Source(value))
	}
	return out
}

func normalizeProvider(value string) Provider {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "aws", "amazon":
		return ProviderAWS
	case "gcp", "google", "google-cloud", "googlecloud":
		return ProviderGCP
	case "kubernetes", "k8s", "eks", "gke":
		return ProviderKubernetes
	case "docker":
		return ProviderDocker
	case "lb-edge", "lbedges", "lb_edge":
		return ProviderLBEdge
	default:
		return ProviderUnknown
	}
}
