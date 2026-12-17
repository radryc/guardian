package results

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	statedomain "github.com/radryc/guardian/internal/domain/state"
	targetdomain "github.com/radryc/guardian/internal/domain/target"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/orchestrator/dispatcher"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/pkg/guardianapi"
)

func mustUpsertState(t *testing.T, state statedomain.IntentState) guardianapi.MutationBatch {
	t.Helper()
	content, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	return guardianapi.MutationBatch{
		Writes:  []guardianapi.PathWrite{{LogicalPath: paths.IntentState(state.Partition, state.Intent), Content: content}},
		Context: guardianapi.MutationContext{PrincipalID: "test"},
	}
}

func TestCapacityCheckSuccessQueuesPerPoolApply(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	proc := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))
	state := baseState("demo", "api", statedomain.StatusChecking)
	state.TargetPusher = "k8s-main"
	state.Target = targetdomain.Placement{Cluster: "prod-aws-eu-1", Namespace: "default"}
	state.CapacityTasks = map[string]statedomain.CapacityTaskState{
		"aws-eu": {TaskID: "t1", Pusher: "k8s-main", Pool: "aws-eu", Status: "Checking"},
	}
	if _, err := store.UpsertFiles(ctx, mustUpsertState(t, state)); err != nil {
		t.Fatal(err)
	}
	task := tierATask(taskdomain.OpCheck)
	task.TargetPusher = "k8s-main"
	task.Target = targetdomain.Placement{Cluster: "prod-aws-eu-1", Namespace: "default"}
	task.CapacityPoolSet = "default"
	task.CapacityPool = "aws-eu"
	task.IntentSpecHash = state.IntentSpecHash
	tierASeedTask(t, ctx, store, task)
	if err := proc.ProcessResult(ctx, &taskdomain.TaskResult{
		APIVersion: "guardian/v1alpha1", Kind: "TaskResult",
		TaskID: "t1", Op: taskdomain.OpCheck, Status: taskdomain.ResultSucceeded,
		Partition: "demo", Intent: "api", Pusher: "k8s-main", FinishedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("ProcessResult: %v", err)
	}
	raw, err := store.ReadFile(ctx, paths.IntentState("demo", "api"))
	if err != nil {
		t.Fatal(err)
	}
	var got statedomain.IntentState
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	ct, ok := got.CapacityTasks["aws-eu"]
	if !ok || ct.TaskID == "t1" || ct.TaskID == "" {
		t.Fatalf("expected a queued per-pool apply task, got %+v", got.CapacityTasks)
	}
	taskRaw, err := store.ReadFile(ctx, paths.QueueTask("k8s-main", ct.TaskID))
	if err != nil {
		t.Fatalf("apply task not queued: %v", err)
	}
	var applyTask taskdomain.Task
	if err := json.Unmarshal(taskRaw, &applyTask); err != nil {
		t.Fatal(err)
	}
	if applyTask.Op != taskdomain.OpApply || applyTask.CapacityPool != "aws-eu" || applyTask.TargetPusher != "k8s-main" {
		t.Fatalf("unexpected apply task: %+v", applyTask)
	}
}
