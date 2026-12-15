package assets

import (
	"fmt"
	"strings"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
)

// ClusterSpec declares a read-only Kubernetes cluster inventory asset. Guardian
// reports version, nodes, and skew through k8sread/k8sobserve and never
// provisions or upgrades control planes.
type ClusterSpec struct {
	Provider string `json:"provider,omitempty" yaml:"provider,omitempty"`
	// Name optionally selects a logical cluster name; defaults to the intent target cluster.
	Name string `json:"name,omitempty" yaml:"name,omitempty"`
}

type clusterDefinition struct{}

func init() {
	Register(clusterDefinition{})
}

func (clusterDefinition) Type() string { return assetdomain.TypeCluster }

func (clusterDefinition) NewSpec() any { return &ClusterSpec{} }

func (clusterDefinition) Validate(spec any, _ ValidationContext) error {
	typed, ok := spec.(*ClusterSpec)
	if !ok {
		return fmt.Errorf("internal cluster spec type mismatch")
	}
	if typed == nil {
		return fmt.Errorf("cluster spec is required")
	}
	switch strings.ToLower(strings.TrimSpace(typed.Provider)) {
	case "", "kubernetes", "k8s":
	default:
		return fmt.Errorf("property provider must be kubernetes")
	}
	return nil
}
