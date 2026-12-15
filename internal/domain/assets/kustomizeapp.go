package assets

import (
	"fmt"
	"regexp"
	"strings"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
)

// KustomizeAppSpec describes a Kustomize base/overlay tree stored in MonoFS.
// The rendered manifest is applied through the regular Kubernetes hash/diff/
// apply path.
type KustomizeAppSpec struct {
	// Path is the absolute MonoFS logical directory containing kustomization.yaml.
	Path string `json:"path" yaml:"path"`
	// Overlays optionally limits rendering to relative overlay directories under Path.
	Overlays []string `json:"overlays,omitempty" yaml:"overlays,omitempty"`
	// Namespace optionally sets the target namespace for rendered resources.
	Namespace string `json:"namespace,omitempty" yaml:"namespace,omitempty"`
}

var kustomizeNamespacePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

type kustomizeAppDefinition struct{}

func init() {
	Register(kustomizeAppDefinition{})
}

func (kustomizeAppDefinition) Type() string { return assetdomain.TypeKustomizeApp }

func (kustomizeAppDefinition) NewSpec() any { return &KustomizeAppSpec{} }

func (kustomizeAppDefinition) Validate(spec any, _ ValidationContext) error {
	typed, ok := spec.(*KustomizeAppSpec)
	if !ok {
		return fmt.Errorf("internal kustomize app spec type mismatch")
	}
	if typed == nil {
		return fmt.Errorf("kustomize app spec is required")
	}
	path := strings.TrimSpace(typed.Path)
	if path == "" {
		return fmt.Errorf("property path is required")
	}
	if !strings.HasPrefix(path, "/") {
		return fmt.Errorf("property path must be an absolute logical path")
	}
	if len(typed.Overlays) > 32 {
		return fmt.Errorf("property overlays supports at most 32 entries")
	}
	for idx, overlay := range typed.Overlays {
		trimmed := strings.TrimSpace(overlay)
		if trimmed == "" {
			return fmt.Errorf("property overlays[%d] must not be empty", idx)
		}
		if strings.HasPrefix(trimmed, "/") || strings.Contains(trimmed, "..") {
			return fmt.Errorf("property overlays[%d] must be a relative path under path", idx)
		}
	}
	if ns := strings.TrimSpace(typed.Namespace); ns != "" {
		if len(ns) > 63 || !kustomizeNamespacePattern.MatchString(ns) {
			return fmt.Errorf("property namespace must be a valid Kubernetes namespace")
		}
	}
	return nil
}
