package assets

import (
	"testing"

	"github.com/radryc/guardian/internal/workloadguard"
)

func TestComputeWorkloadHardeningRejectsUnsafeFeaturesByDefault(t *testing.T) {
	boolTrue := true
	baseCtx := ValidationContext{AssetTypes: map[string]string{
		"sec": "Secret",
	}}
	cases := []struct {
		name string
		spec *ComputeSpec
	}{
		{"privileged", &ComputeSpec{Image: "nginx", Privileged: &boolTrue}},
		{"capabilities", &ComputeSpec{Image: "nginx", Capabilities: []string{"NET_ADMIN"}}},
		{"hostBindMounts", &ComputeSpec{Image: "nginx", HostBindMounts: []HostBindMountSpec{{Source: "/etc", Target: "/hostetc"}}}},
		{"secretMounts", &ComputeSpec{Image: "nginx", SecretMounts: []SecretMountSpec{{Secret: "sec", Path: "/etc/tls"}}}},
		{"hostUsers", &ComputeSpec{Image: "nginx", HostUsers: &boolTrue}},
		{"hostNetwork", &ComputeSpec{Image: "nginx", HostNetwork: true}},
		{"hostPID", &ComputeSpec{Image: "nginx", HostPID: true}},
		{"hostIPC", &ComputeSpec{Image: "nginx", HostIPC: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := (computeDefinition{}).Validate(tc.spec, baseCtx)
			if err == nil {
				t.Fatalf("Validate() accepted unsafe feature %s by default", tc.name)
			}
			unsafeCtx := baseCtx
			unsafeCtx.AllowUnsafeWorkloads = true
			if err := (computeDefinition{}).Validate(tc.spec, unsafeCtx); err != nil {
				t.Fatalf("Validate() with explicit opt-in error = %v", err)
			}
		})
	}
}

func TestComputeWorkloadHardeningEnvOptIn(t *testing.T) {
	boolTrue := true
	spec := &ComputeSpec{Image: "nginx", Privileged: &boolTrue}
	ctx := ValidationContext{}
	if err := (computeDefinition{}).Validate(spec, ctx); err == nil {
		t.Fatal("expected privileged compute to be rejected by default")
	}
	t.Setenv(workloadguard.EnvAllowUnsafeWorkloads, "true")
	if err := (computeDefinition{}).Validate(spec, ctx); err != nil {
		t.Fatalf("Validate() with env opt-in error = %v", err)
	}
}

func TestComputeWorkloadHardeningAllowsSafeDefaults(t *testing.T) {
	boolFalse := false
	spec := &ComputeSpec{
		Image:      "nginx",
		Privileged: &boolFalse,
		HostUsers:  &boolFalse,
	}
	if err := (computeDefinition{}).Validate(spec, ValidationContext{}); err != nil {
		t.Fatalf("Validate() safe compute error = %v", err)
	}
}
