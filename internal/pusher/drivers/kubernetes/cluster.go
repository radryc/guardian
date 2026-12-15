package kubernetesdriver

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	assetdefs "github.com/radryc/guardian/internal/domain/assets"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/k8sobserve"
	"github.com/radryc/guardian/internal/pusher/driverutil"
	"github.com/radryc/guardian/internal/pusher/registry"
)

// ClusterDriver implements the read-only Cluster inventory asset. It reports
// version/node/skew outputs and observations without provisioning or upgrading
// control planes.
type ClusterDriver struct{ baseDriver }

func (d *ClusterDriver) Type() string { return assetdomain.TypeCluster }

func (d *ClusterDriver) Validate(map[string]any) error { return nil }

func decodeCluster(in registry.AssetInput) (*assetdefs.ClusterSpec, error) {
	typed, err := driverutil.DecodeAsset(in)
	if err != nil {
		return nil, err
	}
	spec, ok := typed.(*assetdefs.ClusterSpec)
	if !ok {
		return nil, fmt.Errorf("expected ClusterSpec, got %T", typed)
	}
	return spec, nil
}

func (d *ClusterDriver) snapshot(ctx context.Context) (*k8sobserve.ClusterInfo, error) {
	lister, ok := d.backend.(k8sobserve.ClusterInfoLister)
	if !ok || lister == nil {
		return nil, fmt.Errorf("kubernetes backend does not expose cluster inventory")
	}
	info, err := lister.ClusterInfo(ctx)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return nil, fmt.Errorf("cluster inventory is empty")
	}
	return info, nil
}

func (d *ClusterDriver) Check(ctx context.Context, in registry.AssetInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	spec, err := decodeCluster(in)
	if err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(spec.Provider)) {
	case "", "kubernetes", "k8s":
	default:
		return fmt.Errorf("cluster provider %q must be kubernetes", spec.Provider)
	}
	_, err = d.snapshot(ctx)
	return err
}

func (d *ClusterDriver) Diff(ctx context.Context, in registry.AssetInput) (taskdomain.DriftReport, error) {
	if err := ctx.Err(); err != nil {
		return taskdomain.DriftReport{}, err
	}
	if _, err := decodeCluster(in); err != nil {
		return taskdomain.DriftReport{}, err
	}
	info, err := d.snapshot(ctx)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	prefix := in.Asset.Name + "."
	expected := map[string]string{
		"serverVersion": info.ServerVersion,
		"nodeCount":     strconv.Itoa(info.NodeCount),
		"readyNodes":    strconv.Itoa(info.ReadyNodes),
		"versionSkew":   strconv.FormatBool(info.VersionSkew),
	}
	for key, value := range expected {
		if strings.TrimSpace(in.Outputs[prefix+key]) != value {
			return changedDrift(in.Asset.Name, fmt.Sprintf("cluster inventory differs (%s)", key)), nil
		}
	}
	return inSyncDrift(in.Asset.Name, "cluster inventory is in sync"), nil
}

func (d *ClusterDriver) Apply(ctx context.Context, in registry.AssetInput) (registry.AssetResult, error) {
	if err := ctx.Err(); err != nil {
		return registry.AssetResult{}, err
	}
	if _, err := decodeCluster(in); err != nil {
		return registry.AssetResult{}, err
	}
	info, err := d.snapshot(ctx)
	if err != nil {
		return registry.AssetResult{}, err
	}
	outputs := map[string]string{
		"serverVersion": info.ServerVersion,
		"nodeCount":     strconv.Itoa(info.NodeCount),
		"readyNodes":    strconv.Itoa(info.ReadyNodes),
		"versionSkew":   strconv.FormatBool(info.VersionSkew),
	}
	if len(info.SkewedNodes) > 0 {
		outputs["skewedNodes"] = strings.Join(info.SkewedNodes, ",")
	}
	return registry.AssetResult{Outputs: outputs}, nil
}

func (d *ClusterDriver) Destroy(ctx context.Context, in registry.AssetInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := decodeCluster(in); err != nil {
		return err
	}
	return nil
}

func (d *ClusterDriver) ObserveState(ctx context.Context, in registry.AssetInput) (*taskdomain.HealthObservation, *taskdomain.ApplyReadiness, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if _, err := decodeCluster(in); err != nil {
		return nil, nil, err
	}
	info, err := d.snapshot(ctx)
	if err != nil {
		return nil, nil, err
	}
	summary := fmt.Sprintf("kubernetes %s, %d/%d nodes ready", info.ServerVersion, info.ReadyNodes, info.NodeCount)
	if info.VersionSkew {
		return &taskdomain.HealthObservation{Status: taskdomain.HealthDegraded, Summary: summary + "; kubelet version skew: " + strings.Join(info.SkewedNodes, ", ")},
			&taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessReady, Summary: "cluster inventory available"}, nil
	}
	if info.NodeCount > 0 && info.ReadyNodes < info.NodeCount {
		return &taskdomain.HealthObservation{Status: taskdomain.HealthDegraded, Summary: summary},
			&taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessReady, Summary: "cluster inventory available"}, nil
	}
	return &taskdomain.HealthObservation{Status: taskdomain.HealthHealthy, Summary: summary},
		&taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessReady, Summary: "cluster inventory available"}, nil
}
