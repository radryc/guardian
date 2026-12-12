package chaos

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func manifestExperiment(fault FaultType) Experiment {
	return Experiment{
		Version: 1, ID: "exp-1", Name: "Experiment", Tenant: "default", Partition: "payments",
		Target: Target{Kind: "selector", Labels: map[string]string{"app": "api", "namespace": "payments"}, MaxAffected: 2},
		Fault:  Fault{Type: fault, Duration: "5m", Parameters: map[string]string{}},
		Guards: Guards{Environment: "staging"},
	}
}

func TestChaosMeshManifestPodKill(t *testing.T) {
	data, err := ChaosMeshManifest(manifestExperiment(FaultPodKill))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["kind"] != "PodChaos" {
		t.Fatalf("kind = %v", doc["kind"])
	}
	spec := doc["spec"].(map[string]any)
	if spec["action"] != "pod-kill" || spec["duration"] != "5m" || spec["mode"] != "fixed" || spec["value"] != "2" {
		t.Fatalf("spec = %#v", spec)
	}
	selector := spec["selector"].(map[string]any)
	if names := selector["namespaces"].([]any); len(names) != 1 || names[0] != "payments" {
		t.Fatalf("selector = %#v", selector)
	}
}

func TestChaosMeshManifestNetworkAndStress(t *testing.T) {
	for _, fault := range []FaultType{FaultNetworkDelay, FaultNetworkLoss, FaultCPUStress, FaultMemoryStress, FaultHTTPAbort} {
		data, err := ChaosMeshManifest(manifestExperiment(fault))
		if err != nil {
			t.Fatalf("%s: %v", fault, err)
		}
		if !strings.Contains(string(data), "chaos-mesh.org/v1alpha1") {
			t.Fatalf("%s manifest = %s", fault, data)
		}
	}
}

func TestChaosMeshManifestRejectsProtected(t *testing.T) {
	exp := manifestExperiment(FaultPodKill)
	exp.Target.Labels = map[string]string{"app": "monofs"}
	if _, err := ChaosMeshManifest(exp); err == nil {
		t.Fatal("protected target should be rejected")
	}
}
