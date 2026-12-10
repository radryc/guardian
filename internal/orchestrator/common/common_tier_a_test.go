package common

import (
	"context"
	"errors"
	"os"
	"testing"

	statedomain "github.com/radryc/guardian/internal/domain/state"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/pkg/guardianapi"
)

// faultStore wraps a real in-memory store and injects targeted failures.
type faultStore struct {
	guardianapi.ReadStore
	readErrs   map[string]error
	listDirs   map[string][]guardianapi.DirEntry
	listErr    error
	statErrs   map[string]error
	statExists map[string]bool
}

func newFaultStore() *faultStore {
	return &faultStore{
		ReadStore:  memory.New(),
		readErrs:   map[string]error{},
		listDirs:   map[string][]guardianapi.DirEntry{},
		statErrs:   map[string]error{},
		statExists: map[string]bool{},
	}
}

func (f *faultStore) ReadFile(ctx context.Context, logicalPath string) ([]byte, error) {
	if err, ok := f.readErrs[logicalPath]; ok {
		return nil, err
	}
	return f.ReadStore.ReadFile(ctx, logicalPath)
}

func (f *faultStore) ListDir(ctx context.Context, logicalDir string) ([]guardianapi.DirEntry, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	if entries, ok := f.listDirs[logicalDir]; ok {
		return entries, nil
	}
	return f.ReadStore.ListDir(ctx, logicalDir)
}

func (f *faultStore) Stat(ctx context.Context, logicalPath string) (guardianapi.FileInfo, error) {
	if err, ok := f.statErrs[logicalPath]; ok {
		return guardianapi.FileInfo{}, err
	}
	if f.statExists[logicalPath] {
		return guardianapi.FileInfo{}, nil
	}
	return f.ReadStore.Stat(ctx, logicalPath)
}

func TestReadJSONDecodeError(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	seedJSON(t, ctx, store, "/partitions/demo/.state/partition.json", "not-a-struct")
	var out struct {
		Partition string `json:"partition"`
	}
	if err := ReadJSON(ctx, store, "/partitions/demo/.state/partition.json", &out); err == nil {
		t.Fatal("ReadJSON() error = nil, want decode error")
	}
}

func TestQueuedStatusKeepsUnknownOperation(t *testing.T) {
	if got := QueuedStatus(statedomain.StatusBlocked, taskdomain.Operation("bogus")); got != statedomain.StatusBlocked {
		t.Fatalf("QueuedStatus() = %q, want %q", got, statedomain.StatusBlocked)
	}
}

func TestHasActiveTaskRejectsQueueStatErrors(t *testing.T) {
	ctx := context.Background()
	base := &statedomain.IntentState{
		Status:       statedomain.StatusApplying,
		LastTaskID:   "task_1",
		TargetPusher: "local",
	}
	tests := []struct {
		name string
		path string
	}{
		{"task", paths.QueueTask("local", "task_1")},
		{"claim", paths.QueueClaim("local", "task_1")},
		{"result", paths.QueueResult("local", "task_1")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFaultStore()
			store.statErrs[tt.path] = errors.New("stat failed")
			// Earlier probes must report "absent" so the failing probe is reached.
			for _, other := range tests {
				if other.path != tt.path {
					if tt.name == "task" {
						continue
					}
					store.statErrs[other.path] = os.ErrNotExist
				}
			}
			if _, err := HasActiveTask(ctx, store, base); err == nil {
				t.Fatalf("HasActiveTask() error = nil, want stat error for %s", tt.name)
			}
		})
	}
}

func TestHasActiveTaskDetectsClaimAndResult(t *testing.T) {
	ctx := context.Background()
	state := &statedomain.IntentState{
		Status:       statedomain.StatusApplying,
		LastTaskID:   "task_1",
		TargetPusher: "local",
	}
	for _, probe := range []string{paths.QueueClaim("local", "task_1"), paths.QueueResult("local", "task_1")} {
		store := newFaultStore()
		store.statErrs[paths.QueueTask("local", "task_1")] = os.ErrNotExist
		store.statExists[probe] = true
		active, err := HasActiveTask(ctx, store, state)
		if err != nil {
			t.Fatalf("HasActiveTask() error = %v", err)
		}
		if !active {
			t.Fatalf("HasActiveTask() = false, want true for %s", probe)
		}
	}
}

func TestHasActiveTaskIgnoresInFlightWithoutRecords(t *testing.T) {
	ctx := context.Background()
	store := newFaultStore()
	state := &statedomain.IntentState{
		Status:       statedomain.StatusApplying,
		LastTaskID:   "task_1",
		TargetPusher: "local",
	}
	active, err := HasActiveTask(ctx, store, state)
	if err != nil {
		t.Fatalf("HasActiveTask() error = %v", err)
	}
	if active {
		t.Fatal("HasActiveTask() = true, want false when no queue records exist")
	}
}

func TestLoadQueueTaskRequiresIdentity(t *testing.T) {
	if _, err := LoadQueueTask(context.Background(), memory.New(), "", "task"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LoadQueueTask(empty pusher) error = %v", err)
	}
	if _, err := LoadQueueTask(context.Background(), memory.New(), "local", ""); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LoadQueueTask(empty task) error = %v", err)
	}
}

func TestLoadQueueTaskReadError(t *testing.T) {
	store := newFaultStore()
	store.readErrs[paths.QueueTask("local", "task_1")] = errors.New("read failed")
	if _, err := LoadQueueTask(context.Background(), store, "local", "task_1"); err == nil {
		t.Fatal("LoadQueueTask() error = nil, want read error")
	}
}

func TestBuildTaskHonoursCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	state := &statedomain.IntentState{Partition: "demo", Intent: "api"}
	if _, err := BuildTask(ctx, memory.New(), state, taskdomain.OpApply, nil, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("BuildTask() error = %v, want context.Canceled", err)
	}
}

func TestBuildTaskManifestReadError(t *testing.T) {
	store := newFaultStore()
	store.readErrs[paths.IntentManifest("demo", "api")] = errors.New("read failed")
	state := &statedomain.IntentState{Partition: "demo", Intent: "api"}
	if _, err := BuildTask(context.Background(), store, state, taskdomain.OpApply, nil, false); err == nil {
		t.Fatal("BuildTask() error = nil, want read error")
	}
}

func TestBuildTaskFromManifestParseError(t *testing.T) {
	state := &statedomain.IntentState{Partition: "demo", Intent: "api"}
	if _, err := BuildTaskFromManifest(state, []byte("spec: [unterminated"), taskdomain.OpApply, nil, false); err == nil {
		t.Fatal("BuildTaskFromManifest() error = nil, want parse error")
	}
}

func TestBuildTaskFromManifestSkipsAssetsAndTheirDependencies(t *testing.T) {
	const manifestYAML = `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: api
spec:
  intentType: standard
  targetPusher: local
  target: {}
  assets:
    - type: Config
      name: legacy
      skip: true
    - type: Config
      name: app
      dependsOn:
        - legacy
      payload:
        key: value
      properties:
        a: b
`
	state := &statedomain.IntentState{Partition: "demo", Intent: "api"}
	task, err := BuildTaskFromManifest(state, []byte(manifestYAML), taskdomain.OpApply, nil, false)
	if err != nil {
		t.Fatalf("BuildTaskFromManifest() error = %v", err)
	}
	if len(task.Assets) != 1 || task.Assets[0].Name != "app" {
		t.Fatalf("assets = %+v, want only app", task.Assets)
	}
	if len(task.Assets[0].DependsOn) != 0 {
		t.Fatalf("dependsOn = %v, want skipped dependency removed", task.Assets[0].DependsOn)
	}
	if task.Assets[0].Payload["key"] != "value" {
		t.Fatalf("payload = %v, want copied payload", task.Assets[0].Payload)
	}
}

func TestBuildTaskFromManifestResolverError(t *testing.T) {
	const manifestYAML = `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: api
spec:
  intentType: standard
  targetPusher: local
  target: {}
  assets:
    - type: Config
      name: app
      properties:
        value: ${intent.missing.outputs.url}
`
	state := &statedomain.IntentState{Partition: "demo", Intent: "api"}
	if _, err := BuildTaskFromManifest(state, []byte(manifestYAML), taskdomain.OpApply, nil, false); err == nil {
		t.Fatal("BuildTaskFromManifest() error = nil, want resolver error")
	}
}

func TestBuildTaskFromManifestCycleError(t *testing.T) {
	const manifestYAML = `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: api
spec:
  intentType: standard
  targetPusher: local
  target: {}
  assets:
    - type: Config
      name: a
      dependsOn: [b]
    - type: Config
      name: b
      dependsOn: [a]
`
	state := &statedomain.IntentState{Partition: "demo", Intent: "api"}
	if _, err := BuildTaskFromManifest(state, []byte(manifestYAML), taskdomain.OpApply, nil, false); err == nil {
		t.Fatal("BuildTaskFromManifest() error = nil, want cycle error")
	}
}

func TestBuildTaskCDKWithoutGeneratedAssetsKeepsNative(t *testing.T) {
	const manifestYAML = `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: token
spec:
  intentType: standard
  implementation: cdk
  targetPusher: local
  target: {}
  assets:
    - type: Secret
      name: token
      properties:
        value: x
`
	state := &statedomain.IntentState{Partition: "demo", Intent: "token"}
	task, err := BuildTaskFromManifest(state, []byte(manifestYAML), taskdomain.OpApply, nil, false)
	if err != nil {
		t.Fatalf("BuildTaskFromManifest() error = %v", err)
	}
	if len(task.Assets) != 1 || task.Assets[0].Type != "Secret" {
		t.Fatalf("assets = %+v, want native Secret only", task.Assets)
	}
}

func TestBuildTaskFromExistingNil(t *testing.T) {
	if got := BuildTaskFromExisting(nil, taskdomain.OpCheck); got != nil {
		t.Fatalf("BuildTaskFromExisting(nil) = %+v, want nil", got)
	}
}

func TestBuildTaskFromExistingClonesAndFillsCorrelation(t *testing.T) {
	current := &taskdomain.Task{
		TaskID:     "task_1",
		Partition:  "demo",
		Intent:     "api",
		ForceApply: true,
		Assets: []taskdomain.AbstractAsset{{
			Type:       "Config",
			Name:       "app",
			DependsOn:  []string{"dep"},
			Payload:    map[string]string{"k": "v"},
			Properties: map[string]any{"x": "y"},
		}},
	}
	next := BuildTaskFromExisting(current, taskdomain.OpCheck)
	if next == nil {
		t.Fatal("BuildTaskFromExisting() = nil")
	}
	if next.CorrelationID == "" {
		t.Fatal("CorrelationID was not generated")
	}
	if next.TaskID == current.TaskID || next.Op != taskdomain.OpCheck || next.ForceApply {
		t.Fatalf("unexpected task transformation: %+v", next)
	}
	if len(next.Assets) != 1 || next.Assets[0].Properties["x"] != "y" {
		t.Fatalf("assets = %+v, want cloned properties", next.Assets)
	}
	if BuildTaskFromExisting(&taskdomain.Task{}, taskdomain.OpCheck).Assets != nil {
		t.Fatal("cloneAssets(empty) should be nil")
	}
}

func TestScanPartitionRuntimePartitionStateError(t *testing.T) {
	store := newFaultStore()
	store.readErrs[paths.PartitionState("demo")] = errors.New("read failed")
	if _, err := LoadPartitionRuntime(context.Background(), store, "demo"); err == nil {
		t.Fatal("LoadPartitionRuntime() error = nil, want read error")
	}
}

func TestScanPartitionRuntimeListDirError(t *testing.T) {
	store := newFaultStore()
	store.listErr = errors.New("list failed")
	if _, err := LoadPartitionRuntime(context.Background(), store, "demo"); err == nil {
		t.Fatal("LoadPartitionRuntime() error = nil, want list error")
	}
}

func TestScanPartitionRuntimeSkipsNonIntentEntries(t *testing.T) {
	ctx := context.Background()
	store := newFaultStore()
	seedJSON(t, ctx, store.ReadStore.(*memory.Store), paths.IntentState("demo", "api"), &statedomain.IntentState{
		Partition: "demo",
		Intent:    "api",
		Status:    statedomain.StatusHealthy,
	})
	store.listDirs[paths.StateIntentsDir("demo")] = []guardianapi.DirEntry{
		{Name: "nested", IsDir: true},
		{Name: "x.json"},
		{Name: "notes.txt"},
		{Name: "ghost.json"},
		{Name: "api.json"},
	}
	store.readErrs[paths.IntentState("demo", "ghost")] = os.ErrNotExist
	runtime, err := LoadPartitionRuntime(ctx, store, "demo")
	if err != nil {
		t.Fatalf("LoadPartitionRuntime() error = %v", err)
	}
	if len(runtime.Intents) != 1 || runtime.Intents["api"] == nil {
		t.Fatalf("intents = %+v, want only api", runtime.Intents)
	}
}

func TestScanPartitionRuntimeIntentReadError(t *testing.T) {
	ctx := context.Background()
	store := newFaultStore()
	store.listDirs[paths.StateIntentsDir("demo")] = []guardianapi.DirEntry{{Name: "bad.json"}}
	store.readErrs[paths.IntentState("demo", "bad")] = errors.New("read failed")
	if _, err := LoadPartitionRuntime(ctx, store, "demo"); err == nil {
		t.Fatal("LoadPartitionRuntime() error = nil, want read error")
	}
}

func TestBuildTaskFromExistingPreservesRollout(t *testing.T) {
	current := &taskdomain.Task{
		TaskID: "task-1",
		Assets: []taskdomain.AbstractAsset{{
			Type:       "Compute",
			Name:       "checkout",
			Properties: map[string]any{"image": "example:v2"},
			Rollout:    map[string]any{"strategy": "canary"},
		}},
	}
	next := BuildTaskFromExisting(current, taskdomain.OpApply)
	if next == nil || len(next.Assets) != 1 {
		t.Fatalf("next = %+v", next)
	}
	if next.Assets[0].Rollout == nil || next.Assets[0].Rollout["strategy"] != "canary" {
		t.Fatalf("rollout was not preserved: %+v", next.Assets[0].Rollout)
	}
}
