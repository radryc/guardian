package kubernetesdriver

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/radryc/guardian/internal/domain/assets"
	"helm.sh/helm/v3/pkg/chart"
	"helm.sh/helm/v3/pkg/chartutil"
)

func testHelmChartArchive(t *testing.T) []byte {
	t.Helper()
	chrt := &chart.Chart{
		Metadata: &chart.Metadata{APIVersion: "v2", Name: "demo", Version: "1.0.0"},
		Templates: []*chart.File{
			{
				Name: "templates/configmap.yaml",
				Data: []byte(`apiVersion: v1
kind: ConfigMap
metadata:
  name: {{ .Release.Name }}-cm
data:
  replicas: "{{ .Values.replicaCount }}"
`),
			},
			{
				Name: "templates/hook.yaml",
				Data: []byte(`apiVersion: batch/v1
kind: Job
metadata:
  name: {{ .Release.Name }}-migrate
  annotations:
    "helm.sh/hook": pre-install
spec:
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: migrate
          image: busybox
          command: ["true"]
`),
			},
		},
	}
	dir := t.TempDir()
	path, err := chartutil.Save(chrt, dir)
	if err != nil {
		t.Fatalf("save chart: %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read chart archive: %v", err)
	}
	return content
}

func TestSDKHelmEngineRenderChartFromPayload(t *testing.T) {
	engine := &SDKHelmEngine{capabilitiesOverride: chartutil.DefaultCapabilities.Copy()}
	data := testHelmChartArchive(t)
	req := HelmRenderRequest{
		Chart:       assets.HelmChartSpec{Path: "/charts/demo.tgz"},
		ChartData:   data,
		ReleaseName: "checkout",
		Namespace:   "payments",
		Values:      map[string]any{"replicaCount": 3},
		Hooks:       true,
		CRDs:        "skip",
	}
	rendered, chrt, err := engine.renderChart(context.Background(), req)
	if err != nil {
		t.Fatalf("renderChart error = %v", err)
	}
	if chrt.Name() != "demo" || rendered.ChartName != "demo" || rendered.ChartVersion != "1.0.0" {
		t.Fatalf("chart metadata = %q %+v", chrt.Name(), rendered)
	}
	if !strings.Contains(rendered.Manifest, "name: checkout-cm") || !strings.Contains(rendered.Manifest, `replicas: "3"`) {
		t.Fatalf("manifest = %s", rendered.Manifest)
	}
	if strings.Contains(rendered.Manifest, "checkout-migrate") {
		t.Fatalf("hook rendered into normal manifest: %s", rendered.Manifest)
	}
	if len(rendered.Hooks) != 1 || rendered.Hooks[0].Name != "checkout-migrate" || rendered.Hooks[0].Kind != "Job" {
		t.Fatalf("hooks = %+v", rendered.Hooks)
	}
	if !strings.HasPrefix(rendered.ManifestHash, "sha256:") {
		t.Fatalf("manifest hash = %q", rendered.ManifestHash)
	}
	if rendered.ObjectCount != 1 {
		t.Fatalf("object count = %d", rendered.ObjectCount)
	}
	if err := engine.validateHookPolicy(rendered, req); err != nil {
		t.Fatalf("validateHookPolicy(hooks=true) = %v", err)
	}
	req.Hooks = false
	if err := engine.validateHookPolicy(rendered, req); err == nil || !strings.Contains(err.Error(), "hooks=false") {
		t.Fatalf("validateHookPolicy(hooks=false) = %v", err)
	}
}

func TestHelmHelpers(t *testing.T) {
	content, err := selectHelmValueKey(map[string][]byte{
		"values.yaml": []byte("a: 1"),
		"other":       []byte("b: 2"),
	}, "", "secret ns/name")
	if err != nil || string(content) != "a: 1" {
		t.Fatalf("select default values.yaml = %q, %v", string(content), err)
	}
	content, err = selectHelmValueKey(map[string][]byte{"only": []byte("c: 3")}, "", "cm")
	if err != nil || string(content) != "c: 3" {
		t.Fatalf("select single key = %q, %v", string(content), err)
	}
	if _, err := selectHelmValueKey(map[string][]byte{"a": []byte("1"), "b": []byte("2")}, "", "cm"); err == nil {
		t.Fatal("select multiple keys without key error = nil")
	}
	if _, err := selectHelmValueKey(map[string][]byte{"a": []byte("1")}, "missing", "cm"); err == nil {
		t.Fatal("select missing key error = nil")
	}

	values, err := parseHelmValuesMap([]byte("replicaCount: 2\n"), "values")
	if err != nil || values["replicaCount"] != 2 {
		t.Fatalf("parseHelmValuesMap = %#v, %v", values, err)
	}
	if _, err := parseHelmValuesMap([]byte("- not\n- a\n- map\n"), "values"); err == nil {
		t.Fatal("parseHelmValuesMap accepted a list")
	}

	merged := mergeHelmValues(
		map[string]any{"a": map[string]any{"x": 1}, "b": 1},
		map[string]any{"a": map[string]any{"y": 2}, "c": 3},
	)
	aMap, _ := merged["a"].(map[string]any)
	if aMap["x"] != 1 || aMap["y"] != 2 || merged["b"] != 1 || merged["c"] != 3 {
		t.Fatalf("merged = %#v", merged)
	}

	objects, err := parseManifestObjects(`---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
  namespace: payments
spec:
  replicas: 2
---
apiVersion: v1
kind: List
items:
  - apiVersion: v1
    kind: Service
    metadata:
      name: web
      namespace: payments
`)
	if err != nil {
		t.Fatalf("parseManifestObjects error = %v", err)
	}
	if len(objects) != 2 || objects[0].GetKind() != "Deployment" || objects[1].GetKind() != "Service" {
		t.Fatalf("objects = %+v", objects)
	}

	desired := map[string]any{
		"spec": map[string]any{"replicas": float64(2), "template": map[string]any{"spec": map[string]any{"containers": []any{
			map[string]any{"name": "web", "image": "demo:v1"},
		}}}},
	}
	live := map[string]any{
		"metadata": map[string]any{"name": "web", "uid": "server-added"},
		"spec": map[string]any{"replicas": float64(2), "template": map[string]any{"spec": map[string]any{"containers": []any{
			map[string]any{"name": "web", "image": "demo:v1", "imagePullPolicy": "IfNotPresent"},
		}}}},
		"status": map[string]any{"readyReplicas": float64(2)},
	}
	if ok, path := desiredSubset(desired, live, ""); !ok {
		t.Fatalf("desiredSubset(matching with defaults) = false at %s", path)
	}
	live["spec"].(map[string]any)["replicas"] = float64(5)
	if ok, path := desiredSubset(desired, live, ""); ok || !strings.Contains(path, "replicas") {
		t.Fatalf("desiredSubset(changed) = %v at %q", ok, path)
	}

	redactor := newHelmRedactor()
	redactor.add(map[string]any{"password": "s3cr3t", "nested": map[string]any{"token": "tok-1"}})
	sanitized := redactor.redact("failed password s3cr3t with tok-1")
	if strings.Contains(sanitized, "s3cr3t") || strings.Contains(sanitized, "tok-1") {
		t.Fatalf("redactor leaked value: %s", sanitized)
	}
}
