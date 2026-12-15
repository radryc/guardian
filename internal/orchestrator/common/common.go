package common

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/radryc/guardian/internal/cdkgen"
	"github.com/radryc/guardian/internal/compiler/dag"
	"github.com/radryc/guardian/internal/compiler/manifest"
	"github.com/radryc/guardian/internal/compiler/resolver"
	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	intentdomain "github.com/radryc/guardian/internal/domain/intent"
	partitiondomain "github.com/radryc/guardian/internal/domain/partition"
	statedomain "github.com/radryc/guardian/internal/domain/state"
	targetdomain "github.com/radryc/guardian/internal/domain/target"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/internal/versioning/revisions"
	"github.com/radryc/guardian/pkg/guardianapi"
)

func ReadJSON(ctx context.Context, store guardianapi.ReadStore, logicalPath string, out any) error {
	data, err := store.ReadFile(ctx, logicalPath)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode %s: %w", logicalPath, err)
	}
	return nil
}

// LoadPartitionState returns the partition state with status and metrics
// derived from the authoritative per-intent state files. The persisted
// PartitionState file is only a base (config revision, compiled intent set,
// errors); it is no longer refreshed on every intent write, so deriving on read
// keeps it fresh without O(intents) write amplification.
func LoadPartitionState(ctx context.Context, store guardianapi.ReadStore, partition string) (*statedomain.PartitionState, error) {
	runtime, err := LoadPartitionRuntime(ctx, store, partition)
	if err != nil {
		return nil, err
	}
	if runtime.PartitionState == nil {
		return nil, os.ErrNotExist
	}
	return statedomain.ClonePartitionState(runtime.PartitionState), nil
}

func loadPartitionStateFile(ctx context.Context, store guardianapi.ReadStore, partition string) (*statedomain.PartitionState, error) {
	var state statedomain.PartitionState
	if err := ReadJSON(ctx, store, paths.PartitionState(partition), &state); err != nil {
		return nil, err
	}
	state.Partition = partition
	return &state, nil
}

func LoadIntentState(ctx context.Context, store guardianapi.ReadStore, partition, intent string) (*statedomain.IntentState, error) {
	var state statedomain.IntentState
	if err := ReadJSON(ctx, store, paths.IntentState(partition, intent), &state); err != nil {
		return nil, err
	}
	return &state, nil
}

func LoadAllIntentStates(ctx context.Context, store guardianapi.ReadStore, partition string) (map[string]*statedomain.IntentState, error) {
	runtime, err := LoadPartitionRuntime(ctx, store, partition)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*statedomain.IntentState, len(runtime.Intents))
	for intentName, state := range runtime.Intents {
		out[intentName] = statedomain.CloneIntentState(state)
	}
	return out, nil
}

func IntentOutputs(states map[string]*statedomain.IntentState) map[string]map[string]string {
	outputs := make(map[string]map[string]string, len(states))
	keys := make([]string, 0, len(states))
	for key := range states {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if states[key] == nil || states[key].Outputs == nil {
			continue
		}
		copied := make(map[string]string, len(states[key].Outputs))
		for outKey, value := range states[key].Outputs {
			copied[outKey] = value
		}
		outputs[key] = copied
	}
	return outputs
}

func DependenciesHealthy(intentState *statedomain.IntentState, states map[string]*statedomain.IntentState) bool {
	for _, join := range intentState.Joins {
		joined := states[join]
		if joined == nil || joined.Status != statedomain.StatusHealthy {
			return false
		}
	}
	return true
}

func IsInFlight(status statedomain.IntentStatus) bool {
	switch status {
	case statedomain.StatusChecking, statedomain.StatusDiffing, statedomain.StatusApplying, statedomain.StatusDestroying:
		return true
	default:
		return false
	}
}

func PreserveStatusDuringRefresh(status statedomain.IntentStatus) bool {
	switch status {
	case statedomain.StatusHealthy,
		statedomain.StatusDrifted,
		statedomain.StatusDriftedLocked,
		statedomain.StatusObserved,
		statedomain.StatusObservedDrifted:
		return true
	default:
		return false
	}
}

func QueuedStatus(current statedomain.IntentStatus, op taskdomain.Operation) statedomain.IntentStatus {
	if PreserveStatusDuringRefresh(current) {
		return current
	}
	switch op {
	case taskdomain.OpCheck:
		return statedomain.StatusChecking
	case taskdomain.OpDiff:
		return statedomain.StatusDiffing
	case taskdomain.OpApply:
		return statedomain.StatusApplying
	case taskdomain.OpDestroy:
		return statedomain.StatusDestroying
	default:
		return current
	}
}

func HasActiveTask(ctx context.Context, store guardianapi.ReadStore, intentState *statedomain.IntentState) (bool, error) {
	if intentState == nil {
		return false, nil
	}
	for _, ct := range intentState.CapacityTasks {
		if ct.TaskID == "" || ct.Pusher == "" {
			continue
		}
		if exists, err := pathExists(ctx, store, paths.QueueTask(ct.Pusher, ct.TaskID)); err != nil {
			return false, err
		} else if exists {
			return true, nil
		}
		if exists, err := pathExists(ctx, store, paths.QueueResult(ct.Pusher, ct.TaskID)); err != nil {
			return false, err
		} else if exists {
			return true, nil
		}
	}
	if len(intentState.CapacityTasks) > 0 {
		return false, nil
	}
	if intentState.LastTaskID == "" {
		return IsInFlight(intentState.Status), nil
	}
	if intentState.TargetPusher == "" {
		// The state references a task but does not say where it lives, so the
		// task/claim/result cannot be resolved. Treat it as inactive so the
		// reconciler recompiles and repopulates the missing fields instead of
		// leaving the intent stuck in an in-flight status forever.
		return false, nil
	}
	if exists, err := pathExists(ctx, store, paths.QueueTask(intentState.TargetPusher, intentState.LastTaskID)); err != nil {
		return false, err
	} else if exists {
		return true, nil
	}
	if !IsInFlight(intentState.Status) {
		return false, nil
	}
	if exists, err := pathExists(ctx, store, paths.QueueClaim(intentState.TargetPusher, intentState.LastTaskID)); err != nil {
		return false, err
	} else if exists {
		return true, nil
	}
	if exists, err := pathExists(ctx, store, paths.QueueResult(intentState.TargetPusher, intentState.LastTaskID)); err != nil {
		return false, err
	} else if exists {
		return true, nil
	}
	return false, nil
}

// LoadQueueTask reads the queued task file for a partition's last queued task.
// It is used to inspect what spec an in-flight task actually carries, which can
// differ from the intent state when a newer manifest was pushed mid-flight.
func LoadQueueTask(ctx context.Context, store guardianapi.ReadStore, pusher, taskID string) (*taskdomain.Task, error) {
	if pusher == "" || taskID == "" {
		return nil, os.ErrNotExist
	}
	var task taskdomain.Task
	if err := ReadJSON(ctx, store, paths.QueueTask(pusher, taskID), &task); err != nil {
		return nil, err
	}
	return &task, nil
}

func pathExists(ctx context.Context, store guardianapi.ReadStore, logicalPath string) (bool, error) {
	if _, err := store.Stat(ctx, logicalPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func BuildTask(ctx context.Context, store guardianapi.ReadStore, intentState *statedomain.IntentState, op taskdomain.Operation, outputs map[string]map[string]string, forceApply bool) (*taskdomain.Task, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	manifestContent, err := store.ReadFile(ctx, paths.IntentManifest(intentState.Partition, intentState.Intent))
	if err != nil {
		return nil, err
	}
	return BuildTaskFromManifest(intentState, manifestContent, op, outputs, forceApply)
}

func BuildTaskFromManifest(intentState *statedomain.IntentState, manifestContent []byte, op taskdomain.Operation, outputs map[string]map[string]string, forceApply bool) (*taskdomain.Task, error) {
	parsed, err := manifest.ParseIntent(manifestContent)
	if err != nil {
		return nil, err
	}
	graph := dag.New()
	assetByName := map[string]taskdomain.AbstractAsset{}
	skippedAssetNames := map[string]bool{}
	for _, asset := range parsed.Spec.Assets {
		if asset.Skip {
			skippedAssetNames[asset.Name] = true
			continue
		}
	}
	for _, asset := range parsed.Spec.Assets {
		if asset.Skip {
			continue
		}
		resolved, err := resolver.ResolveProperties(asset.Properties, outputs)
		if err != nil {
			return nil, err
		}
		filteredDeps := make([]string, 0, len(asset.DependsOn))
		for _, dep := range asset.DependsOn {
			if !skippedAssetNames[dep] {
				filteredDeps = append(filteredDeps, dep)
			}
		}
		graph.AddNode(asset.Name, filteredDeps)
		assetByName[asset.Name] = taskdomain.AbstractAsset{
			Type:       asset.Type,
			Name:       asset.Name,
			DependsOn:  filteredDeps,
			Payload:    copyStringMap(asset.Payload),
			Properties: resolved,
			Rollout:    copyAnyMap(asset.Rollout),
		}
	}
	order, err := graph.TopologicalSort()
	if err != nil {
		return nil, err
	}
	assets := make([]taskdomain.AbstractAsset, 0, len(order))
	for _, name := range order {
		assets = append(assets, assetByName[name])
	}
	assets = substituteGeneratedStack(parsed, intentState, assets)
	return &taskdomain.Task{
		APIVersion:        "guardian/v1alpha1",
		Kind:              "Task",
		TaskID:            revisions.NewTaskID(),
		CorrelationID:     revisions.NewCorrelationID(),
		Partition:         intentState.Partition,
		Intent:            intentState.Intent,
		IntentType:        parsed.Spec.IntentType,
		Op:                op,
		TargetPusher:      intentState.TargetPusher,
		Target:            intentState.Target,
		PartitionRevision: intentState.PartitionRevision,
		IntentVersionID:   intentState.IntentVersionID,
		IntentSpecHash:    intentState.IntentSpecHash,
		AssetVersionIDs:   copyStringMap(intentState.AssetVersionIDs),
		AssetVersions:     copyStringMap(intentState.AssetVersions),
		PriorOutputs:      nonNilStringMap(intentState.Outputs),
		ForceApply:        forceApply,
		Assets:            assets,
		CreatedAt:         time.Now().UTC(),
	}, nil
}

// substituteGeneratedStack replaces the CDK-expressible assets of an intent
// using spec.implementation=cdk with one synthetic GeneratedStack asset. The
// AWS pusher deploys the pre-generated stack payload (see cdkgen) as a single
// CloudFormation stack; assets without a construct (Secret, Config, ...) keep
// their native drivers and run first, followed by the stack.
func substituteGeneratedStack(parsed *intentdomain.Intent, state *statedomain.IntentState, assets []taskdomain.AbstractAsset) []taskdomain.AbstractAsset {
	if parsed.Spec.Implementation != intentdomain.ImplementationCDK {
		return assets
	}
	native := make([]taskdomain.AbstractAsset, 0, len(assets))
	generated := false
	for _, asset := range assets {
		if cdkgen.IsSupported(asset.Type) {
			generated = true
			continue
		}
		native = append(native, asset)
	}
	if !generated {
		return native
	}
	dir := paths.GeneratedAWSPayloadDir(state.Partition, state.Intent)
	native = append(native, taskdomain.AbstractAsset{
		Type:       assetdomain.TypeGeneratedStack,
		Name:       "aws-stack",
		Properties: map[string]any{},
		Payload:    map[string]string{"generated": dir},
	})
	return native
}

func BuildTaskFromExisting(current *taskdomain.Task, op taskdomain.Operation) *taskdomain.Task {
	if current == nil {
		return nil
	}
	next := *current
	if next.CorrelationID == "" {
		next.CorrelationID = revisions.NewCorrelationID()
	}
	next.TaskID = revisions.NewTaskID()
	next.Op = op
	next.ForceApply = false
	next.CreatedAt = time.Now().UTC()
	next.AssetVersionIDs = copyStringMap(current.AssetVersionIDs)
	next.AssetVersions = copyStringMap(current.AssetVersions)
	next.PriorOutputs = copyStringMap(current.PriorOutputs)
	next.Assets = cloneAssets(current.Assets)
	return &next
}

// ApplyCapacityTarget stamps a task with one resolved Atlas CapacityPool target.
func ApplyCapacityTarget(task *taskdomain.Task, target partitiondomain.CapacityTarget) *taskdomain.Task {
	if task == nil {
		return nil
	}
	task.TargetPusher = target.PusherRef
	task.Target = targetdomain.Placement{
		Cluster:   target.ClusterName,
		Namespace: task.Target.Namespace,
		Region:    target.Region,
	}
	task.CapacityPoolSet = target.PoolSet
	task.CapacityPool = target.Pool
	task.ReleaseHash = target.ReleaseHash
	task.Labels = map[string]string{}
	for k, v := range target.Labels {
		task.Labels[k] = v
	}
	if task.Labels["guardian.strata.io/release-hash"] == "" && target.ReleaseHash != "" {
		task.Labels["guardian.strata.io/release-hash"] = target.ReleaseHash
	}
	return task
}

func cloneAssets(in []taskdomain.AbstractAsset) []taskdomain.AbstractAsset {
	if len(in) == 0 {
		return nil
	}
	out := make([]taskdomain.AbstractAsset, 0, len(in))
	for _, asset := range in {
		out = append(out, taskdomain.AbstractAsset{
			Type:       asset.Type,
			Name:       asset.Name,
			DependsOn:  append([]string(nil), asset.DependsOn...),
			Payload:    copyStringMap(asset.Payload),
			Properties: copyAnyMap(asset.Properties),
			Rollout:    copyAnyMap(asset.Rollout),
		})
	}
	return out
}

func copyAnyMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func nonNilStringMap(in map[string]string) map[string]string {
	if in == nil {
		return map[string]string{}
	}
	return copyStringMap(in)
}

func copyStringMap(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
