package validator

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/radryc/guardian/internal/compiler/dag"
	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	assetdefs "github.com/radryc/guardian/internal/domain/assets"
	intentdomain "github.com/radryc/guardian/internal/domain/intent"
	"github.com/radryc/guardian/internal/workloadguard"
)

func validateConfigPayloadKeys(payload map[string]string) error {
	used := 0
	for _, key := range []string{"file", "raw", "files"} {
		if strings.TrimSpace(payload[key]) != "" {
			used++
		}
	}
	if used > 1 {
		return fmt.Errorf("payload must use at most one of file, raw, or files")
	}
	return nil
}

func validateIntentAssets(assets []intentdomain.AssetSpec, intentHints []assetdomain.Hint) error {
	assetNames := map[string]struct{}{}
	assetTypes := map[string]string{}
	graph := dag.New()
	orderedAssets := append([]intentdomain.AssetSpec(nil), assets...)
	sort.SliceStable(orderedAssets, func(a, b int) bool { return orderedAssets[a].Name < orderedAssets[b].Name })

	for _, asset := range orderedAssets {
		if asset.Name == "" {
			return fmt.Errorf("asset name is required")
		}
		if !namePattern.MatchString(asset.Name) {
			return fmt.Errorf("invalid asset name %q", asset.Name)
		}
		if asset.Type == "" {
			return fmt.Errorf("asset %q type is required", asset.Name)
		}
		if err := validateRollout(asset); err != nil {
			return err
		}
		for _, group := range asset.FlowMetricGroups {
			trimmed := strings.TrimSpace(group)
			if trimmed == "" {
				return fmt.Errorf("asset %q flowMetricGroups must not contain empty values", asset.Name)
			}
			if !namePattern.MatchString(strings.ReplaceAll(trimmed, "_", "-")) {
				return fmt.Errorf("asset %q has invalid flow metric group %q", asset.Name, group)
			}
		}
		if _, ok := assetdefs.DefinitionFor(asset.Type); !ok {
			return fmt.Errorf("asset %q has unsupported type %q", asset.Name, asset.Type)
		}
		if _, exists := assetNames[asset.Name]; exists {
			return fmt.Errorf("duplicate asset name %q", asset.Name)
		}
		assetNames[asset.Name] = struct{}{}
		assetTypes[asset.Name] = asset.Type
		for provider, logicalPath := range asset.Payload {
			if provider == "" {
				return fmt.Errorf("asset %q payload key is required", asset.Name)
			}
			logicalPath = strings.TrimSpace(logicalPath)
			if logicalPath == "" {
				return fmt.Errorf("asset %q payload[%q] must not be empty", asset.Name, provider)
			}
			if !strings.HasPrefix(logicalPath, "/") {
				return fmt.Errorf("asset %q payload[%q] must be an absolute logical path", asset.Name, provider)
			}
		}
		if asset.Type == assetdomain.TypeCDKStack {
			logicalPath := strings.TrimSpace(asset.Payload["aws"])
			if logicalPath == "" {
				return fmt.Errorf("asset %q (%s): payload.aws is required", asset.Name, asset.Type)
			}
		}
		if asset.Type == assetdomain.TypeK8sResource {
			if strings.TrimSpace(asset.Payload["k8s"]) == "" && strings.TrimSpace(asset.Payload["kubernetes"]) == "" {
				return fmt.Errorf("asset %q (%s): payload.k8s is required", asset.Name, asset.Type)
			}
		}
		if asset.Type == assetdomain.TypeConfig {
			typed, _, err := assetdefs.Decode(assetdomain.Spec{
				Type:       asset.Type,
				Name:       asset.Name,
				DependsOn:  append([]string(nil), asset.DependsOn...),
				Properties: asset.Properties,
			})
			if err != nil {
				return fmt.Errorf("asset %q (%s): %w", asset.Name, asset.Type, err)
			}
			cfg, ok := typed.(*assetdefs.ConfigSpec)
			if !ok {
				return fmt.Errorf("asset %q (%s): internal config spec type mismatch", asset.Name, asset.Type)
			}
			if cfg.Content == "" && len(cfg.Data) == 0 && len(asset.Payload) == 0 {
				return fmt.Errorf("asset %q (%s): requires either property content, property data, or payload", asset.Name, asset.Type)
			}
			if err := validateConfigPayloadKeys(asset.Payload); err != nil {
				return fmt.Errorf("asset %q (%s): %w", asset.Name, asset.Type, err)
			}
		}
		if err := assetdefs.ValidateAssetHints(asset.Hints); err != nil {
			return fmt.Errorf("asset %q: %w", asset.Name, err)
		}
	}
	if err := assetdefs.ValidateIntentHints(intentHints, assetNames); err != nil {
		return err
	}

	ctx := assetdefs.ValidationContext{
		AssetTypes:           assetTypes,
		RequireSecretRefs:    strings.EqualFold(strings.TrimSpace(os.Getenv("GUARDIAN_REQUIRE_SECRET_REFS")), "true"),
		AllowUnsafeWorkloads: workloadguard.UnsafeWorkloadsAllowed(),
	}
	for _, asset := range orderedAssets {
		for _, dep := range asset.DependsOn {
			if _, ok := assetNames[dep]; !ok {
				return fmt.Errorf("asset %q dependsOn unknown asset %q", asset.Name, dep)
			}
		}
		if err := assetdefs.Validate(asset, ctx); err != nil {
			return fmt.Errorf("asset %q (%s): %w", asset.Name, asset.Type, err)
		}
		graph.AddNode(asset.Name, asset.DependsOn)
	}
	if _, err := graph.TopologicalSort(); err != nil {
		return fmt.Errorf("asset dependency graph invalid: %w", err)
	}
	return nil
}

// validateRollout checks the progressive-delivery block while the rollout
// controller is still in its phased implementation. The nested strategy
// details remain open maps so the schema can grow without breaking older
// Guardian binaries; the strategy and traffic controller are enforced.
func validateRollout(asset intentdomain.AssetSpec) error {
	if asset.Rollout == nil {
		return nil
	}
	strategy, _ := asset.Rollout["strategy"].(string)
	strategy = strings.TrimSpace(strategy)
	switch strategy {
	case "canary", "blueGreen", "rolling":
	case "":
		return fmt.Errorf("asset %q rollout.strategy is required", asset.Name)
	default:
		return fmt.Errorf("asset %q rollout.strategy %q must be canary, blueGreen or rolling", asset.Name, strategy)
	}
	if block, ok := asset.Rollout[strategy]; !ok || block == nil {
		return fmt.Errorf("asset %q rollout.%s block is required", asset.Name, strategy)
	}
	if raw, ok := asset.Rollout["traffic"]; ok && raw != nil {
		traffic, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("asset %q rollout.traffic must be a mapping", asset.Name)
		}
		if controller, _ := traffic["controller"].(string); strings.TrimSpace(controller) == "" {
			return fmt.Errorf("asset %q rollout.traffic.controller is required", asset.Name)
		}
	}
	if raw, ok := asset.Rollout["analysis"]; ok && raw != nil {
		analysis, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("asset %q rollout.analysis must be a mapping", asset.Name)
		}
		if gateRaw, ok := analysis["sloGate"]; ok && gateRaw != nil {
			gate, ok := gateRaw.(map[string]any)
			if !ok {
				return fmt.Errorf("asset %q rollout.analysis.sloGate must be a mapping", asset.Name)
			}
			mode, _ := gate["mode"].(string)
			mode = strings.ToLower(strings.TrimSpace(mode))
			switch mode {
			case "", "observe", "enforce":
			default:
				return fmt.Errorf("asset %q rollout.analysis.sloGate.mode %q must be observe or enforce", asset.Name, mode)
			}
		}
	}
	return nil
}
