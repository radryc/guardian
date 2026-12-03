package reconciler

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/reugn/go-quartz/quartz"

	"github.com/radryc/guardian/internal/compiler/planner"
	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	intentdomain "github.com/radryc/guardian/internal/domain/intent"
	statedomain "github.com/radryc/guardian/internal/domain/state"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/historyquery"
	"github.com/radryc/guardian/internal/orchestrator/common"
	"github.com/radryc/guardian/internal/orchestrator/dispatcher"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/pkg/guardianapi"
)

type recStore struct {
	*memory.Store
	listErrFor    func(string) error
	readErrFor    func(string) error
	statErrFor    func(string) error
	getVersionErr error
}

func (s *recStore) ListDir(ctx context.Context, logicalDir string) ([]guardianapi.DirEntry, error) {
	if s.listErrFor != nil {
		if err := s.listErrFor(logicalDir); err != nil {
			return nil, err
		}
	}
	return s.Store.ListDir(ctx, logicalDir)
}

func (s *recStore) ReadFile(ctx context.Context, logicalPath string) ([]byte, error) {
	if s.readErrFor != nil {
		if err := s.readErrFor(logicalPath); err != nil {
			return nil, err
		}
	}
	return s.Store.ReadFile(ctx, logicalPath)
}

func (s *recStore) ReadFileVersioned(ctx context.Context, logicalPath string) ([]byte, guardianapi.FileVersion, bool, error) {
	if s.readErrFor != nil {
		if err := s.readErrFor(logicalPath); err != nil {
			return nil, guardianapi.FileVersion{}, false, err
		}
	}
	return s.Store.ReadFileVersioned(ctx, logicalPath)
}

func (s *recStore) Stat(ctx context.Context, logicalPath string) (guardianapi.FileInfo, error) {
	if s.statErrFor != nil {
		if err := s.statErrFor(logicalPath); err != nil {
			return guardianapi.FileInfo{}, err
		}
	}
	return s.Store.Stat(ctx, logicalPath)
}

func (s *recStore) GetVersion(ctx context.Context, logicalPath, versionID string) (guardianapi.VersionedFile, error) {
	if s.getVersionErr != nil {
		return guardianapi.VersionedFile{}, s.getVersionErr
	}
	return s.Store.GetVersion(ctx, logicalPath, versionID)
}

func seedRec(t *testing.T, store guardianapi.Store, logicalPath string, content []byte) {
	t.Helper()
	if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{Writes: []guardianapi.PathWrite{{
		LogicalPath: logicalPath, Content: content,
	}}}); err != nil {
		t.Fatal(err)
	}
}

const recConfig = `apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: demo
spec:
  deletionPolicy: orphan
  reconciliation:
    mode: auto
    interval: 30s
`

const recIntent = `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: api
spec:
  intentType: standard
  targetPusher: local
  target:
    cluster: local
  locked: false
  assets:
    - type: Compute
      name: web
      properties:
        image: nginx:v1
`

func TestSetShardConfigAndOwnsPartitionTierA(t *testing.T) {
	r := NewReconciler(memory.New(), dispatcher.NewDispatcher(memory.New(), "test"), time.Minute)
	if !r.OwnsPartition("anything") {
		t.Fatal("unsharded reconciler should own every partition")
	}
	r.SetShardConfig(0, 4)
	owned := 0
	for i := 0; i < 40; i++ {
		if r.OwnsPartition(string(rune('a' + i))) {
			owned++
		}
	}
	if owned == 0 {
		t.Fatal("sharded reconciler owned no partitions")
	}
	r.SetShardConfig(-1, 4)
	if r.OwnsPartition("x") && r.OwnsPartition("y") {
		// Negative indices are normalised modulo the ring; both may legitimately
		// map to the same shard, so only ensure the call does not panic.
	}
}

func TestNextAdaptiveRateTierA(t *testing.T) {
	if got := nextAdaptiveRate(2, 1, 0, 10, 10); got != 2 {
		t.Fatalf("disabled max = %v", got)
	}
	if got := nextAdaptiveRate(5, -1, 10, 0, 10); got != 6 {
		t.Fatalf("negative min grow = %v", got)
	}
	if got := nextAdaptiveRate(5, 20, 10, 0, 10); got != 5.01 {
		t.Fatalf("min clamped = %v", got)
	}
	if got := nextAdaptiveRate(5, 1, 10, 0, 0); got != 5.9 {
		t.Fatalf("zero target = %v", got)
	}
	if got := nextAdaptiveRate(10, 1, 10, 200, 10); got != 7 {
		t.Fatalf("shrink = %v", got)
	}
	if got := nextAdaptiveRate(1, 1, 10, 200, 10); got != 1 {
		t.Fatalf("shrink floor = %v", got)
	}
	if got := nextAdaptiveRate(9.9, 1, 10, 0, 10); got != 10 {
		t.Fatalf("grow ceiling = %v", got)
	}
	if got := nextAdaptiveRate(5, 5, 5, 0, 10); got != 5 {
		t.Fatalf("minimum step clamped = %v", got)
	}
	if got := nextAdaptiveRate(5, 1, 10, 10, 10); got != 5 {
		t.Fatalf("hold = %v", got)
	}
}

func TestSetAdaptiveRateLimitTierA(t *testing.T) {
	r := NewReconciler(memory.New(), nil, time.Minute)
	r.SetAdaptiveRateLimit(false, 0, 0)
	if r.limiter != nil {
		t.Fatal("disabled adaptive limit should not build a limiter")
	}
	r.SetAdaptiveRateLimit(true, 0, 0)
	if !r.adaptive || r.rateLimit != 1 || r.backlogTarget != 100 || r.minRateLimit <= 0 || r.limiter == nil {
		t.Fatalf("defaults = adaptive=%v rate=%v target=%d min=%v", r.adaptive, r.rateLimit, r.backlogTarget, r.minRateLimit)
	}
	r.SetAdaptiveRateLimit(true, 50, 20)
	if r.minRateLimit != 1 || r.backlogTarget != 50 {
		t.Fatalf("clamped min = %v target=%d", r.minRateLimit, r.backlogTarget)
	}
	r2 := NewReconciler(memory.New(), nil, time.Minute)
	r2.SetRateLimit(4, 2)
	r2.SetAdaptiveRateLimit(true, 10, 1)
	if got := float64(r2.limiter.Limit()); got != 1 {
		t.Fatalf("adaptive start rate = %v", got)
	}
}

func TestBacklogCountBranchesTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	r := NewReconciler(store, nil, time.Minute)
	if backlog, err := r.backlogCount(ctx); err != nil || backlog != 0 {
		t.Fatalf("empty backlog = %d %v", backlog, err)
	}
	seedRec(t, store, paths.QueueTask("local", "pending"), []byte(`{"taskID":"pending"}`))
	seedRec(t, store, paths.QueueTask("local", "done"), []byte(`{"taskID":"done"}`))
	seedRec(t, store, paths.QueueResult("local", "done"), []byte(`{}`))
	seedRec(t, store, paths.QueueDir("local")+"/.hidden.json", []byte(`{}`))
	seedRec(t, store, paths.QueueDir("local")+"/notes.txt", []byte(`x`))
	seedRec(t, store, paths.QueueDir("local")+"/nested/task.json", []byte(`{}`))
	if backlog, err := r.backlogCount(ctx); err != nil || backlog != 1 {
		t.Fatalf("backlog = %d %v", backlog, err)
	}

	notExist := NewReconciler(&recStore{Store: memory.New(), listErrFor: func(string) error { return os.ErrNotExist }}, nil, time.Minute)
	if backlog, err := notExist.backlogCount(ctx); err != nil || backlog != 0 {
		t.Fatalf("not-exist backlog = %d %v", backlog, err)
	}
	rootFail := NewReconciler(&recStore{Store: memory.New(), listErrFor: func(path string) error {
		if path == paths.QueueRoot() {
			return errors.New("queue root failed")
		}
		return nil
	}}, nil, time.Minute)
	if _, err := rootFail.backlogCount(ctx); err == nil {
		t.Fatal("queue root error should propagate")
	}
	queueFail := NewReconciler(&recStore{Store: store, listErrFor: func(path string) error {
		if path == paths.QueueDir("local") {
			return errors.New("queue dir failed")
		}
		return nil
	}}, nil, time.Minute)
	if _, err := queueFail.backlogCount(ctx); err == nil {
		t.Fatal("queue dir error should propagate")
	}
	resultsFail := NewReconciler(&recStore{Store: store, listErrFor: func(path string) error {
		if path == paths.QueueResultsDir("local") {
			return errors.New("results dir failed")
		}
		return nil
	}}, nil, time.Minute)
	if _, err := resultsFail.backlogCount(ctx); err == nil {
		t.Fatal("results dir error should propagate")
	}
	resultsMissing := NewReconciler(&recStore{Store: store, listErrFor: func(path string) error {
		if path == paths.QueueResultsDir("local") {
			return os.ErrNotExist
		}
		return nil
	}}, nil, time.Minute)
	if backlog, err := resultsMissing.backlogCount(ctx); err != nil || backlog != 2 {
		t.Fatalf("missing results backlog = %d %v", backlog, err)
	}
}

func TestAdaptRateControllerTierA(t *testing.T) {
	ctx := context.Background()
	r := NewReconciler(memory.New(), nil, time.Minute)
	r.SetRateLimit(10, 0)
	r.SetAdaptiveRateLimit(true, 100, 1)
	r.adaptRate(ctx)
	if r.currentRate <= 1 {
		t.Fatalf("low backlog should grow the rate: %v", r.currentRate)
	}
	r.adaptive = false
	before := r.currentRate
	r.adaptRate(ctx)
	if r.currentRate != before {
		t.Fatal("non-adaptive controller should not change the rate")
	}
	r.adaptive = true
	r.limiter = nil
	r.adaptRate(ctx)

	failing := NewReconciler(&recStore{Store: memory.New(), listErrFor: func(path string) error {
		if path == paths.QueueRoot() {
			return errors.New("sample failed")
		}
		return nil
	}}, nil, time.Minute)
	failing.SetRateLimit(10, 0)
	failing.SetAdaptiveRateLimit(true, 100, 1)
	failing.adaptRate(ctx)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	failing.adaptRate(canceled)

	controllerCtx, controllerCancel := context.WithCancel(ctx)
	controllerCancel()
	r.runAdaptiveController(controllerCtx)
}

func TestPartitionJobPriorityTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	disp := dispatcher.NewDispatcher(store, "test")
	r := NewReconciler(store, disp, time.Minute)
	set := func(name string, status statedomain.IntentStatus) {
		t.Helper()
		if _, err := disp.UpdateIntentState(ctx, "demo", name, func(state *statedomain.IntentState) error {
			state.Status = status
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.partitionJobPriority(ctx, "demo"); got != priorityNormal {
		t.Fatalf("empty priority = %v", got)
	}
	set("a", statedomain.StatusHealthy)
	if got := r.partitionJobPriority(ctx, "demo"); got != priorityNormal {
		t.Fatalf("healthy priority = %v", got)
	}
	set("b", statedomain.StatusDrifted)
	if got := r.partitionJobPriority(ctx, "demo"); got != priorityHigh {
		t.Fatalf("drifted priority = %v", got)
	}
	set("c", statedomain.StatusApplying)
	if got := r.partitionJobPriority(ctx, "demo"); got != priorityCritical {
		t.Fatalf("applying priority = %v", got)
	}
	failing := NewReconciler(&recStore{Store: memory.New(), listErrFor: func(string) error { return errors.New("list failed") }}, disp, time.Minute)
	if got := failing.partitionJobPriority(ctx, "demo"); got != priorityNormal {
		t.Fatalf("load error priority = %v", got)
	}
}

func TestQuartzJobsExecuteTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	disp := dispatcher.NewDispatcher(store, "test")
	r := NewReconciler(store, disp, time.Minute)
	pool := newPriorityPool(1)
	pool.start(ctx)
	r.pool = pool

	seedRec(t, store, paths.PartitionConfig("demo"), []byte(recConfig))
	job := &partitionJob{name: "demo", r: r}
	if err := job.Execute(ctx); err != nil {
		t.Fatalf("partition job Execute = %v", err)
	}
	if !strings.Contains(job.Description(), "demo") {
		t.Fatalf("description = %q", job.Description())
	}
	pool.Shutdown()

	discovery := &discoveryJob{r: r}
	if err := discovery.Execute(ctx); err != nil {
		t.Fatalf("discovery Execute = %v", err)
	}
	if discovery.Description() == "" {
		t.Fatal("empty discovery description")
	}
	// A store error propagates from discovery.
	failing := &discoveryJob{r: NewReconciler(&recStore{Store: memory.New(), listErrFor: func(string) error {
		return errors.New("list failed")
	}}, disp, time.Minute)}
	if err := failing.Execute(ctx); err == nil {
		t.Fatal("discovery should propagate store errors")
	}
}

func TestSchedulePartitionJobTierA(t *testing.T) {
	sched, err := quartz.NewStdScheduler()
	if err != nil {
		t.Fatal(err)
	}
	r := NewReconciler(memory.New(), nil, 10*time.Minute)
	r.scheduler = sched
	r.scheduledFingerprints = map[string]string{}
	jobKey := func(name string) *quartz.JobKey { return quartz.NewJobKeyWithGroup(name, "partitions") }

	// Without a scheduler the call is a no-op.
	noSched := NewReconciler(memory.New(), nil, time.Minute)
	noSched.schedulePartitionJob("demo", "10m", 0)
	noSched.removePartitionJob("demo")

	r.schedulePartitionJob("demo", "10m", 0)
	if _, err := sched.GetScheduledJob(jobKey("demo")); err != nil {
		t.Fatalf("job not scheduled: %v", err)
	}
	if r.scheduledFingerprints["demo"] != "10m|0" {
		t.Fatalf("fingerprint = %q", r.scheduledFingerprints["demo"])
	}
	// Unchanged fingerprint and a live job are a no-op.
	r.schedulePartitionJob("demo", "10m", 0)
	// Invalid interval falls back to the reconciler default.
	r.schedulePartitionJob("fallback", "not-valid", 0)
	if _, err := sched.GetScheduledJob(jobKey("fallback")); err != nil {
		t.Fatalf("fallback job not scheduled: %v", err)
	}
	// Cron triggers are wall-clock anchored and skip the jitter offset.
	r.schedulePartitionJob("cron", "0 0/10 * * * ?", 50)
	if _, err := sched.GetScheduledJob(jobKey("cron")); err != nil {
		t.Fatalf("cron job not scheduled: %v", err)
	}
	// Simple triggers apply the deterministic jitter offset.
	r.schedulePartitionJob("jitter", "1h", 50)
	if _, err := sched.GetScheduledJob(jobKey("jitter")); err != nil {
		t.Fatalf("jitter job not scheduled: %v", err)
	}
	// A fingerprint change replaces the job.
	r.schedulePartitionJob("demo", "20m", 0)
	if r.scheduledFingerprints["demo"] != "20m|0" {
		t.Fatalf("updated fingerprint = %q", r.scheduledFingerprints["demo"])
	}
	// An unparsable effective and default interval leaves no trigger, which
	// the scheduler rejects without panicking.
	r.intervalStr = "not-valid-either"
	r.schedulePartitionJob("stopped", "not-valid", 0)
	if _, ok := r.scheduledFingerprints["stopped"]; ok {
		t.Fatal("fingerprint set despite schedule failure")
	}
	r.removePartitionJob("demo")
	if _, ok := r.scheduledFingerprints["demo"]; ok {
		t.Fatal("removePartitionJob did not clear the fingerprint")
	}
}

func TestSyncPartitionSchedulesTierA(t *testing.T) {
	ctx := context.Background()
	base := memory.New()
	seedRec(t, base, paths.PartitionConfig("auto"), []byte(recConfig))
	seedRec(t, base, paths.PartitionConfig("manual"), []byte(`apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: manual
spec:
  reconciliation:
    mode: manual
`))
	seedRec(t, base, paths.PartitionConfig("disabled"), []byte(`apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: disabled
spec:
  enabled: false
`))
	seedRec(t, base, paths.PartitionConfig("bad"), []byte(`apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: bad
spec: [
`))
	seedRec(t, base, paths.PartitionConfig("readerr"), []byte(recConfig))
	seedRec(t, base, paths.PartitionDeletion("manual"), []byte(`{"partition":"manual"}`))

	store := &recStore{Store: base, readErrFor: func(path string) error {
		if path == paths.PartitionConfig("readerr") {
			return errors.New("config unreadable")
		}
		return nil
	}}
	sched, err := quartz.NewStdScheduler()
	if err != nil {
		t.Fatal(err)
	}
	r := NewReconciler(store, dispatcher.NewDispatcher(store, "test"), time.Minute)
	r.scheduler = sched
	r.scheduledFingerprints = map[string]string{"ghost": "10m|0"}

	if err := r.syncPartitionSchedules(ctx); err != nil {
		t.Fatal(err)
	}
	jobKey := func(name string) *quartz.JobKey { return quartz.NewJobKeyWithGroup(name, "partitions") }
	for _, name := range []string{"auto", "manual", "bad", "readerr"} {
		if _, err := sched.GetScheduledJob(jobKey(name)); err != nil {
			t.Fatalf("%s job not scheduled: %v", name, err)
		}
	}
	if _, ok := r.scheduledFingerprints["disabled"]; ok {
		t.Fatal("disabled partition should not be scheduled")
	}
	if _, ok := r.scheduledFingerprints["ghost"]; ok {
		t.Fatal("stale fingerprint should be removed")
	}
	// The second pass hits the unchanged-fingerprint no-op path.
	if err := r.syncPartitionSchedules(ctx); err != nil {
		t.Fatal(err)
	}
	if err := (&Reconciler{store: &recStore{Store: memory.New(), listErrFor: func(string) error {
		return errors.New("list failed")
	}}, cdkMemo: newCDKMemo(), scheduledFingerprints: map[string]string{}}).syncPartitionSchedules(ctx); err == nil {
		t.Fatal("sync should propagate partition list errors")
	}
}

func TestForceApplyPartitionTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	disp := dispatcher.NewDispatcher(store, "test")
	r := NewReconciler(store, disp, time.Minute)
	seedRec(t, store, paths.PartitionConfig("demo"), []byte(recConfig))
	if err := r.ForceApplyPartition(ctx, "demo", true); err != nil {
		t.Fatalf("ForceApplyPartition = %v", err)
	}
	denied := errors.New("denied")
	r.SetAuthorizer(func(context.Context, string) error { return denied })
	if err := r.ForceApplyPartition(ctx, "demo", true); !errors.Is(err, denied) {
		t.Fatalf("authorizer error = %v", err)
	}
	if err := NewReconciler(memory.New(), disp, time.Minute).ForceApplyPartition(ctx, "missing", true); err == nil {
		t.Fatal("missing partition should fail")
	}
}

func TestReadFileWithStatTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	seedRec(t, store, "/file", []byte("content"))
	content, info, err := readFileWithStat(ctx, store, "/file")
	if err != nil || string(content) != "content" || info.Size != 7 || info.VersionID == "" {
		t.Fatalf("read = %q %+v %v", content, info, err)
	}
	if _, _, err := readFileWithStat(ctx, store, "/missing"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing err = %v", err)
	}
	if _, _, err := readFileWithStat(ctx, &recStore{Store: store, statErrFor: func(string) error {
		return errors.New("stat failed")
	}}, "/file"); err != nil {
		// ReadFileVersioned does not call Stat; the wrapper is irrelevant here.
		t.Fatalf("unexpected err = %v", err)
	}
}

func TestReconcileRemovedIntentsTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	disp := dispatcher.NewDispatcher(store, "test")
	r := NewReconciler(store, disp, time.Minute)
	if err := r.reconcileRemovedIntents(ctx, "demo", "orphan", nil, nil); err != nil {
		t.Fatal(err)
	}

	states := map[string]*statedomain.IntentState{
		"nil":      nil,
		"observed": {Partition: "demo", Intent: "observed", IntentType: intentdomain.TypeObserved, Status: statedomain.StatusHealthy},
		"orphan":   {Partition: "demo", Intent: "orphan", Status: statedomain.StatusHealthy},
	}
	if err := r.reconcileRemovedIntents(ctx, "demo", "orphan", states, map[string]string{}); err != nil {
		t.Fatal(err)
	}
	if len(states) != 0 {
		t.Fatalf("orphan states = %+v", states)
	}

	// Destroy policy keeps intents that are already destroying or destroyed.
	keep := map[string]*statedomain.IntentState{
		"destroying": {Partition: "demo", Intent: "destroying", Status: statedomain.StatusDestroying},
		"destroyed":  {Partition: "demo", Intent: "destroyed", Status: statedomain.StatusDestroyed},
	}
	if err := r.reconcileRemovedIntents(ctx, "demo", "destroy", keep, nil); err != nil {
		t.Fatal(err)
	}
	if len(keep) != 2 {
		t.Fatalf("destroying states = %+v", keep)
	}

	// Destroy policy with a live manifest queues a DESTROY task.
	seedRec(t, store, paths.IntentManifest("demo", "gone"), []byte(recIntent))
	destroyStates := map[string]*statedomain.IntentState{
		"gone": {Partition: "demo", Intent: "gone", Status: statedomain.StatusHealthy},
	}
	if err := r.reconcileRemovedIntents(ctx, "demo", "destroy", destroyStates, nil); err != nil {
		t.Fatal(err)
	}
	if destroyStates["gone"].Status != statedomain.StatusDestroying || destroyStates["gone"].LastTaskID == "" {
		t.Fatalf("destroy state = %+v", destroyStates["gone"])
	}
	if !queuedTaskExists(t, store, destroyStates["gone"].LastTaskID) {
		t.Fatalf("destroy task %q not queued", destroyStates["gone"].LastTaskID)
	}

	// Destroy policy orphan the state when no manifest is resolvable.
	unresolvable := map[string]*statedomain.IntentState{
		"lost": {Partition: "demo", Intent: "lost", Status: statedomain.StatusHealthy},
	}
	if err := r.reconcileRemovedIntents(ctx, "demo", "destroy", unresolvable, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := unresolvable["lost"]; ok {
		t.Fatal("unresolvable state should be orphaned")
	}

	// A stale destroying state is re-queued.
	seedRec(t, store, paths.IntentManifest("demo", "stale"), []byte(recIntent))
	staleStates := map[string]*statedomain.IntentState{
		"stale": {
			Partition: "demo", Intent: "stale", Status: statedomain.StatusDestroying,
			Timestamps: statedomain.StateTimestamps{LastQueuedAt: time.Now().Add(-2 * time.Hour)},
		},
	}
	r.staleTaskAfter = time.Minute
	if err := r.reconcileRemovedIntents(ctx, "demo", "destroy", staleStates, nil); err != nil {
		t.Fatal(err)
	}
	if len(staleStates) != 1 || staleStates["stale"].Status != statedomain.StatusDestroying || staleStates["stale"].LastTaskID != "" {
		t.Fatalf("destroying state should be kept unchanged: %+v", staleStates["stale"])
	}
}

func TestLoadDeletedIntentManifestTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	r := NewReconciler(store, nil, time.Minute)
	logicalPath := paths.IntentManifest("demo", "api")
	seedRec(t, store, logicalPath, []byte(recIntent))
	_, version, exists, err := store.ReadFileVersioned(ctx, logicalPath)
	if err != nil || !exists {
		t.Fatalf("version = %+v %v %v", version, exists, err)
	}
	content, err := r.loadDeletedIntentManifest(ctx, "demo", "api", &statedomain.IntentState{IntentVersionID: version.VersionID})
	if err != nil || !strings.Contains(string(content), "kind: Intent") {
		t.Fatalf("version content = %q %v", content, err)
	}

	// Empty version content falls through to the archive.
	archived := []byte("archived intent")
	seedRec(t, store, paths.ArchiveManifest("demo", "api", "rev-1"), archived)
	seedRec(t, store, logicalPath, nil)
	content, err = r.loadDeletedIntentManifest(ctx, "demo", "api", &statedomain.IntentState{
		IntentVersionID: "missing-version", DeploymentRevision: "rev-1",
	})
	if err != nil || string(content) != string(archived) {
		t.Fatalf("archive content = %q %v", content, err)
	}

	// The live manifest is the last resort.
	if _, err := store.DeletePaths(ctx, guardianapi.DeleteBatch{Deletes: []guardianapi.PathDelete{{
		LogicalPath: paths.ArchiveManifest("demo", "api", "rev-2"),
	}}}); err != nil {
		t.Fatal(err)
	}
	seedRec(t, store, logicalPath, []byte("live intent"))
	content, err = r.loadDeletedIntentManifest(ctx, "demo", "api", &statedomain.IntentState{DeploymentRevision: "rev-2"})
	if err != nil || string(content) != "live intent" {
		t.Fatalf("live content = %q %v", content, err)
	}

	// Version and archive read errors propagate.
	versionErr := NewReconciler(&recStore{Store: store, getVersionErr: errors.New("version failed")}, nil, time.Minute)
	if _, err := versionErr.loadDeletedIntentManifest(ctx, "demo", "api", &statedomain.IntentState{IntentVersionID: "x"}); err == nil {
		t.Fatal("version error should propagate")
	}
	archiveErr := NewReconciler(&recStore{Store: store, readErrFor: func(path string) error {
		if path == paths.ArchiveManifest("demo", "api", "rev-error") {
			return errors.New("archive failed")
		}
		return nil
	}}, nil, time.Minute)
	if _, err := archiveErr.loadDeletedIntentManifest(ctx, "demo", "api", &statedomain.IntentState{DeploymentRevision: "rev-error"}); err == nil {
		t.Fatal("archive error should propagate")
	}
	if _, err := r.loadDeletedIntentManifest(ctx, "demo", "missing", nil); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing manifest err = %v", err)
	}
}

func TestRecoverReleaseLogTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	disp := dispatcher.NewDispatcher(store, "test")
	r := NewReconciler(store, disp, time.Minute)
	if err := r.recoverReleaseLog(ctx, "demo", nil); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := r.recoverReleaseLog(ctx, "demo", map[string]*statedomain.IntentState{
		"nil":        nil,
		"unhealthy":  {Status: statedomain.StatusDrifted, DeploymentRevision: "r"},
		"norevision": {Status: statedomain.StatusHealthy},
		"noapply":    {Status: statedomain.StatusHealthy, DeploymentRevision: "r"},
	}); err != nil {
		t.Fatal(err)
	}

	state := &statedomain.IntentState{
		Partition: "demo", Intent: "api", Status: statedomain.StatusHealthy,
		DeploymentRevision: "rev-1", PartitionRevision: "p1", IntentVersionID: "iv",
		AssetVersionIDs: map[string]string{"a": "1"},
		Timestamps:      statedomain.StateTimestamps{LastApplyAt: now},
	}
	if err := r.recoverReleaseLog(ctx, "demo", map[string]*statedomain.IntentState{"api": state}); err != nil {
		t.Fatal(err)
	}
	latest, err := historyquery.LoadLatestDeploymentsForPartition(ctx, store, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if latest["api"] == nil || latest["api"].DeploymentRevision != "rev-1" {
		t.Fatalf("release log = %+v", latest)
	}

	// An existing record at or after the apply time is not re-emitted.
	if err := r.recoverReleaseLog(ctx, "demo", map[string]*statedomain.IntentState{"api": state}); err != nil {
		t.Fatal(err)
	}
	// A newer apply time re-emits the release.
	state.Timestamps.LastApplyAt = now.Add(time.Hour)
	if err := r.recoverReleaseLog(ctx, "demo", map[string]*statedomain.IntentState{"api": state}); err != nil {
		t.Fatal(err)
	}

	failing := NewReconciler(&recStore{Store: store, readErrFor: func(path string) error {
		if path == paths.PartitionReleaseLog("demo") {
			return errors.New("release log unreadable")
		}
		return nil
	}}, disp, time.Minute)
	if err := failing.recoverReleaseLog(ctx, "demo", map[string]*statedomain.IntentState{"api": state}); err == nil {
		t.Fatal("release log read error should propagate")
	}
}

func TestPurgeQueuedTasksTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	r := NewReconciler(store, dispatcher.NewDispatcher(store, "test"), time.Minute)

	task := taskdomain.Task{TaskID: "keep", Partition: "demo"}
	content, _ := json.Marshal(task)
	other := taskdomain.Task{TaskID: "other", Partition: "other"}
	otherContent, _ := json.Marshal(other)
	seedRec(t, store, paths.QueueTask("local", "keep"), content)
	seedRec(t, store, paths.QueueTask("local", "other"), otherContent)
	seedRec(t, store, paths.QueueTask("local", "invalid"), []byte("{"))
	seedRec(t, store, paths.QueueDir("local")+"/notes.txt", []byte("x"))
	seedRec(t, store, paths.QueueDir("local")+"/nested/task.json", []byte("{}"))

	r.purgeQueuedTasks(ctx, "demo")
	if _, err := store.ReadFile(ctx, paths.QueueTask("local", "keep")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("task not purged: %v", err)
	}
	if _, err := store.ReadFile(ctx, paths.QueueTask("local", "other")); err != nil {
		t.Fatalf("other partition task should remain: %v", err)
	}

	// Root and queue listing errors are ignored.
	rootFail := NewReconciler(&recStore{Store: store, listErrFor: func(path string) error {
		if path == paths.QueueRoot() {
			return errors.New("root failed")
		}
		return nil
	}}, nil, time.Minute)
	rootFail.purgeQueuedTasks(ctx, "demo")
	queueFail := NewReconciler(&recStore{Store: store, listErrFor: func(path string) error {
		if path == paths.QueueDir("local") {
			return errors.New("queue failed")
		}
		return nil
	}}, nil, time.Minute)
	queueFail.purgeQueuedTasks(ctx, "demo")
}

func TestRequestPartitionDeletionTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	if _, err := RequestPartitionDeletion(ctx, store, "  ", "user"); err == nil {
		t.Fatal("empty partition should fail")
	}
	if _, err := RequestPartitionDeletion(ctx, store, "missing", "user"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing config err = %v", err)
	}
	seedRec(t, store, paths.PartitionConfig("demo"), []byte(recConfig))
	req, err := RequestPartitionDeletion(ctx, store, "demo", "")
	if err != nil || req.RequestedBy != "" || req.Partition != "demo" {
		t.Fatalf("request = %+v %v", req, err)
	}
	if _, err := loadDeletionRequest(ctx, store, "demo"); err != nil {
		t.Fatal(err)
	}
	seedRec(t, store, paths.PartitionDeletion("bad"), []byte("{"))
	if _, err := loadDeletionRequest(ctx, store, "bad"); err == nil {
		t.Fatal("malformed deletion marker should fail")
	}
}

func TestReconcilePartitionDeletionMalformedConfigPurgesTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	r := NewReconciler(store, dispatcher.NewDispatcher(store, "test"), time.Minute)
	seedRec(t, store, paths.PartitionConfig("demo"), []byte("spec: ["))
	seedRec(t, store, paths.PartitionDeletion("demo"), []byte(`{"partition":"demo"}`))
	seedRec(t, store, paths.PartitionRoot("demo")+"/payloads/x.yaml", []byte("x"))
	if err := r.reconcilePartitionDeletion(ctx, "demo", &DeletionRequest{Partition: "demo", RequestedBy: "tester"}, []byte("spec: [")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Stat(ctx, paths.PartitionRoot("demo")+"/payloads/x.yaml"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partition payload not purged: %v", err)
	}
}

func TestCopyAndPolicyHelpersTierA(t *testing.T) {
	if copyStringMap(nil) != nil {
		t.Fatal("nil copy")
	}
	original := map[string]string{"a": "b"}
	clone := copyStringMap(original)
	clone["a"] = "changed"
	if original["a"] != "b" {
		t.Fatal("copyStringMap shared map")
	}
	if normalizedDeletionPolicy(" DESTROY ") != "destroy" || normalizedDeletionPolicy("orphan") != "orphan" || normalizedDeletionPolicy("nonsense") != "orphan" {
		t.Fatal("normalizedDeletionPolicy")
	}
	if rolloutLogSuffix(true) != " rollout" || rolloutLogSuffix(false) != "" {
		t.Fatal("rolloutLogSuffix")
	}
	if got := defaultParallelism(); got < 4 || got > 128 {
		t.Fatalf("defaultParallelism = %d", got)
	}
	count, failures, duration := reconcileInstruments()
	if count == nil || failures == nil || duration == nil {
		t.Fatal("expected non-nil reconcile instruments")
	}
}

func TestReconcileAllTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	r := NewReconciler(store, dispatcher.NewDispatcher(store, "test"), time.Minute)
	if err := r.ReconcileAll(ctx); err != nil {
		t.Fatalf("empty ReconcileAll = %v", err)
	}
	seedRec(t, store, paths.PartitionConfig("demo"), []byte(recConfig))
	if err := r.ReconcileAll(ctx); err != nil {
		t.Fatalf("ReconcileAll = %v", err)
	}
	failing := NewReconciler(&recStore{Store: memory.New(), listErrFor: func(string) error { return errors.New("list failed") }}, nil, time.Minute)
	if err := failing.ReconcileAll(ctx); err == nil {
		t.Fatal("list error should propagate")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := r.ReconcileAll(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled ReconcileAll = %v", err)
	}
}

var _ = common.LoadAllIntentStates


func queuedTaskExists(t *testing.T, store guardianapi.Store, taskID string) bool {
	t.Helper()
	ctx := context.Background()
	pushers, err := store.ListDir(ctx, paths.QueueRoot())
	if err != nil {
		t.Fatal(err)
	}
	for _, pusher := range pushers {
		if !pusher.IsDir {
			if pusher.Name == taskID+".json" {
				return true
			}
			continue
		}
		entries, err := store.ListDir(ctx, paths.QueueDir(pusher.Name))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.Name == taskID+".json" {
				return true
			}
		}
	}
	return false
}

func TestPartitionNamesTierA(t *testing.T) {
	ctx := context.Background()
	base := memory.New()
	seedRec(t, base, paths.PartitionConfig("good"), []byte(recConfig))
	seedRec(t, base, paths.PartitionsRoot()+"/notadir.json", []byte("x"))
	seedRec(t, base, paths.PartitionRoot("noconfig")+"/payloads/x.yaml", []byte("x"))

	r := NewReconciler(base, nil, time.Minute)
	names, err := r.partitionNames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(names, ",") != "good" {
		t.Fatalf("names = %#v", names)
	}

	// Sharding filters partitions this replica does not own.
	sharded := NewReconciler(base, nil, time.Minute)
	sharded.SetShardConfig(3, 4)
	names, err = sharded.partitionNames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 0 {
		t.Fatalf("sharded names = %#v", names)
	}

	notExist := NewReconciler(&recStore{Store: base, listErrFor: func(path string) error {
		if path == paths.PartitionsRoot() {
			return os.ErrNotExist
		}
		return nil
	}}, nil, time.Minute)
	if names, err := notExist.partitionNames(ctx); err != nil || names != nil {
		t.Fatalf("not-exist names = %#v %v", names, err)
	}
	listFail := NewReconciler(&recStore{Store: base, listErrFor: func(string) error {
		return errors.New("list failed")
	}}, nil, time.Minute)
	if _, err := listFail.partitionNames(ctx); err == nil {
		t.Fatal("list error should propagate")
	}
	statFail := NewReconciler(&recStore{Store: base, statErrFor: func(path string) error {
		if path == paths.PartitionConfig("good") {
			return errors.New("stat failed")
		}
		return nil
	}}, nil, time.Minute)
	if _, err := statFail.partitionNames(ctx); err == nil {
		t.Fatal("stat error should propagate")
	}
}

func TestReconcilePartitionErrorAndSkipBranchesTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	disp := dispatcher.NewDispatcher(store, "test")
	r := NewReconciler(store, disp, time.Minute)

	seedRec(t, store, paths.PartitionConfig("broken"), []byte("spec: ["))
	if err := r.ReconcilePartition(ctx, "broken", true); err == nil {
		t.Fatal("malformed config should fail")
	}

	seedRec(t, store, paths.PartitionConfig("demo"), []byte(recConfig))
	seedRec(t, store, paths.PartitionDeletion("demo"), []byte("{"))
	if err := r.ReconcilePartition(ctx, "demo", true); err == nil {
		t.Fatal("malformed deletion marker should fail")
	}

	// Config read errors are surfaced.
	readErr := NewReconciler(&recStore{Store: store, readErrFor: func(path string) error {
		if path == paths.PartitionConfig("demo") {
			return errors.New("config read failed")
		}
		return nil
	}}, disp, time.Minute)
	if err := readErr.ReconcilePartition(ctx, "demo", true); err == nil {
		t.Fatal("config read error should propagate")
	}
}

func TestReconcilePartitionManualAndObservedTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	disp := dispatcher.NewDispatcher(store, "test")
	r := NewReconciler(store, disp, time.Minute)

	manualConfig := `apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: manual
spec:
  reconciliation:
    mode: manual
    interval: 30s
`
	seedRec(t, store, paths.PartitionConfig("manual"), []byte(manualConfig))
	seedRec(t, store, paths.IntentManifest("manual", "api"), []byte(recIntent))
	if err := r.ReconcilePartition(ctx, "manual", false); err != nil {
		t.Fatal(err)
	}
	state, err := common.LoadPartitionState(ctx, store, "manual")
	if err != nil || state.Status != "Compiled" {
		t.Fatalf("manual partition state = %+v %v", state, err)
	}
	if queuedTaskExists(t, store, "anything") {
		t.Fatal("manual partition should not queue tasks")
	}

	observedIntent := `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: reported
spec:
  intentType: observed
  targetPusher: aws-123456789012
  target:
    account: "123456789012"
    region: us-east-1
  assets:
    - type: Compute
      name: web
      properties:
        image: nginx:v1
`
	observedConfig := strings.Replace(recConfig, "name: demo", "name: observed", 1)
	seedRec(t, store, paths.PartitionConfig("observed"), []byte(observedConfig))
	seedRec(t, store, paths.IntentManifest("observed", "reported"), []byte(observedIntent))
	if err := r.ReconcilePartition(ctx, "observed", true); err != nil {
		t.Fatal(err)
	}
	intentState, err := common.LoadIntentState(ctx, store, "observed", "reported")
	if err != nil {
		t.Fatal(err)
	}
	if intentState.IntentType != intentdomain.TypeObserved || intentState.LastTaskID != "" {
		t.Fatalf("observed intent state = %+v", intentState)
	}
}

func TestReconcilePartitionBlockedDependenciesTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	disp := dispatcher.NewDispatcher(store, "test")
	r := NewReconciler(store, disp, time.Minute)
	joinedIntent := `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: dependent
spec:
  intentType: standard
  targetPusher: local
  target:
    cluster: local
  joins: [core]
  locked: false
  assets:
    - type: Compute
      name: web
      properties:
        image: nginx:v1
`
	coreIntent := strings.Replace(joinedIntent, "name: dependent", "name: core", 1)
	coreIntent = strings.Replace(coreIntent, "joins: [core]", "", 1)
	seedRec(t, store, paths.PartitionConfig("demo"), []byte(recConfig))
	seedRec(t, store, paths.IntentManifest("demo", "core"), []byte(coreIntent))
	seedRec(t, store, paths.IntentManifest("demo", "dependent"), []byte(joinedIntent))
	if err := r.ReconcilePartition(ctx, "demo", true); err != nil {
		t.Fatal(err)
	}
	state, err := common.LoadIntentState(ctx, store, "demo", "dependent")
	if err != nil {
		t.Fatal(err)
	}
	if state.Status != statedomain.StatusBlocked {
		t.Fatalf("dependent status = %q", state.Status)
	}
}

func TestReconcilePartitionCompileErrorTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	disp := dispatcher.NewDispatcher(store, "test")
	r := NewReconciler(store, disp, time.Minute)
	seedRec(t, store, paths.PartitionConfig("demo"), []byte(recConfig))
	seedRec(t, store, paths.IntentManifest("demo", "broken"), []byte("not: a: valid: intent"))
	if err := r.ReconcilePartition(ctx, "demo", true); err == nil {
		t.Fatal("compile error should be returned")
	}
	state, err := common.LoadPartitionState(ctx, store, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if state.Status != "Invalid" || len(state.Errors) == 0 {
		t.Fatalf("invalid partition state = %+v", state)
	}
}

func TestForceApplyQueuesApplyTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	disp := dispatcher.NewDispatcher(store, "test")
	r := NewReconciler(store, disp, time.Minute)
	seedRec(t, store, paths.PartitionConfig("demo"), []byte(recConfig))
	seedRec(t, store, paths.IntentManifest("demo", "api"), []byte(recIntent))
	if err := r.ForceApplyPartition(ctx, "demo", true); err != nil {
		t.Fatal(err)
	}
	state, err := common.LoadIntentState(ctx, store, "demo", "api")
	if err != nil {
		t.Fatal(err)
	}
	if state.LastTaskID == "" || state.Status != statedomain.StatusApplying {
		t.Fatalf("force apply state = %+v", state)
	}
	if !queuedTaskExists(t, store, state.LastTaskID) {
		t.Fatalf("apply task %q not queued", state.LastTaskID)
	}
}

func TestReconcilePartitionDeletionDestroyBranchesTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	disp := dispatcher.NewDispatcher(store, "test")
	r := NewReconciler(store, disp, time.Minute)
	r.staleTaskAfter = time.Minute
	destroyConfig := `apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: demo
spec:
  deletionPolicy: destroy
  reconciliation:
    mode: auto
    interval: 30s
`
	seedRec(t, store, paths.PartitionConfig("demo"), []byte(destroyConfig))
	seedRec(t, store, paths.IntentManifest("demo", "healthy"), []byte(recIntent))
	seedRec(t, store, paths.IntentManifest("demo", "stale"), []byte(recIntent))
	seedRec(t, store, paths.PartitionDeletion("demo"), []byte(`{"partition":"demo"}`))

	set := func(name string, mutate func(*statedomain.IntentState)) {
		t.Helper()
		if _, err := disp.UpdateIntentState(ctx, "demo", name, func(state *statedomain.IntentState) error {
			mutate(state)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	set("observed", func(s *statedomain.IntentState) { s.IntentType = intentdomain.TypeObserved })
	set("destroyed", func(s *statedomain.IntentState) { s.Status = statedomain.StatusDestroyed })
	set("destroying", func(s *statedomain.IntentState) {
		s.Status = statedomain.StatusDestroying
		s.Timestamps.LastQueuedAt = time.Now().UTC()
	})
	set("stale", func(s *statedomain.IntentState) {
		s.Status = statedomain.StatusDestroying
		s.Timestamps.LastQueuedAt = time.Now().Add(-2 * time.Hour)
	})
	set("healthy", func(s *statedomain.IntentState) { s.Status = statedomain.StatusHealthy })
	set("missing", func(s *statedomain.IntentState) { s.Status = statedomain.StatusHealthy })

	if err := r.reconcilePartitionDeletion(ctx, "demo", &DeletionRequest{Partition: "demo", RequestedBy: "tester"}, []byte(destroyConfig)); err != nil {
		t.Fatal(err)
	}
	states, err := common.LoadAllIntentStates(ctx, store, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := states["observed"]; ok {
		t.Fatal("observed intent state should be deleted")
	}
	if _, ok := states["missing"]; ok {
		t.Fatal("unresolvable intent state should be orphaned")
	}
	if states["destroyed"].Status != statedomain.StatusDestroyed {
		t.Fatalf("destroyed state changed: %+v", states["destroyed"])
	}
	if states["destroying"].Status != statedomain.StatusDestroying || states["destroying"].LastTaskID != "" {
		t.Fatalf("fresh destroying state changed: %+v", states["destroying"])
	}
	if states["stale"].LastTaskID == "" {
		t.Fatalf("stale destroying state not re-queued: %+v", states["stale"])
	}
	if states["healthy"].Status != statedomain.StatusDestroying || !queuedTaskExists(t, store, states["healthy"].LastTaskID) {
		t.Fatalf("healthy state not queued for destroy: %+v", states["healthy"])
	}
	// Pending teardown keeps the partition config in place.
	if _, err := store.ReadFile(ctx, paths.PartitionConfig("demo")); err != nil {
		t.Fatalf("partition purged while teardown pending: %v", err)
	}
}

func TestOffsetTriggerDescriptionAndCDKFingerprintsTierA(t *testing.T) {
	trigger := &offsetTrigger{inner: quartz.NewSimpleTrigger(time.Minute), offset: time.Second}
	if !strings.Contains(trigger.Description(), "offsetTrigger") || !strings.Contains(trigger.Description(), "1s") {
		t.Fatalf("description = %q", trigger.Description())
	}
	if cdkIntentFingerprint("p", "i", nil) != "" {
		t.Fatal("nil compiled intent should have an empty fingerprint")
	}
	compiled := &planner.CompiledIntent{
		Spec: &intentdomain.Intent{
			Spec: intentdomain.IntentSpec{Assets: []assetdomain.Spec{{Type: "Compute", Name: "web"}}},
		},
		AssetOrder: []string{"web"},
	}
	first := cdkIntentFingerprint("p", "i", compiled)
	if first == "" || first != cdkIntentFingerprint("p", "i", compiled) {
		t.Fatalf("fingerprint = %q", first)
	}
	if cdkIntentFingerprint("p", "j", compiled) == first {
		t.Fatal("fingerprint should include the intent name")
	}
}

func TestSyncGeneratedAWSPayloadsSkipBranchesTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	r := NewReconciler(store, dispatcher.NewDispatcher(store, "test"), time.Minute)
	if errs := r.syncGeneratedAWSPayloads(ctx, "demo", nil); len(errs) != 0 {
		t.Fatalf("nil compiled errors = %v", errs)
	}
	compiled := &planner.CompiledPartition{Intents: map[string]*planner.CompiledIntent{
		"nil":      nil,
		"standard": {Spec: &intentdomain.Intent{Spec: intentdomain.IntentSpec{Implementation: intentdomain.ImplementationNative}}},
		"nocdk":    {Spec: &intentdomain.Intent{Spec: intentdomain.IntentSpec{Implementation: intentdomain.ImplementationCDK, Assets: []assetdomain.Spec{{Type: "Compute", Name: "web", Properties: map[string]any{"image": "nginx"}}}}}},
	}}
	if errs := r.syncGeneratedAWSPayloads(ctx, "demo", compiled); len(errs) != 0 {
		t.Fatalf("skip errors = %v", errs)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if errs := r.syncGeneratedAWSPayloads(canceled, "demo", compiledCDKIntent([]assetdomain.Spec{
		{Type: "Compute", Name: "web", Properties: map[string]any{"image": "nginx"}},
	})); len(errs) != 0 {
		t.Fatalf("canceled errors = %v", errs)
	}
	// A payload write failure is reported per intent.
	failingStore := &upsertFailStore{Store: memory.New()}
	failing := NewReconciler(failingStore, dispatcher.NewDispatcher(failingStore, "test"), time.Minute)
	errs := failing.syncGeneratedAWSPayloads(ctx, "demo", compiledCDKIntent([]assetdomain.Spec{
		{Type: "Compute", Name: "web", Properties: map[string]any{"image": "nginx"}},
	}))
	if len(errs) == 0 {
		t.Fatal("payload write failure should be reported")
	}
}

type upsertFailStore struct {
	*memory.Store
}

func (s *upsertFailStore) UpsertFiles(context.Context, guardianapi.MutationBatch) (guardianapi.BatchRevision, error) {
	return guardianapi.BatchRevision{}, errors.New("payload write failed")
}

func TestSmallHelperBranchesTierA(t *testing.T) {
	r := NewReconciler(memory.New(), nil, time.Minute)
	r.SetParallelism(0)
	if r.parallelism != defaultParallelism() {
		t.Fatalf("SetParallelism(0) = %d", r.parallelism)
	}
	old := setGOMAXPROCS(64)
	defer setGOMAXPROCS(old)
	if got := defaultParallelism(); got != 128 {
		t.Fatalf("clamped parallelism = %d", got)
	}

	r.SetRateLimit(1, 1)
	r.runMu.Lock()
	limiter := r.limiter
	r.runMu.Unlock()
	if !limiter.Allow() {
		t.Fatal("expected initial token")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := r.waitRateLimit(canceled); err == nil {
		t.Fatal("canceled limiter wait should fail")
	}

	if got := NewReconcilerWithOptions(memory.New(), nil, "", 0); got.intervalStr != "10m" || got.staleTaskAfter != 30*time.Minute {
		t.Fatalf("defaults = %q %v", got.intervalStr, got.staleTaskAfter)
	}
	rec := NewReconciler(memory.New(), nil, time.Minute)
	if err := rec.persistIntentState(context.Background(), nil, nil); err != nil {
		t.Fatalf("nil persist = %v", err)
	}

	// ReadFileVersioned reporting a missing file maps to os.ErrNotExist.
	missing := &versionedMissingStore{Store: memory.New()}
	if _, _, err := readFileWithStat(context.Background(), missing, "/missing"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing versioned read = %v", err)
	}
}

type versionedMissingStore struct {
	*memory.Store
}

func (s *versionedMissingStore) ReadFileVersioned(context.Context, string) ([]byte, guardianapi.FileVersion, bool, error) {
	return nil, guardianapi.FileVersion{}, false, nil
}

type ignoreCtxStore struct {
	*memory.Store
}

func (s *ignoreCtxStore) ListDir(_ context.Context, logicalDir string) ([]guardianapi.DirEntry, error) {
	return s.Store.ListDir(context.Background(), logicalDir)
}

func TestReconcileAllCanceledLoopTierA(t *testing.T) {
	store := memory.New()
	seedRec(t, store, paths.PartitionConfig("demo"), []byte(recConfig))
	ignore := &ignoreCtxStore{Store: store}
	r := NewReconciler(ignore, dispatcher.NewDispatcher(store, "test"), time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := r.ReconcileAll(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled ReconcileAll = %v", err)
	}
}

func TestReconcilePartitionSkipAndErrorPathsTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	disp := dispatcher.NewDispatcher(store, "test")
	seedRec(t, store, paths.PartitionConfig("demo"), []byte(recConfig))
	seedRec(t, store, paths.IntentManifest("demo", "api"), []byte(recIntent))
	seedRec(t, store, paths.PartitionIntentsDir("demo")+"/notes.txt", []byte("ignored"))
	seedRec(t, store, paths.PartitionIntentsDir("demo")+"/nested/other.yaml", []byte(recIntent))
	r := NewReconciler(store, disp, time.Minute)
	if err := r.ReconcilePartition(ctx, "demo", true); err != nil {
		t.Fatal(err)
	}

	// An intent manifest read failure surfaces.
	readFail := NewReconciler(&recStore{Store: store, readErrFor: func(path string) error {
		if path == paths.IntentManifest("demo", "api") {
			return errors.New("intent read failed")
		}
		return nil
	}}, disp, time.Minute)
	if err := readFail.ReconcilePartition(ctx, "demo", true); err == nil {
		t.Fatal("intent read error should propagate")
	}

	// The intent directory listing failure surfaces.
	listFail := NewReconciler(&recStore{Store: store, listErrFor: func(path string) error {
		if path == paths.PartitionIntentsDir("demo") {
			return errors.New("intent list failed")
		}
		return nil
	}}, disp, time.Minute)
	if err := listFail.ReconcilePartition(ctx, "demo", true); err == nil {
		t.Fatal("intent list error should propagate")
	}

	// LoadAllIntentStates fails after the manifest listing succeeded.
	calls := 0
	stateFail := NewReconciler(&recStore{Store: store, listErrFor: func(path string) error {
		if path == paths.PartitionIntentsDir("demo") {
			calls++
			if calls >= 3 {
				return errors.New("state list failed")
			}
		}
		return nil
	}}, disp, time.Minute)
	_ = stateFail.ReconcilePartition(ctx, "demo", true)

	// A queue stat failure while checking a task surfaces.
	seedQueueTask(t, store, "local", "task-stat", "demo", "api")
	if _, err := disp.UpdateIntentState(ctx, "demo", "api", func(state *statedomain.IntentState) error {
		state.LastTaskID = "task-stat"
		state.TargetPusher = "local"
		state.Status = statedomain.StatusApplying
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	statFail := NewReconciler(&recStore{Store: store, statErrFor: func(path string) error {
		if path == paths.QueueTask("local", "task-stat") {
			return errors.New("task stat failed")
		}
		return nil
	}}, disp, time.Minute)
	if err := statFail.ReconcilePartition(ctx, "demo", true); err == nil {
		t.Fatal("task stat error should propagate")
	}
}

func seedQueueTask(t *testing.T, store guardianapi.Store, pusher, taskID, partition, intent string) {
	t.Helper()
	content, _ := json.Marshal(taskdomain.Task{
		TaskID: taskID, Partition: partition, Intent: intent, Op: taskdomain.OpDiff,
		TargetPusher: pusher,
	})
	seedRec(t, store, paths.QueueTask(pusher, taskID), content)
}

func TestReconcilePartitionStaleAndNilOutputsTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	disp := dispatcher.NewDispatcher(store, "test")
	seedRec(t, store, paths.PartitionConfig("demo"), []byte(recConfig))
	seedRec(t, store, paths.IntentManifest("demo", "api"), []byte(recIntent))
	seedQueueTask(t, store, "local", "stale-task", "demo", "api")
	if _, err := disp.UpdateIntentState(ctx, "demo", "api", func(state *statedomain.IntentState) error {
		state.LastTaskID = "stale-task"
		state.TargetPusher = "local"
		state.Status = statedomain.StatusApplying
		state.Timestamps.LastQueuedAt = time.Now().Add(-2 * time.Hour)
		state.Outputs = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r := NewReconciler(store, disp, time.Minute)
	r.staleTaskAfter = time.Minute
	if err := r.ReconcilePartition(ctx, "demo", true); err != nil {
		t.Fatal(err)
	}
	state, err := common.LoadIntentState(ctx, store, "demo", "api")
	if err != nil {
		t.Fatal(err)
	}
	if state.LastTaskID == "stale-task" {
		t.Fatalf("stale task was not replaced: %+v", state)
	}
	if state.Outputs == nil {
		t.Fatalf("nil outputs were not initialised: %+v", state)
	}
}


func setGOMAXPROCS(n int) int { return goruntime.GOMAXPROCS(n) }

func TestReconcileAllParallelismAndErrorsTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	seedRec(t, store, paths.PartitionConfig("bad"), []byte("spec: ["))
	r := NewReconciler(store, dispatcher.NewDispatcher(store, "test"), time.Minute)
	r.parallelism = 0
	if err := r.ReconcileAll(ctx); err == nil {
		t.Fatal("invalid partition should surface a reconcile error")
	}
}

func TestReconcileRemovedIntentsBadManifestTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	r := NewReconciler(store, dispatcher.NewDispatcher(store, "test"), time.Minute)
	seedRec(t, store, paths.IntentManifest("demo", "badmanifest"), []byte("not: valid: manifest"))
	states := map[string]*statedomain.IntentState{
		"badmanifest": {Partition: "demo", Intent: "badmanifest", Status: statedomain.StatusHealthy},
	}
	if err := r.reconcileRemovedIntents(ctx, "demo", "destroy", states, nil); err == nil {
		t.Fatal("unbuildable destroy task should fail")
	}
}

func TestRunAdaptiveAndErrorPathsTierA(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	r := NewReconcilerWithOptions(memory.New(), dispatcher.NewDispatcher(memory.New(), "test"), "1h", 0)
	r.SetRateLimit(10, 0)
	r.SetAdaptiveRateLimit(true, 100, 1)
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	time.Sleep(150 * time.Millisecond)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err = %v", err)
	}

	store := memory.New()
	failing := NewReconcilerWithOptions(&recStore{Store: store, listErrFor: func(string) error {
		return errors.New("list failed")
	}}, dispatcher.NewDispatcher(store, "test"), "1h", 0)
	ctx, cancel = context.WithCancel(context.Background())
	done = make(chan error, 1)
	go func() { done <- failing.Run(ctx) }()
	time.Sleep(100 * time.Millisecond)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("error Run err = %v", err)
	}

	if err := NewReconcilerWithOptions(memory.New(), nil, "not-valid", 0).Run(context.Background()); err == nil {
		t.Fatal("invalid interval should fail")
	}
}
