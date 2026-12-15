package kubernetesdriver

import (
	"context"
	"strings"
	"testing"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	"github.com/radryc/guardian/internal/domain/target"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/k8sobserve"
	"github.com/radryc/guardian/internal/pusher/registry"
	"github.com/radryc/guardian/internal/store/memory"
)

type clusterInfoBackend struct {
	*Backend
	info *k8sobserve.ClusterInfo
	err  error
}

func (b *clusterInfoBackend) ClusterInfo(context.Context) (*k8sobserve.ClusterInfo, error) {
	return b.info, b.err
}

func TestClusterDriverReadOnlyInventory(t *testing.T) {
	ctx := context.Background()
	backend := &clusterInfoBackend{
		Backend: NewBackend(),
		info: &k8sobserve.ClusterInfo{
			Cluster:       "main",
			Provider:      "kubernetes",
			ServerVersion: "v1.30.2",
			NodeCount:     2,
			ReadyNodes:    2,
			VersionSkew:   false,
			Nodes: []k8sobserve.ClusterNode{
				{Name: "node-a", KubeletVersion: "v1.30.2", Ready: true},
				{Name: "node-b", KubeletVersion: "v1.30.1", Ready: true},
			},
		},
	}
	driver := &ClusterDriver{baseDriver: baseDriver{backend: backend}}
	in := registry.AssetInput{
		PartitionName: "demo",
		IntentName:    "cluster",
		Target:        target.Placement{Cluster: "main"},
		Store:         memory.New(),
		Asset: taskdomain.AbstractAsset{
			Type:       assetdomain.TypeCluster,
			Name:       "k8s",
			Properties: map[string]any{"provider": "kubernetes"},
		},
	}
	if err := driver.Check(ctx, in); err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	applied, err := driver.Apply(ctx, in)
	if err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if applied.Outputs["serverVersion"] != "v1.30.2" || applied.Outputs["nodeCount"] != "2" ||
		applied.Outputs["readyNodes"] != "2" || applied.Outputs["versionSkew"] != "false" {
		t.Fatalf("outputs = %#v", applied.Outputs)
	}
	in.Outputs = map[string]string{
		"k8s.serverVersion": "v1.30.2",
		"k8s.nodeCount":     "2",
		"k8s.readyNodes":    "2",
		"k8s.versionSkew":   "false",
	}
	drift, err := driver.Diff(ctx, in)
	if err != nil || drift.Status != "InSync" {
		t.Fatalf("Diff() = %+v, %v", drift, err)
	}
	health, readiness, err := driver.ObserveState(ctx, in)
	if err != nil || health.Status != taskdomain.HealthHealthy || readiness.Status != taskdomain.ApplyReadinessReady {
		t.Fatalf("ObserveState() = health=%+v readiness=%+v err=%v", health, readiness, err)
	}
	backend.info.VersionSkew = true
	backend.info.SkewedNodes = []string{"node-b"}
	backend.info.ReadyNodes = 1
	health, _, err = driver.ObserveState(ctx, in)
	if err != nil || health.Status != taskdomain.HealthDegraded || !strings.Contains(health.Summary, "node-b") {
		t.Fatalf("skewed ObserveState() = %+v, %v", health, err)
	}
	drift, err = driver.Diff(ctx, in)
	if err != nil || drift.Status != "Changed" {
		t.Fatalf("changed Diff() = %+v, %v", drift, err)
	}
	if err := driver.Destroy(ctx, in); err != nil {
		t.Fatalf("Destroy() error = %v", err)
	}
}

func TestBuildClusterInfoNodeSkewAndReady(t *testing.T) {
	info := buildClusterInfo("v1.30.2", "1", "30", []map[string]any{
		{
			"metadata": map[string]any{"name": "node-a", "labels": map[string]any{"node-role.kubernetes.io/control-plane": ""}},
			"status": map[string]any{
				"nodeInfo": map[string]any{"kubeletVersion": "v1.30.2", "osImage": "linux"},
				"conditions": []any{
					map[string]any{"type": "Ready", "status": "True"},
				},
			},
		},
		{
			"metadata": map[string]any{"name": "node-b"},
			"status": map[string]any{
				"nodeInfo": map[string]any{"kubeletVersion": "v1.29.4"},
				"conditions": []any{
					map[string]any{"type": "Ready", "status": "False"},
				},
			},
		},
	})
	if info.NodeCount != 2 || info.ReadyNodes != 1 || !info.VersionSkew {
		t.Fatalf("cluster info = %+v", info)
	}
	if len(info.SkewedNodes) != 1 || info.SkewedNodes[0] != "node-b" {
		t.Fatalf("skewed nodes = %v", info.SkewedNodes)
	}
	if len(info.Nodes) != 2 || info.Nodes[0].Name != "node-a" || !info.Nodes[0].Ready {
		t.Fatalf("nodes = %+v", info.Nodes)
	}
	if len(info.Nodes[0].Roles) != 1 || info.Nodes[0].Roles[0] != "control-plane" {
		t.Fatalf("roles = %+v", info.Nodes[0].Roles)
	}
	if !info.Nodes[1].MinorVersionSkewed || info.Nodes[1].Ready {
		t.Fatalf("node-b = %+v", info.Nodes[1])
	}
}
