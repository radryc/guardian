package kubernetesdriver

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"strings"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	assetdefs "github.com/radryc/guardian/internal/domain/assets"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/pusher/driverutil"
	"github.com/radryc/guardian/internal/pusher/registry"
	"github.com/radryc/guardian/pkg/guardianapi"
	"sigs.k8s.io/kustomize/api/krusty"
	"sigs.k8s.io/kustomize/kyaml/filesys"
)

// KustomizeAppDriver renders a Kustomize tree from MonoFS and applies the
// result through the existing Kubernetes manifest hash/diff/apply path.
type KustomizeAppDriver struct {
	baseDriver
	enabled   bool
	admission AdmissionChecker
}

func (d *KustomizeAppDriver) Type() string { return assetdomain.TypeKustomizeApp }

func (d *KustomizeAppDriver) Validate(map[string]any) error { return nil }

func (d *KustomizeAppDriver) requireEnabled() error {
	if d == nil || !d.enabled {
		return fmt.Errorf("kustomize driver is disabled (set KUSTOMIZE_DRIVER=on)")
	}
	return nil
}

func decodeKustomizeApp(in registry.AssetInput) (*assetdefs.KustomizeAppSpec, error) {
	typed, err := driverutil.DecodeAsset(in)
	if err != nil {
		return nil, err
	}
	spec, ok := typed.(*assetdefs.KustomizeAppSpec)
	if !ok {
		return nil, fmt.Errorf("expected KustomizeAppSpec, got %T", typed)
	}
	return spec, nil
}

func (d *KustomizeAppDriver) render(ctx context.Context, in registry.AssetInput, spec *assetdefs.KustomizeAppSpec) ([]byte, error) {
	if in.Store == nil {
		return nil, fmt.Errorf("store is required to render kustomize path %s", spec.Path)
	}
	root := strings.TrimRight(strings.TrimSpace(spec.Path), "/")
	if root == "" {
		return nil, fmt.Errorf("kustomize path is required")
	}
	fsys := filesys.MakeFsInMemory()
	if err := loadKustomizeTree(ctx, in.Store, root, fsys); err != nil {
		return nil, err
	}
	targets := make([]string, 0, len(spec.Overlays))
	if len(spec.Overlays) == 0 {
		targets = append(targets, root)
	} else {
		for _, overlay := range spec.Overlays {
			overlay = strings.TrimSpace(overlay)
			if overlay == "" {
				continue
			}
			targets = append(targets, path.Join(root, overlay))
		}
	}
	k := krusty.MakeKustomizer(krusty.MakeDefaultOptions())
	var combined bytes.Buffer
	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		resMap, err := k.Run(fsys, target)
		if err != nil {
			return nil, fmt.Errorf("kustomize build %s: %w", target, err)
		}
		rendered, err := resMap.AsYaml()
		if err != nil {
			return nil, fmt.Errorf("render kustomize %s: %w", target, err)
		}
		if len(bytes.TrimSpace(rendered)) == 0 {
			continue
		}
		if combined.Len() > 0 && !bytes.HasSuffix(combined.Bytes(), []byte("\n---\n")) {
			combined.WriteString("\n---\n")
		}
		combined.Write(rendered)
	}
	if combined.Len() == 0 {
		return nil, fmt.Errorf("kustomize build %s produced no manifests", root)
	}
	return combined.Bytes(), nil
}

func loadKustomizeTree(ctx context.Context, store guardianapi.ReadStore, root string, fsys filesys.FileSystem) error {
	root = path.Clean(root)
	if err := fsys.MkdirAll(root); err != nil {
		return fmt.Errorf("create kustomize root %s: %w", root, err)
	}
	var walk func(dir string) error
	walk = func(dir string) error {
		entries, err := store.ListDir(ctx, dir)
		if err != nil {
			return fmt.Errorf("list kustomize path %s: %w", dir, err)
		}
		for _, entry := range entries {
			if entry.Name == "" || entry.Name == ".versions" {
				continue
			}
			child := path.Join(dir, entry.Name)
			if entry.IsDir {
				if err := fsys.MkdirAll(child); err != nil {
					return fmt.Errorf("create kustomize dir %s: %w", child, err)
				}
				if err := walk(child); err != nil {
					return err
				}
				continue
			}
			content, err := store.ReadFile(ctx, child)
			if err != nil {
				return fmt.Errorf("read kustomize file %s: %w", child, err)
			}
			if err := fsys.WriteFile(child, content); err != nil {
				return fmt.Errorf("write kustomize file %s: %w", child, err)
			}
		}
		return nil
	}
	return walk(root)
}

func (d *KustomizeAppDriver) Check(ctx context.Context, in registry.AssetInput) error {
	if err := d.requireEnabled(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	spec, err := decodeKustomizeApp(in)
	if err != nil {
		return err
	}
	rendered, err := d.render(ctx, in, spec)
	if err != nil {
		return err
	}
	if _, err := parseManifestObjects(string(rendered)); err != nil {
		return fmt.Errorf("kustomize rendered invalid manifest: %w", err)
	}
	if err := validateManifestHardening(rendered); err != nil {
		return err
	}
	if d.admission != nil {
		targetNamespace := namespace(in)
		if strings.TrimSpace(spec.Namespace) != "" {
			targetNamespace = strings.TrimSpace(spec.Namespace)
		}
		if err := d.admission.CheckAdmission(ctx, targetNamespace, rendered); err != nil {
			return fmt.Errorf("kustomize check: admission denied: %w", err)
		}
	}
	return nil
}

func (d *KustomizeAppDriver) Diff(ctx context.Context, in registry.AssetInput) (taskdomain.DriftReport, error) {
	if err := d.requireEnabled(); err != nil {
		return taskdomain.DriftReport{}, err
	}
	if err := ctx.Err(); err != nil {
		return taskdomain.DriftReport{}, err
	}
	spec, err := decodeKustomizeApp(in)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	rendered, err := d.render(ctx, in, spec)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	if err := validateManifestHardening(rendered); err != nil {
		return taskdomain.DriftReport{}, err
	}
	hash := hashWithPayload(driverutil.AssetHash(in), string(rendered))
	if strings.TrimSpace(in.Outputs[in.Asset.Name+".manifestHash"]) != hash {
		return changedDrift(in.Asset.Name, "kubernetes kustomize manifest differs"), nil
	}
	return inSyncDrift(in.Asset.Name, "kubernetes kustomize manifest is in sync"), nil
}

func (d *KustomizeAppDriver) Apply(ctx context.Context, in registry.AssetInput) (registry.AssetResult, error) {
	if err := d.requireEnabled(); err != nil {
		return registry.AssetResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return registry.AssetResult{}, err
	}
	spec, err := decodeKustomizeApp(in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	rendered, err := d.render(ctx, in, spec)
	if err != nil {
		return registry.AssetResult{}, err
	}
	if err := validateManifestHardening(rendered); err != nil {
		return registry.AssetResult{}, err
	}
	targetNamespace := namespace(in)
	if strings.TrimSpace(spec.Namespace) != "" {
		targetNamespace = strings.TrimSpace(spec.Namespace)
	}
	if d.admission != nil {
		if err := d.admission.CheckAdmission(ctx, targetNamespace, rendered); err != nil {
			return registry.AssetResult{}, fmt.Errorf("kustomize apply: admission denied: %w", err)
		}
	}
	if err := d.backend.ApplyManifest(ctx, targetNamespace, rendered); err != nil {
		return registry.AssetResult{}, fmt.Errorf("apply kustomize manifest: %w", err)
	}
	hash := hashWithPayload(driverutil.AssetHash(in), string(rendered))
	return registry.AssetResult{Outputs: map[string]string{"manifestHash": hash}}, nil
}

func (d *KustomizeAppDriver) Destroy(ctx context.Context, in registry.AssetInput) error {
	if err := d.requireEnabled(); err != nil {
		return err
	}
	return ctx.Err()
}

func (d *KustomizeAppDriver) ObserveState(ctx context.Context, in registry.AssetInput) (*taskdomain.HealthObservation, *taskdomain.ApplyReadiness, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := d.requireEnabled(); err != nil {
		return &taskdomain.HealthObservation{Status: taskdomain.HealthUnknown, Summary: err.Error()},
			&taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessUnknown, Summary: err.Error()}, nil
	}
	return &taskdomain.HealthObservation{Status: taskdomain.HealthHealthy, Summary: "kubernetes kustomize manifest applied"},
		&taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessReady, Summary: "kubernetes kustomize manifest is ready"}, nil
}
