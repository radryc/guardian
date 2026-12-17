package reconciler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/radryc/guardian/internal/compiler/planner"
	partitiondomain "github.com/radryc/guardian/internal/domain/partition"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/pkg/guardianapi"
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
	return LoadAtlasPoolSets(ctx, r.store, part)
}

// LoadAtlasPoolSets resolves the Atlas CapacityPoolSet referenced by a
// partition's defaults.capacity binding. It prefers the live atlasd API when
// ATLAS_URL is set and falls back to the Guardian MonoFS mirror, so both the
// reconciler and read-only UI can compile capacity-bound partitions.
func LoadAtlasPoolSets(ctx context.Context, store guardianapi.ReadStore, part *partitiondomain.Partition) (map[string]planner.CapacityPoolSet, map[string]bool, map[string]bool, error) {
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
	loadRaw := func(apiPath, storePath string) ([]byte, error) {
		if base := strings.TrimSpace(os.Getenv("ATLAS_URL")); base != "" {
			raw, err := fetchAtlasResource(ctx, base, apiPath)
			if err == nil {
				return raw, nil
			}
			if !errors.Is(err, os.ErrNotExist) {
				// Fall back to the Guardian store mirror if atlasd is down.
				if rawStore, storeErr := store.ReadFile(ctx, storePath); storeErr == nil {
					return rawStore, nil
				}
				return nil, err
			}
		}
		return store.ReadFile(ctx, storePath)
	}
	raw, err := loadRaw("/v1/poolsets/"+url.PathEscape(name), paths.AtlasPoolSet(name))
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
		rawPool, err := loadRaw("/v1/pools/"+url.PathEscape(poolName), paths.AtlasPool(poolName))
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

func fetchAtlasResource(ctx context.Context, base, apiPath string) ([]byte, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return nil, fmt.Errorf("atlas URL is not configured")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, base+apiPath, nil)
	if err != nil {
		return nil, err
	}
	if token := strings.TrimSpace(os.Getenv("ATLAS_TOKEN")); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, os.ErrNotExist
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("atlas GET %s: HTTP %d: %s", apiPath, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}
