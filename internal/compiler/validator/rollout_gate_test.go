package validator

import (
	"testing"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	intentdomain "github.com/radryc/guardian/internal/domain/intent"
)

func TestValidateRolloutSLOGate(t *testing.T) {
	asset := intentdomain.AssetSpec{Name: "app", Type: assetdomain.TypeCompute}
	asset.Rollout = map[string]any{
		"strategy": "canary",
		"traffic":  map[string]any{"controller": "envoy-gateway"},
		"canary":   map[string]any{"steps": []any{}},
		"analysis": map[string]any{"sloGate": map[string]any{"sloId": "slo-1", "mode": "observe"}},
	}
	if err := validateRollout(asset); err != nil {
		t.Fatalf("valid gate rejected: %v", err)
	}
	asset.Rollout["analysis"] = map[string]any{"sloGate": map[string]any{"mode": "enforce", "requireSLO": true}}
	if err := validateRollout(asset); err != nil {
		t.Fatalf("default mode gate rejected: %v", err)
	}
	asset.Rollout["analysis"] = map[string]any{"sloGate": map[string]any{"mode": "sometimes"}}
	if err := validateRollout(asset); err == nil {
		t.Fatal("invalid gate mode should fail")
	}
	asset.Rollout["analysis"] = "bad"
	if err := validateRollout(asset); err == nil {
		t.Fatal("non-mapping analysis should fail")
	}
	asset.Rollout["analysis"] = map[string]any{"sloGate": "bad"}
	if err := validateRollout(asset); err == nil {
		t.Fatal("non-mapping sloGate should fail")
	}
}
