package main

import (
	"context"
	"flag"
	"fmt"
	"strconv"
	"strings"

	"github.com/radryc/guardian/internal/cli/command"
	"github.com/radryc/guardian/internal/cli/output"
	kubernetesdriver "github.com/radryc/guardian/internal/pusher/drivers/kubernetes"
	"github.com/radryc/guardian/internal/rollout/traffic"
)

func rolloutWeightsCommand(printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("rollout weights", flag.ContinueOnError)
	flags.SetOutput(ioDiscard{})
	kubeconfig := flags.String("kubeconfig", "", "kubeconfig path (default in-cluster or ~/.kube/config)")
	contextName := flags.String("context", "", "kubeconfig context")
	kind := flags.String("kind", "HTTPRoute", "HTTPRoute or GRPCRoute")
	namespace := flags.String("namespace", "", "route namespace")
	name := flags.String("name", "", "route name")
	rule := flags.Int("rule", 1, "spec.rules index for the weighted rule")
	weights := flags.String("weights", "baseline=100,canary=0", "comma-separated backend=weight pairs summing to 100")
	return &command.Command{Description: "Set Envoy Gateway route weights", Flags: flags, Run: func(ctx context.Context, _ []string) error {
		ref, err := rolloutRouteRef(*kind, *namespace, *name, *rule)
		if err != nil {
			return err
		}
		parsed, err := parseWeights(*weights)
		if err != nil {
			return err
		}
		client, err := kubernetesdriver.NewDynamicClient(*kubeconfig, *contextName)
		if err != nil {
			return err
		}
		controller, err := traffic.NewEnvoyGatewayController(client)
		if err != nil {
			return err
		}
		if err := controller.SetWeights(ctx, ref, parsed); err != nil {
			return err
		}
		printer.PrintText("applied %s/%s rule %d: %v\n", ref.Namespace, ref.Name, ref.RuleIndex, parsed)
		return nil
	}}
}

func rolloutSwitchCommand(printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("rollout switch", flag.ContinueOnError)
	flags.SetOutput(ioDiscard{})
	kubeconfig := flags.String("kubeconfig", "", "kubeconfig path")
	contextName := flags.String("context", "", "kubeconfig context")
	kind := flags.String("kind", "HTTPRoute", "HTTPRoute or GRPCRoute")
	namespace := flags.String("namespace", "", "route namespace")
	name := flags.String("name", "", "route name")
	rule := flags.Int("rule", 1, "spec.rules index for the weighted rule")
	from := flags.String("from", "blue", "source backend")
	to := flags.String("to", "green", "target backend")
	return &command.Command{Description: "Atomically switch 100% of traffic between backends", Flags: flags, Run: func(ctx context.Context, _ []string) error {
		ref, err := rolloutRouteRef(*kind, *namespace, *name, *rule)
		if err != nil {
			return err
		}
		client, err := kubernetesdriver.NewDynamicClient(*kubeconfig, *contextName)
		if err != nil {
			return err
		}
		controller, err := traffic.NewEnvoyGatewayController(client)
		if err != nil {
			return err
		}
		if err := controller.Switch(ctx, ref, *from, *to); err != nil {
			return err
		}
		printer.PrintText("switched %s/%s rule %d: %s -> %s\n", ref.Namespace, ref.Name, ref.RuleIndex, *from, *to)
		return nil
	}}
}

func rolloutHeaderCommand(printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("rollout header", flag.ContinueOnError)
	flags.SetOutput(ioDiscard{})
	kubeconfig := flags.String("kubeconfig", "", "kubeconfig path")
	contextName := flags.String("context", "", "kubeconfig context")
	kind := flags.String("kind", "HTTPRoute", "HTTPRoute or GRPCRoute")
	namespace := flags.String("namespace", "", "route namespace")
	name := flags.String("name", "", "header route name")
	rule := flags.Int("rule", 0, "spec.rules index for the header rule")
	header := flags.String("header", "X-Strata-Track", "header name")
	value := flags.String("value", "canary", "header value")
	backend := flags.String("backend", "canary", "backend to pin")
	return &command.Command{Description: "Pin a header-matching route to one backend", Flags: flags, Run: func(ctx context.Context, _ []string) error {
		ref, err := rolloutRouteRef(*kind, *namespace, *name, *rule)
		if err != nil {
			return err
		}
		client, err := kubernetesdriver.NewDynamicClient(*kubeconfig, *contextName)
		if err != nil {
			return err
		}
		controller, err := traffic.NewEnvoyGatewayController(client)
		if err != nil {
			return err
		}
		if err := controller.SetHeaderRoute(ctx, ref, *header, *value, *backend); err != nil {
			return err
		}
		printer.PrintText("pinned %s=%s to %s on %s/%s rule %d\n", *header, *value, *backend, ref.Namespace, ref.Name, ref.RuleIndex)
		return nil
	}}
}

func rolloutRouteRef(kind, namespace, name string, rule int) (traffic.RouteRef, error) {
	if strings.TrimSpace(namespace) == "" || strings.TrimSpace(name) == "" {
		return traffic.RouteRef{}, fmt.Errorf("--namespace and --name are required")
	}
	var routeKind traffic.RouteKind
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "httproute", "http":
		routeKind = traffic.HTTPRouteKind
	case "grpcroute", "grpc":
		routeKind = traffic.GRPCRouteKind
	default:
		return traffic.RouteRef{}, fmt.Errorf("--kind must be HTTPRoute or GRPCRoute")
	}
	if rule < 0 {
		return traffic.RouteRef{}, fmt.Errorf("--rule must be >= 0")
	}
	return traffic.RouteRef{Kind: routeKind, Namespace: strings.TrimSpace(namespace), Name: strings.TrimSpace(name), RuleIndex: rule}, nil
}

func parseWeights(raw string) (traffic.Weights, error) {
	out := traffic.Weights{}
	for _, pair := range strings.Split(raw, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		parts := strings.SplitN(pair, "=", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid weight %q (want backend=weight)", pair)
		}
		weight, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil {
			return nil, fmt.Errorf("invalid weight value %q: %w", parts[1], err)
		}
		out[strings.TrimSpace(parts[0])] = weight
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("at least one weight is required")
	}
	return out, nil
}
