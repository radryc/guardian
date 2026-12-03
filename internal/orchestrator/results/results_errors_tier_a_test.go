package results

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	statedomain "github.com/radryc/guardian/internal/domain/state"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/orchestrator/dispatcher"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/pkg/guardianapi"
)

const tierAManifest = `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: api
spec:
  intentType: standard
  targetPusher: local
  target:
    cluster: local
  assets:
    - type: Config
      name: cfg
      properties:
        data:
          key: value
`

func tierAResult(op taskdomain.Operation, status taskdomain.ResultStatus) *taskdomain.TaskResult {
	return &taskdomain.TaskResult{
		APIVersion: "guardian/v1alpha1",
		Kind:       "TaskResult",
		TaskID:     "t1",
		Op:         op,
		Status:     status,
		Partition:  "demo",
		Intent:     "api",
		Pusher:     "local",
		FinishedAt: time.Now().UTC(),
	}
}

func tierATask(op taskdomain.Operation) taskdomain.Task {
	return taskdomain.Task{
		APIVersion:   "guardian/v1alpha1",
		Kind:         "Task",
		TaskID:       "t1",
		Partition:    "demo",
		Intent:       "api",
		Op:           op,
		TargetPusher: "local",
	}
}

func TestProcessResultMissingQueuedTask(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))
	state := baseState("demo", "api", statedomain.StatusApplying)
	tierASeedState(t, ctx, store, state)

	err := processor.ProcessResult(ctx, tierAResult(taskdomain.OpApply, taskdomain.ResultSucceeded))
	if err == nil || !strings.Contains(err.Error(), "has no queued task") {
		t.Fatalf("ProcessResult() error = %v", err)
	}
}

func TestProcessResultCheckFailedPersistError(t *testing.T) {
	ctx := context.Background()
	store := newResultsFaultStore()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))
	state := baseState("demo", "api", statedomain.StatusChecking)
	tierASeedState(t, ctx, store, state)
	tierASeedTask(t, ctx, store, tierATask(taskdomain.OpCheck))
	store.upsertErr = errors.New("write failed")

	reason := "check failed"
	result := tierAResult(taskdomain.OpCheck, taskdomain.ResultFailed)
	result.Error = &reason
	if err := processor.ProcessResult(ctx, result); err == nil {
		t.Fatal("ProcessResult() error = nil, want persist error")
	}
}

func TestProcessResultCheckFailedRollbackError(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))
	state := baseState("demo", "api", statedomain.StatusChecking)
	state.IntentSpecHash = "new-spec"
	state.LastAppliedSpecHash = "old-spec"
	tierASeedState(t, ctx, store, state)
	tierASeedTask(t, ctx, store, tierATask(taskdomain.OpCheck))

	reason := "check failed"
	result := tierAResult(taskdomain.OpCheck, taskdomain.ResultFailed)
	result.Error = &reason
	err := processor.ProcessResult(ctx, result)
	if err == nil || !strings.Contains(err.Error(), "no previous deployment revision") {
		t.Fatalf("ProcessResult() error = %v", err)
	}
}

func TestProcessResultCheckSuccessNextTaskError(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))
	state := baseState("demo", "api", statedomain.StatusChecking)
	tierASeedState(t, ctx, store, state)
	tierASeedTask(t, ctx, store, tierATask(taskdomain.OpCheck))

	// No manifest is seeded, so rebuilding the follow-up task fails.
	if err := processor.ProcessResult(ctx, tierAResult(taskdomain.OpCheck, taskdomain.ResultSucceeded)); err == nil {
		t.Fatal("ProcessResult() error = nil, want build error")
	}
}

func TestProcessResultDiffFailedErrors(t *testing.T) {
	ctx := context.Background()

	persistFault := newResultsFaultStore()
	processor := NewProcessor(persistFault, dispatcher.NewDispatcher(persistFault, "guardiand"))
	state := baseState("demo", "api", statedomain.StatusDiffing)
	tierASeedState(t, ctx, persistFault, state)
	tierASeedTask(t, ctx, persistFault, tierATask(taskdomain.OpDiff))
	persistFault.upsertErr = errors.New("write failed")
	reason := "diff failed"
	result := tierAResult(taskdomain.OpDiff, taskdomain.ResultFailed)
	result.Error = &reason
	if err := processor.ProcessResult(ctx, result); err == nil {
		t.Fatal("ProcessResult(persist) error = nil")
	}

	rollbackStore := memory.New()
	processor = NewProcessor(rollbackStore, dispatcher.NewDispatcher(rollbackStore, "guardiand"))
	state = baseState("demo", "api", statedomain.StatusDiffing)
	state.IntentSpecHash = "new-spec"
	state.LastAppliedSpecHash = "old-spec"
	tierASeedState(t, ctx, rollbackStore, state)
	tierASeedTask(t, ctx, rollbackStore, tierATask(taskdomain.OpDiff))
	result = tierAResult(taskdomain.OpDiff, taskdomain.ResultFailed)
	result.Error = &reason
	err := processor.ProcessResult(ctx, result)
	if err == nil || !strings.Contains(err.Error(), "no previous deployment revision") {
		t.Fatalf("ProcessResult(rollback) error = %v", err)
	}
}

func TestProcessResultObservedDiffErrors(t *testing.T) {
	ctx := context.Background()

	persistFault := newResultsFaultStore()
	processor := NewProcessor(persistFault, dispatcher.NewDispatcher(persistFault, "guardiand"))
	state := baseState("demo", "api", statedomain.StatusObserved)
	state.IntentType = "observed"
	tierASeedState(t, ctx, persistFault, state)
	tierASeedTask(t, ctx, persistFault, tierATask(taskdomain.OpDiff))
	persistFault.upsertErr = errors.New("write failed")
	result := tierAResult(taskdomain.OpDiff, taskdomain.ResultSucceeded)
	result.Drift = &taskdomain.DriftReport{Status: "InSync"}
	if err := processor.ProcessResult(ctx, result); err == nil {
		t.Fatal("ProcessResult(persist) error = nil")
	}

	queueFault := newResultsFaultStore()
	processor = NewProcessor(queueFault, dispatcher.NewDispatcher(queueFault, "guardiand"))
	state = baseState("demo", "api", statedomain.StatusObserved)
	state.IntentType = "observed"
	tierASeedState(t, ctx, queueFault, state)
	tierASeedTask(t, ctx, queueFault, tierATask(taskdomain.OpDiff))
	queueFault.readErrs[paths.PartitionState("demo")] = errors.New("read failed")
	result = tierAResult(taskdomain.OpDiff, taskdomain.ResultSucceeded)
	result.Drift = &taskdomain.DriftReport{Status: "InSync"}
	if err := processor.ProcessResult(ctx, result); err == nil {
		t.Fatal("ProcessResult(queue dependents) error = nil")
	}
}

func TestProcessResultDiffHealthyErrors(t *testing.T) {
	ctx := context.Background()

	persistFault := newResultsFaultStore()
	processor := NewProcessor(persistFault, dispatcher.NewDispatcher(persistFault, "guardiand"))
	state := baseState("demo", "api", statedomain.StatusDiffing)
	tierASeedState(t, ctx, persistFault, state)
	tierASeedTask(t, ctx, persistFault, tierATask(taskdomain.OpDiff))
	persistFault.upsertErr = errors.New("write failed")
	result := tierAResult(taskdomain.OpDiff, taskdomain.ResultSucceeded)
	result.Drift = &taskdomain.DriftReport{Status: "InSync"}
	if err := processor.ProcessResult(ctx, result); err == nil {
		t.Fatal("ProcessResult(persist) error = nil")
	}

	queueFault := newResultsFaultStore()
	processor = NewProcessor(queueFault, dispatcher.NewDispatcher(queueFault, "guardiand"))
	state = baseState("demo", "api", statedomain.StatusDiffing)
	tierASeedState(t, ctx, queueFault, state)
	tierASeedTask(t, ctx, queueFault, tierATask(taskdomain.OpDiff))
	queueFault.readErrs[paths.PartitionState("demo")] = errors.New("read failed")
	result = tierAResult(taskdomain.OpDiff, taskdomain.ResultSucceeded)
	result.Drift = &taskdomain.DriftReport{Status: "InSync"}
	if err := processor.ProcessResult(ctx, result); err == nil {
		t.Fatal("ProcessResult(queue dependents) error = nil")
	}
}

func TestProcessResultApplyNotSettledNextTaskError(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))
	state := baseState("demo", "api", statedomain.StatusApplying)
	tierASeedState(t, ctx, store, state)
	tierASeedTask(t, ctx, store, tierATask(taskdomain.OpApply))

	result := tierAResult(taskdomain.OpApply, taskdomain.ResultSucceeded)
	result.Health = &taskdomain.HealthObservation{Status: taskdomain.HealthUnhealthy}
	if err := processor.ProcessResult(ctx, result); err == nil {
		t.Fatal("ProcessResult() error = nil, want build error")
	}
}

func TestProcessResultApplySuccessLoadManifestError(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))
	state := baseState("demo", "api", statedomain.StatusApplying)
	tierASeedState(t, ctx, store, state)
	tierASeedTask(t, ctx, store, tierATask(taskdomain.OpApply))

	// Settled result with a healthy state, but the intent manifest is missing.
	if err := processor.ProcessResult(ctx, tierAResult(taskdomain.OpApply, taskdomain.ResultSucceeded)); err == nil {
		t.Fatal("ProcessResult() error = nil, want manifest error")
	}
}

func TestProcessResultPersistErrorsForApplyAndDestroy(t *testing.T) {
	ctx := context.Background()

	t.Run("apply success", func(t *testing.T) {
		store := newResultsFaultStore()
		processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))
		state := baseState("demo", "api", statedomain.StatusApplying)
		tierASeedState(t, ctx, store, state)
		tierASeedTask(t, ctx, store, tierATask(taskdomain.OpApply))
		store.upsertErr = errors.New("write failed")
		if err := processor.ProcessResult(ctx, tierAResult(taskdomain.OpApply, taskdomain.ResultSucceeded)); err == nil {
			t.Fatal("ProcessResult() error = nil")
		}
	})

	t.Run("destroy success", func(t *testing.T) {
		store := newResultsFaultStore()
		processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))
		state := baseState("demo", "api", statedomain.StatusDestroying)
		tierASeedState(t, ctx, store, state)
		tierASeedTask(t, ctx, store, tierATask(taskdomain.OpDestroy))
		store.upsertErr = errors.New("write failed")
		if err := processor.ProcessResult(ctx, tierAResult(taskdomain.OpDestroy, taskdomain.ResultSucceeded)); err == nil {
			t.Fatal("ProcessResult() error = nil")
		}
	})

	t.Run("destroy failed", func(t *testing.T) {
		store := newResultsFaultStore()
		processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))
		state := baseState("demo", "api", statedomain.StatusDestroying)
		tierASeedState(t, ctx, store, state)
		tierASeedTask(t, ctx, store, tierATask(taskdomain.OpDestroy))
		store.upsertErr = errors.New("write failed")
		reason := "boom"
		result := tierAResult(taskdomain.OpDestroy, taskdomain.ResultFailed)
		result.Error = &reason
		if err := processor.ProcessResult(ctx, result); err == nil {
			t.Fatal("ProcessResult() error = nil")
		}
	})
}

func TestLoadIntentManifestVersionSuccess(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))
	rev, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{
		Writes: []guardianapi.PathWrite{{
			LogicalPath: paths.IntentManifest("demo", "api"),
			Content:     []byte(tierAManifest),
		}},
	})
	if err != nil {
		t.Fatalf("seed manifest: %v", err)
	}
	state := baseState("demo", "api", statedomain.StatusHealthy)
	state.IntentVersionID = rev.Files[0].VersionID
	content, err := processor.loadIntentManifest(ctx, &state)
	if err != nil {
		t.Fatalf("loadIntentManifest() error = %v", err)
	}
	if string(content) != tierAManifest {
		t.Fatalf("content = %q", content)
	}
}

func TestQueueDependentsSuccess(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))
	state := baseState("demo", "api", statedomain.StatusBlocked)
	tierASeedState(t, ctx, store, state)
	seedRawFile(t, ctx, store, paths.IntentManifest("demo", "api"), []byte(tierAManifest))

	if err := processor.queueDependents(ctx, "demo"); err != nil {
		t.Fatalf("queueDependents() error = %v", err)
	}
	updated := loadState(t, ctx, store, "demo", "api")
	if updated.LastTaskID == "" {
		t.Fatal("queueDependents did not queue a task")
	}
}

func TestQueueDependentsSkipsUnhealthyDependencies(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))
	state := baseState("demo", "api", statedomain.StatusBlocked)
	state.Joins = []string{"missing"}
	tierASeedState(t, ctx, store, state)

	if err := processor.queueDependents(ctx, "demo"); err != nil {
		t.Fatalf("queueDependents() error = %v", err)
	}
	updated := loadState(t, ctx, store, "demo", "api")
	if updated.LastTaskID != "" {
		t.Fatalf("unhealthy dependency was queued: %q", updated.LastTaskID)
	}
}

func TestDiscardStaleResult(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))
	tierASeedTask(t, ctx, store, tierATask(taskdomain.OpApply))
	processor.DiscardStaleResult(ctx, "local", "t1")
	if _, err := store.ReadFile(ctx, paths.QueueTask("local", "t1")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("queue task still present: %v", err)
	}
}

func TestPreDriftAssetsNil(t *testing.T) {
	if got := preDriftAssets(nil); got != nil {
		t.Fatalf("preDriftAssets(nil) = %v", got)
	}
	if got := preDriftAssets(&taskdomain.DriftReport{}); got != nil {
		t.Fatalf("preDriftAssets(empty) = %v", got)
	}
}

func TestRecordAssetObservationsNil(t *testing.T) {
	recordAssetObservations(nil, nil)
	recordAssetObservations(&taskdomain.TaskResult{
		Partition:         "demo",
		Intent:            "api",
		AssetObservations: map[string]*taskdomain.AssetObservation{"web": nil},
	}, nil)
}
