package reconciler

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/radryc/guardian/internal/compiler/planner"
	partitiondomain "github.com/radryc/guardian/internal/domain/partition"
	"github.com/radryc/guardian/internal/paths"
	"gopkg.in/yaml.v3"
)

type atlasPoolSetFile struct {
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		Tenant string   `yaml:"tenant"`
		Pools  []string `yaml:"pools"`
	} `yaml:"spec"`
}

type atlasPoolFile struct {
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		Kind       string `yaml:"kind"`
		Cloud      string `yaml:"cloud"`
		Region     string `yaml:"region"`
		Enabled    *bool  `yaml:"enabled"`
		Kubernetes *struct {
			PusherRef   string `yaml:"pusherRef"`
			ClusterName string `yaml:"clusterName"`
		} `yaml:"kubernetes"`
	} `yaml:"spec"`
}

func (r *Reconciler) loadAtlasPoolSets(ctx context.Context, part *partitiondomain.Partition) (map[string]planner.CapacityPoolSet, map[string]bool, map[string]bool, error) {
	out := map[string]planner.CapacityPoolSet{}
	unreachablePushers := map[string]bool{}
	unreachablePools := map[string]bool{}
	if part == nil || part.Spec.Defaults.Capacity == nil || strings.TrimSpace(part.Spec.Defaults.Capacity.PoolSet) == "" {
		return out, unreachablePushers, unreachablePools, nil
	}
	for _, p := range strings.Split(os.Getenv("GUARDIAN_ATLAS_UNREACHABLE_PUSHERS"), ",") {
		if v := strings.TrimSpace(p); v != "" {
			unreachablePushers[v] = true
		}
	}
	name := strings.TrimSpace(part.Spec.Defaults.Capacity.PoolSet)
	raw, err := r.store.ReadFile(ctx, paths.AtlasPoolSet(name))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil, nil
		}
		return nil, nil, nil, err
	}
	var setFile atlasPoolSetFile
	if err := yaml.Unmarshal(raw, &setFile); err != nil {
		return nil, nil, nil, err
	}
	if setFile.Metadata.Name == "" {
		setFile.Metadata.Name = name
	}
	set := planner.CapacityPoolSet{Name: setFile.Metadata.Name}
	for _, poolName := range setFile.Spec.Pools {
		poolName = strings.TrimSpace(poolName)
		if poolName == "" {
			continue
		}
		rawPool, err := r.store.ReadFile(ctx, paths.AtlasPool(poolName))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				unreachablePools[poolName] = true
				continue
			}
			return nil, nil, nil, err
		}
		var pf atlasPoolFile
		if err := yaml.Unmarshal(rawPool, &pf); err != nil {
			return nil, nil, nil, err
		}
		enabled := true
		if pf.Spec.Enabled != nil {
			enabled = *pf.Spec.Enabled
		}
		pool := planner.CapacityPool{
			Name:    poolName,
			Cloud:   pf.Spec.Cloud,
			Region:  pf.Spec.Region,
			Enabled: enabled,
		}
		if pf.Spec.Kubernetes != nil {
			pool.PusherRef = pf.Spec.Kubernetes.PusherRef
			pool.ClusterName = pf.Spec.Kubernetes.ClusterName
		}
		if strings.EqualFold(pf.Spec.Kind, "api") || pool.PusherRef == "" {
			continue
		}
		set.Pools = append(set.Pools, pool)
	}
	out[set.Name] = set
	return out, unreachablePushers, unreachablePools, nil
}
