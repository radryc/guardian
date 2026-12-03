package dispatcher

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	historydomain "github.com/radryc/guardian/internal/domain/history"
	releasedomain "github.com/radryc/guardian/internal/domain/release"
	statedomain "github.com/radryc/guardian/internal/domain/state"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/pkg/guardianapi"
)

type dispatcherFaultStore struct {
	guardianapi.Store
	readErrs             map[string]error
	listErrs             map[string]error
	statErrs             map[string]error
	upsertErrs           map[string]error
	deleteErr            error
	readVersionErrs      map[string]error
	readVersionConflicts int
	upsertConflicts      int
	deleteConflicts      int
}

func newDispatcherFaultStore() *dispatcherFaultStore {
	return &dispatcherFaultStore{
		Store:           memory.New(),
		readErrs:        map[string]error{},
		listErrs:        map[string]error{},
		statErrs:        map[string]error{},
		upsertErrs:      map[string]error{},
		readVersionErrs: map[string]error{},
	}
}

func (s *dispatcherFaultStore) ReadFile(ctx context.Context, logicalPath string) ([]byte, error) {
	if err, ok := s.readErrs[logicalPath]; ok {
		return nil, err
	}
	return s.Store.ReadFile(ctx, logicalPath)
}

func (s *dispatcherFaultStore) ListDir(ctx context.Context, logicalDir string) ([]guardianapi.DirEntry, error) {
	if err, ok := s.listErrs[logicalDir]; ok {
		return nil, err
	}
	return s.Store.ListDir(ctx, logicalDir)
}

func (s *dispatcherFaultStore) Stat(ctx context.Context, logicalPath string) (guardianapi.FileInfo, error) {
	if err, ok := s.statErrs[logicalPath]; ok {
		return guardianapi.FileInfo{}, err
	}
	return s.Store.Stat(ctx, logicalPath)
}

func (s *dispatcherFaultStore) UpsertFiles(ctx context.Context, batch guardianapi.MutationBatch) (guardianapi.BatchRevision, error) {
	if s.upsertConflicts > 0 {
		s.upsertConflicts--
		return guardianapi.BatchRevision{}, guardianapi.ErrConflict
	}
	for _, write := range batch.Writes {
		if err, ok := s.upsertErrs[write.LogicalPath]; ok {
			return guardianapi.BatchRevision{}, err
		}
	}
	return s.Store.UpsertFiles(ctx, batch)
}

func (s *dispatcherFaultStore) DeletePaths(ctx context.Context, batch guardianapi.DeleteBatch) (guardianapi.BatchRevision, error) {
	if s.deleteErr != nil {
		return guardianapi.BatchRevision{}, s.deleteErr
	}
	if s.deleteConflicts > 0 {
		s.deleteConflicts--
		return guardianapi.BatchRevision{}, guardianapi.ErrConflict
	}
	return s.Store.DeletePaths(ctx, batch)
}

func (s *dispatcherFaultStore) ReadFileVersioned(ctx context.Context, logicalPath string) ([]byte, guardianapi.FileVersion, bool, error) {
	if s.readVersionConflicts > 0 {
		s.readVersionConflicts--
		return nil, guardianapi.FileVersion{}, false, guardianapi.ErrConflict
	}
	if err, ok := s.readVersionErrs[logicalPath]; ok {
		return nil, guardianapi.FileVersion{}, false, err
	}
	reader := s.Store.(guardianapi.VersionedReader)
	return reader.ReadFileVersioned(ctx, logicalPath)
}

// emptyVersionStore reports content for intent state reads but withholds the
// authoritative version so the CAS missing-version paths can be exercised.
type emptyVersionStore struct {
	guardianapi.Store
}

func (s *emptyVersionStore) ReadFileVersioned(ctx context.Context, logicalPath string) ([]byte, guardianapi.FileVersion, bool, error) {
	content, err := s.Store.ReadFile(ctx, logicalPath)
	if err != nil {
		return nil, guardianapi.FileVersion{}, false, err
	}
	return content, guardianapi.FileVersion{}, true, nil
}

func (s *emptyVersionStore) Stat(ctx context.Context, logicalPath string) (guardianapi.FileInfo, error) {
	if _, err := s.Store.ReadFile(ctx, logicalPath); err != nil {
		return guardianapi.FileInfo{}, err
	}
	return guardianapi.FileInfo{Path: logicalPath}, nil
}

type deleteAlwaysFailStore struct {
	guardianapi.Store
	err    error
	always bool
}

func (s *deleteAlwaysFailStore) DeletePaths(context.Context, guardianapi.DeleteBatch) (guardianapi.BatchRevision, error) {
	return guardianapi.BatchRevision{}, s.err
}

type capturePublisher struct {
	paths []string
}

func (p *capturePublisher) Publish(logicalPath string, _ []byte, _ string) {
	p.paths = append(p.paths, logicalPath)
}

func TestDispatcherCaches(t *testing.T) {
	runtime := statedomain.NewPartitionRuntime("demo")
	runtime.PartitionState = &statedomain.PartitionState{Partition: "demo", Status: "Healthy"}

	cache := newRuntimeCache()
	cache.put(nil)
	if cache.len() != 0 {
		t.Fatalf("len = %d, want 0", cache.len())
	}
	cache.put(runtime)
	if got, ok := cache.get("demo"); !ok || got != runtime {
		t.Fatalf("get = %v, %v", got, ok)
	}
	if clone := cache.clone("demo"); clone == nil || clone.Partition != "demo" {
		t.Fatalf("clone = %+v", clone)
	}
	if clone := cache.clone("missing"); clone != nil {
		t.Fatalf("clone(missing) = %+v", clone)
	}
	if _, ok := cache.with("missing", func(*statedomain.PartitionRuntime) {}); ok {
		t.Fatal("with(missing) reported ok")
	}
	if _, ok := cache.with("demo", func(rt *statedomain.PartitionRuntime) { rt.UpdatedAt = time.Now().UTC() }); !ok {
		t.Fatal("with(demo) reported missing")
	}
	if got := cache.status("demo"); got != "Healthy" {
		t.Fatalf("status = %q", got)
	}
	if got := cache.status("missing"); got != "" {
		t.Fatalf("status(missing) = %q", got)
	}
	cache.put(&statedomain.PartitionRuntime{Partition: "empty"})
	if got := cache.status("empty"); got != "" {
		t.Fatalf("status(empty) = %q", got)
	}
	cache.remove("demo")
	if _, ok := cache.get("demo"); ok {
		t.Fatal("remove did not delete the entry")
	}
	if stale := cache.stale(map[string]struct{}{"empty": {}}); len(stale) != 0 {
		t.Fatalf("stale = %v, want none", stale)
	}
	if stale := cache.stale(nil); len(stale) != 1 || stale[0] != "empty" {
		t.Fatalf("stale(all) = %v", stale)
	}
	previous := cache.swap(statedomain.NewPartitionRuntime("swap"))
	if previous != nil {
		t.Fatalf("swap previous = %+v, want nil", previous)
	}
	if taken := cache.take("swap"); taken == nil || taken.Partition != "swap" {
		t.Fatalf("take = %+v", taken)
	}

	releases := newReleaseLogCache()
	releases.put(nil)
	if _, ok := releases.get("demo"); ok {
		t.Fatal("release log cache unexpectedly has demo")
	}
	releases.put(releasedomain.NewPartitionReleaseLog("demo"))
	if log, ok := releases.get("demo"); !ok || log.Partition != "demo" {
		t.Fatalf("release log = %+v, %v", log, ok)
	}
	if stale := releases.stale(map[string]struct{}{"demo": {}}); len(stale) != 0 {
		t.Fatalf("release stale = %v", stale)
	}
	if stale := releases.stale(nil); len(stale) != 1 {
		t.Fatalf("release stale(all) = %v", stale)
	}
	releases.remove("demo")
	if _, ok := releases.get("demo"); ok {
		t.Fatal("release remove did not delete the entry")
	}

	tracker := newWriteTracker()
	tracker.set("/a", 1)
	if got, ok := tracker.get("/a"); !ok || got != 1 {
		t.Fatalf("tracker get = %d, %v", got, ok)
	}
	tracker.delete("/a")
	if _, ok := tracker.get("/a"); ok {
		t.Fatal("tracker delete did not remove the hash")
	}
}

func TestDispatcherPublishesComplianceEvents(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	dispatch := NewDispatcher(store, "test")
	publisher := &capturePublisher{}
	dispatch.SetCompliancePublisher(publisher)

	if err := dispatch.WriteEvent(ctx, &historydomain.EventRecord{Partition: "demo", Type: "test"}); err != nil {
		t.Fatalf("WriteEvent() error = %v", err)
	}
	if len(publisher.paths) != 1 {
		t.Fatalf("published paths = %v", publisher.paths)
	}
}

func TestWriteEventIgnoresNilAndEmptyPartition(t *testing.T) {
	dispatch := NewDispatcher(memory.New(), "test")
	if err := dispatch.WriteEvent(context.Background(), nil); err != nil {
		t.Fatalf("WriteEvent(nil) error = %v", err)
	}
	if err := dispatch.WriteEvent(context.Background(), &historydomain.EventRecord{}); err != nil {
		t.Fatalf("WriteEvent(empty) error = %v", err)
	}
}

func TestWriteEventUpsertError(t *testing.T) {
	store := newDispatcherFaultStore()
	dispatch := NewDispatcher(store, "test")
	dispatch.store = &upsertErrorStore{Store: store, err: errors.New("write failed")}
	if err := dispatch.WriteEvent(context.Background(), &historydomain.EventRecord{Partition: "demo"}); err == nil {
		t.Fatal("WriteEvent() error = nil")
	}
}

type upsertErrorStore struct {
	guardianapi.Store
	err error
}

func (s *upsertErrorStore) UpsertFiles(context.Context, guardianapi.MutationBatch) (guardianapi.BatchRevision, error) {
	return guardianapi.BatchRevision{}, s.err
}

func TestPrunePartitionEventsEvictsOldEvents(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	dispatch := NewDispatcher(store, "test")
	dispatch.eventHistory = nil
	dispatch.prunePartitionEvents(ctx, "", "", "")
	dispatch.prunePartitionEvents(ctx, "demo", "", "")

	for i := 0; i < maxEventsPerPartition+5; i++ {
		if err := dispatch.WriteEvent(ctx, &historydomain.EventRecord{Partition: "demo", Type: "test"}); err != nil {
			t.Fatalf("WriteEvent(%d) error = %v", i, err)
		}
	}
	entries, err := store.ListDir(ctx, paths.StateEventsDir("demo"))
	if err != nil {
		t.Fatalf("ListDir(events) error = %v", err)
	}
	if len(entries) > maxEventsPerPartition {
		t.Fatalf("event count = %d, want <= %d", len(entries), maxEventsPerPartition)
	}
}

func TestSleepBackoffCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleepBackoff(ctx, time.Millisecond); !errors.Is(err, context.Canceled) {
		t.Fatalf("sleepBackoff() error = %v", err)
	}
}

func TestLockHelpersForEmptyKeys(t *testing.T) {
	dispatch := NewDispatcher(memory.New(), "test")
	dispatch.lockPartitionWrites("")()
	dispatch.lockTaskArchive("")()
}

func TestWriteFileSkipsAndReportsErrors(t *testing.T) {
	ctx := context.Background()
	store := newDispatcherFaultStore()
	dispatch := NewDispatcher(store, "test")
	written, err := dispatch.writeFile(ctx, "/a", []byte("x"), "reason", "op")
	if err != nil || !written {
		t.Fatalf("writeFile() = %v, %v", written, err)
	}
	written, err = dispatch.writeFile(ctx, "/a", []byte("x"), "reason", "op")
	if err != nil || written {
		t.Fatalf("writeFile(unchanged) = %v, %v", written, err)
	}
	store.upsertErrs["/b"] = errors.New("write failed")
	if _, err := dispatch.writeFile(ctx, "/b", []byte("x"), "reason", "op"); err == nil {
		t.Fatal("writeFile() error = nil")
	}
}

func TestWriteIntentStateWriteError(t *testing.T) {
	store := newDispatcherFaultStore()
	dispatch := NewDispatcher(store, "test")
	store.upsertErrs[paths.IntentState("demo", "api")] = errors.New("write failed")
	if err := dispatch.WriteIntentState(context.Background(), newIntentState("demo", "api")); err == nil {
		t.Fatal("WriteIntentState() error = nil")
	}
}

func TestWritePartitionStateErrors(t *testing.T) {
	ctx := context.Background()
	store := newDispatcherFaultStore()
	dispatch := NewDispatcher(store, "test")
	state := &statedomain.PartitionState{Partition: "demo", Status: "Healthy"}

	store.upsertErrs[paths.PartitionState("demo")] = errors.New("write failed")
	if err := dispatch.WritePartitionState(ctx, state); err == nil {
		t.Fatal("WritePartitionState(write error) error = nil")
	}

	store = newDispatcherFaultStore()
	dispatch = NewDispatcher(store, "test")
	store.readErrs[paths.PartitionState("demo")] = errors.New("read failed")
	if err := dispatch.WritePartitionState(ctx, state); err == nil {
		t.Fatal("WritePartitionState(runtime error) error = nil")
	}
}

func TestPartitionRuntimeCachedAndErrors(t *testing.T) {
	ctx := context.Background()
	store := newDispatcherFaultStore()
	dispatch := NewDispatcher(store, "test")

	runtime := statedomain.NewPartitionRuntime("demo")
	dispatch.storePartitionRuntime(runtime)
	got, err := dispatch.partitionRuntime(ctx, "demo")
	if err != nil || got == nil || got.Partition != "demo" {
		t.Fatalf("partitionRuntime(cached) = %+v, %v", got, err)
	}

	store.readErrs[paths.PartitionState("missing")] = errors.New("read failed")
	if _, err := dispatch.partitionRuntime(ctx, "missing"); err == nil {
		t.Fatal("partitionRuntime(store error) error = nil")
	}

	dispatch.storePartitionRuntime(nil)
	dispatch.evictPartitionRuntime("never-cached")
	dispatch.ForgetPartition("demo")
	if _, ok := dispatch.runtimeCache.get("demo"); ok {
		t.Fatal("ForgetPartition did not evict")
	}
}

func TestEmitPartitionStatusEvent(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	dispatch := NewDispatcher(store, "test")

	dispatch.emitPartitionStatusEvent(ctx, nil, "")
	dispatch.emitPartitionStatusEvent(ctx, statedomain.NewPartitionRuntime("demo"), "")
	dispatch.emitPartitionStatusEvent(ctx, &statedomain.PartitionRuntime{
		Partition:      "demo",
		PartitionState: &statedomain.PartitionState{Partition: "demo"},
	}, "")

	runtime := statedomain.NewPartitionRuntime("demo")
	runtime.PartitionState = &statedomain.PartitionState{
		Partition: "demo",
		Status:    "Degraded",
		Summary:   "one failing intent",
		Metrics:   statedomain.PartitionStatusMetrics{TotalIntents: 3, HealthyIntents: 2, FailingIntents: 1},
	}
	dispatch.emitPartitionStatusEvent(ctx, runtime, "")
	dispatch.emitPartitionStatusEvent(ctx, runtime, "Degraded")
	events, err := eventRecords(ctx, store, "demo")
	if err != nil {
		t.Fatalf("eventRecords() error = %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
}

func TestPartitionNames(t *testing.T) {
	ctx := context.Background()
	store := newDispatcherFaultStore()
	dispatch := NewDispatcher(store, "test")

	if names, err := dispatch.partitionNames(ctx); err != nil || len(names) != 0 {
		t.Fatalf("partitionNames(empty) = %v, %v", names, err)
	}

	seedPartitionConfig(t, ctx, store, "alpha")
	seedRaw(t, ctx, store, "/partitions/notes.txt", []byte("x"))
	names, err := dispatch.partitionNames(ctx)
	if err != nil {
		t.Fatalf("partitionNames() error = %v", err)
	}
	if len(names) != 1 || names[0] != "alpha" {
		t.Fatalf("partitionNames = %v", names)
	}

	store.listErrs[paths.PartitionsRoot()] = errors.New("list failed")
	if _, err := dispatch.partitionNames(ctx); err == nil {
		t.Fatal("partitionNames(list error) error = nil")
	}

	store = newDispatcherFaultStore()
	dispatch = NewDispatcher(store, "test")
	seedPartitionConfig(t, ctx, store, "beta")
	store.statErrs[paths.PartitionConfig("beta")] = errors.New("stat failed")
	if _, err := dispatch.partitionNames(ctx); err == nil {
		t.Fatal("partitionNames(stat error) error = nil")
	}

	store = newDispatcherFaultStore()
	dispatch = NewDispatcher(store, "test")
	store.listErrs[paths.PartitionsRoot()] = os.ErrNotExist
	if names, err := dispatch.partitionNames(ctx); err != nil || names != nil {
		t.Fatalf("partitionNames(missing) = %v, %v", names, err)
	}
}

func TestSeedRuntimeMetricsErrorsAndEviction(t *testing.T) {
	ctx := context.Background()

	fault := newDispatcherFaultStore()
	fault.listErrs[paths.PartitionsRoot()] = errors.New("list failed")
	dispatch := NewDispatcher(fault, "test")
	if err := dispatch.SeedRuntimeMetrics(ctx); err == nil {
		t.Fatal("SeedRuntimeMetrics(list error) error = nil")
	}

	fault = newDispatcherFaultStore()
	seedPartitionConfig(t, ctx, fault, "demo")
	fault.readErrs[paths.PartitionState("demo")] = errors.New("read failed")
	dispatch = NewDispatcher(fault, "test")
	if err := dispatch.SeedRuntimeMetrics(ctx); err == nil {
		t.Fatal("SeedRuntimeMetrics(runtime error) error = nil")
	}

	store := memory.New()
	dispatch = NewDispatcher(store, "test")
	seedPartitionConfig(t, ctx, store, "demo")
	seedJSON(t, ctx, store, paths.IntentState("demo", "api"), statedomain.IntentState{
		Partition: "demo", Intent: "api", Status: statedomain.StatusHealthy,
	})
	dispatch.storePartitionRuntime(statedomain.NewPartitionRuntime("stale"))
	if err := dispatch.SeedRuntimeMetrics(ctx); err != nil {
		t.Fatalf("SeedRuntimeMetrics() error = %v", err)
	}
	if _, ok := dispatch.runtimeCache.get("demo"); !ok {
		t.Fatal("SeedRuntimeMetrics did not cache demo")
	}
	if _, ok := dispatch.runtimeCache.get("stale"); ok {
		t.Fatal("SeedRuntimeMetrics did not evict stale runtime")
	}
}

func TestQueueTaskStoreAndPruneErrors(t *testing.T) {
	ctx := context.Background()
	fault := newDispatcherFaultStore()
	dispatch := NewDispatcher(fault, "test")
	task := archiveTask("task-1")
	fault.upsertErrs[paths.QueueTask(task.TargetPusher, task.TaskID)] = errors.New("write failed")
	if err := dispatch.QueueTask(ctx, task); err == nil {
		t.Fatal("QueueTask(write error) error = nil")
	}

	// Retention pruning errors are logged but do not fail the queue write.
	store := newDispatcherFaultStore()
	dispatch = NewDispatcher(store, "test")
	dispatch.SetTaskArchiveRetention(1, 0)
	if err := dispatch.QueueTask(ctx, archiveTask("task-a")); err != nil {
		t.Fatalf("QueueTask(a) error = %v", err)
	}
	store.deleteErr = errors.New("delete failed")
	if err := dispatch.QueueTask(ctx, archiveTask("task-b")); err != nil {
		t.Fatalf("QueueTask(b) error = %v", err)
	}
}

func TestBuildTaskArchiveErrors(t *testing.T) {
	ctx := context.Background()

	corrupt := newDispatcherFaultStore()
	seedRaw(t, ctx, corrupt, paths.TaskArchiveChain("demo"), []byte("{"))
	dispatch := NewDispatcher(corrupt, "test")
	if _, _, err := dispatch.buildTaskArchive(ctx, "demo", "task-1", []byte("x"), 0, 0); err == nil {
		t.Fatal("buildTaskArchive(corrupt chain) error = nil")
	}

	listFault := newDispatcherFaultStore()
	listFault.listErrs[paths.TaskSpecDir("demo")] = errors.New("list failed")
	dispatch = NewDispatcher(listFault, "test")
	if _, _, err := dispatch.buildTaskArchive(ctx, "demo", "task-1", []byte("x"), 1, 0); err == nil {
		t.Fatal("buildTaskArchive(list error) error = nil")
	}

	statFault := newDispatcherFaultStore()
	seedRaw(t, ctx, statFault, paths.TaskSpec("demo", "older"), []byte("x"))
	statFault.statErrs[paths.TaskSpec("demo", "older")] = errors.New("stat failed")
	dispatch = NewDispatcher(statFault, "test")
	writes, _, err := dispatch.buildTaskArchive(ctx, "demo", "task-1", []byte("x"), 1, 0)
	if err != nil {
		t.Fatalf("buildTaskArchive(stat error) error = %v", err)
	}
	if len(writes) != 2 {
		t.Fatalf("writes = %d, want 2", len(writes))
	}

	readFault := newDispatcherFaultStore()
	readFault.readErrs[paths.TaskArchiveChain("demo")] = errors.New("read failed")
	dispatch = NewDispatcher(readFault, "test")
	if _, err := dispatch.loadTaskArchiveChain(ctx, "demo"); err == nil {
		t.Fatal("loadTaskArchiveChain(read error) error = nil")
	}
}

func TestTaskArchiveHashRejectsInvalidAllowValue(t *testing.T) {
	t.Setenv("GUARDIAN_ARCHIVE_HMAC_KEY", "")
	t.Setenv("GUARDIAN_ALLOW_UNKEYED_ARCHIVE", "not-a-bool")
	if _, err := taskArchiveHash("", []byte("x")); err == nil {
		t.Fatal("taskArchiveHash(invalid env) error = nil")
	}
}

func TestUpdateIntentStateErrors(t *testing.T) {
	ctx := context.Background()

	readFault := newDispatcherFaultStore()
	readFault.readVersionErrs[paths.IntentState("demo", "api")] = errors.New("read failed")
	dispatch := NewDispatcher(readFault, "test")
	if _, err := dispatch.UpdateIntentState(ctx, "demo", "api", nil); err == nil {
		t.Fatal("UpdateIntentState(read error) error = nil")
	}

	decodeStore := memory.New()
	seedRaw(t, ctx, decodeStore, paths.IntentState("demo", "api"), []byte("{"))
	dispatch = NewDispatcher(decodeStore, "test")
	if _, err := dispatch.UpdateIntentState(ctx, "demo", "api", nil); err == nil {
		t.Fatal("UpdateIntentState(decode error) error = nil")
	}

	mutateStore := memory.New()
	dispatch = NewDispatcher(mutateStore, "test")
	if _, err := dispatch.UpdateIntentState(ctx, "demo", "api", func(*statedomain.IntentState) error {
		return errors.New("mutate failed")
	}); err == nil {
		t.Fatal("UpdateIntentState(mutate error) error = nil")
	}

	// Equal content short-circuits the store write.
	skipStore := memory.New()
	dispatch = NewDispatcher(skipStore, "test")
	if _, err := dispatch.UpdateIntentState(ctx, "demo", "api", func(s *statedomain.IntentState) error {
		s.Status = statedomain.StatusHealthy
		return nil
	}); err != nil {
		t.Fatalf("UpdateIntentState(seed) error = %v", err)
	}
	if _, err := dispatch.UpdateIntentState(ctx, "demo", "api", nil); err != nil {
		t.Fatalf("UpdateIntentState(unchanged) error = %v", err)
	}

	writeFault := newDispatcherFaultStore()
	writeFault.upsertErrs[paths.IntentState("demo", "api")] = errors.New("write failed")
	dispatch = NewDispatcher(writeFault, "test")
	if _, err := dispatch.UpdateIntentState(ctx, "demo", "api", nil); err == nil {
		t.Fatal("UpdateIntentState(write error) error = nil")
	}

	applyFault := newDispatcherFaultStore()
	applyFault.readErrs[paths.PartitionState("demo")] = errors.New("read failed")
	dispatch = NewDispatcher(applyFault, "test")
	if _, err := dispatch.UpdateIntentState(ctx, "demo", "api", nil); err == nil {
		t.Fatal("UpdateIntentState(apply error) error = nil")
	}

	exhausted := newDispatcherFaultStore()
	exhausted.upsertConflicts = 10
	dispatch = NewDispatcher(exhausted, "test")
	if _, err := dispatch.UpdateIntentState(ctx, "demo", "api", nil); !errors.Is(err, guardianapi.ErrConflict) {
		t.Fatalf("UpdateIntentState(exhausted) error = %v, want ErrConflict", err)
	}
}

func TestUpdateIntentStateMissingVersionMode(t *testing.T) {
	ctx := context.Background()
	base := memory.New()
	seedRaw(t, ctx, base, paths.IntentState("demo", "api"), []byte(`{"status":"Healthy"}`))
	store := &emptyVersionStore{Store: base}
	dispatch := NewDispatcher(store, "test")

	t.Setenv("GUARDIAN_INTENT_STATE_CAS_MISSING_VERSION", "error")
	if _, err := dispatch.UpdateIntentState(ctx, "demo", "api", nil); !errors.Is(err, guardianapi.ErrConflict) {
		t.Fatalf("UpdateIntentState(missing version) error = %v, want ErrConflict", err)
	}
}

func TestDeleteIntentStateErrors(t *testing.T) {
	ctx := context.Background()

	// Deleting a missing intent state is a no-op success.
	empty := memory.New()
	dispatch := NewDispatcher(empty, "test")
	if err := dispatch.DeleteIntentState(ctx, "demo", "api", "", "test"); err != nil {
		t.Fatalf("DeleteIntentState(missing) error = %v", err)
	}

	statFault := newDispatcherFaultStore()
	if _, err := NewDispatcher(statFault, "test").UpdateIntentState(ctx, "demo", "api", nil); err != nil {
		t.Fatalf("seed: %v", err)
	}
	statFault.statErrs[paths.IntentState("demo", "api")] = errors.New("stat failed")
	if err := NewDispatcher(statFault, "test").DeleteIntentState(ctx, "demo", "api", "", "test"); err == nil {
		t.Fatal("DeleteIntentState(stat error) error = nil")
	}

	base := memory.New()
	if _, err := NewDispatcher(base, "test").UpdateIntentState(ctx, "demo", "api", nil); err != nil {
		t.Fatalf("seed: %v", err)
	}
	missingVersion := &emptyVersionStore{Store: base}
	t.Setenv("GUARDIAN_INTENT_STATE_CAS_MISSING_VERSION", "error")
	if err := NewDispatcher(missingVersion, "test").DeleteIntentState(ctx, "demo", "api", "", "test"); !errors.Is(err, guardianapi.ErrConflict) {
		t.Fatalf("DeleteIntentState(missing version) error = %v", err)
	}

	genericDelete := &deleteAlwaysFailStore{Store: base, err: errors.New("delete failed")}
	if err := NewDispatcher(genericDelete, "test").DeleteIntentState(ctx, "demo", "api", "", "test"); err == nil {
		t.Fatal("DeleteIntentState(delete error) error = nil")
	}

	conflictDelete := &deleteAlwaysFailStore{Store: base, err: guardianapi.ErrConflict}
	if err := NewDispatcher(conflictDelete, "test").DeleteIntentState(ctx, "demo", "api", "", "test"); !errors.Is(err, guardianapi.ErrConflict) {
		t.Fatalf("DeleteIntentState(exhausted) error = %v", err)
	}

	applyFault := newDispatcherFaultStore()
	if _, err := NewDispatcher(applyFault, "test").UpdateIntentState(ctx, "demo", "api", nil); err != nil {
		t.Fatalf("seed: %v", err)
	}
	applyFault.readErrs[paths.PartitionState("demo")] = errors.New("read failed")
	if err := NewDispatcher(applyFault, "test").DeleteIntentState(ctx, "demo", "api", "", "test"); err == nil {
		t.Fatal("DeleteIntentState(apply error) error = nil")
	}
}

func TestSeedPartitionReleaseLogsErrors(t *testing.T) {
	ctx := context.Background()

	listFault := newDispatcherFaultStore()
	listFault.listErrs[paths.PartitionsRoot()] = errors.New("list failed")
	if err := NewDispatcher(listFault, "test").SeedPartitionReleaseLogs(ctx); err == nil {
		t.Fatal("SeedPartitionReleaseLogs(list error) error = nil")
	}

	readFault := newDispatcherFaultStore()
	seedPartitionConfig(t, ctx, readFault, "demo")
	readFault.readErrs[paths.PartitionReleaseLog("demo")] = errors.New("read failed")
	if err := NewDispatcher(readFault, "test").SeedPartitionReleaseLogs(ctx); err == nil {
		t.Fatal("SeedPartitionReleaseLogs(read error) error = nil")
	}

	store := memory.New()
	dispatch := NewDispatcher(store, "test")
	seedPartitionConfig(t, ctx, store, "demo")
	seedRaw(t, ctx, store, paths.PartitionReleaseLog("demo"), []byte(`{"partition":"demo"}`))
	dispatch.storePartitionReleaseLog(releasedomain.NewPartitionReleaseLog("stale"))
	if err := dispatch.SeedPartitionReleaseLogs(ctx); err != nil {
		t.Fatalf("SeedPartitionReleaseLogs() error = %v", err)
	}
	if _, ok := dispatch.releases.get("demo"); !ok {
		t.Fatal("release log cache was not hydrated")
	}
	if _, ok := dispatch.releases.get("stale"); ok {
		t.Fatal("stale release log was not evicted")
	}
}

func TestLoadPartitionReleaseLogErrors(t *testing.T) {
	ctx := context.Background()
	store := newDispatcherFaultStore()
	dispatch := NewDispatcher(store, "test")

	if _, err := dispatch.loadPartitionReleaseLog(ctx, ""); err == nil {
		t.Fatal("loadPartitionReleaseLog(empty) error = nil")
	}
	store.readErrs[paths.PartitionReleaseLog("demo")] = errors.New("read failed")
	if _, err := dispatch.loadPartitionReleaseLog(ctx, "demo"); err == nil {
		t.Fatal("loadPartitionReleaseLog(read error) error = nil")
	}

	// Missing log files hydrate an empty log.
	if log, err := dispatch.loadPartitionReleaseLog(ctx, "missing"); err != nil || log == nil || log.Partition != "missing" {
		t.Fatalf("loadPartitionReleaseLog(missing) = %+v, %v", log, err)
	}

	// Defaults are filled when the persisted log omits them.
	seedRaw(t, ctx, store, paths.PartitionReleaseLog("sparse"), []byte(`{"updatedAt":"2026-01-01T00:00:00Z"}`))
	log, err := dispatch.loadPartitionReleaseLog(ctx, "sparse")
	if err != nil {
		t.Fatalf("loadPartitionReleaseLog(sparse) error = %v", err)
	}
	if log.Partition != "sparse" || log.Releases == nil {
		t.Fatalf("sparse log = %+v", log)
	}
}

func TestWriteReleaseStoreErrors(t *testing.T) {
	ctx := context.Background()
	fault := newDispatcherFaultStore()
	dispatch := NewDispatcher(fault, "test")
	rec := &releasedomain.ReleaseRecord{
		Partition:          "demo",
		Intent:             "api",
		DeploymentRevision: "rev-1",
		CreatedAt:          time.Now().UTC(),
	}
	fault.readErrs[paths.PartitionReleaseLog("demo")] = errors.New("read failed")
	if err := dispatch.WriteRelease(ctx, rec); err == nil {
		t.Fatal("WriteRelease(load error) error = nil")
	}

	fault = newDispatcherFaultStore()
	dispatch = NewDispatcher(fault, "test")
	fault.upsertErrs[paths.PartitionReleaseLog("demo")] = errors.New("write failed")
	if err := dispatch.WriteRelease(ctx, rec); err == nil {
		t.Fatal("WriteRelease(write error) error = nil")
	}
}

func TestSyncGeneratedPayloadLifecycle(t *testing.T) {
	ctx := context.Background()
	store := newDispatcherFaultStore()
	dispatch := NewDispatcher(store, "test")
	dir := "/partitions/demo/payloads/generated"
	files := map[string][]byte{"a.json": []byte(`{"a":1}`), "nested/b.txt": []byte("b")}

	if err := dispatch.SyncGeneratedPayload(ctx, dir, files, "sync"); err != nil {
		t.Fatalf("SyncGeneratedPayload() error = %v", err)
	}
	// Second sync with identical content skips every write.
	if err := dispatch.SyncGeneratedPayload(ctx, dir, files, "sync"); err != nil {
		t.Fatalf("SyncGeneratedPayload(unchanged) error = %v", err)
	}
	// Removing a file prunes it from the store.
	if err := dispatch.SyncGeneratedPayload(ctx, dir, map[string][]byte{"a.json": []byte(`{"a":1}`)}, "sync"); err != nil {
		t.Fatalf("SyncGeneratedPayload(prune) error = %v", err)
	}
	if _, err := store.ReadFile(ctx, pathJoin(dir, "nested/b.txt")); err == nil {
		t.Fatal("pruned file still exists")
	}

	// A file already identical in the store but unknown to the tracker is not
	// rewritten.
	fresh := newDispatcherFaultStore()
	freshDispatch := NewDispatcher(fresh, "test")
	seedRaw(t, ctx, fresh, pathJoin(dir, "a.json"), []byte(`{"a":1}`))
	if err := freshDispatch.SyncGeneratedPayload(ctx, dir, map[string][]byte{"a.json": []byte(`{"a":1}`)}, "sync"); err != nil {
		t.Fatalf("SyncGeneratedPayload(identical) error = %v", err)
	}

	// Nil generated-payload map is initialized lazily.
	freshDispatch.generatedPayloads = nil
	if err := freshDispatch.SyncGeneratedPayload(ctx, dir, files, "sync"); err != nil {
		t.Fatalf("SyncGeneratedPayload(nil map) error = %v", err)
	}
}

func pathJoin(dir, rel string) string {
	return strings.TrimSuffix(dir, "/") + "/" + rel
}

func TestSyncGeneratedPayloadErrors(t *testing.T) {
	ctx := context.Background()

	listFault := newDispatcherFaultStore()
	listFault.listErrs["/dir"] = errors.New("list failed")
	if err := NewDispatcher(listFault, "test").SyncGeneratedPayload(ctx, "/dir", map[string][]byte{"a": []byte("x")}, "sync"); err == nil {
		t.Fatal("SyncGeneratedPayload(list error) error = nil")
	}

	readFault := newDispatcherFaultStore()
	readFault.readErrs["/dir/a"] = errors.New("read failed")
	if err := NewDispatcher(readFault, "test").SyncGeneratedPayload(ctx, "/dir", map[string][]byte{"a": []byte("x")}, "sync"); err == nil {
		t.Fatal("SyncGeneratedPayload(read error) error = nil")
	}

	writeFault := newDispatcherFaultStore()
	writeFault.upsertErrs["/dir/a"] = errors.New("write failed")
	if err := NewDispatcher(writeFault, "test").SyncGeneratedPayload(ctx, "/dir", map[string][]byte{"a": []byte("x")}, "sync"); err == nil {
		t.Fatal("SyncGeneratedPayload(write error) error = nil")
	}

	deleteFault := newDispatcherFaultStore()
	seedRaw(t, ctx, deleteFault, "/dir/old", []byte("x"))
	deleteFault.deleteErr = errors.New("delete failed")
	if err := NewDispatcher(deleteFault, "test").SyncGeneratedPayload(ctx, "/dir", map[string][]byte{}, "sync"); err == nil {
		t.Fatal("SyncGeneratedPayload(delete error) error = nil")
	}
}

func TestListStoreFilesRecursiveAndError(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	seedRaw(t, ctx, store, "/root/a.txt", []byte("a"))
	seedRaw(t, ctx, store, "/root/nested/b.txt", []byte("b"))
	files, err := listStoreFiles(ctx, store, "/root")
	if err != nil {
		t.Fatalf("listStoreFiles() error = %v", err)
	}
	if len(files) != 2 || files[0] != "/root/a.txt" || files[1] != "/root/nested/b.txt" {
		t.Fatalf("files = %v", files)
	}

	fault := newDispatcherFaultStore()
	fault.listErrs["/root"] = errors.New("list failed")
	if _, err := listStoreFiles(ctx, fault, "/root"); err == nil {
		t.Fatal("listStoreFiles(error) error = nil")
	}
}

func TestRuntimeMetricSnapshots(t *testing.T) {
	applyRuntimeMetricDelta(nil, nil)
	if got := runtimeMetricSnapshotFor(nil); got.partitionStatus != "" || len(got.intentStatusCount) != 0 {
		t.Fatalf("snapshot(nil) = %+v", got)
	}
	runtime := statedomain.NewPartitionRuntime("demo")
	runtime.PartitionState = &statedomain.PartitionState{
		Partition: "demo",
		Status:    "Healthy",
	}
	runtime.Intents["api"] = &statedomain.IntentState{Partition: "demo", Intent: "api", Status: statedomain.StatusHealthy}
	snapshot := runtimeMetricSnapshotFor(runtime)
	if snapshot.partitionStatus != "Healthy" || snapshot.intentStatusCount["Healthy"] != 1 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	applyRuntimeMetricDelta(runtime, runtime)
	if stale := NewDispatcher(memory.New(), "test").staleRuntimePartitions(map[string]struct{}{}); len(stale) != 0 {
		t.Fatalf("stale = %v", stale)
	}
}

type notExistVersionStore struct {
	guardianapi.Store
}

func (s *notExistVersionStore) ReadFileVersioned(context.Context, string) ([]byte, guardianapi.FileVersion, bool, error) {
	return nil, guardianapi.FileVersion{}, false, os.ErrNotExist
}

func TestIntentStateCASMissingVersionFallback(t *testing.T) {
	ctx := context.Background()
	base := memory.New()
	seedRaw(t, ctx, base, paths.IntentState("demo", "api"), []byte(`{"status":"Healthy"}`))
	dispatch := NewDispatcher(&emptyVersionStore{Store: base}, "test")
	t.Setenv("GUARDIAN_INTENT_STATE_CAS_MISSING_VERSION", "")
	state, err := dispatch.UpdateIntentState(ctx, "demo", "api", func(s *statedomain.IntentState) error {
		s.Status = statedomain.StatusBlocked
		return nil
	})
	if err != nil {
		t.Fatalf("UpdateIntentState(fallback) error = %v", err)
	}
	if state.Status != statedomain.StatusBlocked {
		t.Fatalf("state = %+v", state)
	}
}

func TestUpdateIntentStateReadNotExistCreatesState(t *testing.T) {
	ctx := context.Background()
	store := &notExistVersionStore{Store: memory.New()}
	dispatch := NewDispatcher(store, "test")
	state, err := dispatch.UpdateIntentState(ctx, "demo", "api", func(s *statedomain.IntentState) error {
		s.Status = statedomain.StatusHealthy
		return nil
	})
	if err != nil {
		t.Fatalf("UpdateIntentState() error = %v", err)
	}
	if state.Status != statedomain.StatusHealthy {
		t.Fatalf("state = %+v", state)
	}
}

func TestUpdateIntentStateConflictHonoursCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	store := newDispatcherFaultStore()
	store.readVersionConflicts = 1
	dispatch := NewDispatcher(store, "test")
	if _, err := dispatch.UpdateIntentState(ctx, "demo", "api", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("UpdateIntentState() error = %v, want context.Canceled", err)
	}
}

func TestDeleteIntentStateConflictHonoursCancelledContext(t *testing.T) {
	ctx := context.Background()
	base := memory.New()
	if _, err := NewDispatcher(base, "test").UpdateIntentState(ctx, "demo", "api", nil); err != nil {
		t.Fatalf("seed: %v", err)
	}
	store := &deleteAlwaysFailStore{Store: base, err: guardianapi.ErrConflict}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := NewDispatcher(store, "test").DeleteIntentState(cancelled, "demo", "api", "", "test"); !errors.Is(err, context.Canceled) {
		t.Fatalf("DeleteIntentState() error = %v, want context.Canceled", err)
	}
}

func TestPartitionRuntimeMissingCreatesEmptyRuntime(t *testing.T) {
	ctx := context.Background()
	dispatch := NewDispatcher(memory.New(), "test")
	runtime, err := dispatch.partitionRuntime(ctx, "demo")
	if err != nil {
		t.Fatalf("partitionRuntime() error = %v", err)
	}
	if runtime == nil || runtime.Partition != "demo" {
		t.Fatalf("runtime = %+v", runtime)
	}
}

func TestSeedPartitionReleaseLogsSkipsMissingLogs(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	dispatch := NewDispatcher(store, "test")
	seedPartitionConfig(t, ctx, store, "demo")
	seedPartitionConfig(t, ctx, store, "no-log")
	seedRaw(t, ctx, store, paths.PartitionReleaseLog("demo"), []byte(`{"partition":"demo"}`))
	if err := dispatch.SeedPartitionReleaseLogs(ctx); err != nil {
		t.Fatalf("SeedPartitionReleaseLogs() error = %v", err)
	}
	if _, ok := dispatch.releases.get("demo"); !ok {
		t.Fatal("demo release log missing")
	}
	if _, ok := dispatch.releases.get("no-log"); ok {
		t.Fatal("missing release log was cached")
	}
}

func TestStorePartitionReleaseLogNil(t *testing.T) {
	dispatch := NewDispatcher(memory.New(), "test")
	dispatch.storePartitionReleaseLog(nil)
}

func TestListStoreFilesNestedError(t *testing.T) {
	ctx := context.Background()
	store := newDispatcherFaultStore()
	seedRaw(t, ctx, store, "/root/nested/a.txt", []byte("a"))
	store.listErrs["/root/nested"] = errors.New("list failed")
	if _, err := listStoreFiles(ctx, store, "/root"); err == nil {
		t.Fatal("listStoreFiles(nested error) error = nil")
	}
}

func TestArchiveDeploymentUpsertError(t *testing.T) {
	ctx := context.Background()
	store := newDispatcherFaultStore()
	dispatch := NewDispatcher(store, "test")
	rec := &historydomain.DeploymentRecord{
		Partition:          "demo",
		Intent:             "api",
		DeploymentRevision: "rev-1",
	}
	store.upsertErrs[paths.ArchiveState("demo", "api", "rev-1")] = errors.New("write failed")
	if err := dispatch.ArchiveDeployment(ctx, rec, []byte("manifest"), nil); err == nil {
		t.Fatal("ArchiveDeployment() error = nil")
	}
}

func TestApplyRuntimeMetricDeltaStatusChange(t *testing.T) {
	previous := statedomain.NewPartitionRuntime("demo")
	previous.PartitionState = &statedomain.PartitionState{Partition: "demo", Status: "Healthy"}
	previous.Intents["api"] = &statedomain.IntentState{Partition: "demo", Intent: "api", Status: statedomain.StatusHealthy}
	current := statedomain.NewPartitionRuntime("demo")
	current.PartitionState = &statedomain.PartitionState{Partition: "demo", Status: "Degraded"}
	current.Intents["api"] = &statedomain.IntentState{Partition: "demo", Intent: "api", Status: statedomain.StatusDiffFailed}
	applyRuntimeMetricDelta(previous, current)
}

func TestPrunePartitionEventsSkipsNonJSONEntries(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	dispatch := NewDispatcher(store, "test")
	seedRaw(t, ctx, store, pathJoin(paths.StateEventsDir("demo"), "notes.txt"), []byte("x"))
	dispatch.eventHistory = nil
	dispatch.prunePartitionEvents(ctx, "demo", "event-1", "corr")
}
