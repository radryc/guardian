package results

import (
	"context"
	"errors"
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

// resultsFaultStore injects targeted store failures around a memory store.
type resultsFaultStore struct {
	guardianapi.Store
	readErrs       map[string]error
	statErrs       map[string]error
	getVersionErrs map[string]error
	upsertErr      error
	deleteErr      error
}

func newResultsFaultStore() *resultsFaultStore {
	return &resultsFaultStore{
		Store:          memory.New(),
		readErrs:       map[string]error{},
		statErrs:       map[string]error{},
		getVersionErrs: map[string]error{},
	}
}

func (f *resultsFaultStore) ReadFile(ctx context.Context, logicalPath string) ([]byte, error) {
	if err, ok := f.readErrs[logicalPath]; ok {
		return nil, err
	}
	return f.Store.ReadFile(ctx, logicalPath)
}

func (f *resultsFaultStore) Stat(ctx context.Context, logicalPath string) (guardianapi.FileInfo, error) {
	if err, ok := f.statErrs[logicalPath]; ok {
		return guardianapi.FileInfo{}, err
	}
	return f.Store.Stat(ctx, logicalPath)
}

func (f *resultsFaultStore) GetVersion(ctx context.Context, logicalPath, versionID string) (guardianapi.VersionedFile, error) {
	if err, ok := f.getVersionErrs[logicalPath]; ok {
		return guardianapi.VersionedFile{}, err
	}
	return f.Store.GetVersion(ctx, logicalPath, versionID)
}

func (f *resultsFaultStore) UpsertFiles(ctx context.Context, batch guardianapi.MutationBatch) (guardianapi.BatchRevision, error) {
	if f.upsertErr != nil {
		return guardianapi.BatchRevision{}, f.upsertErr
	}
	return f.Store.UpsertFiles(ctx, batch)
}

func (f *resultsFaultStore) DeletePaths(ctx context.Context, batch guardianapi.DeleteBatch) (guardianapi.BatchRevision, error) {
	if f.deleteErr != nil {
		return guardianapi.BatchRevision{}, f.deleteErr
	}
	return f.Store.DeletePaths(ctx, batch)
}

func tierASeedState(t *testing.T, ctx context.Context, store guardianapi.WriteStore, s statedomain.IntentState) {
	t.Helper()
	writeJSONFile(t, ctx, store, paths.IntentState(s.Partition, s.Intent), s)
}

func tierASeedTask(t *testing.T, ctx context.Context, store guardianapi.WriteStore, task taskdomain.Task) {
	t.Helper()
	writeJSONFile(t, ctx, store, paths.QueueTask(task.TargetPusher, task.TaskID), task)
}

func TestValidateResultIdentity(t *testing.T) {
	if err := validateResultIdentity(nil); err == nil {
		t.Fatal("validateResultIdentity(nil) error = nil")
	}
	if err := validateResultIdentity(&taskdomain.TaskResult{Partition: "../evil", Intent: "api", Pusher: "local", TaskID: "t1"}); err == nil {
		t.Fatal("invalid partition error = nil")
	}
	if err := validateResultIdentity(&taskdomain.TaskResult{Partition: "demo", Intent: "Bad Intent", Pusher: "local", TaskID: "t1"}); err == nil {
		t.Fatal("invalid intent error = nil")
	}
	if err := validateResultIdentity(&taskdomain.TaskResult{Partition: "demo", Intent: "api", Pusher: "../local", TaskID: "t1"}); err == nil {
		t.Fatal("invalid pusher error = nil")
	}
	if err := validateResultIdentity(&taskdomain.TaskResult{Partition: "demo", Intent: "api", Pusher: "local", TaskID: "t1"}); err != nil {
		t.Fatalf("valid identity error = %v", err)
	}
}

func TestValidateTaskResultMismatches(t *testing.T) {
	base := taskdomain.Task{TaskID: "t1", Op: taskdomain.OpApply, Partition: "demo", Intent: "api", TargetPusher: "local"}
	okResult := taskdomain.TaskResult{TaskID: "t1", Op: taskdomain.OpApply, Partition: "demo", Intent: "api", Pusher: "local"}
	if err := validateTaskResult(nil, nil); err == nil {
		t.Fatal("nil task/result error = nil")
	}
	if err := validateTaskResult(&base, &okResult); err != nil {
		t.Fatalf("valid result error = %v", err)
	}
	cases := []struct {
		name   string
		task   taskdomain.Task
		result taskdomain.TaskResult
	}{
		{"task id", base, taskdomain.TaskResult{TaskID: "t2", Op: taskdomain.OpApply, Partition: "demo", Intent: "api", Pusher: "local"}},
		{"op", base, taskdomain.TaskResult{TaskID: "t1", Op: taskdomain.OpDiff, Partition: "demo", Intent: "api", Pusher: "local"}},
		{"partition", base, taskdomain.TaskResult{TaskID: "t1", Op: taskdomain.OpApply, Partition: "other", Intent: "api", Pusher: "local"}},
		{"intent", base, taskdomain.TaskResult{TaskID: "t1", Op: taskdomain.OpApply, Partition: "demo", Intent: "other", Pusher: "local"}},
		{"pusher", base, taskdomain.TaskResult{TaskID: "t1", Op: taskdomain.OpApply, Partition: "demo", Intent: "api", Pusher: "other"}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			task := tt.task
			result := tt.result
			if err := validateTaskResult(&task, &result); err == nil {
				t.Fatalf("validateTaskResult(%s) error = nil", tt.name)
			}
		})
	}
}

func TestRedactResultSecrets(t *testing.T) {
	redactResultSecrets(nil, nil)

	task := &taskdomain.Task{Assets: []taskdomain.AbstractAsset{{Type: "Secret", Name: "db"}}}
	withSecret := &taskdomain.TaskResult{
		Outputs: map[string]string{"db.value": "super-secret", "db.valueHash": "hash"},
		Logs:    []taskdomain.LogEntry{{Message: "connecting with super-secret"}},
	}
	msg := "auth failed for super-secret"
	withSecret.Error = &msg
	redactResultSecrets(task, withSecret)
	if withSecret.Outputs["db.value"] != taskdomain.RedactedValue {
		t.Fatalf("secret output = %q, want redacted", withSecret.Outputs["db.value"])
	}
	if strings.Contains(withSecret.Logs[0].Message, "super-secret") {
		t.Fatalf("log was not redacted: %q", withSecret.Logs[0].Message)
	}
	if withSecret.Error == nil || strings.Contains(*withSecret.Error, "super-secret") {
		t.Fatalf("error was not redacted: %v", withSecret.Error)
	}

	// Named secret but no secret material in the outputs: no log rewriting.
	empty := &taskdomain.TaskResult{Outputs: map[string]string{"db.valueHash": "hash"}}
	redactResultSecrets(task, empty)
	if empty.Outputs["db.valueHash"] != "hash" {
		t.Fatalf("outputs = %v", empty.Outputs)
	}

	// Task without secret assets leaves everything untouched.
	plain := &taskdomain.TaskResult{Outputs: map[string]string{"api.value": "visible"}}
	redactResultSecrets(&taskdomain.Task{}, plain)
	if plain.Outputs["api.value"] != "visible" {
		t.Fatalf("outputs = %v", plain.Outputs)
	}
}

func TestLoadTaskErrors(t *testing.T) {
	ctx := context.Background()
	store := newResultsFaultStore()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))

	if _, err := processor.loadTask(ctx, "../bad", "t1"); err == nil {
		t.Fatal("loadTask(invalid identity) error = nil")
	}
	if _, err := processor.loadTask(ctx, "local", "missing"); err == nil {
		t.Fatal("loadTask(missing) error = nil")
	}

	store.readErrs[paths.QueueTask("local", "t1")] = errors.New("read failed")
	if _, err := processor.loadTask(ctx, "local", "t1"); err == nil {
		t.Fatal("loadTask(read error) error = nil")
	}

	seedRawFile(t, ctx, store, paths.QueueTask("local", "corrupt"), []byte("{"))
	if _, err := processor.loadTask(ctx, "local", "corrupt"); err == nil {
		t.Fatal("loadTask(corrupt) error = nil")
	}

	tierASeedTask(t, ctx, store, taskdomain.Task{TaskID: "ok", Op: taskdomain.OpDiff, Partition: "demo", Intent: "api", TargetPusher: "local"})
	task, err := processor.loadTask(ctx, "local", "ok")
	if err != nil || task == nil || task.TaskID != "ok" {
		t.Fatalf("loadTask(ok) = %+v, %v", task, err)
	}
}

func TestPersistIntentStateNil(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))
	if err := processor.persistIntentState(ctx, nil, nil); err != nil {
		t.Fatalf("persistIntentState(nil) error = %v", err)
	}
}

func TestCleanupQueueArtifacts(t *testing.T) {
	ctx := context.Background()

	invalid := memory.New()
	processor := NewProcessor(invalid, dispatcher.NewDispatcher(invalid, "guardiand"))
	processor.cleanupQueueArtifacts(ctx, "../bad", "t1")

	faulty := newResultsFaultStore()
	faulty.deleteErr = errors.New("delete failed")
	processor = NewProcessor(faulty, dispatcher.NewDispatcher(faulty, "guardiand"))
	processor.cleanupQueueArtifacts(ctx, "local", "t1")
}

func TestReleaseTagFromAssetVersions(t *testing.T) {
	if got := releaseTagFromAssetVersions(nil); got != "" {
		t.Fatalf("empty = %q", got)
	}
	if got := releaseTagFromAssetVersions(map[string]string{"a": "v1", "b": "v2"}); got != "" {
		t.Fatalf("differing = %q, want empty", got)
	}
	if got := releaseTagFromAssetVersions(map[string]string{"a": "v1", "b": "v1", "c": " "}); got != "v1" {
		t.Fatalf("same = %q, want v1", got)
	}
}

func TestNextTaskFallbacks(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))

	state := baseState("demo", "api", statedomain.StatusHealthy)
	state.Outputs = nil
	current := &taskdomain.Task{
		TaskID:         "task-old",
		Partition:      "demo",
		Intent:         "api",
		TargetPusher:   "local",
		Op:             taskdomain.OpCheck,
		IntentSpecHash: state.IntentSpecHash,
	}
	next, err := processor.nextTask(ctx, current, &state, taskdomain.OpApply)
	if err != nil {
		t.Fatalf("nextTask(reuse) error = %v", err)
	}
	if next.PriorOutputs == nil {
		t.Fatal("PriorOutputs was not initialized to an empty map")
	}

	// Empty store: the aggregate scan reports not-exist and the state map is
	// initialized before BuildTask fails on the missing manifest.
	if _, err := processor.nextTask(ctx, nil, &state, taskdomain.OpDiff); err == nil {
		t.Fatal("nextTask(missing manifest) error = nil")
	}

	faulty := newResultsFaultStore()
	faulty.readErrs[paths.PartitionState("demo")] = errors.New("read failed")
	processor = NewProcessor(faulty, dispatcher.NewDispatcher(faulty, "guardiand"))
	if _, err := processor.nextTask(ctx, nil, &state, taskdomain.OpDiff); err == nil {
		t.Fatal("nextTask(store error) error = nil")
	}
}

func TestLoadIntentManifestVersionError(t *testing.T) {
	ctx := context.Background()
	store := newResultsFaultStore()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))
	state := baseState("demo", "api", statedomain.StatusHealthy)
	store.getVersionErrs[paths.IntentManifest("demo", "api")] = errors.New("version read failed")
	if _, err := processor.loadIntentManifest(ctx, &state); err == nil {
		t.Fatal("loadIntentManifest(version error) error = nil")
	}
}

func TestQueueDependentsErrors(t *testing.T) {
	ctx := context.Background()

	faulty := newResultsFaultStore()
	faulty.readErrs[paths.PartitionState("demo")] = errors.New("read failed")
	processor := NewProcessor(faulty, dispatcher.NewDispatcher(faulty, "guardiand"))
	if err := processor.queueDependents(ctx, "demo"); err == nil {
		t.Fatal("queueDependents(store error) error = nil")
	}

	// An in-flight state whose queue probe fails aborts the scan.
	statFault := newResultsFaultStore()
	state := baseState("demo", "api", statedomain.StatusApplying)
	state.LastTaskID = "task-1"
	tierASeedState(t, ctx, statFault, state)
	statFault.statErrs[paths.QueueTask("local", "task-1")] = errors.New("stat failed")
	processor = NewProcessor(statFault, dispatcher.NewDispatcher(statFault, "guardiand"))
	if err := processor.queueDependents(ctx, "demo"); err == nil {
		t.Fatal("queueDependents(stat error) error = nil")
	}

	// Observed intents are skipped even when they are not healthy.
	observedStore := memory.New()
	observed := baseState("demo", "observed", statedomain.StatusBlocked)
	observed.IntentType = "observed"
	tierASeedState(t, ctx, observedStore, observed)
	processor = NewProcessor(observedStore, dispatcher.NewDispatcher(observedStore, "guardiand"))
	if err := processor.queueDependents(ctx, "demo"); err != nil {
		t.Fatalf("queueDependents(observed) error = %v", err)
	}

	// A standard state without a manifest fails the follow-up build.
	buildStore := memory.New()
	blocked := baseState("demo", "api", statedomain.StatusBlocked)
	tierASeedState(t, ctx, buildStore, blocked)
	processor = NewProcessor(buildStore, dispatcher.NewDispatcher(buildStore, "guardiand"))
	if err := processor.queueDependents(ctx, "demo"); err == nil {
		t.Fatal("queueDependents(missing manifest) error = nil")
	}
}

func TestRecordRollback(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))

	state := baseState("demo", "api", statedomain.StatusApplyFailed)
	if err := processor.recordRollback(ctx, &state, &taskdomain.TaskResult{Op: taskdomain.OpApply}); err == nil {
		t.Fatal("recordRollback(no deployment) error = nil")
	}

	deployed := baseState("demo", "api", statedomain.StatusApplying)
	deployed.DeploymentRevision = "deploy-1"
	tierASeedState(t, ctx, store, deployed)
	reason := "boom"
	result := &taskdomain.TaskResult{TaskID: "t1", Op: taskdomain.OpApply, Error: &reason}
	if err := processor.recordRollback(ctx, &deployed, result); err != nil {
		t.Fatalf("recordRollback() error = %v", err)
	}
	updated := loadState(t, ctx, store, "demo", "api")
	if updated.RollbackTo != "deploy-1" {
		t.Fatalf("RollbackTo = %q, want deploy-1", updated.RollbackTo)
	}
	if updated.LastError == nil || *updated.LastError != "boom" {
		t.Fatalf("LastError = %v, want boom", updated.LastError)
	}

	faulty := newResultsFaultStore()
	faulty.upsertErr = errors.New("write failed")
	processor = NewProcessor(faulty, dispatcher.NewDispatcher(faulty, "guardiand"))
	if err := processor.recordRollback(ctx, &deployed, result); err == nil {
		t.Fatal("recordRollback(write error) error = nil")
	}
}

func TestResultHelpers(t *testing.T) {
	if got := derefErr(nil); got != "unknown error" {
		t.Fatalf("derefErr(nil) = %q", got)
	}
	if got := valueOrDefault("", "fallback"); got != "fallback" {
		t.Fatalf("valueOrDefault(empty) = %q", got)
	}
	if got := valueOrDefault("set", "fallback"); got != "set" {
		t.Fatalf("valueOrDefault(set) = %q", got)
	}
	if !applyResultSettled(nil) {
		t.Fatal("applyResultSettled(nil) = false")
	}
	if applyResultSettled(&taskdomain.TaskResult{Health: &taskdomain.HealthObservation{Status: "Unhealthy"}}) {
		t.Fatal("applyResultSettled(unhealthy) = true")
	}
	if applyResultSettled(&taskdomain.TaskResult{ApplyReadiness: &taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessBlocked}}) {
		t.Fatal("applyResultSettled(not ready) = true")
	}
	if got := applyNotReadySummary(nil); got != "apply completed but asset is not ready" {
		t.Fatalf("applyNotReadySummary(nil) = %q", got)
	}
	if got := applyNotReadySummary(&taskdomain.TaskResult{ApplyReadiness: &taskdomain.ApplyReadiness{Summary: "waiting"}}); got != "waiting" {
		t.Fatalf("applyNotReadySummary(readiness) = %q", got)
	}
	if got := applyNotReadySummary(&taskdomain.TaskResult{Health: &taskdomain.HealthObservation{Summary: "degraded"}}); got != "degraded" {
		t.Fatalf("applyNotReadySummary(health) = %q", got)
	}
	if got := applyNotReadySummary(&taskdomain.TaskResult{}); got != "apply completed but asset is not ready" {
		t.Fatalf("applyNotReadySummary(default) = %q", got)
	}
	if ids := collectTaskIDs(nil, "t1"); len(ids) != 1 || ids[0] != "t1" {
		t.Fatalf("collectTaskIDs(nil) = %v", ids)
	}
	if ids := collectTaskIDs(&taskdomain.Task{TaskID: "t0"}, "t1"); len(ids) != 2 || ids[0] != "t1" || ids[1] != "t0" {
		t.Fatalf("collectTaskIDs(task) = %v", ids)
	}
	if ids := collectTaskIDs(&taskdomain.Task{TaskID: "t1"}, "t1"); len(ids) != 1 {
		t.Fatalf("collectTaskIDs(same) = %v", ids)
	}
	if resultAttributes(nil) != nil {
		t.Fatal("resultAttributes(nil) != nil")
	}
}

func TestProcessResultSkipsStaleResult(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))

	state := baseState("demo", "api", statedomain.StatusApplying)
	state.LastTaskID = "newer-task"
	tierASeedState(t, ctx, store, state)

	result := &taskdomain.TaskResult{
		TaskID:    "old-task",
		Op:        taskdomain.OpApply,
		Status:    taskdomain.ResultSucceeded,
		Partition: "demo",
		Intent:    "api",
		Pusher:    "local",
	}
	if err := processor.ProcessResult(ctx, result); err != nil {
		t.Fatalf("ProcessResult(stale) error = %v", err)
	}
	updated := loadState(t, ctx, store, "demo", "api")
	if updated.LastTaskID != "newer-task" {
		t.Fatalf("LastTaskID = %q, want newer-task", updated.LastTaskID)
	}
}

func TestProcessResultRejectsPusherMismatch(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))

	state := baseState("demo", "api", statedomain.StatusApplying)
	state.TargetPusher = "other"
	tierASeedState(t, ctx, store, state)
	tierASeedTask(t, ctx, store, taskdomain.Task{
		TaskID: "t1", Op: taskdomain.OpApply, Partition: "demo", Intent: "api", TargetPusher: "local",
	})

	result := &taskdomain.TaskResult{
		TaskID: "t1", Op: taskdomain.OpApply, Status: taskdomain.ResultSucceeded,
		Partition: "demo", Intent: "api", Pusher: "local",
	}
	err := processor.ProcessResult(ctx, result)
	if err == nil || !strings.Contains(err.Error(), "does not match intent target pusher") {
		t.Fatalf("ProcessResult() error = %v", err)
	}
}

func TestProcessResultRejectsObservedApply(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))

	state := baseState("demo", "api", statedomain.StatusObserved)
	state.IntentType = "observed"
	tierASeedState(t, ctx, store, state)
	tierASeedTask(t, ctx, store, taskdomain.Task{
		TaskID: "t1", Op: taskdomain.OpApply, Partition: "demo", Intent: "api", TargetPusher: "local",
	})

	result := &taskdomain.TaskResult{
		TaskID: "t1", Op: taskdomain.OpApply, Status: taskdomain.ResultSucceeded,
		Partition: "demo", Intent: "api", Pusher: "local",
	}
	err := processor.ProcessResult(ctx, result)
	if err == nil || !strings.Contains(err.Error(), "must not receive APPLY") {
		t.Fatalf("ProcessResult() error = %v", err)
	}
}

func TestProcessResultRejectsUnsupportedOperation(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))

	state := baseState("demo", "api", statedomain.StatusApplying)
	tierASeedState(t, ctx, store, state)
	tierASeedTask(t, ctx, store, taskdomain.Task{
		TaskID: "t1", Op: taskdomain.Operation("bogus"), Partition: "demo", Intent: "api", TargetPusher: "local",
	})

	result := &taskdomain.TaskResult{
		TaskID: "t1", Op: taskdomain.Operation("bogus"), Status: taskdomain.ResultSucceeded,
		Partition: "demo", Intent: "api", Pusher: "local",
	}
	err := processor.ProcessResult(ctx, result)
	if err == nil || !strings.Contains(err.Error(), "unsupported result operation") {
		t.Fatalf("ProcessResult() error = %v", err)
	}
}

func TestProcessResultDestroyFailed(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))

	state := baseState("demo", "api", statedomain.StatusDestroying)
	tierASeedState(t, ctx, store, state)
	tierASeedTask(t, ctx, store, taskdomain.Task{
		TaskID: "t1", Op: taskdomain.OpDestroy, Partition: "demo", Intent: "api", TargetPusher: "local",
	})

	reason := "destroy failed"
	result := &taskdomain.TaskResult{
		TaskID: "t1", Op: taskdomain.OpDestroy, Status: taskdomain.ResultFailed,
		Partition: "demo", Intent: "api", Pusher: "local", Error: &reason,
		FinishedAt: time.Now().UTC(),
	}
	if err := processor.ProcessResult(ctx, result); err != nil {
		t.Fatalf("ProcessResult(destroy failed) error = %v", err)
	}
	updated := loadState(t, ctx, store, "demo", "api")
	if updated.Status != statedomain.StatusApplyFailed {
		t.Fatalf("status = %q, want ApplyFailed", updated.Status)
	}
}

func TestProcessResultLoadTaskStoreError(t *testing.T) {
	ctx := context.Background()
	store := newResultsFaultStore()
	processor := NewProcessor(store, dispatcher.NewDispatcher(store, "guardiand"))

	state := baseState("demo", "api", statedomain.StatusApplying)
	tierASeedState(t, ctx, store, state)
	store.readErrs[paths.QueueTask("local", "t1")] = errors.New("read failed")

	result := &taskdomain.TaskResult{
		TaskID: "t1", Op: taskdomain.OpApply, Status: taskdomain.ResultSucceeded,
		Partition: "demo", Intent: "api", Pusher: "local",
	}
	if err := processor.ProcessResult(ctx, result); err == nil {
		t.Fatal("ProcessResult(load task error) error = nil")
	}
}

func TestPreDriftAssetsCopiesChangedAssets(t *testing.T) {
	drift := &taskdomain.DriftReport{ChangedAssets: []string{"a", "b"}}
	got := preDriftAssets(drift)
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("preDriftAssets() = %v", got)
	}
	got[0] = "mutated"
	if drift.ChangedAssets[0] != "a" {
		t.Fatal("preDriftAssets returned the backing slice")
	}
}
