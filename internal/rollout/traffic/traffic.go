// Package traffic defines the progressive-delivery traffic controller
// contract and an Envoy Gateway implementation.
//
// Envoy Gateway is the preferred Kubernetes data plane for rollouts:
// HTTPRoute/GRPCRoute backendRef weights provide request-level splitting,
// header matches provide pre-switch verification, and RequestMirror provides
// shadow traffic. HAProxy remains a supported fallback behind the same
// Controller interface.
package traffic

import (
	"context"
	"fmt"
	"time"
)

// Capabilities describes what a traffic controller can do.
type Capabilities struct {
	Weighted        bool
	HeaderRouting   bool
	ShadowMirroring bool
	AtomicSwitch    bool
	Drain           bool
	PerRequest      bool
	Provider        string
}

// RouteKind identifies the Gateway API route resource.
type RouteKind string

const (
	// HTTPRouteKind is gateway.networking.k8s.io/v1 HTTPRoute.
	HTTPRouteKind RouteKind = "HTTPRoute"
	// GRPCRouteKind is gateway.networking.k8s.io/v1 GRPCRoute.
	GRPCRouteKind RouteKind = "GRPCRoute"
)

// RouteRef identifies a route rule managed by the rollout controller.
type RouteRef struct {
	Kind      RouteKind
	Namespace string
	Name      string
	// RuleIndex selects spec.rules[N]. Defaults to 0.
	RuleIndex int
}

func (r RouteRef) validate() error {
	if r.Kind != HTTPRouteKind && r.Kind != GRPCRouteKind {
		return fmt.Errorf("traffic: unsupported route kind %q", r.Kind)
	}
	if r.Namespace == "" || r.Name == "" {
		return fmt.Errorf("traffic: route namespace and name are required")
	}
	if r.RuleIndex < 0 {
		return fmt.Errorf("traffic: rule index must be >= 0")
	}
	return nil
}

// Weights maps a backend service name to a percentage (0..100). The sum must
// be 100 when at least one backend is above zero.
type Weights map[string]int

// TrafficController moves traffic between revision tracks.
type TrafficController interface {
	Capabilities(ctx context.Context) (Capabilities, error)
	// Prepare verifies that the route exists and all backend names are known.
	Prepare(ctx context.Context, route RouteRef, backends []string) error
	// SetWeights applies a complete weight snapshot atomically.
	SetWeights(ctx context.Context, route RouteRef, weights Weights) error
	// SetHeaderRoute sends matching L7 traffic to one track.
	SetHeaderRoute(ctx context.Context, route RouteRef, header, value, backend string) error
	// SetShadow mirrors a percentage of traffic to a backend.
	SetShadow(ctx context.Context, route RouteRef, percent int, backend string, timeout time.Duration) error
	// Switch moves 100% of traffic from one backend to another.
	Switch(ctx context.Context, route RouteRef, from, to string) error
	// Drain is a no-op for most L7 controllers; the rollout coordinator scales
	// the workload after traffic reaches zero.
	Drain(ctx context.Context, route RouteRef, backend string, deadline time.Duration) error
	// Snapshot returns the current backend weights.
	Snapshot(ctx context.Context, route RouteRef) (Weights, error)
	// Rollback restores a snapshot.
	Rollback(ctx context.Context, route RouteRef, snapshot Weights) error
}
