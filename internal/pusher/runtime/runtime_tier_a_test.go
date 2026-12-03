package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/internal/pusher/drivers"
	"github.com/radryc/guardian/internal/pusher/registry"
	"github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/pkg/guardianapi"
)

type listErrStore struct {
	guardianapi.Store
	err error
}

func (s listErrStore) ListDir(context.Context, string) ([]guardianapi.DirEntry, error) {
	return nil, s.err
}

type closedWatchStore struct {
	guardianapi.Store
}

func (s closedWatchStore) Watch(context.Context, []string) (<-chan guardianapi.ChangeEvent, error) {
	ch := make(chan guardianapi.ChangeEvent)
	close(ch)
	return ch, nil
}

type readErrStore struct {
	guardianapi.Store
	path string
	err  error
}

func (s readErrStore) ReadFile(ctx context.Context, logicalPath string) ([]byte, error) {
	if s.path == "" || logicalPath == s.path {
		return nil, s.err
	}
	return s.Store.ReadFile(ctx, logicalPath)
}

type statErrStore struct {
	guardianapi.Store
	path string
	err  error
}

func (s statErrStore) Stat(ctx context.Context, logicalPath string) (guardianapi.FileInfo, error) {
	if s.path == "" || logicalPath == s.path {
		return guardianapi.FileInfo{}, s.err
	}
	return s.Store.Stat(ctx, logicalPath)
}

type deleteErrStore struct {
	guardianapi.Store
	err error
}

func (s deleteErrStore) DeletePaths(context.Context, guardianapi.DeleteBatch) (guardianapi.BatchRevision, error) {
	return guardianapi.BatchRevision{}, s.err
}

type upsertErrStore struct {
	guardianapi.Store
	err error
}

func (s upsertErrStore) UpsertFiles(context.Context, guardianapi.MutationBatch) (guardianapi.BatchRevision, error) {
	return guardianapi.BatchRevision{}, s.err
}

func waitFor(t *testing.T, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return cond()
}

func seedRuntimeTask(t *testing.T, store *memory.Store, taskID string) {
	t.Helper()
	content, err := json.Marshal(taskdomain.Task{
		APIVersion:   "guardian/v1alpha1",
		Kind:         "Task",
		TaskID:       taskID,
		Partition:    "demo",
		Intent:       "svc",
		Op:           taskdomain.OpApply,
		TargetPusher: "local",
		Assets: []taskdomain.AbstractAsset{{
			Type: "Compute", Name: "web", Properties: map[string]any{"image": "nginx:latest"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{
		Writes: []guardianapi.PathWrite{{LogicalPath: paths.QueueTask("local", taskID), Content: content}},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeRunRequiresStoreAndRegistryTierA(t *testing.T) {
	if err := (&Runtime{}).Run(context.Background()); err == nil {
		t.Fatal("nil store should fail")
	}
	if err := (&Runtime{Store: memory.New()}).Run(context.Background()); err == nil {
		t.Fatal("nil registry should fail")
	}
}

func TestRuntimeRunProcessesWatchAndTickerTierA(t *testing.T) {
	store := memory.New()
	reg := registry.New()
	reg.Register(drivers.NewComputeDriver())
	r := &Runtime{
		QueuePath:    paths.QueueDir("local"),
		WorkerID:     "w1",
		Store:        store,
		Registry:     reg,
		PollInterval: 10 * time.Millisecond,
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()

	seedRuntimeTask(t, store, "task-run")
	if !waitFor(t, func() bool {
		_, err := store.ReadFile(ctx, paths.QueueResult("local", "task-run"))
		return err == nil
	}) {
		t.Fatal("Run did not process the queued task")
	}
	// A delete event is ignored by the loop, and an unrelated write is a no-op
	// scan; neither may stop the loop.
	if _, err := store.DeletePaths(ctx, guardianapi.DeleteBatch{Deletes: []guardianapi.PathDelete{{
		LogicalPath: paths.QueueDir("local") + "/scratch.json",
	}}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err = %v", err)
	}
}

func TestRuntimeRunCanceledInitialScanTierA(t *testing.T) {
	reg := registry.New()
	r := &Runtime{QueuePath: paths.QueueDir("local"), WorkerID: "w1", Store: memory.New(), Registry: reg}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := r.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err = %v", err)
	}
}

func TestRuntimeRunRetriesScanErrorsTierA(t *testing.T) {
	reg := registry.New()
	r := &Runtime{
		QueuePath:    paths.QueueDir("local"),
		WorkerID:     "w1",
		Store:        listErrStore{Store: memory.New(), err: errors.New("scan failed")},
		Registry:     reg,
		PollInterval: 10 * time.Millisecond,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	time.Sleep(40 * time.Millisecond)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err = %v", err)
	}
}

func TestRuntimeRunHandlesClosedWatchTierA(t *testing.T) {
	reg := registry.New()
	r := &Runtime{
		QueuePath:    paths.QueueDir("local"),
		WorkerID:     "w1",
		Store:        closedWatchStore{Store: memory.New()},
		Registry:     reg,
		PollInterval: 10 * time.Millisecond,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	time.Sleep(40 * time.Millisecond)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err = %v", err)
	}
}

func TestRuntimeProcessPendingWrapperTierA(t *testing.T) {
	r := &Runtime{QueuePath: paths.QueueDir("local"), WorkerID: "w1", Store: memory.New(), Registry: registry.New()}
	if err := r.ProcessPending(context.Background()); err != nil {
		t.Fatalf("ProcessPending = %v", err)
	}
	failing := &Runtime{QueuePath: paths.QueueDir("local"), Store: listErrStore{Store: memory.New(), err: errors.New("boom")}}
	if err := failing.ProcessPending(context.Background()); err == nil {
		t.Fatal("ProcessPending should propagate scan errors")
	}
}

func TestClaimExpiryPathAndClaimHelpersTierA(t *testing.T) {
	now := time.Now().UTC()
	if claimExpired(taskdomain.ClaimFile{}, now) {
		t.Fatal("zero claim should not be expired")
	}
	if claimExpired(taskdomain.ClaimFile{ClaimedAt: now, LeaseSeconds: 0}, now) {
		t.Fatal("claim without lease should not be expired")
	}
	if claimExpired(taskdomain.ClaimFile{ClaimedAt: now, LeaseSeconds: 60}, now) {
		t.Fatal("fresh claim should not be expired")
	}
	if !claimExpired(taskdomain.ClaimFile{ClaimedAt: now.Add(-2 * time.Minute), LeaseSeconds: 30}, now) {
		t.Fatal("old claim should be expired")
	}

	store := memory.New()
	if ok, err := pathExists(context.Background(), store, "/missing"); err != nil || ok {
		t.Fatalf("pathExists missing = %v %v", ok, err)
	}
	if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{Writes: []guardianapi.PathWrite{{
		LogicalPath: "/exists", Content: []byte("x"),
	}}}); err != nil {
		t.Fatal(err)
	}
	if ok, err := pathExists(context.Background(), store, "/exists"); err != nil || !ok {
		t.Fatalf("pathExists existing = %v %v", ok, err)
	}
	if _, err := pathExists(context.Background(), statErrStore{Store: store, path: "/exists", err: errors.New("stat failed")}, "/exists"); err == nil {
		t.Fatal("pathExists should propagate stat errors")
	}
}

func TestTaskReadyToClaimBranchesTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	r := &Runtime{QueuePath: paths.QueueDir("local"), WorkerID: "w1", Store: store}
	if ready, err := r.taskReadyToClaim(ctx, "", "task"); err != nil || ready {
		t.Fatalf("empty pusher = %v %v", ready, err)
	}
	if ready, err := r.taskReadyToClaim(ctx, "local", ""); err != nil || ready {
		t.Fatalf("empty task = %v %v", ready, err)
	}

	writeClaim := func(taskID string, claim taskdomain.ClaimFile) {
		t.Helper()
		content, _ := json.Marshal(claim)
		if _, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{Writes: []guardianapi.PathWrite{{
			LogicalPath: paths.QueueClaim("local", taskID), Content: content,
		}}}); err != nil {
			t.Fatal(err)
		}
	}
	writeClaim("fresh", taskdomain.ClaimFile{TaskID: "fresh", ClaimedAt: time.Now().UTC(), LeaseSeconds: 60})
	if ready, err := r.taskReadyToClaim(ctx, "local", "fresh"); err != nil || ready {
		t.Fatalf("fresh claim = %v %v", ready, err)
	}
	writeClaim("malformed", taskdomain.ClaimFile{})
	if _, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{Writes: []guardianapi.PathWrite{{
		LogicalPath: paths.QueueClaim("local", "malformed"), Content: []byte("{"),
	}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.taskReadyToClaim(ctx, "local", "malformed"); err == nil {
		t.Fatal("malformed claim should fail")
	}

	claimPath := paths.QueueClaim("local", "fresh")
	if _, err := (&Runtime{QueuePath: paths.QueueDir("local"), Store: readErrStore{Store: store, path: claimPath, err: errors.New("read failed")}}).taskReadyToClaim(ctx, "local", "fresh"); err == nil {
		t.Fatal("claim read error should propagate")
	}

	// An expired claim whose stat succeeds but delete conflicts is not ready.
	writeClaim("expired", taskdomain.ClaimFile{TaskID: "expired", ClaimedAt: time.Now().Add(-time.Hour), LeaseSeconds: 30})
	conflict := &Runtime{QueuePath: paths.QueueDir("local"), Store: deleteErrStore{Store: store, err: guardianapi.ErrConflict}}
	if ready, err := conflict.taskReadyToClaim(ctx, "local", "expired"); err != nil || ready {
		t.Fatalf("conflict delete = %v %v", ready, err)
	}
	failing := &Runtime{QueuePath: paths.QueueDir("local"), Store: deleteErrStore{Store: store, err: errors.New("delete failed")}}
	if _, err := failing.taskReadyToClaim(ctx, "local", "expired"); err == nil {
		t.Fatal("delete error should propagate")
	}

	// A stat failure other than not-exist propagates.
	writeClaim("stats", taskdomain.ClaimFile{TaskID: "stats", ClaimedAt: time.Now().Add(-time.Hour), LeaseSeconds: 30})
	statFail := &Runtime{QueuePath: paths.QueueDir("local"), Store: statErrStore{Store: store, path: paths.QueueClaim("local", "stats"), err: errors.New("stat failed")}}
	if _, err := statFail.taskReadyToClaim(ctx, "local", "stats"); err == nil {
		t.Fatal("stat error should propagate")
	}

	// A stat not-exist means the claim vanished and the task is ready.
	statMissing := &Runtime{QueuePath: paths.QueueDir("local"), Store: statErrStore{Store: store, path: paths.QueueClaim("local", "stats"), err: os.ErrNotExist}}
	if ready, err := statMissing.taskReadyToClaim(ctx, "local", "stats"); err != nil || !ready {
		t.Fatalf("missing stat = %v %v", ready, err)
	}
}

func TestTryClaimTaskErrorPathsTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	seedRuntimeTask(t, store, "task-claim")
	r := &Runtime{QueuePath: paths.QueueDir("local"), WorkerID: "w1", Store: store}

	// CanHandle rejects the task without claiming it.
	reject := &Runtime{
		QueuePath: paths.QueueDir("local"), WorkerID: "w1", Store: store,
		CanHandle: func(*taskdomain.Task) bool { return false },
	}
	if task, claimed, err := reject.tryClaimTask(ctx, "task-claim"); err != nil || claimed || task != nil {
		t.Fatalf("can handle false = %+v %v %v", task, claimed, err)
	}

	// Malformed task JSON is an error.
	if _, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{Writes: []guardianapi.PathWrite{{
		LogicalPath: paths.QueueTask("local", "bad"), Content: []byte("{"),
	}}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.tryClaimTask(ctx, "bad"); err == nil {
		t.Fatal("malformed task should fail")
	}

	// A generic task read error propagates.
	readFail := &Runtime{
		QueuePath: paths.QueueDir("local"), WorkerID: "w1",
		Store: readErrStore{Store: store, path: paths.QueueTask("local", "task-claim"), err: errors.New("read failed")},
	}
	if _, _, err := readFail.tryClaimTask(ctx, "task-claim"); err == nil {
		t.Fatal("task read error should propagate")
	}

	// A generic claim write error propagates.
	writeFail := &Runtime{
		QueuePath: paths.QueueDir("local"), WorkerID: "w1",
		Store: upsertErrStore{Store: store, err: errors.New("write failed")},
	}
	if _, _, err := writeFail.tryClaimTask(ctx, "task-claim"); err == nil {
		t.Fatal("claim write error should propagate")
	}
}

func TestWriteResultErrorTierA(t *testing.T) {
	r := &Runtime{WorkerID: "w1", Store: upsertErrStore{Store: memory.New(), err: errors.New("write failed")}}
	if err := r.writeResult(context.Background(), &taskdomain.TaskResult{TaskID: "t", Pusher: "local"}); err == nil {
		t.Fatal("writeResult should propagate store errors")
	}
}

func TestStartClaimHeartbeatTierA(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	r := &Runtime{WorkerID: "w1", Store: store}

	// Guard clauses return a no-op stop function.
	for _, args := range []struct {
		pusher string
		claim  taskdomain.ClaimFile
	}{
		{"", taskdomain.ClaimFile{TaskID: "t", LeaseSeconds: 3}},
		{"local", taskdomain.ClaimFile{LeaseSeconds: 3}},
		{"local", taskdomain.ClaimFile{TaskID: "t", LeaseSeconds: 0}},
	} {
		stop := r.startClaimHeartbeat(ctx, args.pusher, args.claim, "")
		stop()
	}

	claim := taskdomain.ClaimFile{TaskID: "task-hb", WorkerID: "w1", ClaimedAt: time.Now().UTC(), LeaseSeconds: 3}
	stop := r.startClaimHeartbeat(ctx, "local", claim, "")
	if !waitFor(t, func() bool {
		_, err := store.ReadFile(ctx, paths.QueueClaim("local", "task-hb"))
		return err == nil
	}) {
		stop()
		t.Fatal("heartbeat did not renew the claim")
	}
	stop()

	// A renewal write error ends the heartbeat goroutine and stop stays safe.
	failing := &Runtime{WorkerID: "w1", Store: upsertErrStore{Store: memory.New(), err: errors.New("hb failed")}}
	stop = failing.startClaimHeartbeat(ctx, "local", claim, "")
	time.Sleep(1200 * time.Millisecond)
	stop()
}

func TestRuntimeObservationHelpersTierA(t *testing.T) {
	if buildAssetObservation(nil, nil) != nil {
		t.Fatal("empty observations should build nothing")
	}
	if buildAssetObservation(&taskdomain.HealthObservation{Status: taskdomain.HealthUnknown}, &taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessUnknown}) != nil {
		t.Fatal("unknown observations should build nothing")
	}
	observation := buildAssetObservation(&taskdomain.HealthObservation{Status: taskdomain.HealthHealthy}, nil)
	if observation == nil || observation.Health == nil || observation.ApplyReadiness != nil {
		t.Fatalf("observation = %+v", observation)
	}
	if !isEmptyHealthObservation(nil) || !isEmptyHealthObservation(&taskdomain.HealthObservation{}) || !isEmptyHealthObservation(&taskdomain.HealthObservation{Status: taskdomain.HealthUnknown}) {
		t.Fatal("empty health detection")
	}
	if isEmptyHealthObservation(&taskdomain.HealthObservation{Status: taskdomain.HealthHealthy}) {
		t.Fatal("healthy observation reported empty")
	}
	if !isEmptyApplyReadiness(nil) || !isEmptyApplyReadiness(&taskdomain.ApplyReadiness{}) || !isEmptyApplyReadiness(&taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessUnknown}) {
		t.Fatal("empty readiness detection")
	}
	if isEmptyApplyReadiness(&taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessReady}) {
		t.Fatal("ready observation reported empty")
	}

	current := &taskdomain.HealthObservation{Status: taskdomain.HealthDegraded, Summary: "degraded"}
	if got := mergeHealthObservation(current, nil, "a"); got != current {
		t.Fatalf("nil next = %+v", got)
	}
	if got := mergeHealthObservation(current, &taskdomain.HealthObservation{}, "a"); got != current {
		t.Fatalf("empty next = %+v", got)
	}
	if got := mergeHealthObservation(current, &taskdomain.HealthObservation{Status: taskdomain.HealthHealthy}, "a"); got != current {
		t.Fatalf("lower severity = %+v", got)
	}
	higher := mergeHealthObservation(current, &taskdomain.HealthObservation{Status: taskdomain.HealthUnhealthy, Summary: "down"}, "asset")
	if higher.Status != taskdomain.HealthUnhealthy || higher.Summary != "asset: down" {
		t.Fatalf("higher severity = %+v", higher)
	}
	qualified := mergeHealthObservation(nil, &taskdomain.HealthObservation{Status: taskdomain.HealthHealthy, Summary: "ok"}, "asset")
	if qualified.Summary != "asset: ok" {
		t.Fatalf("nil current = %+v", qualified)
	}
	if got := mergeHealthObservation(&taskdomain.HealthObservation{Status: taskdomain.HealthHealthy}, &taskdomain.HealthObservation{Status: taskdomain.HealthHealthy, Summary: "ok"}, "asset"); got.Summary != "asset: ok" {
		t.Fatalf("summary fill = %+v", got)
	}
	if qualifyHealthObservation(nil, "asset") != nil {
		t.Fatal("nil qualify health")
	}

	readiness := &taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessBlocked, Summary: "blocked"}
	if got := mergeApplyReadiness(readiness, nil, "a"); got != readiness {
		t.Fatalf("nil readiness next = %+v", got)
	}
	if got := mergeApplyReadiness(readiness, &taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessUnknown}, "a"); got != readiness {
		t.Fatalf("unknown readiness next = %+v", got)
	}
	if got := mergeApplyReadiness(nil, &taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessReady, Summary: "ready"}, "asset"); got.Summary != "asset: ready" {
		t.Fatalf("nil readiness current = %+v", got)
	}
	if got := mergeApplyReadiness(&taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessReady}, &taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessReady, Summary: "ready"}, "asset"); got.Summary != "asset: ready" {
		t.Fatalf("readiness summary fill = %+v", got)
	}
	if qualifyApplyReadiness(nil, "asset") != nil {
		t.Fatal("nil qualify readiness")
	}

	if healthSeverity(taskdomain.HealthHealthy) != 1 || healthSeverity(taskdomain.HealthDegraded) != 2 ||
		healthSeverity(taskdomain.HealthUnhealthy) != 3 || healthSeverity(taskdomain.HealthUnknown) != 0 {
		t.Fatal("health severity mismatch")
	}
	if applyReadinessSeverity(taskdomain.ApplyReadinessReady) != 1 || applyReadinessSeverity(taskdomain.ApplyReadinessBlocked) != 2 ||
		applyReadinessSeverity(taskdomain.ApplyReadinessUnknown) != 0 {
		t.Fatal("readiness severity mismatch")
	}
}

func TestBlockingDependencyTierA(t *testing.T) {
	asset := taskdomain.AbstractAsset{Name: "app", DependsOn: []string{"missing", "blocked", "unhealthy", "empty", "healthy"}}
	observations := map[string]*taskdomain.AssetObservation{
		"blocked":  {ApplyReadiness: &taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessBlocked, Summary: "db down"}},
		"unhealthy": {Health: &taskdomain.HealthObservation{Status: taskdomain.HealthUnhealthy, Summary: "crashed"}},
		"empty":    {Health: &taskdomain.HealthObservation{Status: taskdomain.HealthUnhealthy}},
		"healthy":  {Health: &taskdomain.HealthObservation{Status: taskdomain.HealthHealthy}, ApplyReadiness: &taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessReady}},
	}
	dep, obs, reason, blocked := blockingDependency(asset, observations)
	if !blocked || dep != "blocked" || obs == nil || reason != "db down" {
		t.Fatalf("blocked dependency = %q %+v %q %v", dep, obs, reason, blocked)
	}
	delete(observations, "blocked")
	dep, _, reason, blocked = blockingDependency(asset, observations)
	if !blocked || dep != "unhealthy" || reason != "crashed" {
		t.Fatalf("unhealthy dependency = %q %q %v", dep, reason, blocked)
	}
	delete(observations, "unhealthy")
	dep, _, reason, blocked = blockingDependency(asset, observations)
	if !blocked || dep != "empty" || reason != "dependency is not healthy" {
		t.Fatalf("empty dependency = %q %q %v", dep, reason, blocked)
	}
	delete(observations, "empty")
	if _, _, _, blocked := blockingDependency(asset, observations); blocked {
		t.Fatal("healthy dependencies should not block")
	}
	if _, _, _, blocked := blockingDependency(taskdomain.AbstractAsset{}, nil); blocked {
		t.Fatal("no dependencies should not block")
	}
}

func TestRuntimeConcurrencyAndRetryHelpersTierA(t *testing.T) {
	if got := (&Runtime{}).concurrency(); got < 1 || got > 128 {
		t.Fatalf("default concurrency = %d", got)
	}
	if got := (&Runtime{MaxConcurrency: -1}).concurrency(); got < 1 || got > 128 {
		t.Fatalf("negative concurrency = %d", got)
	}
	if got := (&Runtime{MaxConcurrency: 500}).concurrency(); got != 128 {
		t.Fatalf("large concurrency = %d", got)
	}
	if got := (&Runtime{MaxConcurrency: 3}).concurrency(); got != 3 {
		t.Fatalf("explicit concurrency = %d", got)
	}

	if !(&Runtime{}).ownsTask("any") {
		t.Fatal("unsharded runtime should own every task")
	}
	sharded := &Runtime{ShardIndex: -1, ShardCount: 4}
	owned := 0
	for i := 0; i < 50; i++ {
		if sharded.ownsTask(string(rune('a' + i))) {
			owned++
		}
	}
	if owned == 0 {
		t.Fatal("negative shard index should still own some tasks")
	}

	r := &Runtime{}
	if !r.shouldAttemptClaim("", time.Now()) || !r.shouldAttemptClaim("task", time.Now()) {
		t.Fatal("unconfigured retry delay should always attempt")
	}
	r.UnclaimedTaskRetryDelay = time.Minute
	if !r.shouldAttemptClaim("task", time.Now()) {
		t.Fatal("empty retry map should attempt")
	}
	now := time.Now()
	r.scheduleClaimRetry("task", now)
	if r.shouldAttemptClaim("task", now.Add(time.Second)) {
		t.Fatal("scheduled retry should suppress early attempts")
	}
	if !r.shouldAttemptClaim("task", now.Add(2*time.Minute)) {
		t.Fatal("retry should fire after the delay")
	}
	if !r.shouldAttemptClaim("other", now) {
		t.Fatal("unknown task should attempt")
	}
	r.scheduleClaimRetry("", now)
	r.forgetClaimRetry("")
	r.scheduleClaimRetry("keep", now)
	r.forgetClaimRetry("keep")
	if _, ok := r.nextClaimAttempt["keep"]; ok {
		t.Fatal("forgetClaimRetry did not delete")
	}
	r.scheduleClaimRetry("stale", now)
	r.pruneClaimRetry(map[string]struct{}{"active": {}})
	if _, ok := r.nextClaimAttempt["stale"]; ok {
		t.Fatal("pruneClaimRetry did not delete inactive retries")
	}
	r.pruneClaimRetry(nil)
	noRetry := &Runtime{}
	noRetry.scheduleClaimRetry("task", now)
	noRetry.pruneClaimRetry(map[string]struct{}{})
}

func TestRuntimeTraceAndCloneHelpersTierA(t *testing.T) {
	if got := marshalRuntimeTraceJSON(map[string]string{"a": "b"}); got != `{"a":"b"}` {
		t.Fatalf("marshal = %q", got)
	}
	if got := marshalRuntimeTraceJSON(func() {}); !strings.Contains(got, "marshalError") {
		t.Fatalf("fallback = %q", got)
	}
	if cloneStringMap(nil) != nil {
		t.Fatal("cloneStringMap nil")
	}
	original := map[string]string{"a": "b"}
	clone := cloneStringMap(original)
	clone["a"] = "changed"
	if original["a"] != "b" {
		t.Fatal("cloneStringMap shared map")
	}
	if sortedKeys(map[string]int{}) != nil {
		t.Fatal("sortedKeys empty")
	}
	keys := sortedKeys(map[string]int{"b": 2, "a": 1})
	if strings.Join(keys, ",") != "a,b" {
		t.Fatalf("sortedKeys = %#v", keys)
	}
	if got := uniqueSortedStrings([]string{"b", "a", "b", ""}); strings.Join(got, ",") != ",a,b" {
		t.Fatalf("uniqueSortedStrings = %#v", got)
	}
}

func TestRedactTaskResultSecretsTierA(t *testing.T) {
	redactTaskResultSecrets(nil, nil)
	redactTaskResultSecrets(&taskdomain.Task{}, nil)
	plain := &taskdomain.Task{Assets: []taskdomain.AbstractAsset{{Type: "Compute", Name: "app"}}}
	result := &taskdomain.TaskResult{Outputs: map[string]string{"value": "plain"}}
	redactTaskResultSecrets(plain, result)
	if result.Outputs["value"] != "plain" {
		t.Fatal("non-secret task should not redact")
	}

	task := &taskdomain.Task{Assets: []taskdomain.AbstractAsset{
		{Type: "Secret", Name: "db"},
		{Type: "Secret", Name: "empty"},
	}}
	secret := "super-secret"
	result = &taskdomain.TaskResult{
		Outputs: map[string]string{
			"db.value":    secret,
			"value":       secret,
			"empty.value": " ",
			"other":       "keep",
		},
		Logs:  []taskdomain.LogEntry{{Message: "connecting with " + secret}},
		Error: stringPtr("failed: " + secret),
	}
	redactTaskResultSecrets(task, result)
	if strings.Contains(result.Logs[0].Message, secret) || strings.Contains(*result.Error, secret) {
		t.Fatalf("plaintext secret leaked: %+v", result)
	}
	if result.Outputs["db.value"] != taskdomain.RedactedValue || result.Outputs["value"] != taskdomain.RedactedValue {
		t.Fatalf("outputs not redacted: %#v", result.Outputs)
	}
	if result.Outputs["other"] != "keep" {
		t.Fatalf("unrelated output changed: %#v", result.Outputs)
	}

	// Outputs without plaintext values leave logs and errors untouched.
	result = &taskdomain.TaskResult{
		Outputs: map[string]string{"db.value": ""},
		Logs:    []taskdomain.LogEntry{{Message: "nothing"}},
	}
	redactTaskResultSecrets(task, result)
	if result.Logs[0].Message != "nothing" {
		t.Fatalf("log changed without secrets: %+v", result.Logs)
	}
}

func stringPtr(value string) *string { return &value }
