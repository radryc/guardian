package traffic

import (
	"context"
	"errors"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/util/retry"
)

// ErrUnsupported indicates the controller/resource cannot express the request.
var ErrUnsupported = errors.New("traffic: unsupported operation")

// ErrRouteNotFound indicates the Gateway API route does not exist.
var ErrRouteNotFound = errors.New("traffic: route not found")

var routeGVRs = map[RouteKind]schema.GroupVersionResource{
	HTTPRouteKind: {Group: "gateway.networking.k8s.io", Version: "v1", Resource: "httproutes"},
	GRPCRouteKind: {Group: "gateway.networking.k8s.io", Version: "v1", Resource: "grpcroutes"},
}

// EnvoyGatewayController updates Gateway API route weights. It is the
// preferred Kubernetes traffic controller: Envoy Gateway watches the routes
// and programs the Envoy data plane, so weight changes are request-level and
// do not require a proxy restart.
type EnvoyGatewayController struct {
	client dynamic.Interface
}

// NewEnvoyGatewayController creates a controller backed by a dynamic client.
func NewEnvoyGatewayController(client dynamic.Interface) (*EnvoyGatewayController, error) {
	if client == nil {
		return nil, fmt.Errorf("traffic: dynamic client is required")
	}
	return &EnvoyGatewayController{client: client}, nil
}

// Capabilities implements TrafficController.
func (c *EnvoyGatewayController) Capabilities(context.Context) (Capabilities, error) {
	return Capabilities{
		Weighted:        true,
		HeaderRouting:   true,
		ShadowMirroring: true,
		AtomicSwitch:    true,
		Drain:           false,
		PerRequest:      true,
		Provider:        "envoy-gateway",
	}, nil
}

// Prepare implements TrafficController.
func (c *EnvoyGatewayController) Prepare(ctx context.Context, route RouteRef, backends []string) error {
	obj, err := c.get(ctx, route)
	if err != nil {
		return err
	}
	refs, err := backendRefs(obj, route.RuleIndex)
	if err != nil {
		return err
	}
	known := make(map[string]struct{}, len(refs))
	for _, ref := range refs {
		known[ref.name] = struct{}{}
	}
	for _, backend := range backends {
		if _, ok := known[backend]; !ok {
			return fmt.Errorf("traffic: route %s/%s has no backend %q", route.Namespace, route.Name, backend)
		}
	}
	return nil
}

// SetWeights implements TrafficController.
func (c *EnvoyGatewayController) SetWeights(ctx context.Context, route RouteRef, weights Weights) error {
	if err := route.validate(); err != nil {
		return err
	}
	if err := validateWeights(weights); err != nil {
		return err
	}
	return c.mutate(ctx, route, func(obj *unstructured.Unstructured) error {
		refs, err := backendRefs(obj, route.RuleIndex)
		if err != nil {
			return err
		}
		known := make(map[string]struct{}, len(refs))
		for i, ref := range refs {
			known[ref.name] = struct{}{}
			weight, ok := weights[ref.name]
			if !ok {
				weight = 0
			}
			refs[i].weight = int64(weight)
		}
		for name := range weights {
			if _, ok := known[name]; !ok {
				return fmt.Errorf("traffic: route %s/%s has no backend %q", route.Namespace, route.Name, name)
			}
		}
		return writeBackendRefs(obj, route.RuleIndex, refs)
	})
}

// SetHeaderRoute points a header-matching route at one backend. The caller
// supplies the header route (typically a second HTTPRoute/GRPCRoute with a
// header match) so it can be ordered before the default weighted route.
func (c *EnvoyGatewayController) SetHeaderRoute(ctx context.Context, route RouteRef, header, value, backend string) error {
	if header == "" || value == "" || backend == "" {
		return fmt.Errorf("traffic: header, value and backend are required")
	}
	return c.mutate(ctx, route, func(obj *unstructured.Unstructured) error {
		rules, found, err := unstructured.NestedSlice(obj.Object, "spec", "rules")
		if err != nil || !found || len(rules) == 0 {
			return fmt.Errorf("traffic: route %s/%s has no rules", route.Namespace, route.Name)
		}
		rule, ok := rules[0].(map[string]any)
		if !ok {
			return fmt.Errorf("traffic: route %s/%s rule 0 is invalid", route.Namespace, route.Name)
		}
		matches, _, _ := unstructured.NestedSlice(rule, "matches")
		match := map[string]any{}
		if len(matches) > 0 {
			if existing, ok := matches[0].(map[string]any); ok {
				match = existing
			}
		}
		match["headers"] = []any{map[string]any{
			"type":  "Exact",
			"name":  header,
			"value": value,
		}}
		if len(matches) == 0 {
			matches = []any{match}
		} else {
			matches[0] = match
		}
		if err := unstructured.SetNestedSlice(rule, matches, "matches"); err != nil {
			return err
		}
		raw, _, _ := unstructured.NestedSlice(rule, "backendRefs")
		updated := make([]any, 0, len(raw)+1)
		present := false
		for _, item := range raw {
			entry, ok := item.(map[string]any)
			if !ok {
				updated = append(updated, item)
				continue
			}
			name, _ := entry["name"].(string)
			if name == backend {
				entry["weight"] = int64(100)
				present = true
			} else {
				entry["weight"] = int64(0)
			}
			updated = append(updated, entry)
		}
		if !present {
			// A header rule created by an earlier canary may only reference the
			// old backend. Add the requested backend so it can carry traffic
			// after promotion or rollback.
			updated = append(updated, map[string]any{
				"group":  "",
				"kind":   "Service",
				"name":   backend,
				"port":   routeBackendPort(obj, backend),
				"weight": int64(100),
			})
		}
		if err := unstructured.SetNestedSlice(rule, updated, "backendRefs"); err != nil {
			return err
		}
		rules[0] = rule
		return unstructured.SetNestedSlice(obj.Object, rules, "spec", "rules")
	})
}

// SetShadow implements TrafficController. RequestMirror is HTTP-only in
// Gateway API; GRPCRoute returns ErrUnsupported.
func (c *EnvoyGatewayController) SetShadow(ctx context.Context, route RouteRef, percent int, backend string, timeout time.Duration) error {
	if route.Kind != HTTPRouteKind {
		return fmt.Errorf("%w: shadow mirroring for %s", ErrUnsupported, route.Kind)
	}
	if percent < 0 || percent > 100 {
		return fmt.Errorf("traffic: shadow percent must be 0..100")
	}
	return c.mutate(ctx, route, func(obj *unstructured.Unstructured) error {
		rules, found, err := unstructured.NestedSlice(obj.Object, "spec", "rules")
		if err != nil || !found || len(rules) == 0 {
			return fmt.Errorf("traffic: route %s/%s has no rules", route.Namespace, route.Name)
		}
		rule, ok := rules[route.RuleIndex].(map[string]any)
		if !ok {
			return fmt.Errorf("traffic: route %s/%s rule %d is invalid", route.Namespace, route.Name, route.RuleIndex)
		}
		refs, err := backendRefs(obj, route.RuleIndex)
		if err != nil {
			return err
		}
		var port int64
		for _, ref := range refs {
			if ref.name == backend {
				port = ref.port
				break
			}
		}
		if port == 0 {
			port = 80
		}
		filters, _, _ := unstructured.NestedSlice(rule, "filters")
		// Replace any existing RequestMirror so restarts and repeated calls are
		// idempotent. A zero percent removes mirroring entirely.
		kept := filters[:0]
		for _, existing := range filters {
			entry, ok := existing.(map[string]any)
			if ok && entry["type"] == "RequestMirror" {
				continue
			}
			kept = append(kept, existing)
		}
		filters = kept
		if percent > 0 {
			filter := map[string]any{
				"type": "RequestMirror",
				"requestMirror": map[string]any{
					"backendRef": map[string]any{
						"name": backend,
						"port": port,
					},
					"percent": int64(percent),
				},
			}
			filters = append(filters, filter)
		}
		if len(filters) == 0 {
			unstructured.RemoveNestedField(rule, "filters")
		} else if err := unstructured.SetNestedSlice(rule, filters, "filters"); err != nil {
			return err
		}
		rules[route.RuleIndex] = rule
		return unstructured.SetNestedSlice(obj.Object, rules, "spec", "rules")
	})
}

// Switch implements TrafficController.
func (c *EnvoyGatewayController) Switch(ctx context.Context, route RouteRef, from, to string) error {
	if from == "" || to == "" || from == to {
		return fmt.Errorf("traffic: switch requires distinct source and target backends")
	}
	return c.SetWeights(ctx, route, Weights{from: 0, to: 100})
}

// Drain implements TrafficController. Envoy Gateway drains connections when
// the backend is removed from the route; the rollout coordinator scales the
// workload after weights reach zero.
func (c *EnvoyGatewayController) Drain(context.Context, RouteRef, string, time.Duration) error {
	return nil
}

// Snapshot implements TrafficController.
func (c *EnvoyGatewayController) Snapshot(ctx context.Context, route RouteRef) (Weights, error) {
	obj, err := c.get(ctx, route)
	if err != nil {
		return nil, err
	}
	refs, err := backendRefs(obj, route.RuleIndex)
	if err != nil {
		return nil, err
	}
	out := make(Weights, len(refs))
	for _, ref := range refs {
		out[ref.name] = int(ref.weight)
	}
	return out, nil
}

// Rollback implements TrafficController.
func (c *EnvoyGatewayController) Rollback(ctx context.Context, route RouteRef, snapshot Weights) error {
	return c.SetWeights(ctx, route, snapshot)
}

func (c *EnvoyGatewayController) get(ctx context.Context, route RouteRef) (*unstructured.Unstructured, error) {
	if err := route.validate(); err != nil {
		return nil, err
	}
	gvr := routeGVRs[route.Kind]
	obj, err := c.client.Resource(gvr).Namespace(route.Namespace).Get(ctx, route.Name, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, fmt.Errorf("%w: %s/%s", ErrRouteNotFound, route.Namespace, route.Name)
		}
		return nil, err
	}
	return obj, nil
}

func (c *EnvoyGatewayController) mutate(ctx context.Context, route RouteRef, mutate func(*unstructured.Unstructured) error) error {
	if err := route.validate(); err != nil {
		return err
	}
	gvr := routeGVRs[route.Kind]
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		obj, err := c.get(ctx, route)
		if err != nil {
			return err
		}
		if err := mutate(obj); err != nil {
			return err
		}
		_, err = c.client.Resource(gvr).Namespace(route.Namespace).Update(ctx, obj, metav1.UpdateOptions{})
		return err
	})
}

type backendRef struct {
	name   string
	weight int64
	port   int64
}

func routeBackendPort(obj *unstructured.Unstructured, backend string) int64 {
	rules, _, _ := unstructured.NestedSlice(obj.Object, "spec", "rules")
	for index := range rules {
		refs, err := backendRefs(obj, index)
		if err != nil {
			continue
		}
		for _, ref := range refs {
			if ref.name == backend && ref.port > 0 {
				return ref.port
			}
		}
	}
	return 80
}

func backendRefs(obj *unstructured.Unstructured, ruleIndex int) ([]backendRef, error) {
	rules, found, err := unstructured.NestedSlice(obj.Object, "spec", "rules")
	if err != nil || !found {
		return nil, fmt.Errorf("traffic: route has no rules")
	}
	if ruleIndex < 0 || ruleIndex >= len(rules) {
		return nil, fmt.Errorf("traffic: rule index %d out of range", ruleIndex)
	}
	rule, ok := rules[ruleIndex].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("traffic: rule %d is invalid", ruleIndex)
	}
	raw, _, _ := unstructured.NestedSlice(rule, "backendRefs")
	out := make([]backendRef, 0, len(raw))
	for _, item := range raw {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := entry["name"].(string)
		var port int64
		if rawPort, ok := entry["port"]; ok {
			switch v := rawPort.(type) {
			case int64:
				port = v
			case int:
				port = int64(v)
			case float64:
				port = int64(v)
			}
		}
		weight := int64(100)
		if rawWeight, ok := entry["weight"]; ok {
			switch v := rawWeight.(type) {
			case int64:
				weight = v
			case int:
				weight = int64(v)
			case float64:
				weight = int64(v)
			}
		}
		out = append(out, backendRef{name: name, weight: weight, port: port})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("traffic: rule %d has no backendRefs", ruleIndex)
	}
	return out, nil
}

func writeBackendRefs(obj *unstructured.Unstructured, ruleIndex int, refs []backendRef) error {
	rules, found, err := unstructured.NestedSlice(obj.Object, "spec", "rules")
	if err != nil || !found {
		return fmt.Errorf("traffic: route has no rules")
	}
	rule, ok := rules[ruleIndex].(map[string]any)
	if !ok {
		return fmt.Errorf("traffic: rule %d is invalid", ruleIndex)
	}
	raw, _, _ := unstructured.NestedSlice(rule, "backendRefs")
	updated := make([]any, 0, len(raw))
	for _, item := range raw {
		entry, ok := item.(map[string]any)
		if !ok {
			updated = append(updated, item)
			continue
		}
		name, _ := entry["name"].(string)
		for _, ref := range refs {
			if ref.name == name {
				entry["weight"] = ref.weight
				break
			}
		}
		updated = append(updated, entry)
	}
	if err := unstructured.SetNestedSlice(rule, updated, "backendRefs"); err != nil {
		return err
	}
	rules[ruleIndex] = rule
	return unstructured.SetNestedSlice(obj.Object, rules, "spec", "rules")
}

func validateWeights(weights Weights) error {
	if len(weights) == 0 {
		return fmt.Errorf("traffic: weights are required")
	}
	sum := 0
	for name, weight := range weights {
		if name == "" {
			return fmt.Errorf("traffic: empty backend name")
		}
		if weight < 0 || weight > 100 {
			return fmt.Errorf("traffic: weight for %q must be 0..100", name)
		}
		sum += weight
	}
	if sum != 0 && sum != 100 {
		return fmt.Errorf("traffic: weights must sum to 100 (got %d)", sum)
	}
	return nil
}
