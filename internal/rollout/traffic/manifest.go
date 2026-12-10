package traffic

import (
	"fmt"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Backend is one Gateway API backendRef.
type Backend struct {
	Name   string
	Port   int32
	Weight int
}

// NewHTTPRoute builds a Gateway API HTTPRoute with a single weighted rule.
func NewHTTPRoute(namespace, name, gatewayName, gatewayNamespace string, hostnames []string, backends []Backend) (*unstructured.Unstructured, error) {
	return newRoute(HTTPRouteKind, namespace, name, gatewayName, gatewayNamespace, hostnames, backends)
}

// NewGRPCRoute builds a Gateway API GRPCRoute with a single weighted rule.
func NewGRPCRoute(namespace, name, gatewayName, gatewayNamespace string, hostnames []string, backends []Backend) (*unstructured.Unstructured, error) {
	return newRoute(GRPCRouteKind, namespace, name, gatewayName, gatewayNamespace, hostnames, backends)
}

func newRoute(kind RouteKind, namespace, name, gatewayName, gatewayNamespace string, hostnames []string, backends []Backend) (*unstructured.Unstructured, error) {
	if namespace == "" || name == "" || gatewayName == "" {
		return nil, fmt.Errorf("traffic: namespace, name and gateway name are required")
	}
	if len(backends) == 0 {
		return nil, fmt.Errorf("traffic: at least one backend is required")
	}
	weighted := make([]any, 0, len(backends))
	for _, backend := range backends {
		if backend.Name == "" {
			return nil, fmt.Errorf("traffic: backend name is required")
		}
		ref := map[string]any{
			"name":   backend.Name,
			"kind":   "Service",
			"weight": int64(backend.Weight),
		}
		if backend.Port > 0 {
			ref["port"] = int64(backend.Port)
		}
		weighted = append(weighted, ref)
	}
	rule := map[string]any{"backendRefs": weighted}
	parent := map[string]any{"name": gatewayName}
	if gatewayNamespace != "" {
		parent["namespace"] = gatewayNamespace
	}
	spec := map[string]any{
		"parentRefs": []any{parent},
		"rules":      []any{rule},
	}
	if len(hostnames) > 0 {
		raw := make([]any, 0, len(hostnames))
		for _, host := range hostnames {
			raw = append(raw, host)
		}
		spec["hostnames"] = raw
	}
	apiKind := "HTTPRoute"
	if kind == GRPCRouteKind {
		apiKind = "GRPCRoute"
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "gateway.networking.k8s.io/v1",
		"kind":       apiKind,
		"metadata": map[string]any{
			"name":      name,
			"namespace": namespace,
		},
		"spec": spec,
	}}, nil
}

// NewHeaderRoute builds a second route whose first match is a header match.
// It is ordered by the Gateway before the default weighted route when it uses
// the same hostname/parent.
func NewHeaderRoute(kind RouteKind, namespace, name, gatewayName, gatewayNamespace, header, value, backend string) (*unstructured.Unstructured, error) {
	route, err := newRoute(kind, namespace, name, gatewayName, gatewayNamespace, nil,
		[]Backend{{Name: backend, Weight: 100}})
	if err != nil {
		return nil, err
	}
	match := map[string]any{
		"headers": []any{map[string]any{
			"type":  "Exact",
			"name":  header,
			"value": value,
		}},
	}
	rules, _, _ := unstructured.NestedSlice(route.Object, "spec", "rules")
	if len(rules) == 0 {
		return nil, fmt.Errorf("traffic: header route has no rules")
	}
	rule, _ := rules[0].(map[string]any)
	rule["matches"] = []any{match}
	rules[0] = rule
	if err := unstructured.SetNestedSlice(route.Object, rules, "spec", "rules"); err != nil {
		return nil, err
	}
	return route, nil
}
