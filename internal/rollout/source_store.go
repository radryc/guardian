package rollout

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/radryc/guardian/internal/bundle"
	"github.com/radryc/guardian/internal/compiler/resolver"
	statedomain "github.com/radryc/guardian/internal/domain/state"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/pkg/guardianapi"
)

// StoreSource discovers rollout-managed assets from the Guardian logical
// store, so the worker follows the same partition revisions as the reconciler.
type StoreSource struct {
	Read guardianapi.ReadStore
	// OnError receives per-partition load failures. When nil, a broken
	// partition aborts the pass.
	OnError func(partition string, err error)
}

// Assets implements Source.
func (s StoreSource) Assets(ctx context.Context) ([]AssetRollout, error) {
	if s.Read == nil {
		return nil, fmt.Errorf("rollout: store is required")
	}
	entries, err := s.Read.ListDir(ctx, paths.PartitionsRoot())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []AssetRollout
	for _, entry := range entries {
		if !entry.IsDir {
			continue
		}
		loaded, err := bundle.LoadStore(ctx, s.Read, entry.Name)
		if err != nil {
			if s.OnError != nil {
				s.OnError(entry.Name, err)
				continue
			}
			return nil, fmt.Errorf("rollout: load partition %s: %w", entry.Name, err)
		}
		states, err := loadIntentStates(ctx, s.Read, entry.Name)
		if err != nil && s.OnError != nil {
			s.OnError(entry.Name, err)
		}
		assets, err := AssetsFromBundle(loaded, states)
		if err != nil {
			return nil, err
		}
		out = append(out, assets...)
	}
	return out, nil
}

// loadIntentStates reads the compiled intent state so the source can resolve
// the actual generated Deployment/Service names chosen by the pusher.
func loadIntentStates(ctx context.Context, store guardianapi.ReadStore, partition string) (map[string]*statedomain.IntentState, error) {
	entries, err := store.ListDir(ctx, paths.StateIntentsDir(partition))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	out := make(map[string]*statedomain.IntentState, len(entries))
	for _, entry := range entries {
		if entry.IsDir || !strings.HasSuffix(entry.Name, ".json") {
			continue
		}
		intent := strings.TrimSuffix(entry.Name, ".json")
		raw, err := store.ReadFile(ctx, paths.IntentState(partition, intent))
		if err != nil {
			continue
		}
		var state statedomain.IntentState
		if err := json.Unmarshal(raw, &state); err != nil {
			continue
		}
		out[intent] = &state
	}
	return out, nil
}

// AssetsFromBundle converts the Compute assets that opt into progressive
// delivery into rollout requests. Intent state outputs supply the generated
// Deployment name and service ports when the intent does not pin them.
func AssetsFromBundle(loaded *bundle.Bundle, states map[string]*statedomain.IntentState) ([]AssetRollout, error) {
	if loaded == nil {
		return nil, nil
	}
	outputsByIntent := make(map[string]map[string]string, len(states))
	for name, state := range states {
		if state != nil && state.Outputs != nil {
			outputsByIntent[name] = state.Outputs
		}
	}
	var out []AssetRollout
	for _, intent := range loaded.IntentManifests {
		var outputs map[string]string
		if state := states[intent.Metadata.Name]; state != nil {
			outputs = state.Outputs
		}
		for _, asset := range intent.Spec.Assets {
			if asset.Skip || asset.Rollout == nil || asset.Type != "Compute" {
				continue
			}
			properties := asset.Properties
			if resolved, err := resolver.ResolveProperties(asset.Properties, outputsByIntent); err == nil {
				properties = resolved
			}
			rolloutCfg := asset.Rollout
			if resolved, err := resolver.ResolveProperties(asset.Rollout, outputsByIntent); err == nil {
				rolloutCfg = resolved
			}
			image := stringProperty(properties, "image")
			if image == "" && outputs != nil {
				image = strings.TrimSpace(outputs[asset.Name+".image"])
			}
			if image == "" || strings.Contains(image, "${") {
				// The image build output is not available yet; the pusher will
				// resolve it on the next reconcile.
				continue
			}
			containerPort, servicePort := assetPorts(properties)
			deployment := asset.Name
			if outputs != nil {
				if resolved := strings.TrimSpace(outputs[asset.Name+".id"]); resolved != "" {
					deployment = resolved
				}
			}
			workload := Workload{
				Namespace:   strings.TrimSpace(intent.Spec.Target.Namespace),
				Deployment:  deployment,
				Container:   "app",
				Port:        containerPort,
				ServicePort: servicePort,
			}
			if configured := mapProperty(rolloutCfg, "workload"); configured != nil {
				if value := stringProperty(configured, "namespace"); value != "" {
					workload.Namespace = value
				}
				if value := stringProperty(configured, "deployment"); value != "" {
					workload.Deployment = value
				}
				if value := stringProperty(configured, "container"); value != "" {
					workload.Container = value
				}
				if value := intProperty(configured, "port"); value > 0 {
					workload.Port = int32(value)
				}
				if value := intProperty(configured, "servicePort"); value > 0 {
					workload.ServicePort = int32(value)
				}
			}
			if workload.Namespace == "" {
				return nil, fmt.Errorf("rollout: intent %q has no target namespace", intent.Metadata.Name)
			}
			out = append(out, AssetRollout{
				Partition:    loaded.PartitionName,
				Intent:       intent.Metadata.Name,
				Asset:        asset.Name,
				Workload:     workload,
				DesiredImage: image,
				Config:       rolloutCfg,
			})
		}
	}
	return out, nil
}

func assetPorts(properties map[string]any) (container, service int32) {
	raw, ok := properties["ports"].([]any)
	if !ok {
		return 0, 0
	}
	for _, item := range raw {
		port, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if value := intProperty(port, "containerPort"); value > 0 && container == 0 {
			container = int32(value)
		}
		if value := intProperty(port, "servicePort"); value > 0 && service == 0 {
			service = int32(value)
		}
		if value := intProperty(port, "port"); value > 0 {
			if container == 0 {
				container = int32(value)
			}
			if service == 0 {
				service = int32(value)
			}
		}
	}
	return container, service
}

func stringProperty(values map[string]any, key string) string {
	if values == nil {
		return ""
	}
	value, ok := values[key]
	if !ok {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func intProperty(values map[string]any, key string) int {
	if values == nil {
		return 0
	}
	value, ok := values[key]
	if !ok {
		return 0
	}
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case string:
		var parsed int
		if _, err := fmt.Sscanf(strings.TrimSpace(typed), "%d", &parsed); err == nil {
			return parsed
		}
	}
	return 0
}

func mapProperty(values map[string]any, key string) map[string]any {
	if values == nil {
		return nil
	}
	value, ok := values[key]
	if !ok {
		return nil
	}
	switch typed := value.(type) {
	case map[string]any:
		return typed
	case map[any]any:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			out[fmt.Sprint(k)] = v
		}
		return out
	default:
		return nil
	}
}
