package kubernetesdriver

import (
	"context"
	"strings"
	"testing"

	targetdomain "github.com/radryc/guardian/internal/domain/target"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/pusher/registry"
	"github.com/radryc/guardian/internal/store/memory"
)

func TestKubernetesComputeWorkloadHardeningRejectsUnsafeByDefault(t *testing.T) {
	t.Setenv("GUARDIAN_ALLOW_UNSAFE_WORKLOADS", "")
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	payloadPath := "/partitions/demo/payloads/stack/app/payload.k8s.yaml"
	writeFile(t, ctx, store, payloadPath, []byte(`
image: nginx:1
privileged: true
capabilities:
  - SYS_ADMIN
`))
	in := registry.AssetInput{
		PartitionName: "demo",
		IntentName:    "stack",
		Target:        targetdomain.Placement{Cluster: "main", Namespace: "platform"},
		Store:         store,
		Asset: taskdomain.AbstractAsset{
			Type:       "Compute",
			Name:       "app",
			Payload:    map[string]string{"k8s": payloadPath},
			Properties: map[string]any{"image": "nginx:1"},
		},
	}
	driver := &ComputeDriver{baseDriver{backend: backend}}
	if err := driver.Check(ctx, in); err == nil || !strings.Contains(err.Error(), "privileged") {
		t.Fatalf("Check() error = %v, want privileged rejection", err)
	}
	if _, err := driver.Apply(ctx, in); err == nil || !strings.Contains(err.Error(), "privileged") {
		t.Fatalf("Apply() error = %v, want privileged rejection", err)
	}
	if _, ok, err := backend.GetDeployment(ctx, "platform", "k8s-compute-main-platform-demo-stack-app"); err != nil {
		t.Fatalf("get deployment: %v", err)
	} else if ok {
		t.Fatal("unsafe deployment must not be created")
	}

	t.Setenv("GUARDIAN_ALLOW_UNSAFE_WORKLOADS", "true")
	if err := driver.Check(ctx, in); err != nil {
		t.Fatalf("Check() with opt-in error = %v", err)
	}
	if _, err := driver.Apply(ctx, in); err != nil {
		t.Fatalf("Apply() with opt-in error = %v", err)
	}
}

func TestKubernetesResourceWorkloadHardeningRejectsUnsafeManifest(t *testing.T) {
	t.Setenv("GUARDIAN_ALLOW_UNSAFE_WORKLOADS", "")
	ctx := context.Background()
	store := memory.New()
	payloadPath := "/partitions/demo/payloads/stack/raw.yaml"
	writeFile(t, ctx, store, payloadPath, []byte(`
apiVersion: apps/v1
kind: Deployment
metadata:
  name: bad
spec:
  template:
    spec:
      hostNetwork: true
      containers:
        - name: app
          image: nginx
          securityContext:
            privileged: true
          capabilities: {}
      volumes:
        - name: host
          hostPath:
            path: /etc
`))
	in := registry.AssetInput{
		PartitionName: "demo",
		IntentName:    "stack",
		Target:        targetdomain.Placement{Cluster: "main", Namespace: "platform"},
		Store:         store,
		Asset: taskdomain.AbstractAsset{
			Type:       "K8sResource",
			Name:       "raw",
			Payload:    map[string]string{"k8s": payloadPath},
			Properties: map[string]any{"namespace": "platform"},
		},
	}
	backend := &recordingManifestBackend{Backend: NewBackend()}
	driver := &K8sResourceDriver{baseDriver{backend: backend}}
	if err := driver.Check(ctx, in); err == nil || !strings.Contains(err.Error(), "hostNetwork") {
		t.Fatalf("Check() error = %v, want hostNetwork rejection", err)
	}
	if _, err := driver.Apply(ctx, in); err == nil || !strings.Contains(err.Error(), "hostNetwork") {
		t.Fatalf("Apply() error = %v, want hostNetwork rejection", err)
	}
	if len(backend.manifests) != 0 {
		t.Fatal("unsafe manifest must not be applied")
	}

	t.Setenv("GUARDIAN_ALLOW_UNSAFE_WORKLOADS", "true")
	if err := driver.Check(ctx, in); err != nil {
		t.Fatalf("Check() with opt-in error = %v", err)
	}
	if _, err := driver.Apply(ctx, in); err != nil {
		t.Fatalf("Apply() with opt-in error = %v", err)
	}
	if len(backend.manifests) != 1 {
		t.Fatalf("manifests applied = %d, want 1", len(backend.manifests))
	}
}
