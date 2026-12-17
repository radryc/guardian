package assets

import (
	"fmt"
	"strings"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	"github.com/radryc/guardian/internal/workloadguard"
)

type PortSpec struct {
	Name            string `json:"name,omitempty" yaml:"name,omitempty"`
	Protocol        string `json:"protocol,omitempty" yaml:"protocol,omitempty"`
	Port            *int   `json:"port,omitempty" yaml:"port,omitempty"`
	ContainerPort   *int   `json:"containerPort,omitempty" yaml:"containerPort,omitempty"`
	HostPort        *int   `json:"hostPort,omitempty" yaml:"hostPort,omitempty"`
	ServicePort     *int   `json:"servicePort,omitempty" yaml:"servicePort,omitempty"`
	DynamicHostname string `json:"dynamicHostname,omitempty" yaml:"dynamicHostname,omitempty"`
}

type VolumeMountSpec struct {
	Volume   string `json:"volume" yaml:"volume"`
	Path     string `json:"path" yaml:"path"`
	ReadOnly bool   `json:"readOnly,omitempty" yaml:"readOnly,omitempty"`
}

type ConfigMountSpec struct {
	Config   string `json:"config" yaml:"config"`
	Path     string `json:"path" yaml:"path"`
	File     string `json:"file,omitempty" yaml:"file,omitempty"`
	ReadOnly bool   `json:"readOnly,omitempty" yaml:"readOnly,omitempty"`
}

// SecretMountSpec mounts a Secret asset into the workload.
//
//	secret: Secret asset name in the same intent.
//	path:   absolute destination. With file set, the single key is mounted at
//	        this path; without file, the secret is mounted as a directory.
//	file:   optional key from the Secret asset to mount as one file.
//
// The asset is provider-agnostic. Drivers resolve the Secret asset to the
// native resource underneath (Kubernetes Secret, GCP Secret Manager, AWS
// Secrets Manager); ECS has no secret-file volume and injects the value as an
// environment variable instead.
type SecretMountSpec struct {
	Secret   string `json:"secret" yaml:"secret"`
	Path     string `json:"path" yaml:"path"`
	File     string `json:"file,omitempty" yaml:"file,omitempty"`
	ReadOnly bool   `json:"readOnly,omitempty" yaml:"readOnly,omitempty"`
}

type ResourceClass struct {
	CPU    string `json:"cpu,omitempty" yaml:"cpu,omitempty"`
	Memory string `json:"memory,omitempty" yaml:"memory,omitempty"`
}

type ResourcesSpec struct {
	Limits       ResourceClass `json:"limits,omitempty" yaml:"limits,omitempty"`
	Requests     ResourceClass `json:"requests,omitempty" yaml:"requests,omitempty"`
	Reservations ResourceClass `json:"reservations,omitempty" yaml:"reservations,omitempty"`
}

type ExtendedResourcesSpec struct {
	Limits   map[string]string `json:"limits,omitempty" yaml:"limits,omitempty"`
	Requests map[string]string `json:"requests,omitempty" yaml:"requests,omitempty"`
}

type HealthCheckSpec struct {
	Test     StringList `json:"test,omitempty" yaml:"test,omitempty"`
	Interval string     `json:"interval,omitempty" yaml:"interval,omitempty"`
	Timeout  string     `json:"timeout,omitempty" yaml:"timeout,omitempty"`
	Retries  *int       `json:"retries,omitempty" yaml:"retries,omitempty"`
}

type HostBindMountSpec struct {
	Source   string `json:"source" yaml:"source"`
	Target   string `json:"target" yaml:"target"`
	ReadOnly bool   `json:"readOnly,omitempty" yaml:"readOnly,omitempty"`
}

type ComputeSpec struct {
	Image                  string                 `json:"image" yaml:"image"`
	ImagePullPolicy        string                 `json:"imagePullPolicy,omitempty" yaml:"imagePullPolicy,omitempty"`
	Labels                 map[string]string      `json:"labels,omitempty" yaml:"labels,omitempty"`
	ObserveExisting        bool                   `json:"observeExisting,omitempty" yaml:"observeExisting,omitempty"`
	ExistingDeploymentName string                 `json:"existingDeploymentName,omitempty" yaml:"existingDeploymentName,omitempty"`
	ExistingServiceName    string                 `json:"existingServiceName,omitempty" yaml:"existingServiceName,omitempty"`
	Cluster                string                 `json:"cluster,omitempty" yaml:"cluster,omitempty"`
	Replicas               *int                   `json:"replicas,omitempty" yaml:"replicas,omitempty"`
	Command                StringList             `json:"command,omitempty" yaml:"command,omitempty"`
	Args                   StringList             `json:"args,omitempty" yaml:"args,omitempty"`
	Env                    map[string]any         `json:"env,omitempty" yaml:"env,omitempty"`
	Resources              *ResourcesSpec         `json:"resources,omitempty" yaml:"resources,omitempty"`
	HealthCheck            *HealthCheckSpec       `json:"healthCheck,omitempty" yaml:"healthCheck,omitempty"`
	Privileged             *bool                  `json:"privileged,omitempty" yaml:"privileged,omitempty"`
	Capabilities           []string               `json:"capabilities,omitempty" yaml:"capabilities,omitempty"`
	ShmSize                string                 `json:"shmSize,omitempty" yaml:"shmSize,omitempty"`
	GPUs                   string                 `json:"gpus,omitempty" yaml:"gpus,omitempty"`
	Networks               []string               `json:"networks,omitempty" yaml:"networks,omitempty"`
	Ports                  []PortSpec             `json:"ports,omitempty" yaml:"ports,omitempty"`
	VolumeMounts           []VolumeMountSpec      `json:"volumeMounts,omitempty" yaml:"volumeMounts,omitempty"`
	ConfigMounts           []ConfigMountSpec      `json:"configMounts,omitempty" yaml:"configMounts,omitempty"`
	SecretMounts           []SecretMountSpec      `json:"secretMounts,omitempty" yaml:"secretMounts,omitempty"`
	HostBindMounts         []HostBindMountSpec    `json:"hostBindMounts,omitempty" yaml:"hostBindMounts,omitempty"`
	ExtendedResources      *ExtendedResourcesSpec `json:"extendedResources,omitempty" yaml:"extendedResources,omitempty"`
	HostUsers              *bool                  `json:"hostUsers,omitempty" yaml:"hostUsers,omitempty"`
	HostNetwork            bool                   `json:"hostNetwork,omitempty" yaml:"hostNetwork,omitempty"`
	HostPID                bool                   `json:"hostPID,omitempty" yaml:"hostPID,omitempty"`
	HostIPC                bool                   `json:"hostIPC,omitempty" yaml:"hostIPC,omitempty"`
}

type computeDefinition struct{}

func init() {
	Register(computeDefinition{})
}

func (computeDefinition) Type() string { return assetdomain.TypeCompute }

func (computeDefinition) NewSpec() any { return &ComputeSpec{} }

func (computeDefinition) Validate(spec any, ctx ValidationContext) error {
	typed, ok := spec.(*ComputeSpec)
	if !ok {
		return fmt.Errorf("internal compute spec type mismatch")
	}
	if err := requireString(typed.Image, "image"); err != nil {
		return err
	}
	if typed.ImagePullPolicy != "" {
		switch typed.ImagePullPolicy {
		case "Always", "IfNotPresent", "Never":
		default:
			return fmt.Errorf("property imagePullPolicy must be one of Always, IfNotPresent, Never")
		}
	}
	if strings.TrimSpace(typed.ExistingDeploymentName) != "" && !typed.ObserveExisting {
		return fmt.Errorf("property existingDeploymentName requires observeExisting=true")
	}
	if strings.TrimSpace(typed.ExistingServiceName) != "" && !typed.ObserveExisting {
		return fmt.Errorf("property existingServiceName requires observeExisting=true")
	}
	if err := optionalPositiveInt(typed.Replicas, "replicas"); err != nil {
		return err
	}
	if err := validateStringList(typed.Capabilities, "capabilities"); err != nil {
		return err
	}
	for key := range typed.Labels {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("label key must not be empty")
		}
	}
	for idx, port := range typed.Ports {
		if port.Port == nil && port.ContainerPort == nil {
			return fmt.Errorf("property ports[%d] requires either port or containerPort", idx)
		}
		if strings.TrimSpace(port.DynamicHostname) != "" && port.HostPort != nil {
			return fmt.Errorf("property ports[%d].hostPort cannot be set when dynamicHostname is used", idx)
		}
		if err := optionalPositiveInt(port.Port, fmt.Sprintf("ports[%d].port", idx)); err != nil {
			return err
		}
		if err := optionalPositiveInt(port.ContainerPort, fmt.Sprintf("ports[%d].containerPort", idx)); err != nil {
			return err
		}
		if err := optionalPositiveInt(port.HostPort, fmt.Sprintf("ports[%d].hostPort", idx)); err != nil {
			return err
		}
		if err := optionalPositiveInt(port.ServicePort, fmt.Sprintf("ports[%d].servicePort", idx)); err != nil {
			return err
		}
	}
	for idx, mount := range typed.VolumeMounts {
		if err := validateAssetRef(ctx, mount.Volume, assetdomain.TypeVolume, fmt.Sprintf("volumeMounts[%d].volume", idx)); err != nil {
			return err
		}
		if err := requireAbsolutePath(mount.Path, fmt.Sprintf("volumeMounts[%d].path", idx)); err != nil {
			return err
		}
	}
	for idx, mount := range typed.ConfigMounts {
		if err := validateAssetRef(ctx, mount.Config, assetdomain.TypeConfig, fmt.Sprintf("configMounts[%d].config", idx)); err != nil {
			return err
		}
		if err := requireAbsolutePath(mount.Path, fmt.Sprintf("configMounts[%d].path", idx)); err != nil {
			return err
		}
		if file := strings.TrimSpace(mount.File); file != "" {
			if file != mount.File || strings.ContainsAny(file, `/\`) || file == "." || file == ".." {
				return fmt.Errorf("configMounts[%d].file must be a base filename", idx)
			}
		}
	}
	for idx, mount := range typed.SecretMounts {
		if err := validateAssetRef(ctx, mount.Secret, assetdomain.TypeSecret, fmt.Sprintf("secretMounts[%d].secret", idx)); err != nil {
			return err
		}
		if err := requireAbsolutePath(mount.Path, fmt.Sprintf("secretMounts[%d].path", idx)); err != nil {
			return err
		}
		if file := strings.TrimSpace(mount.File); file != "" {
			if file != mount.File || strings.ContainsAny(file, `/\`) || file == "." || file == ".." {
				return fmt.Errorf("secretMounts[%d].file must be a base filename", idx)
			}
		}
	}
	for idx, mount := range typed.HostBindMounts {
		if err := requireAbsolutePath(mount.Source, fmt.Sprintf("hostBindMounts[%d].source", idx)); err != nil {
			return err
		}
		if err := requireAbsolutePath(mount.Target, fmt.Sprintf("hostBindMounts[%d].target", idx)); err != nil {
			return err
		}
	}
	if typed.HealthCheck != nil {
		if err := optionalPositiveInt(typed.HealthCheck.Retries, "healthCheck.retries"); err != nil {
			return err
		}
	}
	if !ctx.AllowUnsafeWorkloads && !workloadguard.UnsafeWorkloadsAllowed() {
		if typed.Privileged != nil && *typed.Privileged {
			return fmt.Errorf("property privileged is disabled by workload hardening policy (set %s=true to allow)", workloadguard.EnvAllowUnsafeWorkloads)
		}
		if len(typed.Capabilities) > 0 {
			return fmt.Errorf("property capabilities is disabled by workload hardening policy (set %s=true to allow)", workloadguard.EnvAllowUnsafeWorkloads)
		}
		if len(typed.HostBindMounts) > 0 {
			return fmt.Errorf("property hostBindMounts is disabled by workload hardening policy (set %s=true to allow)", workloadguard.EnvAllowUnsafeWorkloads)
		}
		if len(typed.SecretMounts) > 0 {
			return fmt.Errorf("property secretMounts is disabled by workload hardening policy (set %s=true to allow)", workloadguard.EnvAllowUnsafeWorkloads)
		}
		if typed.HostUsers != nil && *typed.HostUsers {
			return fmt.Errorf("property hostUsers is disabled by workload hardening policy (set %s=true to allow)", workloadguard.EnvAllowUnsafeWorkloads)
		}
		if typed.HostNetwork {
			return fmt.Errorf("property hostNetwork is disabled by workload hardening policy (set %s=true to allow)", workloadguard.EnvAllowUnsafeWorkloads)
		}
		if typed.HostPID {
			return fmt.Errorf("property hostPID is disabled by workload hardening policy (set %s=true to allow)", workloadguard.EnvAllowUnsafeWorkloads)
		}
		if typed.HostIPC {
			return fmt.Errorf("property hostIPC is disabled by workload hardening policy (set %s=true to allow)", workloadguard.EnvAllowUnsafeWorkloads)
		}
	}
	return nil
}
