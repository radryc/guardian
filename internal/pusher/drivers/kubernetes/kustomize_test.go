package kubernetesdriver

import (
	"context"
	"errors"
	"strings"
	"testing"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	"github.com/radryc/guardian/internal/domain/target"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/pusher/registry"
	"github.com/radryc/guardian/internal/store/memory"
)

type recordingManifestBackend struct {
	*Backend
	namespaces []string
	manifests  [][]byte
}

func (b *recordingManifestBackend) ApplyManifest(_ context.Context, namespace string, manifest []byte) error {
	b.namespaces = append(b.namespaces, namespace)
	b.manifests = append(b.manifests, append([]byte(nil), manifest...))
	return nil
}

func TestKustomizeAppDriver(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	tree := "/partitions/demo/payloads/kustomize"
	base := tree + "/base"
	writeHelmFile(t, ctx, store, base+"/kustomization.yaml", []byte(`apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - deployment.yaml
`))
	writeHelmFile(t, ctx, store, base+"/deployment.yaml", []byte(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: demo
spec:
  replicas: 1
  selector:
    matchLabels:
      app: demo
  template:
    metadata:
      labels:
        app: demo
    spec:
      containers:
        - name: web
          image: nginx:1.0
`))
	writeHelmFile(t, ctx, store, tree+"/overlays/prod/kustomization.yaml", []byte(`apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../../base
namePrefix: prod-
patches:
  - path: replicas.yaml
`))
	writeHelmFile(t, ctx, store, tree+"/overlays/prod/replicas.yaml", []byte(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: demo
spec:
  replicas: 3
`))

	backend := &recordingManifestBackend{Backend: NewBackend()}
	driver := &KustomizeAppDriver{baseDriver: baseDriver{backend: backend}, enabled: true}
	in := registry.AssetInput{
		PartitionName: "demo",
		IntentName:    "stack",
		Target:        target.Placement{Cluster: "main", Namespace: "payments"},
		Store:         store,
		Asset: taskdomain.AbstractAsset{
			Type:       assetdomain.TypeKustomizeApp,
			Name:       "kustomize",
			Properties: map[string]any{"path": base},
		},
	}
	if err := driver.Check(ctx, in); err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	applied, err := driver.Apply(ctx, in)
	if err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if len(backend.manifests) != 1 || !strings.Contains(string(backend.manifests[0]), "name: demo") {
		t.Fatalf("applied manifest = %s", string(backend.manifests[0]))
	}
	if backend.namespaces[0] != "payments" {
		t.Fatalf("namespace = %q, want payments", backend.namespaces[0])
	}
	in.Outputs = map[string]string{"kustomize.manifestHash": applied.Outputs["manifestHash"]}
	drift, err := driver.Diff(ctx, in)
	if err != nil || drift.Status != "InSync" {
		t.Fatalf("Diff() = %+v, %v", drift, err)
	}
	if _, _, err := driver.ObserveState(ctx, in); err != nil {
		t.Fatalf("ObserveState() error = %v", err)
	}

	// Overlay rendering applies prefix and patch.
	overlayInput := in
	overlayInput.Asset = taskdomain.AbstractAsset{
		Type: assetdomain.TypeKustomizeApp,
		Name: "kustomize-overlay",
		Properties: map[string]any{
			"path":     tree,
			"overlays": []any{"overlays/prod"},
		},
	}
	if _, err := driver.Apply(ctx, overlayInput); err != nil {
		t.Fatalf("overlay Apply() error = %v", err)
	}
	overlayManifest := string(backend.manifests[len(backend.manifests)-1])
	if !strings.Contains(overlayManifest, "name: prod-demo") || !strings.Contains(overlayManifest, "replicas: 3") {
		t.Fatalf("overlay manifest = %s", overlayManifest)
	}

	// Admission policy denial fails CHECK before APPLY.
	denied := &KustomizeAppDriver{
		baseDriver: baseDriver{backend: backend},
		enabled:    true,
		admission:  &fakeAdmissionChecker{err: errors.New("policy require-labels denied Deployment demo")},
	}
	if err := denied.Check(ctx, in); err == nil || !strings.Contains(err.Error(), "admission denied") {
		t.Fatalf("Kustomize admission Check error = %v", err)
	}
	beforeApply := len(backend.manifests)
	if _, err := denied.Apply(ctx, in); err == nil || !strings.Contains(err.Error(), "admission denied") {
		t.Fatalf("Kustomize admission Apply error = %v", err)
	}
	if len(backend.manifests) != beforeApply {
		t.Fatal("Kustomize APPLY mutated backend despite admission denial")
	}

	// Disabled driver refuses clearly.
	disabled := &KustomizeAppDriver{baseDriver: baseDriver{backend: backend}, enabled: false}
	if err := disabled.Check(ctx, in); err == nil || !strings.Contains(err.Error(), "KUSTOMIZE_DRIVER=on") {
		t.Fatalf("disabled Check error = %v", err)
	}
	if _, err := disabled.Apply(ctx, in); err == nil || !strings.Contains(err.Error(), "KUSTOMIZE_DRIVER=on") {
		t.Fatalf("disabled Apply error = %v", err)
	}

	if err := RegisterWithOptions(registry.New(), NewBackend(), nil, DriverOptions{KustomizeEnabled: true}); err != nil {
		t.Fatalf("RegisterWithOptions error = %v", err)
	}
	if assetdomain.TypeKustomizeApp != "KustomizeApp" {
		t.Fatalf("type constant = %q", assetdomain.TypeKustomizeApp)
	}
}
