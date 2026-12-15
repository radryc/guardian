package validator

import (
	"strings"
	"testing"

	partitiondomain "github.com/radryc/guardian/internal/domain/partition"
)

func capacityPartition() *partitiondomain.Partition {
	return &partitiondomain.Partition{
		APIVersion: "guardian/v1alpha1",
		Kind:       "Partition",
		Metadata:   partitiondomain.Metadata{Name: "commerce"},
		Spec: partitiondomain.Spec{
			DeletionPolicy: "orphan",
			Reconciliation: partitiondomain.ReconciliationSpec{Mode: "auto", Interval: "30s"},
			Defaults: partitiondomain.PartitionDefaults{
				Capacity: &partitiondomain.CapacityBinding{
					PoolSet:           "prod-eu",
					HomePool:          "aws-eu",
					Strategy:          "locality-first-waterfall",
					VersionSkewPolicy: "strict",
				},
			},
		},
	}
}

func TestCapacityBindingGatedByFeatureFlag(t *testing.T) {
	t.Setenv("GUARDIAN_ATLAS_POOLS_ENABLED", "false")
	err := ValidatePartition(capacityPartition())
	if err == nil || !strings.Contains(err.Error(), "GUARDIAN_ATLAS_POOLS_ENABLED") {
		t.Fatalf("expected feature-flag gate error, got %v", err)
	}

	t.Setenv("GUARDIAN_ATLAS_POOLS_ENABLED", "true")
	if err := ValidatePartition(capacityPartition()); err != nil {
		t.Fatalf("capacity binding should validate when enabled: %v", err)
	}
}

func TestCapacityBindingValidationRules(t *testing.T) {
	t.Setenv("GUARDIAN_ATLAS_POOLS_ENABLED", "true")

	p := capacityPartition()
	p.Spec.Defaults.Capacity.PoolSet = ""
	if err := ValidatePartition(p); err == nil || !strings.Contains(err.Error(), "poolSet") {
		t.Fatalf("expected missing poolSet error, got %v", err)
	}

	p = capacityPartition()
	p.Spec.Defaults.Capacity.VersionSkewPolicy = "loose"
	if err := ValidatePartition(p); err == nil || !strings.Contains(err.Error(), "versionSkewPolicy") {
		t.Fatalf("expected versionSkewPolicy error, got %v", err)
	}

	p = capacityPartition()
	p.Spec.Defaults.TargetPusher = "local"
	if err := ValidatePartition(p); err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("expected targetPusher conflict, got %v", err)
	}

	p = capacityPartition()
	p.Metadata.Labels = map[string]string{"atlas.strata.io/allow-capacity-override": "true"}
	p.Spec.Defaults.TargetPusher = "local"
	if err := ValidatePartition(p); err != nil {
		t.Fatalf("explicit override annotation should allow static targetPusher: %v", err)
	}
}
