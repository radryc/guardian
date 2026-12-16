package validator

import (
	"testing"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	intentdomain "github.com/radryc/guardian/internal/domain/intent"
	targetdomain "github.com/radryc/guardian/internal/domain/target"
	"github.com/radryc/guardian/internal/workloadguard"
)

func hardeningIntent() *intentdomain.Intent {
	return &intentdomain.Intent{
		Metadata: intentdomain.Metadata{Name: "app"},
		Spec: intentdomain.IntentSpec{
			TargetPusher: "k8s-main",
			Target:       targetdomain.Placement{Cluster: "prod", Namespace: "strata"},
			Assets: []assetdomain.Spec{{
				Type: assetdomain.TypeCompute,
				Name: "web",
				Properties: map[string]any{
					"image":      "nginx:1",
					"privileged": true,
				},
			}},
		},
	}
}

func TestValidateIntentRejectsUnsafeWorkloadByDefault(t *testing.T) {
	intent := hardeningIntent()
	if err := ValidateIntent(intent, nil, []string{"k8s-main"}); err == nil {
		t.Fatal("ValidateIntent() accepted privileged compute by default")
	}
}

func TestValidateIntentAllowsUnsafeWorkloadWithOptIn(t *testing.T) {
	t.Setenv(workloadguard.EnvAllowUnsafeWorkloads, "true")
	intent := hardeningIntent()
	if err := ValidateIntent(intent, nil, []string{"k8s-main"}); err != nil {
		t.Fatalf("ValidateIntent() with opt-in error = %v", err)
	}
}
