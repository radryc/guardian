package planner

import (
	"context"
	"testing"
)

func TestCompileCapacityPoolSetFanOutAndPartialFailure(t *testing.T) {
	t.Setenv("GUARDIAN_ATLAS_POOLS_ENABLED", "true")
	partitionYAML := []byte(`
apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: commerce
spec:
  deletionPolicy: orphan
  reconciliation:
    mode: auto
    interval: 30s
  defaults:
    capacity:
      poolSet: prod-eu
      homePool: aws-eu
      minWarmPerSpillPool: 1
      versionSkewPolicy: strict
`)
	intentYAML := map[string][]byte{
		"checkout": []byte(`
apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: checkout
spec:
  intentType: standard
  assets:
    - type: Compute
      name: web
      properties:
        image: ghcr.io/radryc/checkout:v2
        replicas: 2
        ports:
          - containerPort: 8080
`),
	}
	compiled, err := Compile(context.Background(), CompileInput{
		PartitionName:  "commerce",
		ConfigContent:  partitionYAML,
		IntentContents: intentYAML,
		AtlasPoolSets: map[string]CapacityPoolSet{
			"prod-eu": {
				Name: "prod-eu",
				Pools: []CapacityPool{
					{Name: "aws-eu", Cloud: "aws", Region: "eu-west-1", PusherRef: "k8s-aws-eu", ClusterName: "prod-aws-eu-1", Enabled: true},
					{Name: "gcp-eu", Cloud: "gcp", Region: "europe-west1", PusherRef: "k8s-gcp-eu", ClusterName: "prod-gcp-eu-1", Enabled: true},
					{Name: "onprem-fra", Cloud: "onprem", Region: "dc-fra-1", PusherRef: "k8s-onprem-fra", ClusterName: "onprem-fra-1", Enabled: true},
				},
			},
		},
		UnreachablePushers: map[string]bool{"k8s-gcp-eu": true},
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	intent := compiled.Intents["checkout"]
	if intent == nil {
		t.Fatal("missing compiled intent")
	}
	if intent.CapacityPoolSet != "prod-eu" {
		t.Fatalf("capacity poolset = %q", intent.CapacityPoolSet)
	}
	if len(intent.CapacityTargets) != 3 {
		t.Fatalf("capacity targets = %d, want 3", len(intent.CapacityTargets))
	}
	if intent.ReleaseHash == "" {
		t.Fatal("release hash is empty")
	}
	if len(intent.ReleaseHash) > 63 {
		t.Fatalf("release hash %q is too long for a Kubernetes label value", intent.ReleaseHash)
	}
	if intent.Spec.Spec.TargetPusher != "k8s-aws-eu" || intent.Spec.Spec.Target.Cluster != "prod-aws-eu-1" {
		t.Fatalf("default home target not applied: %+v", intent.Spec.Spec.Target)
	}
	byPool := map[string]struct {
		home, outOfSync bool
		labels          map[string]string
	}{}
	for _, target := range intent.CapacityTargets {
		byPool[target.Pool] = struct {
			home, outOfSync bool
			labels          map[string]string
		}{target.Home, target.OutOfSync, target.Labels}
		if target.Labels["atlas.strata.io/managed"] != "true" {
			t.Fatalf("target %s missing managed label: %+v", target.Pool, target.Labels)
		}
		if target.Labels["atlas.strata.io/pool-set"] != "prod-eu" || target.Labels["atlas.strata.io/pool"] != target.Pool {
			t.Fatalf("target %s labels wrong: %+v", target.Pool, target.Labels)
		}
		if target.Labels["guardian.strata.io/release-hash"] != intent.ReleaseHash {
			t.Fatalf("target %s release hash mismatch: %+v", target.Pool, target.Labels)
		}
	}
	if !byPool["aws-eu"].home || byPool["aws-eu"].outOfSync {
		t.Fatalf("aws-eu target wrong: %+v", byPool["aws-eu"])
	}
	if byPool["aws-eu"].labels["atlas.strata.io/bootstrap-replicas"] != "" {
		t.Fatalf("home target should not set spill bootstrap replicas: %+v", byPool["aws-eu"].labels)
	}
	if byPool["onprem-fra"].labels["atlas.strata.io/bootstrap-replicas"] != "1" {
		t.Fatalf("spill bootstrap replicas = %q, want 1", byPool["onprem-fra"].labels["atlas.strata.io/bootstrap-replicas"])
	}
	if !byPool["gcp-eu"].outOfSync || byPool["gcp-eu"].labels["guardian.strata.io/out-of-sync"] != "true" {
		t.Fatalf("gcp-eu should be OUT_OF_SYNC: %+v", byPool["gcp-eu"])
	}
	if !intent.OutOfSyncPools["gcp-eu"] || intent.OutOfSyncPools["aws-eu"] {
		t.Fatalf("OutOfSyncPools = %+v", intent.OutOfSyncPools)
	}
	reachable := ReachableCapacityTargets(intent.CapacityTargets)
	if len(reachable) != 2 {
		t.Fatalf("reachable targets = %d, want 2", len(reachable))
	}
	for _, target := range reachable {
		if target.OutOfSync || target.Pool == "gcp-eu" {
			t.Fatalf("unreachable target leaked into reachable set: %+v", target)
		}
	}
}

func TestCompileCapacityPoolSetMissingReturnsError(t *testing.T) {
	t.Setenv("GUARDIAN_ATLAS_POOLS_ENABLED", "true")
	partitionYAML := []byte(`
apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: commerce
spec:
  deletionPolicy: orphan
  reconciliation:
    mode: auto
    interval: 30s
  defaults:
    capacity:
      poolSet: missing-set
`)
	_, err := Compile(context.Background(), CompileInput{
		PartitionName: "commerce",
		ConfigContent: partitionYAML,
		IntentContents: map[string][]byte{
			"checkout": []byte(`
apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: checkout
spec:
  intentType: standard
  assets: []
`),
		},
	})
	if err == nil {
		t.Fatal("expected missing capacity poolSet error")
	}
}
