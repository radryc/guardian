package kubernetesdriver

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"helm.sh/helm/v3/pkg/chart"
	"helm.sh/helm/v3/pkg/chartutil"
	apiextclient "k8s.io/apiextensions-apiserver/pkg/client/clientset/clientset"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	"github.com/radryc/guardian/internal/domain/target"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/pusher/registry"
	"github.com/radryc/guardian/internal/store/memory"
)

func requireKindE2E(t *testing.T) {
	t.Helper()
	if strings.TrimSpace(os.Getenv("HELM_KIND_E2E")) != "1" {
		t.Skip("set HELM_KIND_E2E=1 with a running kind cluster to run Helm kind E2E")
	}
}

func e2eHelmChartArchive(t *testing.T, version string, withCRD bool) []byte {
	t.Helper()
	files := []*chart.File{
		{
			Name: "templates/configmap.yaml",
			Data: []byte(`apiVersion: v1
kind: ConfigMap
metadata:
  name: {{ .Release.Name }}-cm
data:
  replicaCount: "{{ .Values.replicaCount }}"
`),
		},
		{
			Name: "templates/pvc.yaml",
			Data: []byte(`apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: {{ .Release.Name }}-data
  annotations:
    "helm.sh/resource-policy": keep
spec:
  accessModes: [ReadWriteOnce]
  resources:
    requests:
      storage: 1Mi
`),
		},
	}
	if withCRD {
		files = append(files, &chart.File{
			Name: "crds/widget.yaml",
			Data: []byte(`apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: widgets.example.com
spec:
  group: example.com
  names:
    kind: Widget
    plural: widgets
    singular: widget
  scope: Namespaced
  versions:
    - name: v1
      served: true
      storage: true
      schema:
        openAPIV3Schema:
          type: object
          properties:
            spec:
              type: object
              properties:
                size:
                  type: string
`),
		})
		files = append(files, &chart.File{
			Name: "templates/widget.yaml",
			Data: []byte(`apiVersion: example.com/v1
kind: Widget
metadata:
  name: {{ .Release.Name }}-widget
spec:
  size: small
`),
		})
	}
	chrt := &chart.Chart{
		Metadata:  &chart.Metadata{APIVersion: "v2", Name: "demo", Version: version},
		Templates: files[:len(files)],
		Files:     nil,
	}
	if withCRD {
		// Move the CRD file out of Templates into Files so Helm
		// chart.CRDObjects() sees it.
		var templates []*chart.File
		for _, file := range chrt.Templates {
			if strings.HasPrefix(file.Name, "crds/") {
				chrt.Files = append(chrt.Files, file)
			} else {
				templates = append(templates, file)
			}
		}
		chrt.Templates = templates
	}
	dir := t.TempDir()
	path, err := chartutil.Save(chrt, dir)
	if err != nil {
		t.Fatalf("save e2e chart: %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read e2e chart: %v", err)
	}
	return content
}

func kindE2EDriver(t *testing.T) (*HelmReleaseDriver, *ClientBackend, *kubernetes.Clientset, context.Context) {
	t.Helper()
	requireKindE2E(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	backend, err := NewClientBackend("", "")
	if err != nil {
		t.Fatalf("NewClientBackend: %v", err)
	}
	engine, err := backend.HelmEngine()
	if err != nil {
		t.Fatalf("HelmEngine: %v", err)
	}
	client, err := kubernetes.NewForConfig(backend.restConfig)
	if err != nil {
		t.Fatalf("kubernetes client: %v", err)
	}
	return NewHelmReleaseDriver(engine, true).WithAdmissionChecker(backend), backend, client, ctx
}

func kindE2EInput(store *memory.Store, namespace, releaseName, chartPath string, values map[string]any, crds string, adopt bool) registry.AssetInput {
	return registry.AssetInput{
		PartitionName: "p119",
		IntentName:    "helm",
		Target:        target.Placement{Cluster: "kind-strata-p119", Namespace: namespace},
		Store:         store,
		Asset: taskdomain.AbstractAsset{
			Type: assetdomain.TypeHelmRelease,
			Name: releaseName,
			Properties: map[string]any{
				"releaseName": releaseName,
				"namespace":   namespace,
				"chart":       map[string]any{"path": chartPath},
				"values":      values,
				"atomic":      false,
				"wait":        false,
				"timeout":     "2m",
				"crds":        crds,
				"hooks":       false,
				"adopt":       adopt,
			},
		},
	}
}

func outputsWithPrefix(values map[string]string, assetName string) map[string]string {
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[assetName+"."+key] = value
	}
	return out
}

func deleteKindNamespace(t *testing.T, client *kubernetes.Clientset, namespace string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = client.CoreV1().Namespaces().Delete(ctx, namespace, metav1.DeleteOptions{})
}

func TestHelmKindE2ELifecycle(t *testing.T) {
	driver, _, client, ctx := kindE2EDriver(t)
	_ = driver
	ns := fmt.Sprintf("p119-life-%d", time.Now().UnixNano())
	defer deleteKindNamespace(t, client, ns)
	store := memory.New()
	writeHelmFile(t, ctx, store, "/charts/demo-1.0.0.tgz", e2eHelmChartArchive(t, "1.0.0", false))
	in := kindE2EInput(store, ns, "checkout", "/charts/demo-1.0.0.tgz", map[string]any{"replicaCount": 1}, "skip", false)

	if err := driver.Check(ctx, in); err != nil {
		t.Fatalf("Check: %v", err)
	}
	first, err := driver.Apply(ctx, in)
	if err != nil {
		t.Fatalf("first Apply: %v", err)
	}
	if first.Outputs["release"] != "checkout" || first.Outputs["revision"] != "1" || first.Outputs["status"] != "deployed" {
		t.Fatalf("first outputs = %#v", first.Outputs)
	}
	cm, err := client.CoreV1().ConfigMaps(ns).Get(ctx, "checkout-cm", metav1.GetOptions{})
	if err != nil || cm.Data["replicaCount"] != "1" {
		t.Fatalf("configmap after install = %+v, %v", cm, err)
	}
	if _, err := client.CoreV1().PersistentVolumeClaims(ns).Get(ctx, "checkout-data", metav1.GetOptions{}); err != nil {
		t.Fatalf("pvc after install: %v", err)
	}
	in.Outputs = outputsWithPrefix(first.Outputs, "checkout")
	if drift, err := driver.Diff(ctx, in); err != nil || drift.Status != "InSync" {
		t.Fatalf("Diff after install = %+v, %v", drift, err)
	}

	// Upgrade values and verify revision increment + live update.
	in.Asset.Properties["values"] = map[string]any{"replicaCount": 2}
	second, err := driver.Apply(ctx, in)
	if err != nil {
		t.Fatalf("upgrade Apply: %v", err)
	}
	if second.Outputs["revision"] != "2" {
		t.Fatalf("upgrade outputs = %#v", second.Outputs)
	}
	cm, err = client.CoreV1().ConfigMaps(ns).Get(ctx, "checkout-cm", metav1.GetOptions{})
	if err != nil || cm.Data["replicaCount"] != "2" {
		t.Fatalf("configmap after upgrade = %+v, %v", cm, err)
	}
	in.Outputs = outputsWithPrefix(second.Outputs, "checkout")

	// Out-of-band drift is detected per object.
	cm.Data["replicaCount"] = "9"
	if _, err := client.CoreV1().ConfigMaps(ns).Update(ctx, cm, metav1.UpdateOptions{}); err != nil {
		t.Fatalf("out-of-band configmap update: %v", err)
	}
	drift, err := driver.Diff(ctx, in)
	if err != nil {
		t.Fatalf("drift Diff: %v", err)
	}
	if drift.Status != "Changed" || !strings.Contains(drift.Summary, "ConfigMap") || !strings.Contains(drift.Summary, "replicaCount") {
		t.Fatalf("drift report = %+v", drift)
	}
	third, err := driver.Apply(ctx, in)
	if err != nil {
		t.Fatalf("drift reconcile Apply: %v", err)
	}
	if third.Outputs["revision"] != "3" {
		t.Fatalf("reconcile outputs = %#v", third.Outputs)
	}
	cm, err = client.CoreV1().ConfigMaps(ns).Get(ctx, "checkout-cm", metav1.GetOptions{})
	if err != nil || cm.Data["replicaCount"] != "2" {
		t.Fatalf("configmap after drift reconcile = %+v, %v", cm, err)
	}
	in.Outputs = outputsWithPrefix(third.Outputs, "checkout")

	// Rollback to revision 1 restores the original manifest as a new revision.
	if err := driver.Rollback(ctx, in, 1); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	releaseInfo, found, err := driver.engine.Get(ctx, ns, "checkout")
	if err != nil || !found {
		t.Fatalf("Get after rollback = %+v found=%t err=%v", releaseInfo, found, err)
	}
	if releaseInfo.Revision <= 3 || releaseInfo.Status != "deployed" {
		t.Fatalf("rollback release info = %+v", releaseInfo)
	}
	cm, err = client.CoreV1().ConfigMaps(ns).Get(ctx, "checkout-cm", metav1.GetOptions{})
	if err != nil || cm.Data["replicaCount"] != "1" {
		t.Fatalf("configmap after rollback = %+v, %v", cm, err)
	}

	// Uninstall removes ConfigMap but keeps the annotated PVC.
	if err := driver.Destroy(ctx, in); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if _, err := client.CoreV1().ConfigMaps(ns).Get(ctx, "checkout-cm", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("configmap after destroy err = %v, want NotFound", err)
	}
	if _, err := client.CoreV1().PersistentVolumeClaims(ns).Get(ctx, "checkout-data", metav1.GetOptions{}); err != nil {
		t.Fatalf("kept PVC after destroy: %v", err)
	}
}

func TestHelmKindE2EAdoptionAndCRD(t *testing.T) {
	driver, backend, client, ctx := kindE2EDriver(t)
	ns := fmt.Sprintf("p119-adopt-%d", time.Now().UnixNano())
	defer deleteKindNamespace(t, client, ns)
	store := memory.New()
	writeHelmFile(t, ctx, store, "/charts/demo-1.0.0.tgz", e2eHelmChartArchive(t, "1.0.0", false))
	writeHelmFile(t, ctx, store, "/charts/demo-2.0.0.tgz", e2eHelmChartArchive(t, "2.0.0", false))
	in := kindE2EInput(store, ns, "adopt-api", "/charts/demo-1.0.0.tgz", map[string]any{"replicaCount": 1}, "skip", false)
	first, err := driver.Apply(ctx, in)
	if err != nil {
		t.Fatalf("install base: %v", err)
	}
	_ = first

	// Mismatched chart adoption is refused in preview and apply.
	mismatch := kindE2EInput(store, ns, "adopt-api", "/charts/demo-2.0.0.tgz", map[string]any{"replicaCount": 1}, "skip", true)
	preview, err := driver.AdoptPreview(ctx, mismatch)
	if err != nil {
		t.Fatalf("AdoptPreview mismatch: %v", err)
	}
	if preview.Eligible || preview.ChartMatches || len(preview.Changes) == 0 || !strings.Contains(strings.Join(preview.Changes, ";"), "adoption refused") {
		t.Fatalf("mismatch preview = %+v", preview)
	}
	mismatch.Outputs = nil
	if _, err := driver.Apply(ctx, mismatch); err == nil || !strings.Contains(err.Error(), "adoption refused") {
		t.Fatalf("mismatch Apply error = %v", err)
	}

	// Matching chart adoption previews eligible and upgrades.
	matching := kindE2EInput(store, ns, "adopt-api", "/charts/demo-1.0.0.tgz", map[string]any{"replicaCount": 1}, "skip", true)
	preview, err = driver.AdoptPreview(ctx, matching)
	if err != nil {
		t.Fatalf("AdoptPreview matching: %v", err)
	}
	if !preview.Eligible || !preview.ChartMatches {
		t.Fatalf("matching preview = %+v", preview)
	}
	adopted, err := driver.Apply(ctx, matching)
	if err != nil {
		t.Fatalf("adopt Apply: %v", err)
	}
	if adopted.Outputs["revision"] != "2" {
		t.Fatalf("adopt outputs = %#v", adopted.Outputs)
	}

	// CRD policy skip fails CHECK when chart CRDs are absent.
	writeHelmFile(t, ctx, store, "/charts/crd-1.0.0.tgz", e2eHelmChartArchive(t, "1.0.0", true))
	crdInput := kindE2EInput(store, ns, "widgets", "/charts/crd-1.0.0.tgz", map[string]any{"replicaCount": 1}, "skip", false)
	if err := driver.Check(ctx, crdInput); err == nil || !strings.Contains(err.Error(), "crds=skip") {
		t.Fatalf("CRD skip Check error = %v", err)
	}
	crdInput.Asset.Properties["crds"] = "create"
	applied, err := driver.Apply(ctx, crdInput)
	if err != nil {
		t.Fatalf("CRD create Apply: %v", err)
	}
	if applied.Outputs["revision"] != "1" {
		t.Fatalf("CRD apply outputs = %#v", applied.Outputs)
	}
	extClient, err := apiextclient.NewForConfig(backend.restConfig)
	if err != nil {
		t.Fatalf("apiextensions client: %v", err)
	}
	if _, err := extClient.ApiextensionsV1().CustomResourceDefinitions().Get(ctx, "widgets.example.com", metav1.GetOptions{}); err != nil {
		t.Fatalf("CRD after apply: %v", err)
	}
	if _, err := client.CoreV1().ConfigMaps(ns).Get(ctx, "widgets-cm", metav1.GetOptions{}); err != nil {
		t.Fatalf("configmap after CRD apply: %v", err)
	}
	// Verify the custom resource was created after CRD Established.
	dyn, err := NewDynamicClient("", "")
	if err != nil {
		t.Fatalf("dynamic client: %v", err)
	}
	widgetGVR := schema.GroupVersionResource{Group: "example.com", Version: "v1", Resource: "widgets"}
	if _, err := dyn.Resource(widgetGVR).Namespace(ns).Get(ctx, "widgets-widget", metav1.GetOptions{}); err != nil {
		t.Fatalf("custom resource after CRD apply: %v", err)
	}
	if err := driver.Destroy(ctx, crdInput); err != nil {
		t.Fatalf("destroy CRD release: %v", err)
	}
	if err := driver.Destroy(ctx, matching); err != nil {
		t.Fatalf("destroy adopted release: %v", err)
	}
}
