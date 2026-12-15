package kubernetesdriver

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	"github.com/radryc/guardian/internal/domain/target"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/pusher/registry"
	"github.com/radryc/guardian/internal/pusher/secrets"
	"github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/pkg/guardianapi"
)

type fakeAdmissionChecker struct {
	err       error
	called    bool
	namespace string
	manifest  []byte
}

func (f *fakeAdmissionChecker) CheckAdmission(_ context.Context, namespace string, manifest []byte) error {
	f.called = true
	f.namespace = namespace
	f.manifest = append([]byte(nil), manifest...)
	return f.err
}

type fakeHelmEngine struct {
	checkReq    HelmRenderRequest
	checkRes    HelmRenderResult
	checkErr    error
	applyReq    HelmApplyRequest
	applyRes    HelmReleaseResult
	applyErr    error
	getRes      HelmReleaseResult
	getExists   bool
	getErr      error
	diffRes     HelmDiffResult
	diffErr     error
	rollback    HelmRollbackRequest
	rollbackErr error
	uninstall   HelmUninstallRequest
	secretVals  map[string]any
	secretErr   error
	configVals  map[string]any
	configErr   error
	calls       []string
}

func (f *fakeHelmEngine) Check(_ context.Context, req HelmRenderRequest) (HelmRenderResult, error) {
	f.calls = append(f.calls, "check")
	f.checkReq = req
	return f.checkRes, f.checkErr
}

func (f *fakeHelmEngine) Diff(_ context.Context, req HelmRenderRequest, existing HelmReleaseResult, exists bool) (HelmDiffResult, error) {
	f.calls = append(f.calls, "diff")
	f.checkReq = req
	if f.diffErr != nil {
		return HelmDiffResult{}, f.diffErr
	}
	return f.diffRes, nil
}

func (f *fakeHelmEngine) Apply(_ context.Context, req HelmApplyRequest) (HelmReleaseResult, error) {
	f.calls = append(f.calls, "apply")
	f.applyReq = req
	return f.applyRes, f.applyErr
}

func (f *fakeHelmEngine) Get(_ context.Context, namespace, releaseName string) (HelmReleaseResult, bool, error) {
	f.calls = append(f.calls, "get")
	return f.getRes, f.getExists, f.getErr
}

func (f *fakeHelmEngine) Rollback(_ context.Context, req HelmRollbackRequest) error {
	f.calls = append(f.calls, "rollback")
	f.rollback = req
	return f.rollbackErr
}

func (f *fakeHelmEngine) Uninstall(_ context.Context, req HelmUninstallRequest) error {
	f.calls = append(f.calls, "uninstall")
	f.uninstall = req
	return nil
}

func (f *fakeHelmEngine) ValuesFromSecret(context.Context, string, string, string) (map[string]any, error) {
	f.calls = append(f.calls, "secret")
	return f.secretVals, f.secretErr
}

func (f *fakeHelmEngine) ValuesFromConfigMap(context.Context, string, string, string) (map[string]any, error) {
	f.calls = append(f.calls, "configmap")
	return f.configVals, f.configErr
}

func writeHelmFile(t *testing.T, ctx context.Context, store guardianapi.Store, path string, content []byte) {
	t.Helper()
	if _, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{
		Writes:  []guardianapi.PathWrite{{LogicalPath: path, Content: content}},
		Context: guardianapi.MutationContext{PrincipalID: "test"},
	}); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func helmInput(store guardianapi.Store, name string, props map[string]any) registry.AssetInput {
	return registry.AssetInput{
		PartitionName: "demo",
		IntentName:    "stack",
		Target:        target.Placement{Cluster: "main", Namespace: "payments"},
		Store:         store,
		Asset: taskdomain.AbstractAsset{
			Type:       assetdomain.TypeHelmRelease,
			Name:       name,
			Properties: props,
		},
	}
}

func TestHelmReleaseDriverDisabled(t *testing.T) {
	driver := &HelmReleaseDriver{}
	in := helmInput(memory.New(), "checkout", map[string]any{
		"releaseName": "checkout",
		"chart":       map[string]any{"path": "/charts/checkout.tgz"},
	})
	if err := driver.Check(context.Background(), in); err == nil || !strings.Contains(err.Error(), "HELM_DRIVER=on") {
		t.Fatalf("disabled Check error = %v", err)
	}
	if _, err := driver.Diff(context.Background(), in); err == nil || !strings.Contains(err.Error(), "HELM_DRIVER=on") {
		t.Fatalf("disabled Diff error = %v", err)
	}
	if _, err := driver.Apply(context.Background(), in); err == nil || !strings.Contains(err.Error(), "HELM_DRIVER=on") {
		t.Fatalf("disabled Apply error = %v", err)
	}
	if err := driver.Destroy(context.Background(), in); err == nil || !strings.Contains(err.Error(), "HELM_DRIVER=on") {
		t.Fatalf("disabled Destroy error = %v", err)
	}
	health, readiness, err := driver.ObserveState(context.Background(), in)
	if err != nil || health.Status != taskdomain.HealthUnknown || readiness.Status != taskdomain.ApplyReadinessUnknown {
		t.Fatalf("disabled ObserveState = health=%+v readiness=%+v err=%v", health, readiness, err)
	}
}

func TestHelmReleaseDriverCheckValuesAndRedaction(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	writeHelmFile(t, ctx, store, "/values/checkout.yaml", []byte("replicaCount: 3\nnested:\n  enabled: true\n"))
	writeHelmFile(t, ctx, store, "/charts/checkout-1.0.0.tgz", []byte("chart-bytes"))
	engine := &fakeHelmEngine{
		secretVals: map[string]any{
			"password": "sup3r-secret",
			"nested":   map[string]any{"token": "tok-123"},
		},
		checkErr: errors.New("helm render failed for sup3r-secret and tok-123"),
	}
	driver := &HelmReleaseDriver{engine: engine, enabled: true}
	in := helmInput(store, "checkout", map[string]any{
		"releaseName": "checkout",
		"namespace":   "",
		"chart":       map[string]any{"path": "/charts/checkout-1.0.0.tgz"},
		"valuesFrom": []any{
			map[string]any{"kind": "monofsPath", "path": "/values/checkout.yaml"},
			map[string]any{"kind": "secretRef", "name": "checkout-secrets"},
		},
		"values": map[string]any{
			"replicaCount": 5,
			"image":        map[string]any{"tag": "v2"},
			"apiToken":     "inline-secret-token",
		},
	})
	err := driver.Check(ctx, in)
	if err == nil {
		t.Fatal("Check error = nil")
	}
	message := err.Error()
	if !strings.Contains(message, "[REDACTED]") {
		t.Fatalf("error was not redacted: %s", message)
	}
	for _, secret := range []string{"sup3r-secret", "tok-123", "inline-secret-token"} {
		if strings.Contains(message, secret) {
			t.Fatalf("error leaked secret %q: %s", secret, message)
		}
	}
	if string(engine.checkReq.ChartData) != "chart-bytes" {
		t.Fatalf("chart data = %q", string(engine.checkReq.ChartData))
	}
	if engine.checkReq.Namespace != "payments" {
		t.Fatalf("namespace = %q, want target namespace payments", engine.checkReq.Namespace)
	}
	if engine.checkReq.Values["replicaCount"] != float64(5) {
		t.Fatalf("inline values did not override valuesFrom: %#v", engine.checkReq.Values)
	}
	nested, _ := engine.checkReq.Values["nested"].(map[string]any)
	if nested["enabled"] != true || nested["token"] != "tok-123" {
		t.Fatalf("merged values = %#v", engine.checkReq.Values)
	}
	if engine.checkReq.Values["password"] != "sup3r-secret" {
		t.Fatalf("secret values missing: %#v", engine.checkReq.Values)
	}
}

func TestHelmReleaseDriverApplyDiffDestroyRollback(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	engine := &fakeHelmEngine{
		applyRes: HelmReleaseResult{
			ReleaseName:  "checkout",
			Namespace:    "payments",
			Revision:     7,
			Status:       "deployed",
			ManifestHash: "sha256:abc",
			ChartName:    "checkout",
			ChartVersion: "1.2.3",
			Hooks:        []HelmHook{{Name: "migrate", Event: "pre-install", Kind: "Job"}},
		},
		getRes: HelmReleaseResult{
			ReleaseName:  "checkout",
			Namespace:    "payments",
			Revision:     7,
			Status:       "deployed",
			ManifestHash: "sha256:abc",
			ChartName:    "checkout",
			ChartVersion: "1.2.3",
		},
		getExists: true,
		diffRes: HelmDiffResult{
			Exists:       true,
			Revision:     7,
			Status:       "deployed",
			ManifestHash: "sha256:abc",
			ChartName:    "checkout",
			ChartVersion: "1.2.3",
			InSync:       true,
		},
	}
	driver := &HelmReleaseDriver{engine: engine, enabled: true}
	in := helmInput(store, "checkout", map[string]any{
		"releaseName": "checkout",
		"chart":       map[string]any{"oci": "oci://ghcr.io/acme/charts/checkout", "version": "1.2.3"},
		"atomic":      true,
		"wait":        true,
		"timeout":     "2m",
		"crds":        "create",
		"hooks":       true,
		"maxHistory":  5,
		"adopt":       true,
	})
	applied, err := driver.Apply(ctx, in)
	if err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if applied.Outputs["release"] != "checkout" || applied.Outputs["revision"] != "7" ||
		applied.Outputs["status"] != "deployed" || applied.Outputs["manifestHash"] != "sha256:abc" ||
		applied.Outputs["chart"] != "checkout" || applied.Outputs["chartVersion"] != "1.2.3" {
		t.Fatalf("outputs = %#v", applied.Outputs)
	}
	if len(applied.Logs) == 0 || !strings.Contains(applied.Logs[0].Message, "migrate") {
		t.Fatalf("hook audit log missing: %#v", applied.Logs)
	}
	if engine.applyReq.Timeout != 2*time.Minute || !engine.applyReq.Atomic || !engine.applyReq.Wait ||
		engine.applyReq.CRDs != "create" || !engine.applyReq.Hooks || engine.applyReq.MaxHistory != 5 || !engine.applyReq.Adopt {
		t.Fatalf("apply request = %+v", engine.applyReq)
	}

	in.Outputs = map[string]string{
		"checkout.release":      "checkout",
		"checkout.revision":     "7",
		"checkout.manifestHash": "sha256:abc",
	}
	drift, err := driver.Diff(ctx, in)
	if err != nil {
		t.Fatalf("Diff() error = %v", err)
	}
	if drift.Status != "InSync" {
		t.Fatalf("in-sync drift = %+v", drift)
	}

	engine.diffRes.InSync = false
	engine.diffRes.Changes = []string{"Deployment payments/checkout drifted at spec.replicas"}
	drift, err = driver.Diff(ctx, in)
	if err != nil {
		t.Fatalf("Diff() drift error = %v", err)
	}
	if drift.Status != "Changed" || !strings.Contains(drift.Summary, "spec.replicas") {
		t.Fatalf("drift = %+v", drift)
	}

	if err := driver.Destroy(ctx, in); err != nil {
		t.Fatalf("Destroy() error = %v", err)
	}
	if !engine.uninstall.KeepHistory || engine.uninstall.ReleaseName != "checkout" ||
		engine.uninstall.Namespace != "payments" || !engine.uninstall.Hooks || !engine.uninstall.Wait {
		t.Fatalf("uninstall request = %+v", engine.uninstall)
	}
	if err := driver.Rollback(ctx, in, 3); err != nil {
		t.Fatalf("Rollback() error = %v", err)
	}
	if engine.rollback.Revision != 3 || engine.rollback.ReleaseName != "checkout" {
		t.Fatalf("rollback request = %+v", engine.rollback)
	}

	health, readiness, err := driver.ObserveState(ctx, in)
	if err != nil || health.Status != taskdomain.HealthHealthy || readiness.Status != taskdomain.ApplyReadinessReady {
		t.Fatalf("ObserveState deployed = health=%+v readiness=%+v err=%v", health, readiness, err)
	}
	engine.getRes.Status = "failed"
	health, readiness, err = driver.ObserveState(ctx, in)
	if err != nil || health.Status != taskdomain.HealthUnhealthy || readiness.Status != taskdomain.ApplyReadinessBlocked {
		t.Fatalf("ObserveState failed = health=%+v readiness=%+v err=%v", health, readiness, err)
	}
	engine.getExists = false
	health, readiness, err = driver.ObserveState(ctx, in)
	if err != nil || health.Status != taskdomain.HealthUnhealthy || readiness.Status != taskdomain.ApplyReadinessBlocked {
		t.Fatalf("ObserveState missing = health=%+v readiness=%+v err=%v", health, readiness, err)
	}
}

func TestHelmReleaseAdmissionDenialBlocksCheckAndApply(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	writeHelmFile(t, ctx, store, "/charts/checkout.tgz", []byte("chart"))
	engine := &fakeHelmEngine{
		checkRes: HelmRenderResult{
			Manifest: "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: checkout-cm\ndata:\n  key: value\n",
		},
		applyRes: HelmReleaseResult{ReleaseName: "checkout", Revision: 1, Status: "deployed"},
	}
	checker := &fakeAdmissionChecker{err: errors.New("policy require-labels denied ConfigMap checkout-cm")}
	driver := &HelmReleaseDriver{engine: engine, enabled: true, admission: checker}
	in := helmInput(store, "checkout", map[string]any{
		"releaseName": "checkout",
		"chart":       map[string]any{"path": "/charts/checkout.tgz"},
	})
	if err := driver.Check(ctx, in); err == nil || !strings.Contains(err.Error(), "admission denied") {
		t.Fatalf("Check admission error = %v", err)
	}
	if !checker.called || checker.namespace != "payments" || !strings.Contains(string(checker.manifest), "checkout-cm") {
		t.Fatalf("admission checker call = %+v", checker)
	}
	if _, err := driver.Apply(ctx, in); err == nil || !strings.Contains(err.Error(), "admission denied") {
		t.Fatalf("Apply admission error = %v", err)
	}
	for _, call := range engine.calls {
		if call == "apply" {
			t.Fatalf("engine.Apply was called despite admission denial: %v", engine.calls)
		}
	}
}

func TestHelmReleaseDriverRegistrationAndOptions(t *testing.T) {
	reg := registry.New()
	engine := &fakeHelmEngine{}
	if err := RegisterWithOptions(reg, NewBackend(), secrets.NoopResolver{}, DriverOptions{
		Helm:        engine,
		HelmEnabled: true,
	}); err != nil {
		t.Fatalf("RegisterWithOptions error = %v", err)
	}
	driver, ok := reg.Get(assetdomain.TypeHelmRelease)
	if !ok {
		t.Fatal("HelmRelease driver not registered")
	}
	if driver.Type() != assetdomain.TypeHelmRelease {
		t.Fatalf("driver type = %q", driver.Type())
	}
	if _, ok := reg.Get(assetdomain.TypeK8sResource); !ok {
		t.Fatal("K8sResource driver missing")
	}

	t.Setenv("HELM_DRIVER", "on")
	opts := OptionsFromEnv()
	if !opts.HelmEnabled {
		t.Fatal("OptionsFromEnv HelmEnabled = false")
	}
	t.Setenv("HELM_DRIVER", "off")
	if OptionsFromEnv().HelmEnabled {
		t.Fatal("OptionsFromEnv HelmEnabled = true for off")
	}
}

func TestHelmReleaseAdoptPreview(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	in := helmInput(store, "checkout", map[string]any{
		"releaseName": "checkout",
		"chart":       map[string]any{"oci": "oci://ghcr.io/acme/charts/checkout", "version": "1.2.3"},
		"adopt":       true,
	})
	engine := &fakeHelmEngine{
		checkRes:  HelmRenderResult{ChartName: "checkout", ChartVersion: "1.2.3", ManifestHash: "sha256:new"},
		getExists: true,
		getRes: HelmReleaseResult{
			ReleaseName: "checkout", Revision: 4, Status: "deployed",
			ChartName: "checkout", ChartVersion: "1.1.0", ManifestHash: "sha256:old",
		},
		diffRes: HelmDiffResult{
			Exists: true, Revision: 4, Status: "deployed",
			ChartName: "checkout", ChartVersion: "1.1.0",
			Changes: []string{"chart changed from checkout@1.1.0 to checkout@1.2.3"},
		},
	}
	driver := &HelmReleaseDriver{engine: engine, enabled: true}
	preview, err := driver.AdoptPreview(ctx, in)
	if err != nil {
		t.Fatalf("AdoptPreview() error = %v", err)
	}
	if preview.Eligible || preview.ChartMatches || !preview.Exists {
		t.Fatalf("mismatch preview = %+v", preview)
	}
	if len(preview.Changes) == 0 || !strings.Contains(strings.Join(preview.Changes, ";"), "adoption refused") {
		t.Fatalf("mismatch changes = %v", preview.Changes)
	}

	engine.getRes.ChartVersion = "1.2.3"
	engine.diffRes.ChartVersion = "1.2.3"
	engine.diffRes.InSync = true
	engine.diffRes.Changes = nil
	preview, err = driver.AdoptPreview(ctx, in)
	if err != nil {
		t.Fatalf("AdoptPreview() matching error = %v", err)
	}
	if !preview.Eligible || !preview.ChartMatches || !preview.InSync {
		t.Fatalf("matching preview = %+v", preview)
	}
	if preview.DesiredChart != "checkout" || preview.DesiredChartVersion != "1.2.3" {
		t.Fatalf("desired chart = %+v", preview)
	}
}

func TestHelmReleaseDecode(t *testing.T) {
	in := helmInput(memory.New(), "checkout", map[string]any{
		"releaseName": "checkout",
		"chart":       map[string]any{"path": "/charts/checkout.tgz"},
	})
	spec, err := decodeHelmRelease(in)
	if err != nil {
		t.Fatal(err)
	}
	if spec.ReleaseName != "checkout" || spec.Chart.Path != "/charts/checkout.tgz" {
		t.Fatalf("spec = %+v", spec)
	}
}
