package chaos

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// AWSFISExperimentTemplate renders an AWS Fault Injection Service experiment
// template from the same experiment model used for Chaos Mesh. The template is
// fed to `aws fis create-experiment-template --cli-input-json`.
//
// The IAM role and CloudWatch alarm are install-specific; they are read from
// fault parameters (roleArn, stopAlarmArn) so the experiment document stays
// portable.
func AWSFISExperimentTemplate(e Experiment) ([]byte, error) {
	if err := e.Validate(); err != nil {
		return nil, err
	}
	action, ok := awsFISAction(e.Fault.Type)
	if !ok {
		return nil, fmt.Errorf("chaos: fault %q has no AWS FIS action", e.Fault.Type)
	}
	namespace := strings.TrimSpace(e.Target.Labels["namespace"])
	if namespace == "" {
		namespace = strings.TrimSpace(e.Partition)
	}
	targetParams := map[string]string{
		"namespace": namespace,
	}
	if cluster := strings.TrimSpace(e.Fault.Parameters["cluster"]); cluster != "" {
		targetParams["cluster"] = cluster
	}
	if selector := labelSelector(e.Target.Labels); selector != "" {
		targetParams["labelSelector"] = selector
	}
	actionParams := map[string]string{}
	switch e.Fault.Type {
	case FaultNetworkDelay:
		actionParams["duration"] = durationISO(e.Fault.Duration)
		actionParams["latency"] = defaultString(e.Fault.Parameters["latency"], "100ms")
	case FaultNetworkLoss:
		actionParams["duration"] = durationISO(e.Fault.Duration)
		actionParams["lossPercent"] = defaultString(e.Fault.Parameters["loss"], "50")
	default:
		actionParams["duration"] = durationISO(e.Fault.Duration)
	}
	template := map[string]any{
		"description": fmt.Sprintf("strata chaos %s (%s)", e.ID, e.Fault.Type),
		"targets": map[string]any{
			"strata-targets": map[string]any{
				"resourceType":  "aws:eks:pod",
				"selectionMode": fmt.Sprintf("COUNT(%d)", e.Target.MaxAffected),
				"parameters":    targetParams,
			},
		},
		"actions": map[string]any{
			"fault": map[string]any{
				"actionId":   action,
				"parameters": actionParams,
				"targets":    map[string]string{"Targets": "strata-targets"},
			},
		},
		"stopConditions": []map[string]string{},
		"tags": map[string]string{
			"guardian.strata/chaos":     "true",
			"guardian.strata/partition": e.Partition,
			"guardian.strata/tenant":    e.Tenant,
		},
	}
	if role := strings.TrimSpace(e.Fault.Parameters["roleArn"]); role != "" {
		template["roleArn"] = role
	}
	if alarm := strings.TrimSpace(e.Fault.Parameters["stopAlarmArn"]); alarm != "" {
		template["stopConditions"] = []map[string]string{{
			"source": "aws:cloudwatch:alarm",
			"value":  alarm,
		}}
	}
	data, err := json.MarshalIndent(template, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func awsFISAction(fault FaultType) (string, bool) {
	switch fault {
	case FaultPodKill, FaultPodFailure:
		return "aws:eks:pod-delete", true
	case FaultNetworkDelay:
		return "aws:eks:pod-network-latency", true
	case FaultNetworkLoss:
		return "aws:eks:pod-network-packet-loss", true
	case FaultCPUStress:
		return "aws:eks:pod-cpu-stress", true
	case FaultMemoryStress:
		return "aws:eks:pod-memory-stress", true
	}
	return "", false
}

func durationISO(raw string) string {
	// AWS FIS takes ISO-8601 durations; the experiment model uses Go
	// durations. Convert the common minute/second forms.
	raw = strings.TrimSpace(raw)
	if strings.HasSuffix(raw, "m") {
		return "PT" + strings.TrimSuffix(raw, "m") + "M"
	}
	if strings.HasSuffix(raw, "s") {
		return "PT" + strings.TrimSuffix(raw, "s") + "S"
	}
	return "PT5M"
}

func labelSelector(labels map[string]string) string {
	keys := make([]string, 0, len(labels))
	for key := range labels {
		if key != "namespace" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%s", key, labels[key]))
	}
	return strings.Join(parts, ",")
}
