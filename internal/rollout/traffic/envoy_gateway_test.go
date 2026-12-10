package traffic

import (
	"context"
	"errors"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic/fake"
)

func newTestController(t *testing.T) (*EnvoyGatewayController, RouteRef) {
	t.Helper()
	route, err := NewHTTPRoute("default", "checkout", "eg", "envoy-gateway", []string{"checkout.example.com"}, []Backend{
		{Name: "checkout-baseline", Port: 8080, Weight: 100},
		{Name: "checkout-canary", Port: 8080, Weight: 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	client := fake.NewSimpleDynamicClient(runtime.NewScheme(), route)
	controller, err := NewEnvoyGatewayController(client)
	if err != nil {
		t.Fatal(err)
	}
	return controller, RouteRef{Kind: HTTPRouteKind, Namespace: "default", Name: "checkout"}
}

func TestEnvoySetWeightsAndSnapshot(t *testing.T) {
	controller, route := newTestController(t)
	ctx := context.Background()

	if err := controller.Prepare(ctx, route, []string{"checkout-baseline", "checkout-canary"}); err != nil {
		t.Fatal(err)
	}
	if err := controller.SetWeights(ctx, route, Weights{"checkout-baseline": 75, "checkout-canary": 25}); err != nil {
		t.Fatal(err)
	}
	got, err := controller.Snapshot(ctx, route)
	if err != nil {
		t.Fatal(err)
	}
	if got["checkout-baseline"] != 75 || got["checkout-canary"] != 25 {
		t.Fatalf("weights = %+v", got)
	}

	if err := controller.SetWeights(ctx, route, Weights{"checkout-baseline": 75}); err == nil {
		t.Fatal("expected non-100 sum to fail")
	}
	if err := controller.SetWeights(ctx, route, Weights{"missing": 100}); err == nil {
		t.Fatal("expected unknown backend to fail")
	}
	if err := controller.Prepare(ctx, route, []string{"missing"}); err == nil {
		t.Fatal("expected Prepare to reject unknown backend")
	}
}

func TestEnvoyHeaderRouteAddsMissingBackend(t *testing.T) {
	headerRoute, err := NewHeaderRoute(HTTPRouteKind, "default", "checkout-header", "eg", "envoy-gateway", "X-Strata-Track", "canary", "checkout-canary")
	if err != nil {
		t.Fatal(err)
	}
	client := fake.NewSimpleDynamicClient(runtime.NewScheme(), headerRoute)
	controller, err := NewEnvoyGatewayController(client)
	if err != nil {
		t.Fatal(err)
	}
	headerRef := RouteRef{Kind: HTTPRouteKind, Namespace: "default", Name: "checkout-header"}
	// The header route starts with only the canary backend. Pinning it to the
	// baseline must add that backend rather than silently doing nothing.
	if err := controller.SetHeaderRoute(context.Background(), headerRef, "X-Strata-Track", "canary", "checkout-baseline"); err != nil {
		t.Fatal(err)
	}
	obj, err := controller.get(context.Background(), headerRef)
	if err != nil {
		t.Fatal(err)
	}
	refs, err := backendRefs(obj, 0)
	if err != nil {
		t.Fatal(err)
	}
	weights := map[string]int64{}
	for _, ref := range refs {
		weights[ref.name] = ref.weight
	}
	if weights["checkout-baseline"] != 100 || weights["checkout-canary"] != 0 {
		t.Fatalf("weights = %+v", weights)
	}
}

func TestEnvoySwitchAndRollback(t *testing.T) {
	controller, route := newTestController(t)
	ctx := context.Background()

	snapshot, err := controller.Snapshot(ctx, route)
	if err != nil {
		t.Fatal(err)
	}
	if err := controller.Switch(ctx, route, "checkout-baseline", "checkout-canary"); err != nil {
		t.Fatal(err)
	}
	got, _ := controller.Snapshot(ctx, route)
	if got["checkout-baseline"] != 0 || got["checkout-canary"] != 100 {
		t.Fatalf("switch weights = %+v", got)
	}
	if err := controller.Rollback(ctx, route, snapshot); err != nil {
		t.Fatal(err)
	}
	got, _ = controller.Snapshot(ctx, route)
	if got["checkout-baseline"] != 100 || got["checkout-canary"] != 0 {
		t.Fatalf("rollback weights = %+v", got)
	}
}

func TestEnvoyHeaderRouteAndShadow(t *testing.T) {
	controller, route := newTestController(t)
	ctx := context.Background()

	headerRoute, err := NewHeaderRoute(HTTPRouteKind, "default", "checkout-header", "eg", "envoy-gateway", "X-Strata-Track", "canary", "checkout-canary")
	if err != nil {
		t.Fatal(err)
	}
	// The fake client is not shared with newTestController; use a fresh one
	// that contains both routes.
	client := fake.NewSimpleDynamicClient(runtime.NewScheme(), headerRoute)
	controller, err = NewEnvoyGatewayController(client)
	if err != nil {
		t.Fatal(err)
	}
	headerRef := RouteRef{Kind: HTTPRouteKind, Namespace: "default", Name: "checkout-header"}
	if err := controller.SetHeaderRoute(ctx, headerRef, "X-Strata-Track", "canary", "checkout-canary"); err != nil {
		t.Fatal(err)
	}
	obj, err := controller.get(ctx, headerRef)
	if err != nil {
		t.Fatal(err)
	}
	matches, _, _ := unstructured.NestedSlice(obj.Object, "spec", "rules")
	if len(matches) == 0 {
		t.Fatal("header route has no rules")
	}
	rule := matches[0].(map[string]any)
	rawMatches, _, _ := unstructured.NestedSlice(rule, "matches")
	if len(rawMatches) == 0 {
		t.Fatal("header route rule has no matches")
	}
	headerMatch := rawMatches[0].(map[string]any)
	headers := headerMatch["headers"].([]any)
	header := headers[0].(map[string]any)
	if header["name"] != "X-Strata-Track" || header["value"] != "canary" {
		t.Fatalf("header match = %+v", header)
	}

	// Use a fresh client containing the weighted route.
	weighted, err := NewHTTPRoute("default", "checkout", "eg", "envoy-gateway", nil, []Backend{
		{Name: "checkout-baseline", Port: 8080, Weight: 100},
		{Name: "checkout-canary", Port: 8080, Weight: 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	client = fake.NewSimpleDynamicClient(runtime.NewScheme(), weighted)
	controller, _ = NewEnvoyGatewayController(client)
	if err := controller.SetShadow(ctx, route, 5, "checkout-canary", 250*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	obj, err = controller.get(ctx, route)
	if err != nil {
		t.Fatal(err)
	}
	rules, _, _ := unstructured.NestedSlice(obj.Object, "spec", "rules")
	rule = rules[0].(map[string]any)
	filters, _, _ := unstructured.NestedSlice(rule, "filters")
	if len(filters) != 1 {
		t.Fatalf("filters = %+v", filters)
	}
	filter := filters[0].(map[string]any)
	if filter["type"] != "RequestMirror" {
		t.Fatalf("filter = %+v", filter)
	}
}

func TestEnvoyCapabilities(t *testing.T) {
	controller, _ := newTestController(t)
	caps, err := controller.Capabilities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !caps.Weighted || !caps.HeaderRouting || !caps.ShadowMirroring || !caps.AtomicSwitch || !caps.PerRequest {
		t.Fatalf("capabilities = %+v", caps)
	}
	if caps.Provider != "envoy-gateway" {
		t.Fatalf("provider = %q", caps.Provider)
	}
}

func TestEnvoyGRPCShadowUnsupported(t *testing.T) {
	route, err := NewGRPCRoute("default", "grpc", "eg", "envoy-gateway", nil, []Backend{{Name: "a", Weight: 100}})
	if err != nil {
		t.Fatal(err)
	}
	client := fake.NewSimpleDynamicClient(runtime.NewScheme(), route)
	controller, _ := NewEnvoyGatewayController(client)
	ref := RouteRef{Kind: GRPCRouteKind, Namespace: "default", Name: "grpc"}
	if err := controller.SetShadow(context.Background(), ref, 5, "a", time.Second); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("expected ErrUnsupported, got %v", err)
	}
}
