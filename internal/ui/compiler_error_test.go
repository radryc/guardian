package ui

import (
	"context"
	"strings"
	"testing"

	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/pkg/guardianapi"
)

func TestPartitionDetailCompilesCapacityBindingWithAtlasPoolSet(t *testing.T) {
	t.Setenv("GUARDIAN_ATLAS_POOLS_ENABLED", "true")
	t.Setenv("ATLAS_URL", "")
	ctx := context.Background()
	store := memory.New()
	partConfig := []byte(`apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: chaos
spec:
  deletionPolicy: destroy
  reconciliation:
    mode: auto
    interval: 1m
  defaults:
    capacity:
      poolSet: default
      homePool: aws-eu
`)
	poolSet := []byte(`apiVersion: atlas/v1alpha1
kind: CapacityPoolSet
metadata:
  name: default
spec:
  tenant: default
  pools: [aws-eu]
`)
	pool := []byte(`apiVersion: atlas/v1alpha1
kind: CapacityPool
metadata:
  name: aws-eu
spec:
  kind: kubernetes
  cloud: aws
  region: eu-west-1
  enabled: true
  kubernetes:
    pusherRef: k8s-main
    clusterName: prod-aws-eu-1
`)
	seedRawFiles(t, ctx, store,
		guardianapi.PathWrite{LogicalPath: paths.PartitionConfig("chaos"), Content: partConfig},
		guardianapi.PathWrite{LogicalPath: paths.AtlasPoolSet("default"), Content: poolSet},
		guardianapi.PathWrite{LogicalPath: paths.AtlasPool("aws-eu"), Content: pool},
	)
	srv, err := New(Options{Store: store, PrincipalID: "test-ui", Pushers: []string{"k8s-main"}})
	if err != nil {
		t.Fatal(err)
	}
	detail, err := srv.loadPartitionDetail(ctx, "chaos")
	if err != nil {
		t.Fatal(err)
	}
	if detail.CompilerError != "" {
		t.Fatalf("unexpected compiler error: %q", detail.CompilerError)
	}
}

func TestPartitionDetailExposesActionableCompilerError(t *testing.T) {
	t.Setenv("GUARDIAN_ATLAS_POOLS_ENABLED", "true")
	t.Setenv("ATLAS_URL", "")
	ctx := context.Background()
	store := memory.New()
	partConfig := []byte(`apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: chaos
spec:
  deletionPolicy: destroy
  reconciliation:
    mode: auto
    interval: 1m
  defaults:
    capacity:
      poolSet: missing
`)
	seedRawFiles(t, ctx, store, guardianapi.PathWrite{LogicalPath: paths.PartitionConfig("chaos"), Content: partConfig})
	srv, err := New(Options{Store: store, PrincipalID: "test-ui", Pushers: []string{"k8s-main"}})
	if err != nil {
		t.Fatal(err)
	}
	detail, err := srv.loadPartitionDetail(ctx, "chaos")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detail.CompilerError, `capacity poolSet "missing" not found`) {
		t.Fatalf("compiler error = %q", detail.CompilerError)
	}
	if !strings.Contains(detail.CompilerHint, "CapacityPoolSet") || !strings.Contains(detail.CompilerHint, "seed-atlas-default-poolset") {
		t.Fatalf("compiler hint is not actionable: %q", detail.CompilerHint)
	}
}
