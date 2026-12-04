package kubernetesdriver

import (
	"testing"

	"github.com/radryc/guardian/internal/k8sobserve"
)

func TestApplyResourceStatusServiceLoadBalancer(t *testing.T) {
	status := map[string]any{
		"loadBalancer": map[string]any{
			"ingress": []any{map[string]any{"hostname": "lb.example.com"}},
		},
	}
	spec := map[string]any{
		"type":      "LoadBalancer",
		"clusterIP": "10.0.0.1",
		"ports": []any{
			map[string]any{"name": "http", "port": float64(80), "protocol": "TCP"},
			map[string]any{"name": "https", "port": float64(443), "protocol": "TCP"},
		},
	}
	resource := k8sobserve.Resource{Kind: "Service"}
	applyResourceStatus(&resource, status, spec, nil)

	if resource.Status != "LoadBalancer" {
		t.Errorf("status = %q, want LoadBalancer", resource.Status)
	}
	if resource.Ready != "lb.example.com" {
		t.Errorf("ready = %q, want ingress hostname", resource.Ready)
	}
	if len(resource.Ports) != 2 {
		t.Fatalf("ports = %+v", resource.Ports)
	}
	if resource.Ports[0].Name != "http" || resource.Ports[0].Protocol != "tcp" || resource.Ports[0].Port != 80 {
		t.Errorf("port[0] = %+v", resource.Ports[0])
	}
}

func TestApplyResourceStatusServiceIngressIPFallback(t *testing.T) {
	status := map[string]any{
		"loadBalancer": map[string]any{
			"ingress": []any{map[string]any{"ip": "203.0.113.5"}},
		},
	}
	spec := map[string]any{"type": "LoadBalancer", "clusterIP": "10.0.0.1"}
	resource := k8sobserve.Resource{Kind: "Service"}
	applyResourceStatus(&resource, status, spec, nil)

	if resource.Ready != "203.0.113.5" {
		t.Errorf("ready = %q, want ingress IP", resource.Ready)
	}
}

func TestApplyResourceStatusServiceClusterIP(t *testing.T) {
	spec := map[string]any{
		"type":      "ClusterIP",
		"clusterIP": "10.0.0.7",
		"ports": []any{
			map[string]any{"port": float64(8080)},
		},
	}
	resource := k8sobserve.Resource{Kind: "Service"}
	applyResourceStatus(&resource, map[string]any{}, spec, nil)

	if resource.Status != "ClusterIP" {
		t.Errorf("status = %q, want ClusterIP", resource.Status)
	}
	if resource.Ready != "10.0.0.7" {
		t.Errorf("ready = %q, want clusterIP", resource.Ready)
	}
	if len(resource.Ports) != 1 || resource.Ports[0].Protocol != "tcp" || resource.Ports[0].Port != 8080 {
		t.Errorf("ports = %+v", resource.Ports)
	}
}
