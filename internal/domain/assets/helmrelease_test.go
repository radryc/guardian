package assets

import (
	"strings"
	"testing"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
)

func TestHelmReleaseValidate(t *testing.T) {
	t.Parallel()
	valid := []*HelmReleaseSpec{
		{
			ReleaseName: "checkout",
			Chart:       HelmChartSpec{Path: "/partitions/demo/payloads/charts/checkout-1.0.0.tgz"},
		},
		{
			ReleaseName: "checkout",
			Namespace:   "payments",
			Chart:       HelmChartSpec{OCI: "oci://ghcr.io/acme/charts/checkout", Version: "1.2.3"},
			Values:      map[string]any{"replicaCount": 2},
			ValuesFrom: []HelmValueRef{
				{Kind: "monofsPath", Path: "/partitions/demo/values/checkout.yaml"},
				{Kind: "secretRef", Name: "checkout-secrets", Key: "values.yaml"},
				{Kind: "configMapRef", Name: "checkout-config"},
			},
			Atomic: true, Wait: true, Timeout: "10m", CRDs: "skip", Hooks: true, MaxHistory: 10, Adopt: true,
		},
		{
			ReleaseName: "checkout",
			Chart:       HelmChartSpec{Repo: "https://charts.example.com", Name: "checkout", Version: "1.2.3"},
			CRDs:        "createReplace",
		},
	}
	for _, spec := range valid {
		if err := (helmReleaseDefinition{}).Validate(spec, ValidationContext{}); err != nil {
			t.Fatalf("Validate(%+v): %v", spec, err)
		}
	}

	invalid := []*HelmReleaseSpec{
		nil,
		{ReleaseName: "checkout"},
		{ReleaseName: "checkout", Chart: HelmChartSpec{Path: "relative/path.tgz"}},
		{ReleaseName: "checkout", Chart: HelmChartSpec{Path: "/chart.tgz", OCI: "oci://example/chart"}},
		{ReleaseName: "checkout", Chart: HelmChartSpec{OCI: "http://example/chart"}},
		{ReleaseName: "checkout", Chart: HelmChartSpec{OCI: "oci://example/chart", Repo: "https://charts.example.com"}},
		{ReleaseName: "checkout", Chart: HelmChartSpec{Repo: "https://charts.example.com", Name: "checkout"}},
		{ReleaseName: "", Chart: HelmChartSpec{Path: "/chart.tgz"}},
		{ReleaseName: "Bad_Name", Chart: HelmChartSpec{Path: "/chart.tgz"}},
		{ReleaseName: "checkout", Namespace: "Bad_NS", Chart: HelmChartSpec{Path: "/chart.tgz"}},
		{ReleaseName: "checkout", Chart: HelmChartSpec{Path: "/chart.tgz"}, ValuesFrom: []HelmValueRef{{Kind: "secretRef"}}},
		{ReleaseName: "checkout", Chart: HelmChartSpec{Path: "/chart.tgz"}, ValuesFrom: []HelmValueRef{{Kind: "monofsPath", Path: "relative.yaml"}}},
		{ReleaseName: "checkout", Chart: HelmChartSpec{Path: "/chart.tgz"}, ValuesFrom: []HelmValueRef{{Kind: "unknown"}}},
		{ReleaseName: "checkout", Chart: HelmChartSpec{Path: "/chart.tgz"}, ValuesFrom: []HelmValueRef{{Kind: "secretRef", Name: "s", Path: "/x"}}},
		{ReleaseName: "checkout", Chart: HelmChartSpec{Path: "/chart.tgz"}, Timeout: "not-a-duration"},
		{ReleaseName: "checkout", Chart: HelmChartSpec{Path: "/chart.tgz"}, Timeout: "-1s"},
		{ReleaseName: "checkout", Chart: HelmChartSpec{Path: "/chart.tgz"}, CRDs: "replace"},
		{ReleaseName: "checkout", Chart: HelmChartSpec{Path: "/chart.tgz"}, MaxHistory: -1},
	}
	for _, spec := range invalid {
		if err := (helmReleaseDefinition{}).Validate(spec, ValidationContext{}); err == nil {
			t.Fatalf("Validate accepted invalid spec: %+v", spec)
		}
	}
	if err := (helmReleaseDefinition{}).Validate("wrong", ValidationContext{}); err == nil {
		t.Fatal("Validate accepted wrong spec type")
	}
}

func TestKustomizeAndClusterValidate(t *testing.T) {
	t.Parallel()
	if err := (kustomizeAppDefinition{}).Validate(&KustomizeAppSpec{Path: "/partitions/demo/payloads/kustomize/base", Overlays: []string{"overlays/prod"}, Namespace: "payments"}, ValidationContext{}); err != nil {
		t.Fatalf("valid kustomize: %v", err)
	}
	for _, spec := range []*KustomizeAppSpec{
		nil,
		{},
		{Path: "relative"},
		{Path: "/x", Overlays: []string{"/absolute"}},
		{Path: "/x", Overlays: []string{"../escape"}},
		{Path: "/x", Namespace: "Bad_NS"},
	} {
		if err := (kustomizeAppDefinition{}).Validate(spec, ValidationContext{}); err == nil {
			t.Fatalf("kustomize accepted %+v", spec)
		}
	}
	for _, spec := range []*ClusterSpec{
		nil,
		{Provider: "aws"},
	} {
		if err := (clusterDefinition{}).Validate(spec, ValidationContext{}); err == nil {
			t.Fatalf("cluster accepted %+v", spec)
		}
	}
	if err := (clusterDefinition{}).Validate(&ClusterSpec{Provider: "kubernetes", Name: "k8s-main"}, ValidationContext{}); err != nil {
		t.Fatalf("valid cluster: %v", err)
	}
}

func TestHelmReleaseCatalogAndKnownType(t *testing.T) {
	found := false
	for _, typ := range assetdomain.KnownTypes() {
		if typ == assetdomain.TypeHelmRelease {
			found = true
		}
	}
	if !found {
		t.Fatal("KnownTypes missing HelmRelease")
	}
	tpl, ok := CatalogFor(assetdomain.TypeHelmRelease)
	if !ok {
		t.Fatal("CatalogFor(HelmRelease) missing")
	}
	if tpl.Title == "" || len(tpl.Fields) == 0 {
		t.Fatalf("HelmRelease catalog incomplete: %+v", tpl)
	}
	joined := ""
	for _, field := range tpl.Fields {
		joined += field.Path + ","
	}
	for _, want := range []string{"releaseName", "chart.path", "chart.oci", "valuesFrom", "crds", "hooks", "adopt"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("HelmRelease catalog missing field %q: %s", want, joined)
		}
	}
}
