package kubernetesdriver

import (
	"fmt"
	"strings"

	assetdefs "github.com/radryc/guardian/internal/domain/assets"
	"github.com/radryc/guardian/internal/workloadguard"
)

const workloadHardeningHint = "set " + workloadguard.EnvAllowUnsafeWorkloads + "=true to allow"

// validateComputeHardening applies the default-deny workload policy to the
// Compute spec properties and its Kubernetes payload overlays before apply.
func validateComputeHardening(spec *assetdefs.ComputeSpec, payload workloadPayload) error {
	if workloadguard.UnsafeWorkloadsAllowed() || spec == nil {
		return nil
	}
	switch {
	case spec.Privileged != nil && *spec.Privileged:
		return fmt.Errorf("compute workload hardening: privileged containers are disabled (%s)", workloadHardeningHint)
	case len(spec.Capabilities) > 0:
		return fmt.Errorf("compute workload hardening: added capabilities are disabled (%s)", workloadHardeningHint)
	case len(spec.HostBindMounts) > 0:
		return fmt.Errorf("compute workload hardening: hostBindMounts are disabled (%s)", workloadHardeningHint)
	case len(spec.SecretMounts) > 0:
		return fmt.Errorf("compute workload hardening: secretMounts are disabled (%s)", workloadHardeningHint)
	case spec.HostUsers != nil && *spec.HostUsers:
		return fmt.Errorf("compute workload hardening: hostUsers is disabled (%s)", workloadHardeningHint)
	case spec.HostNetwork:
		return fmt.Errorf("compute workload hardening: hostNetwork is disabled (%s)", workloadHardeningHint)
	case spec.HostPID:
		return fmt.Errorf("compute workload hardening: hostPID is disabled (%s)", workloadHardeningHint)
	case spec.HostIPC:
		return fmt.Errorf("compute workload hardening: hostIPC is disabled (%s)", workloadHardeningHint)
	case payload.Privileged != nil && *payload.Privileged:
		return fmt.Errorf("compute workload hardening: payload privileged containers are disabled (%s)", workloadHardeningHint)
	case len(payload.Capabilities) > 0:
		return fmt.Errorf("compute workload hardening: payload added capabilities are disabled (%s)", workloadHardeningHint)
	case payload.HostUsers != nil && *payload.HostUsers:
		return fmt.Errorf("compute workload hardening: payload hostUsers is disabled (%s)", workloadHardeningHint)
	case payload.HostNetwork != nil && *payload.HostNetwork:
		return fmt.Errorf("compute workload hardening: payload hostNetwork is disabled (%s)", workloadHardeningHint)
	case payload.HostPID != nil && *payload.HostPID:
		return fmt.Errorf("compute workload hardening: payload hostPID is disabled (%s)", workloadHardeningHint)
	case payload.HostIPC != nil && *payload.HostIPC:
		return fmt.Errorf("compute workload hardening: payload hostIPC is disabled (%s)", workloadHardeningHint)
	}
	for _, mount := range payload.VolumeMounts {
		kind := strings.TrimSpace(mount.SourceKind)
		if strings.EqualFold(kind, "HostPath") {
			return fmt.Errorf("compute workload hardening: payload hostPath mounts are disabled (%s)", workloadHardeningHint)
		}
		if strings.EqualFold(kind, "Secret") {
			return fmt.Errorf("compute workload hardening: payload secret mounts are disabled (%s)", workloadHardeningHint)
		}
	}
	return nil
}

// validateEffectiveKubernetesDeployment checks the fully merged Deployment
// (spec properties plus payload overlays) immediately before it is applied.
func validateEffectiveKubernetesDeployment(deployment Deployment) error {
	if workloadguard.UnsafeWorkloadsAllowed() {
		return nil
	}
	switch {
	case deployment.Container.Privileged:
		return fmt.Errorf("compute workload hardening: privileged containers are disabled (%s)", workloadHardeningHint)
	case len(deployment.Container.Capabilities) > 0:
		return fmt.Errorf("compute workload hardening: added capabilities are disabled (%s)", workloadHardeningHint)
	case deployment.HostUsers != nil && *deployment.HostUsers:
		return fmt.Errorf("compute workload hardening: hostUsers is disabled (%s)", workloadHardeningHint)
	case deployment.HostNetwork:
		return fmt.Errorf("compute workload hardening: hostNetwork is disabled (%s)", workloadHardeningHint)
	case deployment.HostPID:
		return fmt.Errorf("compute workload hardening: hostPID is disabled (%s)", workloadHardeningHint)
	case deployment.HostIPC:
		return fmt.Errorf("compute workload hardening: hostIPC is disabled (%s)", workloadHardeningHint)
	}
	for _, mount := range deployment.Container.VolumeMounts {
		kind := strings.TrimSpace(mount.SourceKind)
		if strings.EqualFold(kind, "HostPath") {
			return fmt.Errorf("compute workload hardening: host bind mounts are disabled (%s)", workloadHardeningHint)
		}
		if strings.EqualFold(kind, "Secret") {
			return fmt.Errorf("compute workload hardening: secret mounts are disabled (%s)", workloadHardeningHint)
		}
	}
	return nil
}

func validateManifestHardening(manifest []byte) error {
	if len(strings.TrimSpace(string(manifest))) == 0 {
		return nil
	}
	if err := workloadguard.ValidateManifest(manifest); err != nil {
		return fmt.Errorf("kubernetes workload hardening: %w", err)
	}
	return nil
}
