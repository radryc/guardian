package assets

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
)

// HelmChartSpec identifies a chart source. Exactly one of Path, OCI, or
// Repo+Name+Version must be set.
type HelmChartSpec struct {
	// Repo is an HTTP(S) Helm chart repository URL.
	Repo string `json:"repo,omitempty" yaml:"repo,omitempty"`
	// Name is the chart name within Repo (or an OCI chart name when OCI is set).
	Name string `json:"name,omitempty" yaml:"name,omitempty"`
	// Version is the chart version constraint or exact version.
	Version string `json:"version,omitempty" yaml:"version,omitempty"`
	// OCI is a fully qualified oci:// chart reference.
	OCI string `json:"oci,omitempty" yaml:"oci,omitempty"`
	// Path is an absolute MonoFS logical path to a packaged chart (.tgz).
	Path string `json:"path,omitempty" yaml:"path,omitempty"`
}

// HelmValueRef imports values from a Kubernetes Secret, ConfigMap, or MonoFS
// logical path. Secret values are resolved at apply time and redacted from
// results and logs.
type HelmValueRef struct {
	// Kind is secretRef, configMapRef, or monofsPath.
	Kind string `json:"kind" yaml:"kind"`
	// Name is the Kubernetes Secret/ConfigMap name for secretRef/configMapRef.
	Name string `json:"name,omitempty" yaml:"name,omitempty"`
	// Namespace overrides the release namespace for cluster refs.
	Namespace string `json:"namespace,omitempty" yaml:"namespace,omitempty"`
	// Key is the Secret/ConfigMap data key to parse as YAML/JSON values.
	// Defaults to values.yaml when present, or the only data key.
	Key string `json:"key,omitempty" yaml:"key,omitempty"`
	// Path is the MonoFS logical path for monofsPath refs.
	Path string `json:"path,omitempty" yaml:"path,omitempty"`
}

// HelmReleaseSpec describes a single Helm release managed as one Guardian
// asset. Helm owns rendering and release revisions inside the Kubernetes
// pusher; Guardian owns the desired state, lifecycle, and history.
type HelmReleaseSpec struct {
	Chart       HelmChartSpec  `json:"chart" yaml:"chart"`
	ReleaseName string         `json:"releaseName" yaml:"releaseName"`
	Namespace   string         `json:"namespace,omitempty" yaml:"namespace,omitempty"`
	Values      map[string]any `json:"values,omitempty" yaml:"values,omitempty"`
	ValuesFrom  []HelmValueRef `json:"valuesFrom,omitempty" yaml:"valuesFrom,omitempty"`
	Atomic      bool           `json:"atomic,omitempty" yaml:"atomic,omitempty"`
	Wait        bool           `json:"wait,omitempty" yaml:"wait,omitempty"`
	Timeout     string         `json:"timeout,omitempty" yaml:"timeout,omitempty"`
	// CRDs controls chart CRD handling: skip (default), create, createReplace.
	CRDs string `json:"crds,omitempty" yaml:"crds,omitempty"`
	// Hooks allows Helm pre/post hooks. Charts that declare hooks are rejected
	// when false.
	Hooks bool `json:"hooks,omitempty" yaml:"hooks,omitempty"`
	// MaxHistory limits stored Helm revisions.
	MaxHistory int `json:"maxHistory,omitempty" yaml:"maxHistory,omitempty"`
	// Adopt allows taking over an existing Helm release only when release
	// name, namespace, chart, and version match.
	Adopt bool `json:"adopt,omitempty" yaml:"adopt,omitempty"`
}

// HelmReleaseState is the last applied release metadata recorded in outputs.
type HelmReleaseState struct {
	Revision     int       `json:"revision,omitempty"`
	Status       string    `json:"status,omitempty"`
	ManifestHash string    `json:"manifestHash,omitempty"`
	LastDeployed time.Time `json:"lastDeployed,omitempty"`
}

var helmReleaseNamePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)

type helmReleaseDefinition struct{}

func init() {
	Register(helmReleaseDefinition{})
}

func (helmReleaseDefinition) Type() string { return assetdomain.TypeHelmRelease }

func (helmReleaseDefinition) NewSpec() any { return &HelmReleaseSpec{} }

func (helmReleaseDefinition) Validate(spec any, _ ValidationContext) error {
	typed, ok := spec.(*HelmReleaseSpec)
	if !ok {
		return fmt.Errorf("internal helm release spec type mismatch")
	}
	if typed == nil {
		return fmt.Errorf("helm release spec is required")
	}
	if err := validateHelmChart(typed.Chart); err != nil {
		return err
	}
	if err := requireString(typed.ReleaseName, "releaseName"); err != nil {
		return err
	}
	if len(typed.ReleaseName) > 53 || !helmReleaseNamePattern.MatchString(typed.ReleaseName) {
		return fmt.Errorf("property releaseName must be a valid Helm release name (DNS-1123 style, max 53 chars)")
	}
	if ns := strings.TrimSpace(typed.Namespace); ns != "" && !helmReleaseNamePattern.MatchString(ns) {
		return fmt.Errorf("property namespace must be a valid Kubernetes namespace")
	}
	if len(typed.ValuesFrom) > 32 {
		return fmt.Errorf("property valuesFrom supports at most 32 entries")
	}
	for idx, ref := range typed.ValuesFrom {
		if err := validateHelmValueRef(ref); err != nil {
			return fmt.Errorf("property valuesFrom[%d]: %w", idx, err)
		}
	}
	if strings.TrimSpace(typed.Timeout) != "" {
		d, err := time.ParseDuration(strings.TrimSpace(typed.Timeout))
		if err != nil || d <= 0 {
			return fmt.Errorf("property timeout must be a positive Go duration")
		}
	}
	switch strings.ToLower(strings.TrimSpace(typed.CRDs)) {
	case "", "skip", "create", "createreplace":
	default:
		return fmt.Errorf("property crds must be skip, create, or createReplace")
	}
	if typed.MaxHistory < 0 {
		return fmt.Errorf("property maxHistory must not be negative")
	}
	return nil
}

func validateHelmChart(chart HelmChartSpec) error {
	path := strings.TrimSpace(chart.Path)
	oci := strings.TrimSpace(chart.OCI)
	repo := strings.TrimSpace(chart.Repo)
	name := strings.TrimSpace(chart.Name)
	version := strings.TrimSpace(chart.Version)

	switch {
	case path != "":
		if !strings.HasPrefix(path, "/") {
			return fmt.Errorf("property chart.path must be an absolute logical path")
		}
		if oci != "" || repo != "" || name != "" || version != "" {
			return fmt.Errorf("property chart.path cannot be combined with oci or repo/name/version")
		}
	case oci != "":
		if !strings.HasPrefix(oci, "oci://") || len(strings.TrimPrefix(oci, "oci://")) == 0 {
			return fmt.Errorf("property chart.oci must be an oci:// reference")
		}
		if repo != "" || name != "" {
			return fmt.Errorf("property chart.oci cannot be combined with repo or name")
		}
	case repo != "" || name != "":
		if repo == "" || name == "" || version == "" {
			return fmt.Errorf("property chart.repo, chart.name, and chart.version are all required for a repository chart")
		}
	default:
		return fmt.Errorf("property chart must specify exactly one source: path, oci, or repo+name+version")
	}
	return nil
}

func validateHelmValueRef(ref HelmValueRef) error {
	kind := strings.ToLower(strings.TrimSpace(ref.Kind))
	switch kind {
	case "secretref", "configmapref":
		if strings.TrimSpace(ref.Name) == "" {
			return fmt.Errorf("name is required for %s", ref.Kind)
		}
		if ref.Path != "" {
			return fmt.Errorf("path is not valid for %s", ref.Kind)
		}
	case "monofspath":
		if strings.TrimSpace(ref.Path) == "" {
			return fmt.Errorf("path is required for monofsPath")
		}
		if !strings.HasPrefix(strings.TrimSpace(ref.Path), "/") {
			return fmt.Errorf("path must be an absolute logical path")
		}
		if ref.Name != "" || ref.Namespace != "" || ref.Key != "" {
			return fmt.Errorf("name, namespace, and key are not valid for monofsPath")
		}
	default:
		return fmt.Errorf("kind %q must be secretRef, configMapRef, or monofsPath", ref.Kind)
	}
	return nil
}
