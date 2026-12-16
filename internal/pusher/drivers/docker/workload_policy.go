package dockerdriver

import (
	"fmt"

	assetdefs "github.com/radryc/guardian/internal/domain/assets"
	"github.com/radryc/guardian/internal/workloadguard"
)

func validateDockerWorkload(spec *assetdefs.ComputeSpec, container Container) error {
	if workloadguard.UnsafeWorkloadsAllowed() {
		return nil
	}
	hint := "set " + workloadguard.EnvAllowUnsafeWorkloads + "=true to allow"
	switch {
	case container.Privileged:
		return fmt.Errorf("docker workload hardening: privileged containers are disabled (%s)", hint)
	case len(container.Capabilities) > 0:
		return fmt.Errorf("docker workload hardening: added capabilities are disabled (%s)", hint)
	case len(container.HostBindMounts) > 0:
		return fmt.Errorf("docker workload hardening: hostBindMounts are disabled (%s)", hint)
	case spec != nil && len(spec.SecretMounts) > 0:
		return fmt.Errorf("docker workload hardening: secretMounts are disabled (%s)", hint)
	case spec != nil && spec.HostNetwork:
		return fmt.Errorf("docker workload hardening: hostNetwork is disabled (%s)", hint)
	case spec != nil && spec.HostPID:
		return fmt.Errorf("docker workload hardening: hostPID is disabled (%s)", hint)
	case spec != nil && spec.HostIPC:
		return fmt.Errorf("docker workload hardening: hostIPC is disabled (%s)", hint)
	}
	return nil
}
