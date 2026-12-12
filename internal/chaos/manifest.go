package chaos

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// ChaosMeshManifest renders the Chaos Mesh custom resource for an experiment.
// The Guardian worker applies this through the Kubernetes pusher (or kubectl in
// the CLI) and reaps it after the fault duration.
func ChaosMeshManifest(e Experiment) ([]byte, error) {
	if err := e.Validate(); err != nil {
		return nil, err
	}
	namespace := strings.TrimSpace(e.Target.Labels["namespace"])
	if namespace == "" {
		namespace = strings.TrimSpace(e.Partition)
	}
	labels := map[string]string{}
	for key, value := range e.Target.Labels {
		if key == "namespace" {
			continue
		}
		labels[key] = value
	}
	selector := map[string]any{
		"namespaces": []string{namespace},
	}
	if len(labels) > 0 {
		selector["labelSelectors"] = labels
	}
	metadata := map[string]any{
		"name":      e.ID,
		"namespace": namespace,
		"labels": map[string]string{
			"guardian.strata/chaos":     "true",
			"guardian.strata/tenant":    e.Tenant,
			"guardian.strata/partition": e.Partition,
		},
	}
	spec := map[string]any{
		"selector": selector,
		"mode":     "fixed",
		"value":    fmt.Sprintf("%d", e.Target.MaxAffected),
		"duration": e.Fault.Duration,
	}
	var kind string
	switch e.Fault.Type {
	case FaultPodKill, FaultPodFailure:
		kind = "PodChaos"
		spec["action"] = string(e.Fault.Type)
	case FaultNetworkDelay, FaultNetworkLoss:
		kind = "NetworkChaos"
		if e.Fault.Type == FaultNetworkDelay {
			spec["action"] = "delay"
			spec["delay"] = map[string]string{
				"latency":     defaultString(e.Fault.Parameters["latency"], "100ms"),
				"jitter":      defaultString(e.Fault.Parameters["jitter"], "0ms"),
				"correlation": defaultString(e.Fault.Parameters["correlation"], "0"),
			}
		} else {
			spec["action"] = "loss"
			spec["loss"] = map[string]string{
				"loss":        defaultString(e.Fault.Parameters["loss"], "50"),
				"correlation": defaultString(e.Fault.Parameters["correlation"], "0"),
			}
		}
		spec["direction"] = defaultString(e.Fault.Parameters["direction"], "to")
	case FaultCPUStress, FaultMemoryStress:
		kind = "StressChaos"
		stressors := map[string]any{}
		if e.Fault.Type == FaultCPUStress {
			stressors["cpu"] = map[string]string{
				"workers": defaultString(e.Fault.Parameters["workers"], "1"),
				"load":    defaultString(e.Fault.Parameters["load"], "100"),
			}
		} else {
			stressors["memory"] = map[string]string{
				"workers": defaultString(e.Fault.Parameters["workers"], "1"),
				"size":    defaultString(e.Fault.Parameters["size"], "256MB"),
			}
		}
		spec["stressors"] = stressors
	case FaultHTTPAbort:
		kind = "HTTPChaos"
		spec["action"] = "abort"
		spec["target"] = "Request"
		spec["port"] = defaultString(e.Fault.Parameters["port"], "80")
		spec["path"] = defaultString(e.Fault.Parameters["path"], "*")
		spec["method"] = defaultString(e.Fault.Parameters["method"], "GET")
	default:
		return nil, fmt.Errorf("chaos: unsupported fault %q", e.Fault.Type)
	}
	doc := map[string]any{
		"apiVersion": "chaos-mesh.org/v1alpha1",
		"kind":       kind,
		"metadata":   metadata,
		"spec":       spec,
	}
	return yaml.Marshal(doc)
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}
