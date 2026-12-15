package validator

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	intentdomain "github.com/radryc/guardian/internal/domain/intent"
	partitiondomain "github.com/radryc/guardian/internal/domain/partition"
	targetdomain "github.com/radryc/guardian/internal/domain/target"
	policy "github.com/radryc/monofs/pkg/authz/policy"
	"github.com/reugn/go-quartz/quartz"
)

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

func ValidatePartition(p *partitiondomain.Partition) error {
	if p == nil {
		return fmt.Errorf("partition is nil")
	}
	if !namePattern.MatchString(p.Metadata.Name) {
		return fmt.Errorf("invalid partition name %q", p.Metadata.Name)
	}
	switch p.Spec.DeletionPolicy {
	case "", "orphan", "destroy":
	default:
		return fmt.Errorf("invalid deletionPolicy %q", p.Spec.DeletionPolicy)
	}
	switch p.Spec.Reconciliation.Mode {
	case "", "auto", "manual", "readonly":
	default:
		return fmt.Errorf("invalid reconciliation mode %q", p.Spec.Reconciliation.Mode)
	}
	if p.Spec.Reconciliation.Interval != "" {
		if err := validateInterval(p.Spec.Reconciliation.Interval); err != nil {
			return err
		}
	}
	switch p.Spec.Defaults.Observability.AutoInstrument {
	case "", "otelc", "none":
	default:
		return fmt.Errorf("invalid observability autoInstrument %q", p.Spec.Defaults.Observability.AutoInstrument)
	}
	switch p.Spec.Defaults.Observability.CloudWatch {
	case "", "auto", "true", "false":
	default:
		return fmt.Errorf("invalid observability cloudwatch %q", p.Spec.Defaults.Observability.CloudWatch)
	}
	switch p.Spec.Defaults.Observability.Instrumentation {
	case "", "auto", "env", "sidecar", "gateway", "collector":
	default:
		return fmt.Errorf("invalid observability instrumentation %q", p.Spec.Defaults.Observability.Instrumentation)
	}
	if interval := p.Spec.Defaults.Probes.Interval; interval != "" {
		parsed, err := time.ParseDuration(interval)
		if err != nil || parsed <= 0 {
			return fmt.Errorf("invalid probe interval %q", interval)
		}
	}
	if timeout := p.Spec.Defaults.Probes.Timeout; timeout != "" {
		parsed, err := time.ParseDuration(timeout)
		if err != nil || parsed <= 0 {
			return fmt.Errorf("invalid probe timeout %q", timeout)
		}
	}
	if retries := p.Spec.Defaults.Probes.Retries; retries != nil && *retries < 0 {
		return fmt.Errorf("invalid probe retries %d", *retries)
	}
	if maxTargets := p.Spec.Defaults.Probes.MaxTargets; maxTargets != nil && *maxTargets < 1 {
		return fmt.Errorf("invalid probe maxTargets %d", *maxTargets)
	}
	for _, port := range p.Spec.Defaults.Probes.TCPPorts {
		if port <= 0 || port > 65535 {
			return fmt.Errorf("invalid probe TCP port %d", port)
		}
	}
	if p.Spec.Quota != nil {
		if err := policy.ValidateQuota(*p.Spec.Quota); err != nil {
			return fmt.Errorf("invalid quota: %w", err)
		}
	}
	if err := validateCapacityBinding(p); err != nil {
		return err
	}
	return nil
}

func atlasPoolsEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("GUARDIAN_ATLAS_POOLS_ENABLED"))) {
	case "1", "true", "yes", "on", "enabled":
		return true
	default:
		return false
	}
}

func validateCapacityBinding(p *partitiondomain.Partition) error {
	binding := p.Spec.Defaults.Capacity
	if binding == nil {
		return nil
	}
	if !atlasPoolsEnabled() {
		return fmt.Errorf("defaults.capacity requires GUARDIAN_ATLAS_POOLS_ENABLED=true")
	}
	if strings.TrimSpace(binding.PoolSet) == "" {
		return fmt.Errorf("defaults.capacity.poolSet is required")
	}
	if binding.MinWarmPerSpillPool != nil && *binding.MinWarmPerSpillPool < 0 {
		return fmt.Errorf("defaults.capacity.minWarmPerSpillPool must be non-negative")
	}
	if binding.MaxHourlySpendUSD < 0 {
		return fmt.Errorf("defaults.capacity.maxHourlySpendUsd must be non-negative")
	}
	if binding.Strategy != "" && binding.Strategy != "locality-first-waterfall" {
		return fmt.Errorf("invalid defaults.capacity.strategy %q", binding.Strategy)
	}
	if binding.VersionSkewPolicy != "" && binding.VersionSkewPolicy != "strict" && binding.VersionSkewPolicy != "allow-previous" {
		return fmt.Errorf("invalid defaults.capacity.versionSkewPolicy %q", binding.VersionSkewPolicy)
	}
	if strings.TrimSpace(p.Spec.Defaults.TargetPusher) != "" {
		// A static targetPusher conflicts with poolSet fan-out unless the
		// partition explicitly asks for an override (for migration/testing).
		allow := strings.EqualFold(p.Metadata.Labels["atlas.strata.io/allow-capacity-override"], "true") ||
			strings.EqualFold(p.Spec.Labels["atlas.strata.io/allow-capacity-override"], "true") ||
			strings.EqualFold(p.Metadata.Labels["guardian.strata.io/allow-capacity-override"], "true")
		if !allow {
			return fmt.Errorf("defaults.capacity.poolSet conflicts with defaults.targetPusher; set atlas.strata.io/allow-capacity-override=true to override")
		}
	}
	return nil
}

func ValidateIntent(i *intentdomain.Intent, knownIntents []string, knownPushers []string) error {
	if i == nil {
		return fmt.Errorf("intent is nil")
	}
	if !namePattern.MatchString(i.Metadata.Name) {
		return fmt.Errorf("invalid intent name %q", i.Metadata.Name)
	}
	switch i.Spec.IntentType {
	case "", intentdomain.TypeStandard:
	case intentdomain.TypeObserved:
		if !isAWSPusher(i.Spec.TargetPusher) {
			return fmt.Errorf("intentType %q requires an AWS targetPusher", intentdomain.TypeObserved)
		}
	default:
		return fmt.Errorf("unsupported intentType %q", i.Spec.IntentType)
	}
	switch i.Spec.Implementation {
	case "", intentdomain.ImplementationNative:
		if strings.EqualFold(strings.TrimSpace(os.Getenv("GUARDIAN_NATIVE_AWS_STRICT")), "true") && isAWSPusher(i.Spec.TargetPusher) {
			for _, asset := range i.Spec.Assets {
				switch asset.Type {
				case assetdomain.TypeDatabase, assetdomain.TypeSQLDatabase, assetdomain.TypeVolume,
					assetdomain.TypeNetwork, assetdomain.TypeLoadBalancer, assetdomain.TypeObjectStore:
					return fmt.Errorf("asset %q type %q is experimental with implementation native; use implementation: cdk or set GUARDIAN_NATIVE_AWS_STRICT=false", asset.Name, asset.Type)
				}
			}
		}
	case intentdomain.ImplementationCDK:
		if i.Spec.IntentType == intentdomain.TypeObserved {
			return fmt.Errorf("implementation %q is not supported for observed intents", intentdomain.ImplementationCDK)
		}
		if !isAWSPusher(i.Spec.TargetPusher) {
			return fmt.Errorf("implementation %q requires an AWS targetPusher", intentdomain.ImplementationCDK)
		}
	default:
		return fmt.Errorf("unsupported implementation %q", i.Spec.Implementation)
	}

	knownIntentSet := toSet(knownIntents)
	for _, join := range i.Spec.Joins {
		if _, ok := knownIntentSet[join]; !ok {
			return fmt.Errorf("join %q references unknown intent", join)
		}
	}

	if len(knownPushers) > 0 && i.Spec.TargetPusher != "" {
		if _, ok := toSet(knownPushers)[i.Spec.TargetPusher]; !ok {
			return fmt.Errorf("targetPusher %q is not known", i.Spec.TargetPusher)
		}
	}
	if err := validateTargetPlacement(i.Spec.TargetPusher, i.Spec.Target); err != nil {
		return err
	}
	return validateIntentAssets(i.Spec.Assets, i.Spec.Hints)
}

func toSet(values []string) map[string]struct{} {
	out := make(map[string]struct{}, len(values))
	for _, value := range values {
		out[value] = struct{}{}
	}
	return out
}

func isAWSPusher(targetPusher string) bool {
	return strings.Contains(strings.ToLower(strings.TrimSpace(targetPusher)), "aws")
}

func validateTargetPlacement(targetPusher string, placement targetdomain.Placement) error {
	name := strings.ToLower(strings.TrimSpace(targetPusher))
	switch {
	case strings.Contains(name, "k8s") || strings.Contains(name, "kubernetes"):
		if strings.TrimSpace(placement.Cluster) == "" {
			return fmt.Errorf("target.cluster is required for pusher %q", targetPusher)
		}
	case strings.Contains(name, "docker"):
		if strings.TrimSpace(placement.Cluster) == "" {
			return fmt.Errorf("target.cluster is required for pusher %q", targetPusher)
		}
	case isAWSPusher(name):
		if strings.TrimSpace(placement.Region) == "" {
			return fmt.Errorf("target.region is required for pusher %q", targetPusher)
		}
		if strings.TrimSpace(placement.Account) == "" {
			return fmt.Errorf("target.account is required for pusher %q", targetPusher)
		}
	default:
		if strings.TrimSpace(placement.Cluster) == "" &&
			strings.TrimSpace(placement.Namespace) == "" &&
			strings.TrimSpace(placement.Region) == "" &&
			strings.TrimSpace(placement.Account) == "" {
			return fmt.Errorf("target placement is required")
		}
	}
	return nil
}

// validateInterval accepts either a positive Go duration ("10m", "1h30m") or a
// quartz cron expression ("0 0/10 * * * ?").
func validateInterval(s string) error {
	if _, err := quartz.NewCronTrigger(s); err == nil {
		return nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid reconciliation interval %q: must be a Go duration or quartz cron expression", s)
	}
	if d <= 0 {
		return fmt.Errorf("reconciliation interval must be positive, got %q", s)
	}
	return nil
}
