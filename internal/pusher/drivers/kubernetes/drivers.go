package kubernetesdriver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	assetdefs "github.com/radryc/guardian/internal/domain/assets"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	probepkg "github.com/radryc/guardian/internal/pusher/drivers/probe"
	"github.com/radryc/guardian/internal/pusher/driverutil"
	"github.com/radryc/guardian/internal/pusher/registry"
	"github.com/radryc/guardian/internal/pusher/secrets"
	"github.com/radryc/guardian/internal/versioning/digest"
)

type baseDriver struct {
	backend  BackendAPI
	resolver secrets.Resolver
}

type VolumeDriver struct{ baseDriver }
type ConfigDriver struct{ baseDriver }
type SecretDriver struct{ baseDriver }
type ComputeDriver struct{ baseDriver }
type TraefikRouteDriver struct{ baseDriver }
type LoadBalancerDriver struct{ baseDriver }
type ObjectStoreDriver struct{ baseDriver }
type SQLDatabaseDriver struct {
	baseDriver
	typeName string
}
type ObservabilityDriver struct{ baseDriver }
type K8sResourceDriver struct{ baseDriver }

// DriverOptions controls optional Kubernetes drivers. Both default off so
// existing K8sResource behavior is unchanged until explicitly enabled.
type DriverOptions struct {
	Helm             HelmEngine
	HelmEnabled      bool
	KustomizeEnabled bool
}

func envDriverEnabled(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on", "enabled":
		return true
	default:
		return false
	}
}

// OptionsFromEnv reads HELM_DRIVER=off|on and KUSTOMIZE_DRIVER=off|on.
func OptionsFromEnv() DriverOptions {
	return DriverOptions{
		HelmEnabled:      envDriverEnabled("HELM_DRIVER"),
		KustomizeEnabled: envDriverEnabled("KUSTOMIZE_DRIVER"),
	}
}

type helmEngineProvider interface {
	HelmEngine() (HelmEngine, error)
}

func Register(reg *registry.Registry, backend BackendAPI, resolver secrets.Resolver) error {
	return RegisterWithOptions(reg, backend, resolver, OptionsFromEnv())
}

func RegisterWithOptions(reg *registry.Registry, backend BackendAPI, resolver secrets.Resolver, opts DriverOptions) error {
	if reg == nil {
		return errors.New("kubernetesdriver: registry is required")
	}
	if backend == nil {
		return errors.New("kubernetesdriver: backend is required")
	}
	if resolver == nil {
		resolver = secrets.NoopResolver{}
	}
	if opts.HelmEnabled && opts.Helm == nil {
		if provider, ok := backend.(helmEngineProvider); ok {
			engine, err := provider.HelmEngine()
			if err != nil {
				return fmt.Errorf("kubernetesdriver: initialize helm engine: %w", err)
			}
			opts.Helm = engine
		}
	}
	base := baseDriver{backend: backend, resolver: resolver}
	admission, _ := backend.(AdmissionChecker)
	reg.Register(&VolumeDriver{base})
	reg.Register(&ConfigDriver{base})
	reg.Register(&SecretDriver{base})
	reg.Register(&ComputeDriver{base})
	reg.Register(&ImageBuildDriver{baseDriver: base, backend: NewImageBuildBackend(), defaultRegistry: strings.TrimSpace(os.Getenv("GUARDIAN_IMAGE_BUILD_REGISTRY"))})
	reg.Register(&TraefikRouteDriver{base})
	reg.Register(&LoadBalancerDriver{base})
	reg.Register(&ObjectStoreDriver{base})
	reg.Register(&SQLDatabaseDriver{baseDriver: base, typeName: "Database"})
	reg.Register(&SQLDatabaseDriver{baseDriver: base, typeName: "SQLDatabase"})
	reg.Register(&ObservabilityDriver{base})
	reg.Register(&K8sResourceDriver{base})
	reg.Register(&HelmReleaseDriver{engine: opts.Helm, enabled: opts.HelmEnabled, admission: admission})
	reg.Register(&KustomizeAppDriver{baseDriver: base, enabled: opts.KustomizeEnabled, admission: admission})
	reg.Register(&ClusterDriver{base})
	reg.Register(&NetworkDriver{base})
	reg.Register(probepkg.New())
	return nil
}

func (d *VolumeDriver) Type() string                         { return "Volume" }
func (d *ConfigDriver) Type() string                         { return "Config" }
func (d *SecretDriver) Type() string                         { return "Secret" }
func (d *ComputeDriver) Type() string                        { return "Compute" }
func (d *TraefikRouteDriver) Type() string                   { return "TraefikRoute" }
func (d *LoadBalancerDriver) Type() string                   { return "LoadBalancer" }
func (d *ObjectStoreDriver) Type() string                    { return "ObjectStore" }
func (d *SQLDatabaseDriver) Type() string                    { return d.typeName }
func (d *ObservabilityDriver) Type() string                  { return "Observability" }
func (d *K8sResourceDriver) Type() string                    { return "K8sResource" }
func (d *VolumeDriver) Validate(map[string]any) error        { return nil }
func (d *ConfigDriver) Validate(map[string]any) error        { return nil }
func (d *SecretDriver) Validate(map[string]any) error        { return nil }
func (d *ComputeDriver) Validate(map[string]any) error       { return nil }
func (d *TraefikRouteDriver) Validate(map[string]any) error  { return nil }
func (d *LoadBalancerDriver) Validate(map[string]any) error  { return nil }
func (d *ObjectStoreDriver) Validate(map[string]any) error   { return nil }
func (d *SQLDatabaseDriver) Validate(map[string]any) error   { return nil }
func (d *ObservabilityDriver) Validate(map[string]any) error { return nil }
func (d *K8sResourceDriver) Validate(map[string]any) error   { return nil }

func (d *VolumeDriver) Check(ctx context.Context, in registry.AssetInput) error { return ctx.Err() }

func (d *VolumeDriver) Diff(ctx context.Context, in registry.AssetInput) (taskdomain.DriftReport, error) {
	if err := ctx.Err(); err != nil {
		return taskdomain.DriftReport{}, err
	}
	spec, err := decodeVolume(in)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	payload, err := loadVolumePayload(ctx, in)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	ephemeral := driverutil.BoolValue(spec.Ephemeral)
	if payload.Ephemeral != nil {
		ephemeral = *payload.Ephemeral
	}
	if ephemeral {
		return inSyncDrift(in.Asset.Name, "ephemeral volume is in sync"), nil
	}
	name := volumeClaimName(in, spec, in.Asset.Name)
	claim, ok, err := d.backend.GetClaim(ctx, namespace(in), name)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	if spec.ObserveExisting {
		if !ok {
			return changedDrift(in.Asset.Name, "kubernetes volume differs"), nil
		}
		return inSyncDrift(in.Asset.Name, "kubernetes volume is in sync"), nil
	}
	hash := hashWithPayload(driverutil.AssetHash(in), payload)
	if !ok || claim.Hash != hash ||
		claim.Size != firstNonEmpty(payload.Size, firstNonEmpty(spec.Size, "1Gi")) ||
		claim.AccessMode != firstNonEmpty(payload.AccessMode, firstNonEmpty(spec.AccessMode, "ReadWriteOnce")) {
		return changedDrift(in.Asset.Name, "kubernetes volume differs"), nil
	}
	// An empty desired storage class means "let the cluster choose". The API
	// server defaults spec.storageClassName on the claim, so comparing it to
	// the empty desired value reports drift on every pass forever (the field is
	// also immutable after creation). Only compare when the intent pins a class.
	if desiredClass := firstNonEmpty(payload.StorageClass, spec.Class); desiredClass != "" && claim.StorageClass != desiredClass {
		return changedDrift(in.Asset.Name, "kubernetes volume differs"), nil
	}
	return inSyncDrift(in.Asset.Name, "kubernetes volume is in sync"), nil
}

func (d *VolumeDriver) Apply(ctx context.Context, in registry.AssetInput) (registry.AssetResult, error) {
	if err := ctx.Err(); err != nil {
		return registry.AssetResult{}, err
	}
	spec, err := decodeVolume(in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	payload, err := loadVolumePayload(ctx, in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	ephemeral := driverutil.BoolValue(spec.Ephemeral)
	if payload.Ephemeral != nil {
		ephemeral = *payload.Ephemeral
	}
	if ephemeral {
		return registry.AssetResult{Outputs: map[string]string{"kind": "emptyDir"}}, nil
	}
	name := volumeClaimName(in, spec, in.Asset.Name)
	if spec.ObserveExisting {
		_, ok, err := d.backend.GetClaim(ctx, namespace(in), name)
		if err != nil {
			return registry.AssetResult{}, err
		}
		if !ok {
			return registry.AssetResult{}, fmt.Errorf("observed volume %s is missing", name)
		}
		return registry.AssetResult{Outputs: map[string]string{"name": name}}, nil
	}
	hash := hashWithPayload(driverutil.AssetHash(in), payload)
	if err := d.backend.UpsertClaim(ctx, PersistentVolumeClaim{
		Namespace:    namespace(in),
		Name:         name,
		Hash:         hash,
		Labels:       driverutil.Labels("kubernetes", in, hash),
		Size:         firstNonEmpty(payload.Size, firstNonEmpty(spec.Size, "1Gi")),
		AccessMode:   firstNonEmpty(payload.AccessMode, firstNonEmpty(spec.AccessMode, "ReadWriteOnce")),
		StorageClass: firstNonEmpty(payload.StorageClass, spec.Class),
	}); err != nil {
		return registry.AssetResult{}, err
	}
	return registry.AssetResult{Outputs: map[string]string{"name": name}}, nil
}

func (d *VolumeDriver) Destroy(ctx context.Context, in registry.AssetInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	spec, err := decodeVolume(in)
	if err != nil {
		return err
	}
	if spec.ObserveExisting {
		return nil
	}
	return d.backend.DeleteClaim(ctx, namespace(in), volumeClaimName(in, spec, in.Asset.Name))
}

func (d *ConfigDriver) Check(ctx context.Context, in registry.AssetInput) error { return ctx.Err() }

func (d *ConfigDriver) Diff(ctx context.Context, in registry.AssetInput) (taskdomain.DriftReport, error) {
	if err := ctx.Err(); err != nil {
		return taskdomain.DriftReport{}, err
	}
	spec, err := decodeConfig(in)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	files, err := driverutil.ResolveConfigFiles(ctx, in, []string{"k8s", "kubernetes"}, spec)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	hash := hashWithPayload(driverutil.AssetHash(in), files.HashStruct())
	name := configMapName(in, in.Asset.Name)
	data, binaryData := splitConfigFileSet(files)
	cm, ok, err := d.backend.GetConfigMap(ctx, namespace(in), name)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	if !ok || cm.Hash != hash || !equalStringMaps(cm.Data, data) || !equalStringMaps(cm.BinaryData, binaryData) {
		return changedDrift(in.Asset.Name, "kubernetes config differs"), nil
	}
	return inSyncDrift(in.Asset.Name, "kubernetes config is in sync"), nil
}

func (d *ConfigDriver) Apply(ctx context.Context, in registry.AssetInput) (registry.AssetResult, error) {
	if err := ctx.Err(); err != nil {
		return registry.AssetResult{}, err
	}
	spec, err := decodeConfig(in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	files, err := driverutil.ResolveConfigFiles(ctx, in, []string{"k8s", "kubernetes"}, spec)
	if err != nil {
		return registry.AssetResult{}, err
	}
	hash := hashWithPayload(driverutil.AssetHash(in), files.HashStruct())
	name := configMapName(in, in.Asset.Name)
	data, binaryData := splitConfigFileSet(files)
	if err := d.backend.UpsertConfigMap(ctx, ConfigMap{
		Namespace:  namespace(in),
		Name:       name,
		Hash:       hash,
		Labels:     driverutil.Labels("kubernetes", in, hash),
		Data:       data,
		BinaryData: binaryData,
	}); err != nil {
		return registry.AssetResult{}, err
	}
	return registry.AssetResult{Outputs: map[string]string{"name": name}}, nil
}

func (d *ConfigDriver) Destroy(ctx context.Context, in registry.AssetInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return d.backend.DeleteConfigMap(ctx, namespace(in), configMapName(in, in.Asset.Name))
}

func splitConfigFileSet(files driverutil.ConfigFileSet) (map[string]string, map[string]string) {
	if files.Binary {
		return nil, cloneStringMap(files.Files)
	}
	return cloneStringMap(files.Files), nil
}

func (d *SecretDriver) Check(ctx context.Context, in registry.AssetInput) error {
	return ctx.Err()
}

func (d *SecretDriver) ObserveState(ctx context.Context, in registry.AssetInput) (*taskdomain.HealthObservation, *taskdomain.ApplyReadiness, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return &taskdomain.HealthObservation{Status: taskdomain.HealthHealthy, Summary: "secret value is available"}, &taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessReady, Summary: "secret value is ready"}, nil
}

func (d *SecretDriver) Diff(ctx context.Context, in registry.AssetInput) (taskdomain.DriftReport, error) {
	if err := ctx.Err(); err != nil {
		return taskdomain.DriftReport{}, err
	}
	spec, err := decodeSecret(in)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	value := spec.Value
	if strings.TrimSpace(spec.SecretRef) != "" {
		value, err = d.resolver.Resolve(ctx, spec.SecretRef)
		if err != nil {
			return taskdomain.DriftReport{}, err
		}
	}
	hash := digest.ContentHash([]byte(value))
	if stored := strings.TrimSpace(in.Outputs[in.Asset.Name+".valueHash"]); stored != "" {
		if stored != hash {
			return changedDrift(in.Asset.Name, "secret outputs differ"), nil
		}
	} else if strings.TrimSpace(in.Outputs[in.Asset.Name+".value"]) != strings.TrimSpace(value) {
		return changedDrift(in.Asset.Name, "secret outputs differ"), nil
	}
	if strings.TrimSpace(spec.SecretRef) != "" && strings.TrimSpace(in.Outputs[in.Asset.Name+".secretRef"]) != strings.TrimSpace(spec.SecretRef) {
		return changedDrift(in.Asset.Name, "secret reference differs"), nil
	}
	return inSyncDrift(in.Asset.Name, "secret asset is in sync"), nil
}

func (d *SecretDriver) Apply(ctx context.Context, in registry.AssetInput) (registry.AssetResult, error) {
	if err := ctx.Err(); err != nil {
		return registry.AssetResult{}, err
	}
	spec, err := decodeSecret(in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	value := spec.Value
	if strings.TrimSpace(spec.SecretRef) != "" {
		value, err = d.resolver.Resolve(ctx, spec.SecretRef)
		if err != nil {
			return registry.AssetResult{}, err
		}
	}
	key := strings.TrimSpace(spec.Key)
	if key == "" {
		key = "value"
	}
	if adopted := strings.TrimSpace(spec.ExistingSecret); adopted != "" {
		outputs := map[string]string{
			"value":     value,
			"valueHash": digest.ContentHash([]byte(value)),
			"name":      adopted,
			"key":       key,
		}
		if spec.SecretRef != "" {
			outputs["secretRef"] = spec.SecretRef
		}
		return registry.AssetResult{Outputs: outputs}, nil
	}
	name := secretObjectName(in, in.Asset.Name)
	manifest, err := json.Marshal(map[string]any{
		"apiVersion": "v1",
		"kind":       "Secret",
		"metadata": map[string]any{
			"name":      name,
			"namespace": namespace(in),
			"labels": map[string]string{
				"app.kubernetes.io/managed-by": "guardian",
				"guardian.partition":           in.PartitionName,
				"guardian.intent":              in.IntentName,
			},
		},
		"type":       "Opaque",
		"stringData": map[string]string{key: value},
	})
	if err != nil {
		return registry.AssetResult{}, fmt.Errorf("encode secret manifest: %w", err)
	}
	if err := d.backend.ApplyManifest(ctx, namespace(in), manifest); err != nil {
		return registry.AssetResult{}, fmt.Errorf("apply secret %s: %w", name, err)
	}
	outputs := map[string]string{
		"value":     value,
		"valueHash": digest.ContentHash([]byte(value)),
		"name":      name,
		"key":       key,
	}
	if spec.SecretRef != "" {
		outputs["secretRef"] = spec.SecretRef
	}
	return registry.AssetResult{Outputs: outputs}, nil
}

func (d *SecretDriver) Destroy(ctx context.Context, in registry.AssetInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	spec, err := decodeSecret(in)
	if err != nil {
		return err
	}
	if strings.TrimSpace(spec.ExistingSecret) != "" {
		return nil
	}
	return d.backend.DeleteSecret(ctx, namespace(in), secretObjectName(in, in.Asset.Name))
}

func (d *ComputeDriver) Check(ctx context.Context, in registry.AssetInput) error {
	if err := d.checkReferences(ctx, in); err != nil {
		return err
	}
	spec, err := decodeCompute(in)
	if err != nil {
		return err
	}
	if !spec.ObserveExisting {
		payload, err := loadWorkloadPayload(ctx, in)
		if err != nil {
			return err
		}
		if err := validateComputeHardening(spec, payload); err != nil {
			return err
		}
	}
	deployment, ok, err := d.backend.GetDeployment(ctx, namespace(in), computeDeploymentName(in, spec))
	if err != nil {
		return err
	}
	if !ok || !deployment.CrashLoopBackOff {
		return nil
	}
	// A crash-looping workload must not block rolling out a new spec. During a
	// rollout the live deployment is still the previous revision; failing CHECK
	// on it would prevent APPLY from ever running and deadlock the reconcile
	// loop. Only fail when the crashing deployment is the desired revision
	// (i.e. steady state), otherwise let the rollout proceed.
	if desired, hashErr := d.desiredComputeHash(ctx, in, spec); hashErr != nil {
		return hashErr
	} else if deployment.Hash != "" && deployment.Hash != desired {
		return nil
	}
	reason := deployment.PodFailureReason
	if reason == "" {
		reason = "CrashLoopBackOff"
	}
	return fmt.Errorf("deployment %s has pods in %s", deployment.Name, reason)
}

func (d *ComputeDriver) desiredComputeHash(ctx context.Context, in registry.AssetInput, spec *assetdefs.ComputeSpec) (string, error) {
	payload, err := loadWorkloadPayload(ctx, in)
	if err != nil {
		return "", err
	}
	env, err := driverutil.ResolveEnv(ctx, d.resolver, spec.Env)
	if err != nil {
		return "", err
	}
	if atlasManaged(in) {
		payload.Replicas = nil
	}
	return hashWithPayload(computeHash(in, spec, env), payload), nil
}

func (d *ComputeDriver) ObserveState(ctx context.Context, in registry.AssetInput) (*taskdomain.HealthObservation, *taskdomain.ApplyReadiness, error) {
	readiness, err := d.observeApplyReadiness(ctx, in)
	if err != nil {
		return nil, nil, err
	}
	spec, err := decodeCompute(in)
	if err != nil {
		return nil, nil, err
	}
	health, err := d.observeComputeHealth(ctx, in, len(spec.Ports) > 0)
	if err != nil {
		return nil, nil, err
	}
	return health, readiness, nil
}

func (d *ComputeDriver) Diff(ctx context.Context, in registry.AssetInput) (taskdomain.DriftReport, error) {
	if err := ctx.Err(); err != nil {
		return taskdomain.DriftReport{}, err
	}
	spec, err := decodeCompute(in)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	payload, err := loadWorkloadPayload(ctx, in)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	deploymentName := computeDeploymentName(in, spec)
	serviceName := computeServiceName(in, spec)
	deployment, ok, err := d.backend.GetDeployment(ctx, namespace(in), deploymentName)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	if spec.ObserveExisting {
		if !ok {
			return changedDrift(in.Asset.Name, "kubernetes deployment differs"), nil
		}
		if len(spec.Ports) > 0 {
			service, serviceOK, err := d.backend.GetService(ctx, namespace(in), serviceName)
			if err != nil {
				return taskdomain.DriftReport{}, err
			}
			if !serviceOK {
				return changedDrift(in.Asset.Name, "kubernetes service differs"), nil
			}
			_ = service
		}
		return inSyncDrift(in.Asset.Name, "kubernetes compute is in sync"), nil
	}
	if in.Asset.Rollout != nil && ok {
		// The rollout controller owns the image revision. Compare/apply every
		// other field against the current image so env/config changes still
		// reach the baseline Deployment.
		spec.Image = deployment.Container.Image
	}
	env, err := driverutil.ResolveEnv(ctx, d.resolver, spec.Env)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	managed := atlasManaged(in)
	hashPayload := payload
	if managed {
		hashPayload.Replicas = nil
	}
	hash := hashWithPayload(computeHash(in, spec, env), hashPayload)
	replicas := max(1, driverutil.IntValue(spec.Replicas, 1))
	if payload.Replicas != nil && *payload.Replicas > 0 {
		replicas = *payload.Replicas
	}
	if managed {
		// Atlas owns live replica scaling; Guardian ignores spec.replicas drift
		// and only compares the controller-owned spec/hash.
		if !ok || deployment.Hash != hash {
			return changedDrift(in.Asset.Name, "kubernetes deployment differs"), nil
		}
	} else if !ok || deployment.Hash != hash || deployment.Replicas != replicas {
		return changedDrift(in.Asset.Name, "kubernetes deployment differs"), nil
	}
	if len(spec.Ports) > 0 {
		service, ok, err := d.backend.GetService(ctx, namespace(in), serviceName)
		if err != nil {
			return taskdomain.DriftReport{}, err
		}
		if !ok || service.Hash != hash {
			return changedDrift(in.Asset.Name, "kubernetes service differs"), nil
		}
	}
	return inSyncDrift(in.Asset.Name, "kubernetes compute is in sync"), nil
}

func (d *ComputeDriver) Apply(ctx context.Context, in registry.AssetInput) (registry.AssetResult, error) {
	if err := ctx.Err(); err != nil {
		return registry.AssetResult{}, err
	}
	spec, err := decodeCompute(in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	if spec.ObserveExisting {
		deploymentName := computeDeploymentName(in, spec)
		deployment, ok, err := d.backend.GetDeployment(ctx, namespace(in), deploymentName)
		if err != nil {
			return registry.AssetResult{}, err
		}
		if !ok {
			return registry.AssetResult{}, fmt.Errorf("observed deployment %s is missing", deploymentName)
		}
		outputs := map[string]string{"id": deploymentName, "image": deployment.Container.Image}
		if len(spec.Ports) > 0 {
			svcName := computeServiceName(in, spec)
			svc, ok, err := d.backend.GetService(ctx, namespace(in), svcName)
			if err != nil {
				return registry.AssetResult{}, err
			}
			if !ok {
				return registry.AssetResult{}, fmt.Errorf("observed service %s is missing", svcName)
			}
			if port := firstServicePort(svc.Ports); port > 0 {
				outputs["address"] = fmt.Sprintf("%s.%s.svc.cluster.local:%d", svc.Name, namespace(in), port)
			}
		}
		return registry.AssetResult{Outputs: outputs}, nil
	}
	if in.Asset.Rollout != nil {
		// Bootstrapping a new baseline uses the desired image. Once it exists,
		// keep the running image and let the rollout controller promote the
		// requested revision after ACA.
		if existing, ok, err := d.backend.GetDeployment(ctx, namespace(in), computeDeploymentName(in, spec)); err == nil && ok {
			spec.Image = existing.Container.Image
		}
	}
	payload, err := loadWorkloadPayload(ctx, in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	env, err := driverutil.ResolveEnv(ctx, d.resolver, spec.Env)
	if err != nil {
		return registry.AssetResult{}, err
	}
	managed := atlasManaged(in)
	hashPayload := payload
	if managed {
		hashPayload.Replicas = nil
	}
	hash := hashWithPayload(computeHash(in, spec, env), hashPayload)
	replicas := max(1, driverutil.IntValue(spec.Replicas, 1))
	if payload.Replicas != nil && *payload.Replicas > 0 {
		replicas = *payload.Replicas
	}
	if managed {
		if existing, exists, getErr := d.backend.GetDeployment(ctx, namespace(in), computeDeploymentName(in, spec)); getErr == nil && exists {
			// Preserve Atlas's live replica count across Guardian reapplies.
			replicas = existing.Replicas
		} else if raw, has := in.Labels["atlas.strata.io/bootstrap-replicas"]; has {
			if n, parseErr := strconv.Atoi(strings.TrimSpace(raw)); parseErr == nil && n >= 0 {
				replicas = n
			}
		}
	}
	container, err := buildComputeContainer(ctx, in, d.resolver, spec)
	if err != nil {
		return registry.AssetResult{}, err
	}
	container.Env = env
	if !driverutil.AutoInstrumentDisabled(spec.Labels) {
		container.Env = driverutil.ApplyObservabilityEnv(env, in, "kubernetes", "http://otel-collector.otel.svc.cluster.local:4317")
	}
	container.Image = spec.Image
	deployment := Deployment{
		Namespace:         namespace(in),
		Name:              computeDeploymentName(in, spec),
		Kind:              "Compute",
		Hash:              hash,
		Labels:            driverutil.Labels("kubernetes", in, hash),
		Replicas:          replicas,
		ReadyReplicas:     replicas,
		AvailableReplicas: replicas,
		Container:         container,
		HostUsers:         spec.HostUsers,
		HostNetwork:       spec.HostNetwork,
		HostPID:           spec.HostPID,
		HostIPC:           spec.HostIPC,
		AllowZeroReplicas: managed,
	}
	if managed {
		if deployment.Labels == nil {
			deployment.Labels = map[string]string{}
		}
		for k, v := range in.Labels {
			deployment.Labels[k] = v
		}
	}
	for key, value := range spec.Labels {
		if deployment.Labels == nil {
			deployment.Labels = map[string]string{}
		}
		if _, reserved := deployment.Labels[key]; reserved {
			continue
		}
		deployment.Labels[key] = value
	}
	applyWorkloadPayload(&deployment, payload)
	if err := validateEffectiveKubernetesDeployment(deployment); err != nil {
		return registry.AssetResult{}, err
	}
	// Join every referenced network so its NetworkPolicy selects these pods.
	if len(spec.Networks) > 0 {
		if deployment.Labels == nil {
			deployment.Labels = map[string]string{}
		}
		for _, network := range spec.Networks {
			if ref := strings.TrimSpace(network); ref != "" {
				deployment.Labels[networkPodLabel(ref)] = "true"
			}
		}
	}
	markDeploymentReady(&deployment)
	if err := d.backend.UpsertDeployment(ctx, deployment); err != nil {
		return registry.AssetResult{}, err
	}
	outputs := map[string]string{"id": computeDeploymentName(in, spec), "image": deployment.Container.Image}
	ports := toServicePorts(spec.Ports)
	if len(payload.ServicePorts) > 0 {
		ports = append([]ServicePort(nil), payload.ServicePorts...)
	}
	if len(ports) > 0 {
		name := computeServiceName(in, spec)
		if err := d.backend.UpsertService(ctx, Service{
			Namespace:   namespace(in),
			Name:        name,
			Hash:        hash,
			Type:        firstNonEmpty(payload.ServiceType, "ClusterIP"),
			Labels:      driverutil.Labels("kubernetes", in, hash),
			Annotations: payload.ServiceAnnotations,
			Selector:    selectorForLabels(deployment.Labels),
			Ports:       ports,
		}); err != nil {
			return registry.AssetResult{}, err
		}
		if port := firstServicePort(ports); port > 0 {
			outputs["address"] = fmt.Sprintf("%s.%s.svc.cluster.local:%d", name, namespace(in), port)
		}
	}
	return registry.AssetResult{Outputs: outputs}, nil
}

func (d *ComputeDriver) Destroy(ctx context.Context, in registry.AssetInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	spec, err := decodeCompute(in)
	if err != nil {
		return err
	}
	deploymentName := computeDeploymentName(in, spec)
	if in.Asset.Rollout != nil {
		// Reap any sibling tracks created by the rollout controller. The
		// baseline is handled below (or left alone for observeExisting).
		for _, track := range []string{"canary", "green"} {
			_ = d.backend.DeleteDeployment(ctx, namespace(in), deploymentName+"-"+track)
			_ = d.backend.DeleteService(ctx, namespace(in), in.Asset.Name+"-"+track)
		}
	}
	if spec.ObserveExisting {
		return nil
	}
	if err := d.backend.DeleteDeployment(ctx, namespace(in), deploymentName); err != nil {
		return err
	}
	return d.backend.DeleteService(ctx, namespace(in), computeServiceName(in, spec))
}

func (d *TraefikRouteDriver) Check(ctx context.Context, in registry.AssetInput) error {
	return ctx.Err()
}

func (d *TraefikRouteDriver) ObserveState(ctx context.Context, in registry.AssetInput) (*taskdomain.HealthObservation, *taskdomain.ApplyReadiness, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return &taskdomain.HealthObservation{Status: taskdomain.HealthHealthy, Summary: "Traefik route is managed by bootstrap"}, &taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessReady, Summary: "Traefik route metadata is ready"}, nil
}

func (d *TraefikRouteDriver) Diff(ctx context.Context, in registry.AssetInput) (taskdomain.DriftReport, error) {
	if err := ctx.Err(); err != nil {
		return taskdomain.DriftReport{}, err
	}
	spec, err := decodeTraefikRoute(in)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	if in.Store == nil {
		return changedDrift(in.Asset.Name, "Traefik route metadata pending"), nil
	}
	if strings.TrimSpace(in.Outputs[in.Asset.Name+".hostname"]) != strings.TrimSpace(spec.Hostname) ||
		strings.TrimSpace(in.Outputs[in.Asset.Name+".target"]) != strings.TrimSpace(spec.Target) ||
		strings.TrimSpace(in.Outputs[in.Asset.Name+".portName"]) != strings.TrimSpace(spec.PortName) {
		return changedDrift(in.Asset.Name, "Traefik route metadata differs"), nil
	}
	return inSyncDrift(in.Asset.Name, "Traefik route metadata is in sync"), nil
}

func (d *TraefikRouteDriver) Apply(ctx context.Context, in registry.AssetInput) (registry.AssetResult, error) {
	if err := ctx.Err(); err != nil {
		return registry.AssetResult{}, err
	}
	spec, err := decodeTraefikRoute(in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	return registry.AssetResult{Outputs: map[string]string{
		"hostname": spec.Hostname,
		"target":   spec.Target,
		"portName": spec.PortName,
		"mode":     "bootstrap",
	}}, nil
}

func (d *TraefikRouteDriver) Destroy(ctx context.Context, in registry.AssetInput) error {
	return ctx.Err()
}

func (d *LoadBalancerDriver) Check(ctx context.Context, in registry.AssetInput) error {
	return d.checkReferences(ctx, in)
}

func (d *LoadBalancerDriver) ObserveState(ctx context.Context, in registry.AssetInput) (*taskdomain.HealthObservation, *taskdomain.ApplyReadiness, error) {
	return d.observeServiceBackedState(ctx, in, workloadName(in, "lb"), serviceName(in, "lb"), "kubernetes load balancer is ready")
}

func (d *LoadBalancerDriver) Diff(ctx context.Context, in registry.AssetInput) (taskdomain.DriftReport, error) {
	if err := ctx.Err(); err != nil {
		return taskdomain.DriftReport{}, err
	}
	spec, err := decodeLoadBalancer(in)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	payload, err := loadWorkloadPayload(ctx, in)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	serviceType := resolvedKubernetesServiceType(spec.ServiceType, payload.ServiceType, "LoadBalancer")
	hash := hashWithPayload(loadBalancerHash(in, spec), payload)
	deployment, ok, err := d.backend.GetDeployment(ctx, namespace(in), workloadName(in, "lb"))
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	if !ok || deployment.Hash != hash {
		return changedDrift(in.Asset.Name, "kubernetes load balancer deployment differs"), nil
	}
	service, ok, err := d.backend.GetService(ctx, namespace(in), serviceName(in, "lb"))
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	if !ok || service.Hash != hash || service.Type != serviceType {
		return changedDrift(in.Asset.Name, "kubernetes load balancer service differs"), nil
	}
	return inSyncDrift(in.Asset.Name, "kubernetes load balancer is in sync"), nil
}

func (d *LoadBalancerDriver) Apply(ctx context.Context, in registry.AssetInput) (registry.AssetResult, error) {
	if err := ctx.Err(); err != nil {
		return registry.AssetResult{}, err
	}
	spec, err := decodeLoadBalancer(in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	payload, err := loadWorkloadPayload(ctx, in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	serviceType := resolvedKubernetesServiceType(spec.ServiceType, payload.ServiceType, "LoadBalancer")
	hash := hashWithPayload(loadBalancerHash(in, spec), payload)
	bootstrapConfig, err := d.loadBalancerBootstrap(in, spec)
	if err != nil {
		return registry.AssetResult{}, err
	}
	container := Container{
		Name:            "lb-edge",
		Image:           loadBalancerImage(spec),
		ImagePullPolicy: "IfNotPresent",
		Env: map[string]string{
			"LB_BOOTSTRAP": bootstrapConfig,
		},
		Ports: toListenerServicePorts(spec.Listeners),
	}
	deployment := Deployment{
		Namespace:         namespace(in),
		Name:              workloadName(in, "lb"),
		Kind:              "LoadBalancer",
		Hash:              hash,
		Labels:            driverutil.Labels("kubernetes", in, hash),
		Replicas:          1,
		ReadyReplicas:     1,
		AvailableReplicas: 1,
		Container:         container,
	}
	applyWorkloadPayload(&deployment, payload)
	deployment.Container.Env = driverutil.ApplyLBOtelEnv(deployment.Container.Env, in)
	markDeploymentReady(&deployment)
	if err := d.backend.UpsertDeployment(ctx, deployment); err != nil {
		return registry.AssetResult{}, err
	}
	ports := toListenerServicePorts(spec.Listeners)
	if len(payload.ServicePorts) > 0 {
		ports = append([]ServicePort(nil), payload.ServicePorts...)
	}
	if err := d.backend.UpsertService(ctx, Service{
		Namespace:   namespace(in),
		Name:        serviceName(in, "lb"),
		Hash:        hash,
		Type:        serviceType,
		Labels:      driverutil.Labels("kubernetes", in, hash),
		Annotations: payload.ServiceAnnotations,
		Selector:    selectorForLabels(deployment.Labels),
		Ports:       ports,
	}); err != nil {
		return registry.AssetResult{}, err
	}
	outputs := map[string]string{"id": workloadName(in, "lb")}
	if port := firstServicePort(ports); port > 0 {
		outputs["address"] = fmt.Sprintf("%s.%s.svc.cluster.local:%d", serviceName(in, "lb"), namespace(in), port)
	}
	return registry.AssetResult{Outputs: outputs}, nil
}

func (d *LoadBalancerDriver) Destroy(ctx context.Context, in registry.AssetInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := d.backend.DeleteDeployment(ctx, namespace(in), workloadName(in, "lb")); err != nil {
		return err
	}
	return d.backend.DeleteService(ctx, namespace(in), serviceName(in, "lb"))
}

func (d *ObjectStoreDriver) Check(ctx context.Context, in registry.AssetInput) error {
	spec, err := decodeObjectStore(in)
	if err != nil {
		return err
	}
	if spec.Endpoint != "" {
		return ctx.Err()
	}
	return d.checkReferences(ctx, in)
}

func (d *ObjectStoreDriver) ObserveState(ctx context.Context, in registry.AssetInput) (*taskdomain.HealthObservation, *taskdomain.ApplyReadiness, error) {
	spec, err := decodeObjectStore(in)
	if err != nil {
		return nil, nil, err
	}
	if spec.Endpoint != "" {
		return observeExternalObjectStore(ctx, spec.Endpoint)
	}
	return d.observeServiceBackedState(ctx, in, workloadName(in, "obj"), serviceName(in, "obj"), "kubernetes object store is ready")
}

func (d *ObjectStoreDriver) Diff(ctx context.Context, in registry.AssetInput) (taskdomain.DriftReport, error) {
	spec, err := decodeObjectStore(in)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	if spec.Endpoint != "" {
		return externalObjectStoreDiff(ctx, in, spec.Endpoint)
	}
	payload, err := loadWorkloadPayload(ctx, in)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	return d.diffServiceBackedDeployment(ctx, in, workloadName(in, "obj"), serviceName(in, "obj"), hashWithPayload(objectStoreHash(in), payload))
}

func (d *ObjectStoreDriver) Apply(ctx context.Context, in registry.AssetInput) (registry.AssetResult, error) {
	spec, err := decodeObjectStore(in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	if spec.Endpoint != "" {
		return registry.AssetResult{Outputs: map[string]string{
			"id":       in.Asset.Name,
			"endpoint": spec.Endpoint,
		}}, nil
	}
	payload, err := loadWorkloadPayload(ctx, in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	hash := hashWithPayload(objectStoreHash(in), payload)
	runAsRoot := int64(0)
	container := Container{
		Name:         "minio",
		Image:        "docker.io/bitnamilegacy/minio:latest",
		Command:      []string{"minio"},
		Args:         []string{"server", "/data", "--console-address=:9001"},
		Env:          map[string]string{"MINIO_ROOT_USER": "minio", "MINIO_ROOT_PASSWORD": "minio123"},
		Ports:        []ServicePort{{Name: "api", Port: 9000, TargetPort: 9000, Protocol: "TCP"}, {Name: "console", Port: 9001, TargetPort: 9001, Protocol: "TCP"}},
		VolumeMounts: objectStoreMounts(in, spec),
		RunAsUser:    &runAsRoot,
	}
	deployment := Deployment{
		Namespace:         namespace(in),
		Name:              workloadName(in, "obj"),
		Kind:              "ObjectStore",
		Hash:              hash,
		Labels:            driverutil.Labels("kubernetes", in, hash),
		Replicas:          1,
		ReadyReplicas:     1,
		AvailableReplicas: 1,
		Container:         container,
	}
	applyWorkloadPayload(&deployment, payload)
	markDeploymentReady(&deployment)
	if err := d.backend.UpsertDeployment(ctx, deployment); err != nil {
		return registry.AssetResult{}, err
	}
	servicePorts := container.Ports
	if len(payload.ServicePorts) > 0 {
		servicePorts = append([]ServicePort(nil), payload.ServicePorts...)
	}
	if err := d.backend.UpsertService(ctx, Service{
		Namespace: namespace(in),
		Name:      serviceName(in, "obj"),
		Hash:      hash,
		Type:      firstNonEmpty(payload.ServiceType, "ClusterIP"),
		Labels:    driverutil.Labels("kubernetes", in, hash),
		Selector:  selectorForLabels(deployment.Labels),
		Ports:     servicePorts,
	}); err != nil {
		return registry.AssetResult{}, err
	}
	port := firstServicePort(servicePorts)
	return registry.AssetResult{Outputs: map[string]string{
		"id":       workloadName(in, "obj"),
		"endpoint": fmt.Sprintf("http://%s.%s.svc.cluster.local:%d", serviceName(in, "obj"), namespace(in), port),
	}}, nil
}

func (d *ObjectStoreDriver) Destroy(ctx context.Context, in registry.AssetInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	spec, err := decodeObjectStore(in)
	if err != nil {
		return err
	}
	if spec.Endpoint != "" {
		return nil
	}
	if err := d.backend.DeleteDeployment(ctx, namespace(in), workloadName(in, "obj")); err != nil {
		return err
	}
	return d.backend.DeleteService(ctx, namespace(in), serviceName(in, "obj"))
}

func (d *SQLDatabaseDriver) Check(ctx context.Context, in registry.AssetInput) error {
	return d.checkReferences(ctx, in)
}

func (d *SQLDatabaseDriver) ObserveState(ctx context.Context, in registry.AssetInput) (*taskdomain.HealthObservation, *taskdomain.ApplyReadiness, error) {
	return d.observeServiceBackedState(ctx, in, workloadName(in, "db"), serviceName(in, "db"), "kubernetes database is ready")
}

func (d *SQLDatabaseDriver) Diff(ctx context.Context, in registry.AssetInput) (taskdomain.DriftReport, error) {
	payload, err := loadWorkloadPayload(ctx, in)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	return d.diffServiceBackedDeployment(ctx, in, workloadName(in, "db"), serviceName(in, "db"), hashWithPayload(sqlDatabaseHash(in), payload))
}

func (d *SQLDatabaseDriver) Apply(ctx context.Context, in registry.AssetInput) (registry.AssetResult, error) {
	spec, err := decodeSQLDatabase(in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	payload, err := loadWorkloadPayload(ctx, in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	image, port, env := sqlDatabaseImagePortEnv(spec)
	hash := hashWithPayload(sqlDatabaseHash(in), payload)
	container := Container{
		Name:         "database",
		Image:        image,
		Env:          env,
		Ports:        []ServicePort{{Name: "db", Protocol: "TCP", Port: port, TargetPort: port}},
		VolumeMounts: sqlDatabaseMounts(in, spec),
	}
	deployment := Deployment{
		Namespace:         namespace(in),
		Name:              workloadName(in, "db"),
		Kind:              "SQLDatabase",
		Hash:              hash,
		Labels:            driverutil.Labels("kubernetes", in, hash),
		Replicas:          1,
		ReadyReplicas:     1,
		AvailableReplicas: 1,
		Container:         container,
	}
	applyWorkloadPayload(&deployment, payload)
	markDeploymentReady(&deployment)
	if err := d.backend.UpsertDeployment(ctx, deployment); err != nil {
		return registry.AssetResult{}, err
	}
	servicePorts := container.Ports
	if len(payload.ServicePorts) > 0 {
		servicePorts = append([]ServicePort(nil), payload.ServicePorts...)
	}
	if err := d.backend.UpsertService(ctx, Service{
		Namespace: namespace(in),
		Name:      serviceName(in, "db"),
		Hash:      hash,
		Type:      firstNonEmpty(payload.ServiceType, "ClusterIP"),
		Labels:    driverutil.Labels("kubernetes", in, hash),
		Selector:  selectorForLabels(deployment.Labels),
		Ports:     servicePorts,
	}); err != nil {
		return registry.AssetResult{}, err
	}
	engine := strings.ToLower(spec.Engine)
	resolvedPort := firstServicePort(servicePorts)
	return registry.AssetResult{Outputs: map[string]string{
		"id":     workloadName(in, "db"),
		"engine": engine,
		"url":    fmt.Sprintf("%s://%s.%s.svc.cluster.local:%d/%s", engine, serviceName(in, "db"), namespace(in), resolvedPort, defaultDatabaseName(spec, in.Asset.Name)),
	}}, nil
}

func (d *SQLDatabaseDriver) Destroy(ctx context.Context, in registry.AssetInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := d.backend.DeleteDeployment(ctx, namespace(in), workloadName(in, "db")); err != nil {
		return err
	}
	return d.backend.DeleteService(ctx, namespace(in), serviceName(in, "db"))
}

func (d *ObservabilityDriver) Check(ctx context.Context, in registry.AssetInput) error {
	return d.checkReferences(ctx, in)
}

func (d *ObservabilityDriver) ObserveState(ctx context.Context, in registry.AssetInput) (*taskdomain.HealthObservation, *taskdomain.ApplyReadiness, error) {
	if spec, err := decodeObservability(in); err == nil && observabilityEnvOnly(spec) {
		return &taskdomain.HealthObservation{Status: taskdomain.HealthHealthy, Summary: "observability environment injection is ready"},
			&taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessReady, Summary: "observability environment injection is ready"}, nil
	}
	return d.observeServiceBackedState(ctx, in, workloadName(in, "obs"), serviceName(in, "obs"), "kubernetes observability stack is ready")
}

func (d *ObservabilityDriver) Diff(ctx context.Context, in registry.AssetInput) (taskdomain.DriftReport, error) {
	if spec, err := decodeObservability(in); err == nil && observabilityEnvOnly(spec) {
		return inSyncDrift(in.Asset.Name, "observability environment injection is applied by target compute assets"), nil
	}
	payload, err := loadWorkloadPayload(ctx, in)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	return d.diffServiceBackedDeployment(ctx, in, workloadName(in, "obs"), serviceName(in, "obs"), hashWithPayload(observabilityHash(in), payload))
}

func (d *ObservabilityDriver) Apply(ctx context.Context, in registry.AssetInput) (registry.AssetResult, error) {
	spec, err := decodeObservability(in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	if observabilityEnvOnly(spec) {
		endpoint := strings.TrimSpace(spec.Endpoint)
		if endpoint == "" {
			endpoint = "http://otel-collector.otel.svc.cluster.local:4317"
		}
		return registry.AssetResult{Outputs: map[string]string{"endpoint": endpoint, "mode": "env"}}, nil
	}
	payload, err := loadWorkloadPayload(ctx, in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	hash := hashWithPayload(observabilityHash(in), payload)
	port := observabilityPort(spec)
	container := Container{
		Name:         "otelcol",
		Image:        "otel/opentelemetry-collector-contrib:0.102.1",
		Command:      []string{"otelcol-contrib"},
		Args:         []string{"--config=/etc/otelcol/config.yaml"},
		Ports:        []ServicePort{{Name: "otlp", Protocol: "TCP", Port: port, TargetPort: port}},
		VolumeMounts: observabilityMounts(in, spec),
		InlineFiles:  observabilityInlineFiles(spec),
	}
	if spec.Config != "" {
		subPath, err := singleConfigFileName(ctx, in, spec.Config, []string{"k8s", "kubernetes"})
		if err != nil {
			return registry.AssetResult{}, err
		}
		container.VolumeMounts = append(container.VolumeMounts, VolumeMount{
			SourceKind: "ConfigMap",
			SourceName: configMapName(in, spec.Config),
			MountPath:  "/etc/otelcol/config.yaml",
			SubPath:    subPath,
			ReadOnly:   true,
		})
	} else if len(container.InlineFiles) > 0 {
		container.VolumeMounts = append(container.VolumeMounts, VolumeMount{
			SourceKind: "InlineFile",
			SourceName: "config.yaml",
			MountPath:  "/etc/otelcol/config.yaml",
			SubPath:    "config.yaml",
			ReadOnly:   true,
		})
	}
	deployment := Deployment{
		Namespace:         namespace(in),
		Name:              workloadName(in, "obs"),
		Kind:              "Observability",
		Hash:              hash,
		Labels:            driverutil.Labels("kubernetes", in, hash),
		Replicas:          1,
		ReadyReplicas:     1,
		AvailableReplicas: 1,
		Container:         container,
	}
	applyWorkloadPayload(&deployment, payload)
	markDeploymentReady(&deployment)
	if err := d.backend.UpsertDeployment(ctx, deployment); err != nil {
		return registry.AssetResult{}, err
	}
	servicePorts := container.Ports
	if len(payload.ServicePorts) > 0 {
		servicePorts = append([]ServicePort(nil), payload.ServicePorts...)
	}
	if err := d.backend.UpsertService(ctx, Service{
		Namespace: namespace(in),
		Name:      serviceName(in, "obs"),
		Hash:      hash,
		Type:      firstNonEmpty(payload.ServiceType, "ClusterIP"),
		Labels:    driverutil.Labels("kubernetes", in, hash),
		Selector:  selectorForLabels(deployment.Labels),
		Ports:     servicePorts,
	}); err != nil {
		return registry.AssetResult{}, err
	}
	resolvedPort := firstServicePort(servicePorts)
	return registry.AssetResult{Outputs: map[string]string{
		"id":       workloadName(in, "obs"),
		"endpoint": fmt.Sprintf("%s.%s.svc.cluster.local:%d", serviceName(in, "obs"), namespace(in), resolvedPort),
	}}, nil
}

func (d *ObservabilityDriver) Destroy(ctx context.Context, in registry.AssetInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if spec, err := decodeObservability(in); err == nil && observabilityEnvOnly(spec) {
		return nil
	}
	if err := d.backend.DeleteDeployment(ctx, namespace(in), workloadName(in, "obs")); err != nil {
		return err
	}
	return d.backend.DeleteService(ctx, namespace(in), serviceName(in, "obs"))
}

func (d *K8sResourceDriver) Check(ctx context.Context, in registry.AssetInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	manifest, ok, err := loadK8sResourceManifest(ctx, in)
	if err != nil {
		return err
	}
	if ok {
		return validateManifestHardening(manifest)
	}
	return nil
}

func (d *K8sResourceDriver) ObserveState(ctx context.Context, in registry.AssetInput) (*taskdomain.HealthObservation, *taskdomain.ApplyReadiness, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return &taskdomain.HealthObservation{Status: taskdomain.HealthHealthy, Summary: "kubernetes manifest applied"}, &taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessReady, Summary: "kubernetes manifest is ready"}, nil
}

func (d *K8sResourceDriver) Diff(ctx context.Context, in registry.AssetInput) (taskdomain.DriftReport, error) {
	if err := ctx.Err(); err != nil {
		return taskdomain.DriftReport{}, err
	}
	manifest, ok, err := loadK8sResourceManifest(ctx, in)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	if !ok {
		return changedDrift(in.Asset.Name, "kubernetes manifest payload is missing"), nil
	}
	if err := validateManifestHardening(manifest); err != nil {
		return taskdomain.DriftReport{}, err
	}
	if in.Store == nil {
		return changedDrift(in.Asset.Name, "kubernetes manifest outputs pending"), nil
	}
	canonical, err := canonicalK8sResourceManifest(in, manifest)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	hash := hashWithPayload(driverutil.AssetHash(in), string(canonical))
	if strings.TrimSpace(in.Outputs[in.Asset.Name+".manifestHash"]) != hash {
		return changedDrift(in.Asset.Name, "kubernetes manifest differs"), nil
	}
	if atlasManaged(in) {
		drifted, checkErr := d.atlasManifestLiveDrift(ctx, in, canonical)
		if checkErr != nil {
			return taskdomain.DriftReport{}, checkErr
		}
		if drifted {
			return changedDrift(in.Asset.Name, "atlas-managed kubernetes workload differs"), nil
		}
	}
	return inSyncDrift(in.Asset.Name, "kubernetes manifest is in sync"), nil
}

func (d *K8sResourceDriver) Apply(ctx context.Context, in registry.AssetInput) (registry.AssetResult, error) {
	if err := ctx.Err(); err != nil {
		return registry.AssetResult{}, err
	}
	spec, err := decodeK8sResource(in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	manifest, ok, err := loadK8sResourceManifest(ctx, in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	if !ok {
		return registry.AssetResult{}, fmt.Errorf("asset %s: payload.k8s is required", in.Asset.Name)
	}
	if err := validateManifestHardening(manifest); err != nil {
		return registry.AssetResult{}, err
	}
	canonical, err := canonicalK8sResourceManifest(in, manifest)
	if err != nil {
		return registry.AssetResult{}, err
	}
	toApply := manifest
	if atlasManaged(in) {
		bootstrap := int64(-1)
		if raw, has := in.Labels["atlas.strata.io/bootstrap-replicas"]; has {
			if n, parseErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); parseErr == nil && n >= 0 {
				bootstrap = n
			}
		}
		toApplyBytes, normErr := normalizeAtlasManagedK8sManifest(string(manifest), in.Labels,
			func(kind, objNS, name string, current any, has bool) (any, bool) {
				ns := strings.TrimSpace(objNS)
				if ns == "" {
					ns = strings.TrimSpace(spec.Namespace)
					if ns == "" {
						ns = namespace(in)
					}
				}
				if kind == "Deployment" {
					if _, exists, getErr := d.backend.GetDeployment(ctx, ns, name); getErr == nil && exists {
						return nil, false
					}
				}
				if bootstrap >= 0 {
					return bootstrap, true
				}
				if has {
					return current, true
				}
				return nil, false
			})
		if normErr != nil {
			return registry.AssetResult{}, fmt.Errorf("normalize atlas manifest: %w", normErr)
		}
		toApply = []byte(toApplyBytes)
	}
	if err := d.backend.ApplyManifest(ctx, spec.Namespace, toApply); err != nil {
		return registry.AssetResult{}, fmt.Errorf("apply kubernetes manifest: %w", err)
	}
	hash := hashWithPayload(driverutil.AssetHash(in), string(canonical))
	return registry.AssetResult{Outputs: map[string]string{"manifestHash": hash}}, nil
}

// atlasManifestLiveDrift checks the managed Deployment labels in the local
// cluster. Intent outputs are shared across capacity-pool fan-out tasks, so a
// hash-only comparison can wrongly report a spill pool in sync after only the
// home pool applied the manifest.
func (d *K8sResourceDriver) atlasManifestLiveDrift(ctx context.Context, in registry.AssetInput, manifest []byte) (bool, error) {
	objects, err := parseManifestObjects(string(manifest))
	if err != nil {
		return false, err
	}
	checked := 0
	for _, obj := range objects {
		if obj.GetKind() != "Deployment" {
			continue
		}
		checked++
		ns := strings.TrimSpace(obj.GetNamespace())
		if ns == "" {
			ns = strings.TrimSpace(namespace(in))
		}
		live, ok, err := d.backend.GetDeployment(ctx, ns, obj.GetName())
		if err != nil {
			return false, err
		}
		if !ok {
			return true, nil
		}
		for k, v := range in.Labels {
			if live.Labels[k] != v {
				return true, nil
			}
		}
	}
	if checked == 0 {
		// Raw manifests without a Deployment (for example CronJob-only
		// partitions) fall back to the outputs hash comparison above.
		return false, nil
	}
	return false, nil
}

func canonicalK8sResourceManifest(in registry.AssetInput, manifest []byte) ([]byte, error) {
	if !atlasManaged(in) {
		return manifest, nil
	}
	normalized, err := normalizeAtlasManagedK8sManifest(string(manifest), in.Labels,
		func(_ string, _ string, _ string, _ any, _ bool) (any, bool) { return nil, false })
	if err != nil {
		return nil, fmt.Errorf("normalize atlas manifest: %w", err)
	}
	return []byte(normalized), nil
}

func (d *K8sResourceDriver) Destroy(ctx context.Context, in registry.AssetInput) error {
	return ctx.Err()
}

// loadK8sResourceManifest returns the raw manifest bytes referenced by the
// asset's k8s/kubernetes payload. Multi-document YAML is passed through
// unchanged.
func loadK8sResourceManifest(ctx context.Context, in registry.AssetInput) ([]byte, bool, error) {
	if in.Store == nil || len(in.Asset.Payload) == 0 {
		return nil, false, nil
	}
	logicalPath := ""
	for _, key := range []string{"k8s", "kubernetes"} {
		if value := strings.TrimSpace(in.Asset.Payload[key]); value != "" {
			logicalPath = value
			break
		}
	}
	if logicalPath == "" {
		return nil, false, nil
	}
	content, err := in.Store.ReadFile(ctx, logicalPath)
	if err != nil {
		return nil, false, fmt.Errorf("read payload %s: %w", logicalPath, err)
	}
	return content, true, nil
}

func decodeK8sResource(in registry.AssetInput) (*assetdefs.K8sResourceSpec, error) {
	typed, err := driverutil.DecodeAsset(in)
	if err != nil {
		return nil, err
	}
	spec, ok := typed.(*assetdefs.K8sResourceSpec)
	if !ok {
		return nil, fmt.Errorf("expected K8sResourceSpec, got %T", typed)
	}
	return spec, nil
}

func (d *baseDriver) checkReferences(ctx context.Context, in registry.AssetInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, dep := range in.Asset.DependsOn {
		asset, ok := in.Assets[dep]
		if !ok {
			continue
		}
		switch asset.Type {
		case "Config":
			if _, _, err := d.backend.GetConfigMap(ctx, namespace(in), configMapName(in, dep)); err != nil {
				return err
			}
		case "Volume":
			_, typed, err := driverutil.DecodeNamedAsset(in, dep)
			if err != nil {
				return err
			}
			spec := typed.(*assetdefs.VolumeSpec)
			if driverutil.BoolValue(spec.Ephemeral) {
				continue
			}
			if _, _, err := d.backend.GetClaim(ctx, namespace(in), volumeClaimName(in, spec, dep)); err != nil {
				return err
			}
		case "ImageBuild":
			if err := d.checkImageBuildExists(ctx, in, dep); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *baseDriver) checkImageBuildExists(ctx context.Context, in registry.AssetInput, depName string) error {
	_, typed, err := driverutil.DecodeNamedAsset(in, depName)
	if err != nil {
		return err
	}
	_ = typed.(*assetdefs.ImageBuildSpec)
	imageRef, err := resolveImageBuildRef(ctx, in, depName)
	if err != nil {
		return err
	}
	if imageRef == "" {
		return fmt.Errorf("image build dependency %s has no imageRef yet", depName)
	}
	host, repo, tag, ok := parseImageRef(imageRef)
	if !ok {
		return fmt.Errorf("image build dependency %s has invalid imageRef %q", depName, imageRef)
	}
	url := fmt.Sprintf("http://%s/v2/%s/manifests/%s", host, repo, tag)
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return fmt.Errorf("check image %s: %w", imageRef, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("registry unreachable for %s: %w", imageRef, err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("image %s not found in registry (status %d)", imageRef, resp.StatusCode)
	}
	return nil
}

func resolveImageBuildRef(_ context.Context, in registry.AssetInput, assetName string) (string, error) {
	return strings.TrimSpace(in.Outputs[assetName+".imageRef"]), nil
}

func (d *baseDriver) observeApplyReadiness(ctx context.Context, in registry.AssetInput) (*taskdomain.ApplyReadiness, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := d.checkReferences(ctx, in); err != nil {
		return &taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessBlocked, Summary: err.Error()}, nil
	}
	return &taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessReady, Summary: "dependencies resolved"}, nil
}

func (d *baseDriver) observeComputeHealth(ctx context.Context, in registry.AssetInput, expectService bool) (*taskdomain.HealthObservation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	deploymentName := workloadName(in, "compute")
	serviceLookupName := serviceName(in, "compute")
	if strings.EqualFold(strings.TrimSpace(in.Asset.Type), assetdomain.TypeCompute) {
		spec, err := decodeCompute(in)
		if err != nil {
			return nil, err
		}
		deploymentName = computeDeploymentName(in, spec)
		serviceLookupName = computeServiceName(in, spec)
	}
	deployment, ok, err := d.backend.GetDeployment(ctx, namespace(in), deploymentName)
	if err != nil {
		return nil, err
	}
	if !ok {
		return &taskdomain.HealthObservation{Status: taskdomain.HealthUnhealthy, Summary: fmt.Sprintf("kubernetes deployment %s missing", deploymentName)}, nil
	}
	if deployment.CrashLoopBackOff {
		reason := deployment.PodFailureReason
		if reason == "" {
			reason = "CrashLoopBackOff"
		}
		summary := fmt.Sprintf("kubernetes deployment has pods in %s", reason)
		if deployment.PodFailureMessage != "" {
			summary += ". " + deployment.PodFailureMessage
		}
		if events, _ := d.backend.GetPodEvents(ctx, deployment.Namespace, deployment.PodFailurePodName); len(events) > 0 {
			summary += "\n" + strings.Join(events, "\n")
		}
		return &taskdomain.HealthObservation{Status: taskdomain.HealthUnhealthy, Summary: summary}, nil
	}
	if deployment.ReadyReplicas < deployment.Replicas {
		return &taskdomain.HealthObservation{Status: taskdomain.HealthDegraded, Summary: fmt.Sprintf("kubernetes deployment %s is not ready", deploymentName)}, nil
	}
	if !expectService {
		return &taskdomain.HealthObservation{Status: taskdomain.HealthHealthy, Summary: "kubernetes workload is ready"}, nil
	}
	service, ok, err := d.backend.GetService(ctx, namespace(in), serviceLookupName)
	if err != nil {
		return nil, err
	}
	if !ok {
		return &taskdomain.HealthObservation{Status: taskdomain.HealthUnhealthy, Summary: fmt.Sprintf("kubernetes service %s missing", serviceLookupName)}, nil
	}
	return &taskdomain.HealthObservation{Status: taskdomain.HealthHealthy, Summary: fmt.Sprintf("kubernetes service %s is ready", service.Name)}, nil
}

func (d *baseDriver) observeServiceBackedState(ctx context.Context, in registry.AssetInput, deploymentName, serviceName, healthySummary string) (*taskdomain.HealthObservation, *taskdomain.ApplyReadiness, error) {
	readiness, err := d.observeApplyReadiness(ctx, in)
	if err != nil {
		return nil, nil, err
	}
	health, err := d.observeServiceBackedHealth(ctx, in, deploymentName, serviceName, healthySummary)
	if err != nil {
		return nil, nil, err
	}
	return health, readiness, nil
}

func (d *baseDriver) observeServiceBackedHealth(ctx context.Context, in registry.AssetInput, deploymentName, svcName, healthySummary string) (*taskdomain.HealthObservation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	deployment, ok, err := d.backend.GetDeployment(ctx, namespace(in), deploymentName)
	if err != nil {
		return nil, err
	}
	if !ok {
		return &taskdomain.HealthObservation{Status: taskdomain.HealthUnhealthy, Summary: fmt.Sprintf("kubernetes deployment %s missing", deploymentName)}, nil
	}
	if deployment.CrashLoopBackOff {
		reason := deployment.PodFailureReason
		if reason == "" {
			reason = "CrashLoopBackOff"
		}
		summary := fmt.Sprintf("kubernetes deployment has pods in %s", reason)
		if deployment.PodFailureMessage != "" {
			summary += ". " + deployment.PodFailureMessage
		}
		if events, _ := d.backend.GetPodEvents(ctx, deployment.Namespace, deployment.PodFailurePodName); len(events) > 0 {
			summary += "\n" + strings.Join(events, "\n")
		}
		return &taskdomain.HealthObservation{Status: taskdomain.HealthUnhealthy, Summary: summary}, nil
	}
	if deployment.ReadyReplicas < deployment.Replicas {
		return &taskdomain.HealthObservation{Status: taskdomain.HealthDegraded, Summary: fmt.Sprintf("kubernetes deployment %s is not ready", deploymentName)}, nil
	}
	service, ok, err := d.backend.GetService(ctx, namespace(in), svcName)
	if err != nil {
		return nil, err
	}
	if !ok {
		return &taskdomain.HealthObservation{Status: taskdomain.HealthUnhealthy, Summary: fmt.Sprintf("kubernetes service %s missing", svcName)}, nil
	}
	if healthySummary == "" {
		healthySummary = fmt.Sprintf("kubernetes service %s is ready", service.Name)
	}
	return &taskdomain.HealthObservation{Status: taskdomain.HealthHealthy, Summary: healthySummary}, nil
}

func (d *baseDriver) diffServiceBackedDeployment(ctx context.Context, in registry.AssetInput, deploymentName, svcName, hash string) (taskdomain.DriftReport, error) {
	if err := ctx.Err(); err != nil {
		return taskdomain.DriftReport{}, err
	}
	deployment, ok, err := d.backend.GetDeployment(ctx, namespace(in), deploymentName)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	if !ok || deployment.Hash != hash {
		return changedDrift(in.Asset.Name, "kubernetes deployment differs"), nil
	}
	service, ok, err := d.backend.GetService(ctx, namespace(in), svcName)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	if !ok || service.Hash != hash {
		return changedDrift(in.Asset.Name, "kubernetes service differs"), nil
	}
	return inSyncDrift(in.Asset.Name, "kubernetes resource is in sync"), nil
}

func decodeVolume(in registry.AssetInput) (*assetdefs.VolumeSpec, error) {
	typed, err := driverutil.DecodeAsset(in)
	if err != nil {
		return nil, err
	}
	spec, ok := typed.(*assetdefs.VolumeSpec)
	if !ok {
		return nil, fmt.Errorf("expected VolumeSpec, got %T", typed)
	}
	return spec, nil
}

func decodeConfig(in registry.AssetInput) (*assetdefs.ConfigSpec, error) {
	typed, err := driverutil.DecodeAsset(in)
	if err != nil {
		return nil, err
	}
	spec, ok := typed.(*assetdefs.ConfigSpec)
	if !ok {
		return nil, fmt.Errorf("expected ConfigSpec, got %T", typed)
	}
	return spec, nil
}

func decodeSecret(in registry.AssetInput) (*assetdefs.SecretSpec, error) {
	typed, err := driverutil.DecodeAsset(in)
	if err != nil {
		return nil, err
	}
	spec, ok := typed.(*assetdefs.SecretSpec)
	if !ok {
		return nil, fmt.Errorf("expected SecretSpec, got %T", typed)
	}
	return spec, nil
}

func decodeCompute(in registry.AssetInput) (*assetdefs.ComputeSpec, error) {
	typed, err := driverutil.DecodeAsset(in)
	if err != nil {
		return nil, err
	}
	spec, ok := typed.(*assetdefs.ComputeSpec)
	if !ok {
		return nil, fmt.Errorf("expected ComputeSpec, got %T", typed)
	}
	return spec, nil
}

func decodeLoadBalancer(in registry.AssetInput) (*assetdefs.LoadBalancerSpec, error) {
	typed, err := driverutil.DecodeAsset(in)
	if err != nil {
		return nil, err
	}
	spec, ok := typed.(*assetdefs.LoadBalancerSpec)
	if !ok {
		return nil, fmt.Errorf("expected LoadBalancerSpec, got %T", typed)
	}
	return spec, nil
}

func decodeTraefikRoute(in registry.AssetInput) (*assetdefs.TraefikRouteSpec, error) {
	typed, err := driverutil.DecodeAsset(in)
	if err != nil {
		return nil, err
	}
	spec, ok := typed.(*assetdefs.TraefikRouteSpec)
	if !ok {
		return nil, fmt.Errorf("expected TraefikRouteSpec, got %T", typed)
	}
	return spec, nil
}

func decodeObjectStore(in registry.AssetInput) (*assetdefs.ObjectStoreSpec, error) {
	typed, err := driverutil.DecodeAsset(in)
	if err != nil {
		return nil, err
	}
	spec, ok := typed.(*assetdefs.ObjectStoreSpec)
	if !ok {
		return nil, fmt.Errorf("expected ObjectStoreSpec, got %T", typed)
	}
	return spec, nil
}

func decodeSQLDatabase(in registry.AssetInput) (*assetdefs.SQLDatabaseSpec, error) {
	typed, err := driverutil.DecodeAsset(in)
	if err != nil {
		return nil, err
	}
	spec, ok := typed.(*assetdefs.SQLDatabaseSpec)
	if !ok {
		return nil, fmt.Errorf("expected SQLDatabaseSpec, got %T", typed)
	}
	return spec, nil
}

func decodeObservability(in registry.AssetInput) (*assetdefs.ObservabilitySpec, error) {
	typed, err := driverutil.DecodeAsset(in)
	if err != nil {
		return nil, err
	}
	spec, ok := typed.(*assetdefs.ObservabilitySpec)
	if !ok {
		return nil, fmt.Errorf("expected ObservabilitySpec, got %T", typed)
	}
	return spec, nil
}

func observabilityEnvOnly(spec *assetdefs.ObservabilitySpec) bool {
	if spec == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(spec.Mode)) {
	case "auto", "env":
		return true
	default:
		return false
	}
}

func atlasManaged(in registry.AssetInput) bool {
	if strings.EqualFold(strings.TrimSpace(in.Labels["atlas.strata.io/managed"]), "true") {
		return true
	}
	if props, ok := in.Asset.Properties["labels"].(map[string]string); ok {
		return strings.EqualFold(strings.TrimSpace(props["atlas.strata.io/managed"]), "true")
	}
	if props, ok := in.Asset.Properties["labels"].(map[string]any); ok {
		if v, ok := props["atlas.strata.io/managed"].(string); ok {
			return strings.EqualFold(strings.TrimSpace(v), "true")
		}
	}
	return false
}

func computeHash(in registry.AssetInput, spec *assetdefs.ComputeSpec, resolvedEnv map[string]string) string {
	refs := make([]string, 0, len(spec.VolumeMounts)+len(spec.ConfigMounts)+len(spec.SecretMounts)+len(spec.Networks)+len(resolvedEnv)+len(in.Labels))
	// Atlas-managed workloads ignore spec.replicas in the controller hash so
	// Atlas's live scale changes never fight Guardian.
	if atlasManaged(in) {
		props := make(map[string]any, len(in.Asset.Properties))
		for k, v := range in.Asset.Properties {
			props[k] = v
		}
		delete(props, "replicas")
		in.Asset.Properties = props
		labelKeys := make([]string, 0, len(in.Labels))
		for k := range in.Labels {
			labelKeys = append(labelKeys, k)
		}
		sort.Strings(labelKeys)
		for _, k := range labelKeys {
			refs = append(refs, "label:"+k+"="+in.Labels[k])
		}
	}
	for _, mount := range spec.VolumeMounts {
		refs = append(refs, mount.Volume)
	}
	for _, mount := range spec.ConfigMounts {
		refs = append(refs, mount.Config)
	}
	for _, mount := range spec.SecretMounts {
		refs = append(refs, mount.Secret+"|"+mount.Path+"|"+mount.File)
	}
	refs = append(refs, spec.Networks...)
	// Include resolved env values so rotating a secret triggers a redeploy.
	keys := make([]string, 0, len(resolvedEnv))
	for key := range resolvedEnv {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		refs = append(refs, "env:"+key+"="+resolvedEnv[key])
	}
	return driverutil.CompositeHash(in, refs...)
}

func loadBalancerHash(in registry.AssetInput, spec *assetdefs.LoadBalancerSpec) string {
	refs := append([]string{}, spec.Targets...)
	if spec.Config != "" {
		refs = append(refs, spec.Config)
	}
	return driverutil.CompositeHash(in, refs...)
}

func objectStoreHash(in registry.AssetInput) string { return driverutil.CompositeHash(in) }

func observeExternalObjectStore(ctx context.Context, endpoint string) (*taskdomain.HealthObservation, *taskdomain.ApplyReadiness, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(endpoint) == "" {
		return nil, nil, nil
	}
	return &taskdomain.HealthObservation{Status: taskdomain.HealthHealthy, Summary: "external object store reference resolved"}, &taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessReady, Summary: "external object store reference resolved"}, nil
}

func externalObjectStoreDiff(ctx context.Context, in registry.AssetInput, endpoint string) (taskdomain.DriftReport, error) {
	if err := ctx.Err(); err != nil {
		return taskdomain.DriftReport{}, err
	}
	if in.Store == nil {
		return changedDrift(in.Asset.Name, "external object store reference pending"), nil
	}
	want := strings.TrimSpace(endpoint)
	got := strings.TrimSpace(in.Outputs[in.Asset.Name+".endpoint"])
	if got != want {
		return changedDrift(in.Asset.Name, "external object store endpoint differs"), nil
	}
	return inSyncDrift(in.Asset.Name, "external object store reference"), nil
}

func sqlDatabaseHash(in registry.AssetInput) string   { return driverutil.CompositeHash(in) }
func observabilityHash(in registry.AssetInput) string { return driverutil.CompositeHash(in) }

func buildComputeContainer(ctx context.Context, in registry.AssetInput, resolver secrets.Resolver, spec *assetdefs.ComputeSpec) (Container, error) {
	env, err := driverutil.ResolveEnv(ctx, resolver, spec.Env)
	if err != nil {
		return Container{}, err
	}
	container := Container{
		Name:            in.Asset.Name,
		Image:           spec.Image,
		ImagePullPolicy: spec.ImagePullPolicy,
		Command:         []string(spec.Command),
		Args:            []string(spec.Args),
		Env:             env,
		Ports:           toServicePorts(spec.Ports),
		Privileged:      driverutil.BoolValue(spec.Privileged),
		Capabilities:    append([]string(nil), spec.Capabilities...),
	}
	if r := spec.Resources; r != nil {
		container.Resources = ContainerResources{
			CPURequest:    r.Requests.CPU,
			CPULimit:      r.Limits.CPU,
			MemoryRequest: r.Requests.Memory,
			MemoryLimit:   r.Limits.Memory,
		}
	}
	if er := spec.ExtendedResources; er != nil {
		container.Resources.ExtendedResources = make(map[string]string)
		for k, v := range er.Limits {
			container.Resources.ExtendedResources["limits."+k] = v
		}
		for k, v := range er.Requests {
			container.Resources.ExtendedResources["requests."+k] = v
		}
	}
	for _, mount := range spec.VolumeMounts {
		_, typed, err := driverutil.DecodeNamedAsset(in, mount.Volume)
		if err != nil {
			return Container{}, err
		}
		volume := typed.(*assetdefs.VolumeSpec)
		vm := VolumeMount{MountPath: mount.Path, ReadOnly: mount.ReadOnly}
		if driverutil.BoolValue(volume.Ephemeral) {
			vm.SourceKind = "EmptyDir"
			vm.SourceName = mount.Volume
			vm.Ephemeral = true
		} else {
			vm.SourceKind = "PersistentVolumeClaim"
			vm.SourceName = volumeClaimName(in, volume, mount.Volume)
		}
		container.VolumeMounts = append(container.VolumeMounts, vm)
	}
	for _, mount := range spec.ConfigMounts {
		cm := VolumeMount{
			SourceKind: "ConfigMap",
			SourceName: configMapName(in, mount.Config),
			MountPath:  mount.Path,
			ReadOnly:   mount.ReadOnly,
		}
		fileName, explicit, err := configMountFile(ctx, in, mount)
		if err != nil {
			return Container{}, err
		}
		if fileName != "" && (explicit || configMountUsesSubPath(mount.Path, fileName)) {
			cm.SubPath = fileName
		}
		container.VolumeMounts = append(container.VolumeMounts, cm)
	}
	for _, mount := range spec.SecretMounts {
		_, typed, err := driverutil.DecodeNamedAsset(in, mount.Secret)
		if err != nil {
			return Container{}, err
		}
		secretSpec, ok := typed.(*assetdefs.SecretSpec)
		if !ok {
			return Container{}, fmt.Errorf("secret mount %q is not a Secret asset", mount.Secret)
		}
		key := strings.TrimSpace(secretSpec.Key)
		if key == "" {
			key = "value"
		}
		file := strings.TrimSpace(mount.File)
		if file != "" && file != key {
			return Container{}, fmt.Errorf("secret mount %q file %q does not match Secret key %q", mount.Secret, file, key)
		}
		sourceName := strings.TrimSpace(secretSpec.ExistingSecret)
		if sourceName == "" {
			sourceName = secretObjectName(in, mount.Secret)
		}
		container.VolumeMounts = append(container.VolumeMounts, VolumeMount{
			SourceKind: "Secret",
			SourceName: sourceName,
			MountPath:  mount.Path,
			SubPath:    file,
			ReadOnly:   true,
		})
	}
	for _, mount := range spec.HostBindMounts {
		container.VolumeMounts = append(container.VolumeMounts, VolumeMount{
			SourceKind: "HostPath",
			SourceName: mount.Source,
			MountPath:  mount.Target,
			ReadOnly:   mount.ReadOnly,
		})
	}
	return container, nil
}

func (d *LoadBalancerDriver) loadBalancerBootstrap(in registry.AssetInput, spec *assetdefs.LoadBalancerSpec) (string, error) {
	entries := make([]string, 0, len(spec.Listeners))
	for _, listener := range spec.Listeners {
		if listener.Port == nil {
			continue
		}
		backends := make([]string, 0, len(spec.Targets))
		for _, target := range spec.Targets {
			_, typed, err := driverutil.DecodeNamedAsset(in, target)
			if err != nil {
				return "", err
			}
			compute := typed.(*assetdefs.ComputeSpec)
			port := matchComputePort(compute, *listener.Port)
			service := driverutil.ResourceName("k8s-svc-compute", in.Target, in.PartitionName, in.IntentName, target)
			backends = append(backends, fmt.Sprintf("%s.%s.svc.cluster.local:%d", service, namespace(in), port))
		}
		if len(backends) == 0 {
			continue
		}
		entries = append(entries, driverutil.BuildBootstrapEntry(listener, backends))
	}
	return strings.Join(entries, ";"), nil
}

func loadBalancerContainerImage() string {
	if override := strings.TrimSpace(os.Getenv("GUARDIAN_LB_IMAGE")); override != "" {
		return override
	}
	return "lb:latest"
}

func loadBalancerImage(spec *assetdefs.LoadBalancerSpec) string {
	if strings.TrimSpace(spec.Image) != "" {
		return strings.TrimSpace(spec.Image)
	}
	return loadBalancerContainerImage()
}

func matchComputePort(spec *assetdefs.ComputeSpec, prefer int) int {
	for _, port := range spec.Ports {
		if port.ServicePort != nil && (*port.ServicePort == prefer || prefer == 0) {
			return *port.ServicePort
		}
		if port.Port != nil && (*port.Port == prefer || prefer == 0) {
			return *port.Port
		}
		if port.ContainerPort != nil && (*port.ContainerPort == prefer || prefer == 0) {
			return *port.ContainerPort
		}
	}
	return driverutil.FirstPort(spec.Ports)
}

func toServicePorts(ports []assetdefs.PortSpec) []ServicePort {
	out := make([]ServicePort, 0, len(ports))
	for _, port := range ports {
		containerPort := 0
		if port.ContainerPort != nil {
			containerPort = *port.ContainerPort
		} else if port.Port != nil {
			containerPort = *port.Port
		}
		servicePort := containerPort
		if port.ServicePort != nil {
			servicePort = *port.ServicePort
		} else if port.Port != nil {
			servicePort = *port.Port
		}
		hostPort := 0
		if strings.TrimSpace(port.DynamicHostname) == "" {
			hostPort = intPtrVal(port.HostPort)
		}
		out = append(out, ServicePort{
			Name:       port.Name,
			Protocol:   firstNonEmpty(port.Protocol, "TCP"),
			Port:       servicePort,
			TargetPort: containerPort,
			HostPort:   hostPort,
		})
	}
	return out
}

func toListenerServicePorts(listeners []assetdefs.ListenerSpec) []ServicePort {
	out := make([]ServicePort, 0, len(listeners))
	for _, listener := range listeners {
		if listener.Port == nil {
			continue
		}
		out = append(out, ServicePort{
			Name:       listener.Name,
			Protocol:   firstNonEmpty(listener.Protocol, "TCP"),
			Port:       *listener.Port,
			TargetPort: *listener.Port,
		})
	}
	return out
}

func firstServicePort(ports []ServicePort) int {
	for _, port := range ports {
		if port.Port > 0 {
			return port.Port
		}
		if port.TargetPort > 0 {
			return port.TargetPort
		}
	}
	return 0
}

func objectStoreMounts(in registry.AssetInput, spec *assetdefs.ObjectStoreSpec) []VolumeMount {
	out := make([]VolumeMount, 0)
	if spec.Volume != "" {
		out = append(out, volumeMountFromRef(in, spec.Volume, "/data"))
	}
	if spec.Config != "" {
		out = append(out, VolumeMount{SourceKind: "ConfigMap", SourceName: configMapName(in, spec.Config), MountPath: "/etc/minio", ReadOnly: true})
	}
	return out
}

func sqlDatabaseMounts(in registry.AssetInput, spec *assetdefs.SQLDatabaseSpec) []VolumeMount {
	out := make([]VolumeMount, 0)
	if spec.Volume != "" {
		out = append(out, volumeMountFromRef(in, spec.Volume, databaseMountPath(spec.Engine)))
	}
	if spec.Config != "" {
		out = append(out, VolumeMount{SourceKind: "ConfigMap", SourceName: configMapName(in, spec.Config), MountPath: "/etc/guardian-db", ReadOnly: true})
	}
	return out
}

func observabilityMounts(in registry.AssetInput, spec *assetdefs.ObservabilitySpec) []VolumeMount {
	out := make([]VolumeMount, 0)
	if spec.Volume != "" {
		out = append(out, volumeMountFromRef(in, spec.Volume, "/var/lib/otelcol"))
	}
	return out
}

func volumeMountFromRef(in registry.AssetInput, assetName, path string) VolumeMount {
	_, typed, err := driverutil.DecodeNamedAsset(in, assetName)
	if err != nil {
		return VolumeMount{SourceKind: "PersistentVolumeClaim", SourceName: claimName(in, assetName), MountPath: path}
	}
	volume := typed.(*assetdefs.VolumeSpec)
	if driverutil.BoolValue(volume.Ephemeral) {
		return VolumeMount{SourceKind: "EmptyDir", SourceName: assetName, MountPath: path, Ephemeral: true}
	}
	return VolumeMount{SourceKind: "PersistentVolumeClaim", SourceName: volumeClaimName(in, volume, assetName), MountPath: path}
}

func sqlDatabaseImagePortEnv(spec *assetdefs.SQLDatabaseSpec) (string, int, map[string]string) {
	engine := strings.ToLower(strings.TrimSpace(spec.Engine))
	version := strings.TrimSpace(spec.Version)
	dbName := defaultDatabaseName(spec, "app")
	user := spec.User
	if user == "" {
		user = "guardian"
	}
	switch engine {
	case "mysql":
		if version == "" {
			version = "8"
		}
		return "mysql:" + version, defaultPort(spec.Port, 3306), map[string]string{
			"MYSQL_DATABASE":             dbName,
			"MYSQL_USER":                 user,
			"MYSQL_ALLOW_EMPTY_PASSWORD": "yes",
		}
	case "mariadb":
		if version == "" {
			version = "11"
		}
		return "mariadb:" + version, defaultPort(spec.Port, 3306), map[string]string{
			"MARIADB_DATABASE":                  dbName,
			"MARIADB_USER":                      user,
			"MARIADB_ALLOW_EMPTY_ROOT_PASSWORD": "yes",
		}
	default:
		if version == "" {
			version = "16"
		}
		return "postgres:" + version, defaultPort(spec.Port, 5432), map[string]string{
			"POSTGRES_DB":               dbName,
			"POSTGRES_USER":             user,
			"POSTGRES_HOST_AUTH_METHOD": "trust",
		}
	}
}

func observabilityPort(spec *assetdefs.ObservabilitySpec) int {
	if spec.Endpoint == "" {
		return 4317
	}
	parts := strings.Split(spec.Endpoint, ":")
	if len(parts) == 0 {
		return 4317
	}
	port, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil || port <= 0 {
		return 4317
	}
	return port
}

func observabilityInlineFiles(spec *assetdefs.ObservabilitySpec) map[string]string {
	if spec.Config != "" {
		return nil
	}
	endpoint := spec.Endpoint
	if endpoint == "" {
		endpoint = "0.0.0.0:4317"
	}
	exporter := "logging"
	if len(spec.Exporters) > 0 {
		exporter = spec.Exporters[0]
	}
	return map[string]string{
		"config.yaml": fmt.Sprintf("receivers:\n  otlp:\n    protocols:\n      grpc:\n        endpoint: %s\nexporters:\n  %s: {}\nservice:\n  pipelines:\n    traces:\n      receivers: [otlp]\n      exporters: [%s]\n", endpoint, exporter, exporter),
	}
}

func configMountFile(ctx context.Context, in registry.AssetInput, mount assetdefs.ConfigMountSpec) (string, bool, error) {
	if file := strings.TrimSpace(mount.File); file != "" {
		files, _, err := driverutil.ResolveNamedConfigFiles(ctx, in, mount.Config, []string{"k8s", "kubernetes"})
		if err != nil {
			return "", false, err
		}
		if _, ok := files.Files[file]; !ok {
			return "", false, fmt.Errorf("configMounts file %q not found in Config asset %q", file, mount.Config)
		}
		return file, true, nil
	}
	files, spec, err := driverutil.ResolveNamedConfigFiles(ctx, in, mount.Config, []string{"k8s", "kubernetes"})
	if err != nil {
		return "", false, err
	}
	if fileName, ok := driverutil.SingleConfigFileName(files.Files); ok && configMountUsesSubPath(mount.Path, fileName) {
		return fileName, false, nil
	}
	if fileName, _, ok := driverutil.SingleConfigFile(spec); ok && configMountUsesSubPath(mount.Path, fileName) {
		return fileName, false, nil
	}
	return "", false, nil
}

func singleConfigFileName(ctx context.Context, in registry.AssetInput, assetName string, providerKeys []string) (string, error) {
	files, spec, err := driverutil.ResolveNamedConfigFiles(ctx, in, assetName, providerKeys)
	if err != nil {
		return "", err
	}
	if fileName, ok := driverutil.SingleConfigFileName(files.Files); ok {
		return fileName, nil
	}
	if fileName, _, ok := driverutil.SingleConfigFile(spec); ok {
		return fileName, nil
	}
	return "", nil
}

func configMountUsesSubPath(mountPath, fileName string) bool {
	cleanPath := strings.TrimSuffix(strings.TrimSpace(mountPath), "/")
	if cleanPath == "" || fileName == "" {
		return false
	}
	return path.Base(cleanPath) == fileName
}

func workloadName(in registry.AssetInput, suffix string) string {
	return driverutil.ResourceName("k8s-"+suffix, in.Target, in.PartitionName, in.IntentName, in.Asset.Name)
}

func computeDeploymentName(in registry.AssetInput, spec *assetdefs.ComputeSpec) string {
	if spec != nil && spec.ObserveExisting {
		if explicit := strings.TrimSpace(spec.ExistingDeploymentName); explicit != "" {
			return explicit
		}
		return in.Asset.Name
	}
	return workloadName(in, "compute")
}

func serviceName(in registry.AssetInput, suffix string) string {
	return driverutil.ResourceName("k8s-svc-"+suffix, in.Target, in.PartitionName, in.IntentName, in.Asset.Name)
}

func computeServiceName(in registry.AssetInput, spec *assetdefs.ComputeSpec) string {
	if spec != nil && spec.ObserveExisting {
		if explicit := strings.TrimSpace(spec.ExistingServiceName); explicit != "" {
			return explicit
		}
		return in.Asset.Name
	}
	return serviceName(in, "compute")
}

func claimName(in registry.AssetInput, assetName string) string {
	return driverutil.ResourceName("k8s-pvc", in.Target, in.PartitionName, in.IntentName, assetName)
}

// volumeClaimName resolves the PVC a Volume asset refers to. Observed volumes
// keep their upstream name (ExistingID, else the asset name) and are never
// renamed by Guardian; managed volumes use the namespaced claim name.
func volumeClaimName(in registry.AssetInput, spec *assetdefs.VolumeSpec, assetName string) string {
	if spec != nil && spec.ObserveExisting {
		if explicit := strings.TrimSpace(spec.ExistingID); explicit != "" {
			return explicit
		}
		return assetName
	}
	return claimName(in, assetName)
}

func configMapName(in registry.AssetInput, assetName string) string {
	return driverutil.ResourceName("k8s-cm", in.Target, in.PartitionName, in.IntentName, assetName)
}

func secretObjectName(in registry.AssetInput, assetName string) string {
	return driverutil.ResourceName("k8s-secret", in.Target, in.PartitionName, in.IntentName, assetName)
}

func namespace(in registry.AssetInput) string {
	if strings.TrimSpace(in.Target.Namespace) == "" {
		return "default"
	}
	return in.Target.Namespace
}

func defaultDatabaseName(spec *assetdefs.SQLDatabaseSpec, fallback string) string {
	if strings.TrimSpace(spec.Database) != "" {
		return spec.Database
	}
	return fallback
}

func databaseMountPath(engine string) string {
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "mysql", "mariadb":
		return "/var/lib/mysql"
	default:
		return "/var/lib/postgresql/data"
	}
}

func defaultPort(port *int, fallback int) int {
	if port != nil && *port > 0 {
		return *port
	}
	return fallback
}

func resolvedKubernetesServiceType(specValue, payloadValue, fallback string) string {
	return firstNonEmpty(payloadValue, firstNonEmpty(specValue, fallback))
}

func markDeploymentReady(deployment *Deployment) {
	if deployment == nil {
		return
	}
	if deployment.Replicas < 0 {
		deployment.Replicas = 0
	}
	if deployment.Replicas < 1 && !deployment.AllowZeroReplicas {
		deployment.Replicas = 1
	}
	deployment.ReadyReplicas = deployment.Replicas
	deployment.AvailableReplicas = deployment.Replicas
}

func changedDrift(asset, summary string) taskdomain.DriftReport {
	return taskdomain.DriftReport{Status: "Changed", Summary: summary, ChangedAssets: []string{asset}}
}

func inSyncDrift(asset, summary string) taskdomain.DriftReport {
	return taskdomain.DriftReport{Status: "InSync", Summary: summary}
}

func firstNonEmpty(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func intPtrVal(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func equalStringMaps(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}
