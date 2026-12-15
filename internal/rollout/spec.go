package rollout

import (
	"fmt"
	"strings"
	"time"

	"github.com/radryc/guardian/internal/rollout/traffic"
)

// ParseSpec converts the open `rollout` map from an intent asset into a Spec.
func ParseSpec(partition, intent, asset string, cfg map[string]any, workload Workload, fromImage, toImage string) (Spec, error) {
	if cfg == nil {
		return Spec{}, fmt.Errorf("rollout: missing rollout configuration")
	}
	strategy := Strategy(stringValue(cfg, "strategy"))
	if strategy == "" {
		return Spec{}, fmt.Errorf("rollout: strategy is required")
	}
	spec := Spec{
		Partition:        partition,
		Intent:           intent,
		Asset:            asset,
		Strategy:         strategy,
		Workload:         workload,
		FromRevision:     fromImage,
		ToRevision:       toImage,
		CanaryReplicas:   1,
		GreenReplicas:    1,
		ProgressDeadline: 45 * time.Minute,
		WarmupDelay:      45 * time.Second,
		PostSwitchBake:   10 * time.Minute,
	}
	if common := mapValue(cfg, "common"); common != nil {
		spec.ProgressDeadline = durationValue(common, "progressDeadline", spec.ProgressDeadline)
		spec.WarmupDelay = durationValue(common, "warmupDelay", spec.WarmupDelay)
		spec.RetainBlueFor = durationValue(common, "retainBlueFor", spec.RetainBlueFor)
	}
	spec.ProgressDeadline = durationValue(cfg, "progressDeadline", spec.ProgressDeadline)
	spec.WarmupDelay = durationValue(cfg, "warmupDelay", spec.WarmupDelay)

	if trafficCfg := mapValue(cfg, "traffic"); trafficCfg != nil {
		spec.Traffic = TrafficPlan{
			Controller:  stringValue(trafficCfg, "controller"),
			Route:       routeRef(mapValue(trafficCfg, "route"), 1),
			HeaderRoute: routeRef(mapValue(trafficCfg, "headerRoute"), 0),
		}
		if backends := mapValue(trafficCfg, "backends"); backends != nil {
			spec.Traffic.BaselineBackend = stringValue(backends, "baseline")
			spec.Traffic.CanaryBackend = stringValue(backends, "canary")
			spec.Traffic.BlueBackend = stringValue(backends, "blue")
			spec.Traffic.GreenBackend = stringValue(backends, "green")
		}
		if header := mapValue(trafficCfg, "headerRouting"); header != nil {
			spec.Traffic.HeaderName = stringValue(header, "header")
			spec.Traffic.HeaderValue = stringValue(header, "value")
		}
		if shadow := mapValue(trafficCfg, "shadow"); shadow != nil && boolValue(shadow, "enabled") {
			spec.Traffic.ShadowPercent = intValue(shadow, "percent", 0)
			spec.Traffic.ShadowTimeout = durationValue(shadow, "timeoutMs", 250*time.Millisecond)
			if timeoutMs := intValue(shadow, "timeoutMs", 0); timeoutMs > 0 {
				spec.Traffic.ShadowTimeout = time.Duration(timeoutMs) * time.Millisecond
			}
		}
	}

	switch strategy {
	case StrategyCanary:
		canaryCfg := mapValue(cfg, "canary")
		if canaryCfg == nil {
			return Spec{}, fmt.Errorf("rollout: canary block is required")
		}
		spec.CanaryReplicas = intValue(canaryCfg, "canaryReplicas", 1)
		steps, err := parseSteps(canaryCfg["steps"])
		if err != nil {
			return Spec{}, err
		}
		spec.Steps = steps

	case StrategyBlueGreen:
		bgCfg := mapValue(cfg, "blueGreen")
		if bgCfg == nil {
			return Spec{}, fmt.Errorf("rollout: blueGreen block is required")
		}
		spec.GreenReplicas = intValue(bgCfg, "greenReplicas", 1)
		spec.RetainBlueFor = durationValue(bgCfg, "retainBlueFor", spec.RetainBlueFor)
		if cleanupCfg := mapValue(bgCfg, "cleanup"); cleanupCfg != nil {
			spec.RetainBlueFor = durationValue(cleanupCfg, "retainBlueFor", spec.RetainBlueFor)
		}
		if preSwitchCfg := mapValue(bgCfg, "preSwitch"); preSwitchCfg != nil {
			switch header := preSwitchCfg["headerRouting"].(type) {
			case bool:
				if header && spec.Traffic.HeaderName == "" {
					spec.Traffic.HeaderName = "X-Strata-Track"
					spec.Traffic.HeaderValue = "green"
				}
			case map[string]any:
				spec.Traffic.HeaderName = stringValue(header, "header")
				spec.Traffic.HeaderValue = stringValue(header, "value")
			}
			if shadow := mapValue(preSwitchCfg, "shadow"); shadow != nil && boolValue(shadow, "enabled") {
				spec.Traffic.ShadowPercent = intValue(shadow, "percent", 0)
				if timeoutMs := intValue(shadow, "timeoutMs", 0); timeoutMs > 0 {
					spec.Traffic.ShadowTimeout = time.Duration(timeoutMs) * time.Millisecond
				}
			}
		}
		if switchCfg := mapValue(bgCfg, "switch"); switchCfg != nil {
			spec.PostSwitchBake = durationValue(switchCfg, "postSwitchBake", spec.PostSwitchBake)
			spec.RetainBlueFor = durationValue(switchCfg, "retainBlueFor", spec.RetainBlueFor)
		}

	case StrategyRolling:
		rollingCfg := mapValue(cfg, "rolling")
		if rollingCfg == nil {
			return Spec{}, fmt.Errorf("rollout: rolling block is required")
		}
		spec.Rolling = RollingPlan{
			Mode:             stringValue(rollingCfg, "mode"),
			MaxSurge:         stringValue(rollingCfg, "maxSurge"),
			MaxUnavailable:   stringValue(rollingCfg, "maxUnavailable"),
			BatchSize:        intValue(rollingCfg, "batchSize", 1),
			AnalysisPerBatch: boolValue(rollingCfg, "analysisPerBatch"),
		}
	}

	if analysisCfg := mapValue(cfg, "analysis"); analysisCfg != nil {
		spec.Analysis = AnalysisPolicy{
			Interval:           durationValue(analysisCfg, "interval", 30*time.Second),
			WarmupDelay:        durationValue(analysisCfg, "warmupDelay", spec.WarmupDelay),
			MinSamples:         intValue(analysisCfg, "minSamples", 0),
			FailureThreshold:   intValue(analysisCfg, "failureThreshold", 2),
			SuccessThreshold:   intValue(analysisCfg, "successThreshold", 1),
			OnMissingData:      stringValue(analysisCfg, "onMissingData"),
			InsufficientAction: stringValue(analysisCfg, "insufficientSamplesAction"),
		}
		if metrics, ok := analysisCfg["metrics"].([]any); ok {
			for _, raw := range metrics {
				entry, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				spec.Analysis.Queries = append(spec.Analysis.Queries, AnalysisQuery{
					Name:              stringValue(entry, "name"),
					Query:             stringValue(entry, "query"),
					MaxDeviationRatio: floatValue(entry, "maxDeviationRatio", 1),
					HardCap:           floatValue(entry, "hardCap", 0),
					MinValue:          floatValue(entry, "minValue", 0),
				})
			}
		}
		if gateCfg := mapValue(analysisCfg, "sloGate"); gateCfg != nil {
			mode := strings.ToLower(strings.TrimSpace(stringValue(gateCfg, "mode")))
			if mode == "" {
				mode = "observe"
			}
			spec.Analysis.SLOGate = &SLOGatePolicy{
				SLOID:      strings.TrimSpace(stringValue(gateCfg, "sloId")),
				Mode:       mode,
				RequireSLO: boolValue(gateCfg, "requireSLO"),
			}
		}
	}
	return spec, nil
}

func parseSteps(raw any) ([]Step, error) {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil, fmt.Errorf("rollout: canary.steps must be a non-empty list")
	}
	steps := make([]Step, 0, len(items))
	for i, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("rollout: canary.steps[%d] must be a mapping", i)
		}
		step := Step{Weight: intValue(entry, "setWeight", 0)}
		if pause := mapValue(entry, "pause"); pause != nil {
			step.Pause = durationValue(pause, "duration", 0)
			step.ManualApproval = boolValue(pause, "manualApproval")
		}
		steps = append(steps, step)
	}
	return steps, nil
}

func routeRef(cfg map[string]any, defaultRule int) traffic.RouteRef {
	if cfg == nil {
		return traffic.RouteRef{RuleIndex: defaultRule}
	}
	kind := traffic.RouteKind(stringValue(cfg, "kind"))
	if kind == "" {
		kind = traffic.HTTPRouteKind
	}
	return traffic.RouteRef{
		Kind:      kind,
		Namespace: stringValue(cfg, "namespace"),
		Name:      stringValue(cfg, "name"),
		RuleIndex: intValue(cfg, "ruleIndex", defaultRule),
	}
}

func mapValue(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	value, ok := m[key]
	if !ok {
		return nil
	}
	switch typed := value.(type) {
	case map[string]any:
		return typed
	case map[any]any:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			out[fmt.Sprint(k)] = v
		}
		return out
	default:
		return nil
	}
}

func stringValue(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	value, ok := m[key]
	if !ok {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func intValue(m map[string]any, key string, fallback int) int {
	if m == nil {
		return fallback
	}
	value, ok := m[key]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case string:
		var parsed int
		if _, err := fmt.Sscanf(strings.TrimSpace(typed), "%d", &parsed); err == nil {
			return parsed
		}
	}
	return fallback
}

func floatValue(m map[string]any, key string, fallback float64) float64 {
	if m == nil {
		return fallback
	}
	value, ok := m[key]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case float64:
		return typed
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	case string:
		var parsed float64
		if _, err := fmt.Sscanf(strings.TrimSpace(typed), "%f", &parsed); err == nil {
			return parsed
		}
	}
	return fallback
}

func boolValue(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	value, ok := m[key]
	if !ok {
		return false
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "true")
	default:
		return false
	}
}

func durationValue(m map[string]any, key string, fallback time.Duration) time.Duration {
	if m == nil {
		return fallback
	}
	value, ok := m[key]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case string:
		if parsed, err := time.ParseDuration(strings.TrimSpace(typed)); err == nil {
			return parsed
		}
		if key == "timeoutMs" {
			var ms int
			if _, err := fmt.Sscanf(strings.TrimSpace(typed), "%d", &ms); err == nil {
				return time.Duration(ms) * time.Millisecond
			}
		}
	case int:
		if key == "timeoutMs" {
			return time.Duration(typed) * time.Millisecond
		}
	case int64:
		if key == "timeoutMs" {
			return time.Duration(typed) * time.Millisecond
		}
	}
	return fallback
}
