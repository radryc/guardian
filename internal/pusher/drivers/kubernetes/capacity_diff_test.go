package kubernetesdriver

import (
	"context"
	"testing"

	targetdomain "github.com/radryc/guardian/internal/domain/target"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/pusher/registry"
)

func atlasComputeInput(replicas int, labels map[string]string) registry.AssetInput {
	return registry.AssetInput{
		PartitionName:   "commerce",
		IntentName:      "checkout",
		PusherName:      "k8s-aws-eu",
		CapacityPoolSet: "prod-eu",
		CapacityPool:    "aws-eu",
		ReleaseHash:     "sha256:release",
		Labels:          labels,
		Target:          targetdomain.Placement{Cluster: "prod-aws-eu-1", Namespace: "commerce"},
		Asset: taskdomain.AbstractAsset{
			Type: "Compute",
			Name: "web",
			Properties: map[string]any{
				"image":    "checkout:v2",
				"replicas": replicas,
				"ports": []any{
					map[string]any{"containerPort": 8080, "servicePort": 80},
				},
			},
		},
	}
}

func TestAtlasManagedComputeDiffIgnoresReplicas(t *testing.T) {
	ctx := context.Background()
	backend := NewBackend()
	driver := &ComputeDriver{baseDriver: baseDriver{backend: backend}}
	labels := map[string]string{
		"atlas.strata.io/managed":            "true",
		"atlas.strata.io/pool":               "aws-eu",
		"atlas.strata.io/pool-set":           "prod-eu",
		"guardian.strata.io/release-hash":    "sha256:release",
		"atlas.strata.io/bootstrap-replicas": "3",
	}
	in := atlasComputeInput(3, labels)
	spec, err := decodeCompute(in)
	if err != nil {
		t.Fatal(err)
	}
	depName := computeDeploymentName(in, spec)
	if _, err := driver.Apply(ctx, in); err != nil {
		t.Fatalf("initial apply: %v", err)
	}
	dep, ok, err := backend.GetDeployment(ctx, "commerce", depName)
	if err != nil || !ok {
		t.Fatalf("get deployment: ok=%v err=%v", ok, err)
	}
	if dep.Replicas != 3 {
		t.Fatalf("bootstrap replicas = %d, want 3", dep.Replicas)
	}
	if dep.Labels["atlas.strata.io/managed"] != "true" || dep.Labels["atlas.strata.io/pool"] != "aws-eu" {
		t.Fatalf("atlas labels missing from deployment: %+v", dep.Labels)
	}

	// Atlas scales the live Deployment; Guardian diff must ignore the replica
	// difference and a reapplied spec must preserve the live replica count.
	dep.Replicas = 7
	if err := backend.UpsertDeployment(ctx, dep); err != nil {
		t.Fatal(err)
	}
	inReplicasChanged := atlasComputeInput(5, labels)
	drift, err := driver.Diff(ctx, inReplicasChanged)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if drift.Status != "InSync" {
		t.Fatalf("atlas-managed replica drift should be ignored: %+v", drift)
	}
	if _, err := driver.Apply(ctx, inReplicasChanged); err != nil {
		t.Fatalf("reapply: %v", err)
	}
	dep, _, _ = backend.GetDeployment(ctx, "commerce", depName)
	if dep.Replicas != 7 {
		t.Fatalf("reapply reverted Atlas replica count to %d", dep.Replicas)
	}

	// A real image change still reports drift.
	inImageChanged := inReplicasChanged
	inImageChanged.Asset.Properties = map[string]any{
		"image":    "checkout:v3",
		"replicas": 5,
		"ports": []any{
			map[string]any{"containerPort": 8080, "servicePort": 80},
		},
	}
	drift, err = driver.Diff(ctx, inImageChanged)
	if err != nil {
		t.Fatal(err)
	}
	if drift.Status == "InSync" {
		t.Fatal("image change must still be detected for atlas-managed workloads")
	}
}

func TestAtlasManagedSpillPoolBootstrapsAtZero(t *testing.T) {
	ctx := context.Background()
	backend := NewBackend()
	driver := &ComputeDriver{baseDriver: baseDriver{backend: backend}}
	labels := map[string]string{
		"atlas.strata.io/managed":            "true",
		"atlas.strata.io/pool":               "gcp-eu",
		"atlas.strata.io/bootstrap-replicas": "0",
	}
	in := atlasComputeInput(4, labels)
	in.Target.Cluster = "prod-gcp-eu-1"
	in.PusherName = "k8s-gcp-eu"
	spec, err := decodeCompute(in)
	if err != nil {
		t.Fatal(err)
	}
	depName := computeDeploymentName(in, spec)
	if _, err := driver.Apply(ctx, in); err != nil {
		t.Fatalf("apply: %v", err)
	}
	dep, ok, err := backend.GetDeployment(ctx, "commerce", depName)
	if err != nil || !ok {
		t.Fatalf("get deployment: %v %v", ok, err)
	}
	if dep.Replicas != 0 || !dep.AllowZeroReplicas {
		t.Fatalf("spill pool should bootstrap at 0 with AllowZeroReplicas: %+v", dep)
	}
	items := deploymentManifestItems(dep)
	foundZero := false
	for _, item := range items {
		if item["kind"] != "Deployment" {
			continue
		}
		spec, _ := item["spec"].(map[string]any)
		if replicas, ok := spec["replicas"].(int); ok && replicas == 0 {
			foundZero = true
		}
	}
	if !foundZero {
		t.Fatalf("rendered Deployment manifest did not retain replicas=0: %+v", items)
	}
}
