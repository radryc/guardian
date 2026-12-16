package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"os"
	goruntime "runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/radryc/guardian/internal/clock"
	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	intentdomain "github.com/radryc/guardian/internal/domain/intent"
	statedomain "github.com/radryc/guardian/internal/domain/state"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/orchestrator/common"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/internal/pusher/registry"
	supplychainpkg "github.com/radryc/guardian/internal/supplychain"
	"github.com/radryc/guardian/internal/telemetry"
	"github.com/radryc/guardian/pkg/guardianapi"
	sc "github.com/radryc/monofs/pkg/supplychain"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	metricapi "go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

const runtimeScope = "guardian.pusher.runtime"

type runtimeInstrumentSet struct {
	taskCounter  metricapi.Int64Counter
	failCounter  metricapi.Int64Counter
	inFlight     metricapi.Int64UpDownCounter
	duration     metricapi.Float64Histogram
	pollDuration metricapi.Float64Histogram
}

var (
	runtimeMetricsOnce     sync.Once
	runtimeInstrumentCache runtimeInstrumentSet
)

type Runtime struct {
	QueuePath               string
	WorkerID                string
	PrincipalID             string
	Store                   guardianapi.Store
	Registry                *registry.Registry
	PollInterval            time.Duration
	UnclaimedTaskRetryDelay time.Duration
	// MaxConcurrency bounds how many claimed tasks execute at once. Zero selects
	// a CPU-derived default; values are clamped to [1, 128].
	MaxConcurrency int
	// TaskTimeout bounds a single task execution (including driver retries).
	// Zero disables the timeout. Keep it below the control-plane stale-task
	// timeout so the pusher can write a failure result before Guardian treats
	// the task as dead and queues a replacement.
	TaskTimeout time.Duration
	// ShardIndex/ShardCount let multiple replicas of the same pusher split a
	// queue by task-ID hash. ShardCount <= 1 disables sharding.
	ShardIndex int
	ShardCount int
	CanHandle  func(*taskdomain.Task) bool
	// Clock overrides time.Now for tests; nil uses the system clock.
	Clock clock.Clock
	// SupplyChain verifies image attestations during CHECK. When nil the
	// runtime builds one from the environment on the first image CHECK; an
	// unconfigured environment leaves CHECK unchanged.
	SupplyChain *supplychainpkg.Checker
	supplyOnce  sync.Once

	retryMu          sync.Mutex
	nextClaimAttempt map[string]time.Time

	observableOnce     sync.Once
	observableReg      metricapi.Registration
	observedQueueDepth atomic.Int64
	observedRetry      atomic.Int64
	observedDiscovered atomic.Int64
	activeClaims       atomic.Int64
}

func (r *Runtime) now() time.Time {
	return clock.Or(r.Clock).Now().UTC()
}

// supplyChainChecker lazily builds the checker from the environment so pusher
// binaries do not each need wiring code.
func (r *Runtime) supplyChainChecker() *supplychainpkg.Checker {
	r.supplyOnce.Do(func() {
		if r.SupplyChain == nil {
			r.SupplyChain = supplychainpkg.FromEnv()
		}
	})
	return r.SupplyChain
}

// checkSupplyChain verifies an ImageBuild asset when supply-chain checking is
// enabled. It returns checked=false when the asset is not an image or has no
// reference/output yet.
func (r *Runtime) checkSupplyChain(ctx context.Context, partition string, asset taskdomain.AbstractAsset, outputs map[string]string) (supplychainpkg.Result, bool, error) {
	checker := r.supplyChainChecker()
	if checker == nil {
		return supplychainpkg.Result{}, false, nil
	}
	var imageRef, digest, repo string
	switch asset.Type {
	case assetdomain.TypeImageBuild:
		imageRef = strings.TrimSpace(outputs[asset.Name+".imageRef"])
		digest = strings.TrimSpace(outputs[asset.Name+".imageDigest"])
		if value, ok := asset.Properties["repository"].(string); ok {
			repo = strings.TrimSpace(value)
		}
	case assetdomain.TypeCompute:
		if value, ok := asset.Properties["image"].(string); ok {
			imageRef = strings.TrimSpace(value)
		}
		digest = strings.TrimSpace(outputs[asset.Name+".imageDigest"])
	default:
		return supplychainpkg.Result{}, false, nil
	}
	if imageRef == "" && digest == "" {
		return supplychainpkg.Result{}, false, nil
	}
	if strings.Contains(imageRef, "${") {
		// The image reference is still a template; CHECK cannot resolve a
		// subject. A later reconcile (after application) will.
		return supplychainpkg.Result{}, false, nil
	}
	// A digest embedded in the reference is more precise than the tag. The
	// repository is derived from the reference so an ImageBuild and the
	// Compute that deploys it resolve the same attestation.
	if idx := strings.Index(imageRef, "@sha256:"); idx >= 0 && digest == "" {
		digest = imageRef[idx+1:]
	}
	if repo == "" {
		repo = imageRepository(imageRef)
	}
	if repo == "" {
		repo = asset.Name
	}
	result, err := checker.Check(ctx, r.Store, supplychainpkg.Input{
		Partition: partition, Repository: repo, ImageRef: imageRef, Digest: digest,
	})
	if err != nil {
		return result, true, err
	}
	return result, true, nil
}

// imageRepository strips a tag or digest from an image reference, keeping the
// registry and repository path.
func imageRepository(ref string) string {
	ref = strings.TrimSpace(ref)
	if idx := strings.Index(ref, "@"); idx >= 0 {
		ref = ref[:idx]
	}
	slash := strings.LastIndex(ref, "/")
	if colon := strings.LastIndex(ref, ":"); colon > slash {
		ref = ref[:colon]
	}
	return strings.TrimSpace(ref)
}

func imageLabel(outputs map[string]string, assetName string) string {
	if value := strings.TrimSpace(outputs[assetName+".imageDigest"]); value != "" {
		return value
	}
	if value := strings.TrimSpace(outputs[assetName+".imageRef"]); value != "" {
		return value
	}
	return assetName
}

func (r *Runtime) Run(ctx context.Context) error {
	if r.Store == nil {
		return fmt.Errorf("runtime store is required")
	}
	if r.Registry == nil {
		return fmt.Errorf("runtime registry is required")
	}
	if r.PollInterval <= 0 {
		r.PollInterval = 5 * time.Second
	}
	r.registerObservableMetrics()
	defer r.shutdownObservableMetrics()

	if err := r.processPending(ctx); err != nil {
		if errors.Is(err, context.Canceled) {
			return err
		}
		log.Printf("[Pusher] error on initial queue scan (will retry): %v", err)
	}

	var watchCh <-chan guardianapi.ChangeEvent
	if ws, ok := r.Store.(guardianapi.WatchStore); ok && strings.TrimSpace(r.QueuePath) != "" {
		if ch, err := ws.Watch(ctx, []string{r.QueuePath}); err == nil {
			watchCh = ch
		}
	}

	ticker := time.NewTicker(r.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ev, ok := <-watchCh:
			if !ok {
				watchCh = nil
				continue
			}
			if ev.Type == guardianapi.ChangeDeleted {
				continue
			}
			if err := r.processPending(ctx); err != nil {
				if errors.Is(err, context.Canceled) {
					return err
				}
				log.Printf("[Pusher] error processing queue on watch event: %v", err)
			}
		case <-ticker.C:
			if err := r.processPending(ctx); err != nil {
				if errors.Is(err, context.Canceled) {
					return err
				}
				log.Printf("[Pusher] error processing queue (will retry in %s): %v", r.PollInterval, err)
			}
		}
	}
}

func (r *Runtime) ProcessPending(ctx context.Context) error {
	return r.processPending(ctx)
}

func (r *Runtime) tryClaimTask(ctx context.Context, taskID string) (*taskdomain.Task, bool, error) {
	t, _, _, claimed, err := r.tryClaimTaskWithLease(ctx, taskID)
	return t, claimed, err
}

func (r *Runtime) tryClaimTaskWithLease(ctx context.Context, taskID string) (*taskdomain.Task, taskdomain.ClaimFile, string, bool, error) {
	pusher := strings.TrimPrefix(strings.TrimPrefix(r.QueuePath, paths.QueueRoot()), "/")
	ready, err := r.taskReadyToClaim(ctx, pusher, taskID)
	if err != nil {
		return nil, taskdomain.ClaimFile{}, "", false, err
	}
	if !ready {
		return nil, taskdomain.ClaimFile{}, "", false, nil
	}
	taskPath := strings.TrimSuffix(r.QueuePath, "/") + "/" + taskID + ".json"
	raw, err := r.Store.ReadFile(ctx, taskPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, taskdomain.ClaimFile{}, "", false, nil
		}
		return nil, taskdomain.ClaimFile{}, "", false, err
	}
	var t taskdomain.Task
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, taskdomain.ClaimFile{}, "", false, fmt.Errorf("decode task %s: %w", taskID, err)
	}
	if r.CanHandle != nil && !r.CanHandle(&t) {
		return nil, taskdomain.ClaimFile{}, "", false, nil
	}

	claim := taskdomain.ClaimFile{
		TaskID:       taskID,
		WorkerID:     r.WorkerID,
		ClaimedAt:    r.now().UTC(),
		LeaseSeconds: int((5 * time.Minute).Seconds()),
	}
	claimContent, err := json.MarshalIndent(claim, "", "  ")
	if err != nil {
		return nil, taskdomain.ClaimFile{}, "", false, err
	}

	principalID := strings.TrimSpace(r.PrincipalID)
	if principalID == "" {
		principalID = r.WorkerID
	}
	rev, err := r.Store.UpsertFiles(ctx, guardianapi.MutationBatch{
		Writes: []guardianapi.PathWrite{{
			LogicalPath:       paths.QueueClaim(pusher, taskID),
			Content:           claimContent,
			ExpectedVersionID: "absent",
		}},
		Context: guardianapi.MutationContext{PrincipalID: principalID, Reason: "claim task"},
	})
	if err != nil {
		if errors.Is(err, guardianapi.ErrConflict) {
			return nil, taskdomain.ClaimFile{}, "", false, nil
		}
		return nil, taskdomain.ClaimFile{}, "", false, err
	}
	versionID := ""
	if len(rev.Files) > 0 {
		versionID = rev.Files[0].VersionID
	}
	return &t, claim, versionID, true, nil
}

func (r *Runtime) startClaimHeartbeat(ctx context.Context, pusher string, claim taskdomain.ClaimFile, initialVersionID string) func() {
	if pusher == "" || claim.TaskID == "" || claim.LeaseSeconds <= 0 {
		return func() {}
	}
	interval := time.Duration(claim.LeaseSeconds) * time.Second / 3
	if interval < time.Second {
		interval = time.Second
	}
	hbCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		versionID := initialVersionID
		principalID := strings.TrimSpace(r.PrincipalID)
		if principalID == "" {
			principalID = r.WorkerID
		}
		claimPath := paths.QueueClaim(pusher, claim.TaskID)
		for {
			select {
			case <-hbCtx.Done():
				return
			case <-ticker.C:
				claim.ClaimedAt = r.now().UTC()
				content, err := json.MarshalIndent(claim, "", "  ")
				if err != nil {
					continue
				}
				rev, err := r.Store.UpsertFiles(hbCtx, guardianapi.MutationBatch{
					Writes: []guardianapi.PathWrite{{
						LogicalPath:       claimPath,
						Content:           content,
						ExpectedVersionID: versionID,
					}},
					Context: guardianapi.MutationContext{
						PrincipalID:   principalID,
						Reason:        "renew task claim lease",
						CorrelationID: claim.TaskID,
					},
				})
				if err != nil {
					return
				}
				if len(rev.Files) > 0 && rev.Files[0].VersionID != "" {
					versionID = rev.Files[0].VersionID
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func (r *Runtime) taskReadyToClaim(ctx context.Context, pusher, taskID string) (bool, error) {
	if pusher == "" || taskID == "" {
		return false, nil
	}
	if done, err := pathExists(ctx, r.Store, paths.QueueResult(pusher, taskID)); err != nil {
		return false, err
	} else if done {
		return false, nil
	}

	claimPath := paths.QueueClaim(pusher, taskID)
	raw, err := r.Store.ReadFile(ctx, claimPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return true, nil
		}
		return false, err
	}
	var claim taskdomain.ClaimFile
	if err := json.Unmarshal(raw, &claim); err != nil {
		return false, fmt.Errorf("decode claim %s: %w", taskID, err)
	}
	if !claimExpired(claim, r.now().UTC()) {
		return false, nil
	}
	info, err := r.Store.Stat(ctx, claimPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return true, nil
		}
		return false, err
	}

	principalID := strings.TrimSpace(r.PrincipalID)
	if principalID == "" {
		principalID = r.WorkerID
	}
	_, err = r.Store.DeletePaths(ctx, guardianapi.DeleteBatch{
		Deletes: []guardianapi.PathDelete{{
			LogicalPath:       claimPath,
			ExpectedVersionID: info.VersionID,
		}},
		Context: guardianapi.MutationContext{
			PrincipalID:   principalID,
			Reason:        "release expired claim",
			CorrelationID: taskID,
		},
	})
	if err != nil {
		if errors.Is(err, guardianapi.ErrConflict) || errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func claimExpired(claim taskdomain.ClaimFile, now time.Time) bool {
	if claim.ClaimedAt.IsZero() || claim.LeaseSeconds <= 0 {
		return false
	}
	return now.After(claim.ClaimedAt.Add(time.Duration(claim.LeaseSeconds) * time.Second))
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

func (r *Runtime) writeResult(ctx context.Context, result *taskdomain.TaskResult) error {
	content, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	pusher := result.Pusher
	principalID := strings.TrimSpace(r.PrincipalID)
	if principalID == "" {
		principalID = r.WorkerID
	}
	_, err = r.Store.UpsertFiles(ctx, guardianapi.MutationBatch{
		Writes: []guardianapi.PathWrite{{
			LogicalPath: paths.QueueResult(pusher, result.TaskID),
			Content:     content,
		}},
		Context: guardianapi.MutationContext{PrincipalID: principalID, Reason: "write result", CorrelationID: result.TaskID},
	})
	return err
}

func (r *Runtime) processPending(ctx context.Context) error {
	started := r.now()
	defer func() {
		runtimeInstruments().pollDuration.Record(ctx, time.Since(started).Seconds(), metricapi.WithAttributes(r.runtimeObservableAttributes()...))
	}()
	entries, err := r.Store.ListDir(ctx, r.QueuePath)
	if err != nil {
		return err
	}
	pusher := strings.TrimPrefix(strings.TrimPrefix(r.QueuePath, paths.QueueRoot()), "/")
	activeTaskIDs := make(map[string]struct{}, len(entries))
	scanAt := r.now()
	pending := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir || !strings.HasSuffix(entry.Name, ".json") || strings.HasPrefix(entry.Name, ".") {
			continue
		}
		taskID := strings.TrimSuffix(entry.Name, ".json")
		activeTaskIDs[taskID] = struct{}{}
		if !r.ownsTask(taskID) {
			continue
		}
		if !r.shouldAttemptClaim(taskID, scanAt) {
			continue
		}
		pending = append(pending, taskID)
	}
	if len(pending) > 0 {
		r.runTaskWorkers(ctx, pusher, pending, scanAt)
	}
	r.pruneClaimRetry(activeTaskIDs)
	r.refreshObservableMetrics(len(pending), len(entries))
	return nil
}

// refreshObservableMetrics publishes the latest queue state to the async
// instrument callbacks. The queue/retry values are gauges, so replacing them
// prevents double counting when a poll re-observes the same tasks.
func (r *Runtime) refreshObservableMetrics(pending, scanned int) {
	r.observedQueueDepth.Store(int64(pending))
	r.observedDiscovered.Add(int64(scanned))
	r.retryMu.Lock()
	r.observedRetry.Store(int64(len(r.nextClaimAttempt)))
	r.retryMu.Unlock()
}

// runtimeObservableAttributes is the bounded label set shared by queue and
// worker instruments.
func (r *Runtime) runtimeObservableAttributes() []attribute.KeyValue {
	attrs := []attribute.KeyValue{attribute.String("guardian.worker.id", r.WorkerID)}
	if r.ShardCount > 1 {
		attrs = append(attrs,
			attribute.Int("guardian.shard.index", r.ShardIndex),
			attribute.Int("guardian.shard.count", r.ShardCount),
		)
	}
	return attrs
}

// registerObservableMetrics creates async instruments backed by Runtime state.
// The SDK invokes the callback whenever metrics are collected.
func (r *Runtime) registerObservableMetrics() {
	r.observableOnce.Do(func() {
		meter := otel.Meter(runtimeScope)
		attrs := metricapi.WithAttributes(r.runtimeObservableAttributes()...)
		queueDepth, err := meter.Int64ObservableGauge(
			"guardian.pusher.queue.depth",
			metricapi.WithDescription("Tasks currently eligible for this worker."),
		)
		if err != nil {
			return
		}
		retryBacklog, err := meter.Int64ObservableGauge(
			"guardian.pusher.claim.retry_backlog",
			metricapi.WithDescription("Claim attempts waiting for a retry delay."),
		)
		if err != nil {
			return
		}
		scanned, err := meter.Int64ObservableCounter(
			"guardian.pusher.tasks.scanned",
			metricapi.WithDescription("Total queue entries scanned by this worker."),
		)
		if err != nil {
			return
		}
		concurrency, err := meter.Int64ObservableGauge(
			"guardian.pusher.worker.concurrency",
			metricapi.WithDescription("Maximum task workers for this runtime."),
		)
		if err != nil {
			return
		}
		activeClaims, err := meter.Int64ObservableUpDownCounter(
			"guardian.pusher.active_claims",
			metricapi.WithDescription("Task claims currently held by this worker."),
		)
		if err != nil {
			return
		}
		registration, err := meter.RegisterCallback(func(_ context.Context, observer metricapi.Observer) error {
			observer.ObserveInt64(queueDepth, r.observedQueueDepth.Load(), attrs)
			observer.ObserveInt64(retryBacklog, r.observedRetry.Load(), attrs)
			observer.ObserveInt64(scanned, r.observedDiscovered.Load(), attrs)
			observer.ObserveInt64(concurrency, int64(r.concurrency()), attrs)
			observer.ObserveInt64(activeClaims, r.activeClaims.Load(), attrs)
			return nil
		}, queueDepth, retryBacklog, scanned, concurrency, activeClaims)
		if err != nil {
			return
		}
		r.observableReg = registration
	})
}

func (r *Runtime) shutdownObservableMetrics() {
	if r.observableReg != nil {
		_ = r.observableReg.Unregister()
		r.observableReg = nil
	}
}

// runTaskWorkers claims and executes the given tasks on a bounded worker pool so
// a slow asset no longer blocks every other task in the queue. Calls within a
// single processPending are serialised by the polling loop.
func (r *Runtime) runTaskWorkers(ctx context.Context, pusher string, taskIDs []string, scanAt time.Time) {
	workers := r.concurrency()
	if workers > len(taskIDs) {
		workers = len(taskIDs)
	}
	if workers < 1 {
		workers = 1
	}
	tasks := make(chan string)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for taskID := range tasks {
				r.processTaskEntry(ctx, pusher, taskID, scanAt)
			}
		}()
	}
	for _, taskID := range taskIDs {
		select {
		case tasks <- taskID:
		case <-ctx.Done():
			close(tasks)
			wg.Wait()
			return
		}
	}
	close(tasks)
	wg.Wait()
}

func (r *Runtime) processTaskEntry(ctx context.Context, pusher, taskID string, scanAt time.Time) {
	t, claim, claimVersionID, claimed, err := r.tryClaimTaskWithLease(ctx, taskID)
	if err != nil {
		log.Printf("[Pusher] Error trying to claim task %s: %v", taskID, err)
		return
	}
	if !claimed {
		// Task already has a result file and is awaiting control-plane cleanup.
		// Do not emit a noisy warning in this expected completion window.
		if completed, err := pathExists(ctx, r.Store, paths.QueueResult(pusher, taskID)); err == nil && completed {
			r.forgetClaimRetry(taskID)
			return
		}
		r.scheduleClaimRetry(taskID, scanAt)
		log.Printf("[Pusher] Task %s was not claimed (maybe locked or not ready).", taskID)
		return
	}
	r.forgetClaimRetry(taskID)
	log.Printf("[Pusher] Successfully claimed task %s! op=%s partition=%s intent=%s assets=%d Executing...",
		taskID, t.Op, t.Partition, t.Intent, len(t.Assets))
	r.activeClaims.Add(1)
	defer r.activeClaims.Add(-1)
	stopHeartbeat := r.startClaimHeartbeat(ctx, pusher, claim, claimVersionID)
	taskCtx := ctx
	cancel := func() {}
	if r.TaskTimeout > 0 {
		taskCtx, cancel = context.WithTimeout(ctx, r.TaskTimeout)
	}
	result := r.executeTask(taskCtx, t)
	timedOut := taskCtx.Err() == context.DeadlineExceeded
	cancel()
	stopHeartbeat()
	if timedOut {
		log.Printf("[Pusher] Task %s exceeded task timeout %s; cancelling", taskID, r.TaskTimeout)
		result = taskTimeoutResult(t, r.TaskTimeout)
	}
	redactTaskResultSecrets(t, result)
	changed := []string{}
	if result.Drift != nil {
		changed = result.Drift.ChangedAssets
	}
	log.Printf("[Pusher] Task %s execution finished. op=%s partition=%s intent=%s status=%v changed=%v",
		taskID, t.Op, t.Partition, t.Intent, result.Status, changed)
	if err := r.writeResult(ctx, result); err != nil {
		log.Printf("[Pusher] Error writing result for task %s: %v", taskID, err)
	}
}

// taskTimeoutResult builds a failed result when a task exceeds TaskTimeout.
// It replaces whatever the driver returned, so a driver that ignores context
// cancellation cannot report success after the deadline.
func taskTimeoutResult(t *taskdomain.Task, timeout time.Duration) *taskdomain.TaskResult {
	msg := fmt.Sprintf("task exceeded timeout %s", timeout)
	return &taskdomain.TaskResult{
		APIVersion: "guardian/v1alpha1",
		Kind:       "TaskResult",
		TaskID:     t.TaskID,
		Op:         t.Op,
		Partition:  t.Partition,
		Intent:     t.Intent,
		Pusher:     t.TargetPusher,
		Status:     taskdomain.ResultFailed,
		Error:      &msg,
		Logs:       []taskdomain.LogEntry{logEntry("error", "", msg)},
		FinishedAt: time.Now().UTC(),
	}
}

// redactTaskResultSecrets removes plaintext Secret asset values from the
// result before it is written to the store. valueHash and secretRef are kept so
// drift detection can still work without persisting the secret.
func redactTaskResultSecrets(t *taskdomain.Task, result *taskdomain.TaskResult) {
	if t == nil || result == nil {
		return
	}
	names := t.SecretAssetNames()
	if len(names) == 0 {
		return
	}
	secrets := make([]string, 0, len(names)+1)
	for _, name := range names {
		if value := result.Outputs[name+".value"]; strings.TrimSpace(value) != "" {
			secrets = append(secrets, value)
		}
	}
	if value := result.Outputs["value"]; strings.TrimSpace(value) != "" {
		secrets = append(secrets, value)
	}
	result.Outputs = taskdomain.RedactSecretOutputs(t, result.Outputs)
	if len(secrets) == 0 {
		return
	}
	for i := range result.Logs {
		result.Logs[i].Message = taskdomain.RedactSecretStrings([]string{result.Logs[i].Message}, secrets)[0]
	}
	if result.Error != nil {
		redacted := taskdomain.RedactSecretStrings([]string{*result.Error}, secrets)[0]
		result.Error = &redacted
	}
}

// concurrency returns the effective worker count, clamped to a sane range.
func (r *Runtime) concurrency() int {
	n := r.MaxConcurrency
	if n <= 0 {
		n = goruntime.GOMAXPROCS(0) * 2
	}
	if n < 1 {
		n = 1
	}
	if n > 128 {
		n = 128
	}
	return n
}

// ownsTask reports whether this replica is responsible for taskID when sharded.
func (r *Runtime) ownsTask(taskID string) bool {
	if r.ShardCount <= 1 {
		return true
	}
	shard := r.ShardIndex % r.ShardCount
	if shard < 0 {
		shard += r.ShardCount
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(taskID))
	return int(h.Sum32()%uint32(r.ShardCount)) == shard
}

func (r *Runtime) shouldAttemptClaim(taskID string, now time.Time) bool {
	if r.UnclaimedTaskRetryDelay <= 0 || taskID == "" {
		return true
	}
	r.retryMu.Lock()
	defer r.retryMu.Unlock()
	if len(r.nextClaimAttempt) == 0 {
		return true
	}
	nextAttempt, ok := r.nextClaimAttempt[taskID]
	if !ok {
		return true
	}
	if now.Before(nextAttempt) {
		return false
	}
	delete(r.nextClaimAttempt, taskID)
	return true
}

func (r *Runtime) scheduleClaimRetry(taskID string, now time.Time) {
	if r.UnclaimedTaskRetryDelay <= 0 || taskID == "" {
		return
	}
	r.retryMu.Lock()
	defer r.retryMu.Unlock()
	if r.nextClaimAttempt == nil {
		r.nextClaimAttempt = make(map[string]time.Time)
	}
	r.nextClaimAttempt[taskID] = now.Add(r.UnclaimedTaskRetryDelay)
}

func (r *Runtime) forgetClaimRetry(taskID string) {
	if r.UnclaimedTaskRetryDelay <= 0 || taskID == "" {
		return
	}
	r.retryMu.Lock()
	defer r.retryMu.Unlock()
	delete(r.nextClaimAttempt, taskID)
}

func (r *Runtime) pruneClaimRetry(activeTaskIDs map[string]struct{}) {
	if r.UnclaimedTaskRetryDelay <= 0 || len(activeTaskIDs) == 0 {
		return
	}
	r.retryMu.Lock()
	defer r.retryMu.Unlock()
	for taskID := range r.nextClaimAttempt {
		if _, ok := activeTaskIDs[taskID]; ok {
			continue
		}
		delete(r.nextClaimAttempt, taskID)
	}
}

func (r *Runtime) executeTask(ctx context.Context, t *taskdomain.Task) *taskdomain.TaskResult {
	attrs := runtimeTaskAttributes(t, r.WorkerID)
	instruments := runtimeInstruments()
	instruments.taskCounter.Add(ctx, 1, metricapi.WithAttributes(attrs...))
	instruments.inFlight.Add(ctx, 1, metricapi.WithAttributes(attrs...))
	// Every task gets its own trace even if the run-loop context was derived
	// from a long-lived span (for example an auto-instrumented streaming call
	// held in goroutine-local storage). Without this, a leaked span merges
	// every task executed by the process into one ever-growing trace.
	ctx, span := otel.Tracer(runtimeScope).Start(ctx, "guardian.pusher.task.execute",
		trace.WithNewRoot(),
		trace.WithAttributes(attrs...),
	)
	span.AddEvent("guardian.task.input", trace.WithAttributes(
		attribute.String("guardian.task.input_json", runtimeTaskTraceJSON(t, r.WorkerID)),
	))
	startedAt := r.now()
	telemetry.EmitInfo(ctx, runtimeScope, fmt.Sprintf("executing %s task %s for %s/%s", strings.ToLower(string(t.Op)), t.TaskID, t.Partition, t.Intent))
	defer func() {
		instruments.duration.Record(ctx, time.Since(startedAt).Seconds(), metricapi.WithAttributes(attrs...))
		instruments.inFlight.Add(ctx, -1, metricapi.WithAttributes(attrs...))
		span.End()
	}()

	result := &taskdomain.TaskResult{
		APIVersion: "guardian/v1alpha1",
		Kind:       "TaskResult",
		TaskID:     t.TaskID,
		Op:         t.Op,
		Partition:  t.Partition,
		Intent:     t.Intent,
		Pusher:     t.TargetPusher,
		FinishedAt: r.now().UTC(),
	}
	result.Logs = append(result.Logs, logEntry("info", "", "starting "+string(t.Op)+" task"))

	fail := func(err error) *taskdomain.TaskResult {
		instruments.failCounter.Add(ctx, 1, metricapi.WithAttributes(attrs...))
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		telemetry.EmitError(ctx, runtimeScope, fmt.Sprintf("task %s failed: %v", t.TaskID, err))
		msg := err.Error()
		result.Status = taskdomain.ResultFailed
		result.Error = &msg
		result.Logs = append(result.Logs, logEntry("error", "", msg))
		result.FinishedAt = r.now().UTC()
		annotateRuntimeTaskResultSpan(span, result)
		return result
	}

	assets := t.Assets
	priorOutputs := t.PriorOutputs
	if priorOutputs == nil {
		// Tasks queued by an older control plane (or built directly by tests)
		// carry no snapshot. Take one read at task start so the whole task sees a
		// consistent view, instead of letting each driver re-read live state.
		if state, err := common.LoadIntentState(ctx, r.Store, t.Partition, t.Intent); err == nil {
			priorOutputs = state.Outputs
		}
	}
	if t.IntentType == intentdomain.TypeObserved && t.Op == taskdomain.OpApply {
		return fail(fmt.Errorf("observed intent %s/%s must not receive APPLY tasks", t.Partition, t.Intent))
	}
	if t.Op == taskdomain.OpDestroy {
		reversed := make([]taskdomain.AbstractAsset, len(assets))
		for i := range assets {
			reversed[i] = assets[len(assets)-1-i]
		}
		assets = reversed
	}

	changedAssets := make([]string, 0)
	outputs := map[string]string{}
	var aggregatedHealth *taskdomain.HealthObservation
	var aggregatedApplyReadiness *taskdomain.ApplyReadiness
	assetObservations := map[string]*taskdomain.AssetObservation{}
	var dependencyBlock *dependencyBlockInfo
	assetIndex := make(map[string]taskdomain.AbstractAsset, len(t.Assets))
	for _, taskAsset := range t.Assets {
		assetIndex[taskAsset.Name] = taskAsset
	}
	for _, asset := range assets {
		if t.Op == taskdomain.OpApply {
			if depName, depObservation, depReason, ok := blockingDependency(asset, assetObservations); ok {
				dependencyBlock = &dependencyBlockInfo{
					assetName:      asset.Name,
					dependencyName: depName,
					reason:         depReason,
					observation:    depObservation,
				}
				result.Logs = append(result.Logs, logEntry("warn", asset.Name, fmt.Sprintf("waiting for dependency %s: %s", depName, depReason)))
				break
			}
		}
		driver, ok := r.Registry.Get(asset.Type)
		if !ok {
			return fail(fmt.Errorf("no driver registered for asset type %q", asset.Type))
		}
		assetAttrs := append([]attribute.KeyValue{}, attrs...)
		assetAttrs = append(assetAttrs,
			attribute.String("guardian.asset.name", asset.Name),
			attribute.String("guardian.asset.type", asset.Type),
		)
		assetCtx, assetSpan := otel.Tracer(runtimeScope).Start(ctx, "guardian.asset."+strings.ToLower(string(t.Op)), trace.WithAttributes(assetAttrs...))
		var validateErr error
		if contextValidator, ok := driver.(registry.ContextValidator); ok {
			validateErr = contextValidator.ValidateInContext(asset.Properties, assetIndex)
		} else {
			validateErr = driver.Validate(asset.Properties)
		}
		if validateErr != nil {
			assetSpan.RecordError(validateErr)
			assetSpan.SetStatus(codes.Error, validateErr.Error())
			assetSpan.End()
			return fail(validateErr)
		}
		input := registry.AssetInput{
			PartitionName:   t.Partition,
			IntentName:      t.Intent,
			IntentType:      t.IntentType,
			PusherName:      t.TargetPusher,
			Asset:           asset,
			Assets:          assetIndex,
			AssetVersions:   t.AssetVersions,
			Outputs:         priorOutputs,
			Target:          t.Target,
			Labels:          t.Labels,
			CapacityPoolSet: t.CapacityPoolSet,
			CapacityPool:    t.CapacityPool,
			ReleaseHash:     t.ReleaseHash,
			Store:           r.Store,
			WorkerID:        r.WorkerID,
		}
		result.Logs = append(result.Logs, logEntry("info", asset.Name, strings.ToLower(string(t.Op))+" "+asset.Type+" asset"))
		telemetry.EmitInfo(assetCtx, runtimeScope, fmt.Sprintf("%s %s asset %s", strings.ToLower(string(t.Op)), asset.Type, asset.Name))
		var assetErr error
		switch t.Op {
		case taskdomain.OpCheck:
			if err := driver.Check(assetCtx, input); err != nil {
				assetErr = err
				break
			}
			if scResult, checked, scErr := r.checkSupplyChain(assetCtx, t.Partition, asset, input.Outputs); scErr != nil {
				assetErr = scErr
			} else if checked {
				level := "info"
				switch scResult.Decision.Result {
				case sc.ResultBlock:
					level = "error"
					assetErr = fmt.Errorf("supply-chain policy blocked image %s: %s", imageLabel(input.Outputs, asset.Name), scResult.Message)
				case sc.ResultWarn:
					level = "warn"
					telemetry.EmitWarn(assetCtx, runtimeScope, fmt.Sprintf("supply-chain warning for asset %s: %s", asset.Name, scResult.Message))
				default:
					telemetry.EmitInfo(assetCtx, runtimeScope, fmt.Sprintf("supply-chain verification passed for asset %s", asset.Name))
				}
				result.Logs = append(result.Logs, logEntry(level, asset.Name, "supply-chain: "+scResult.Message))
			}
			if assetErr != nil {
				break
			}
			result.Logs = append(result.Logs, logEntry("info", asset.Name, "check succeeded"))
			telemetry.EmitInfo(assetCtx, runtimeScope, fmt.Sprintf("check succeeded for asset %s", asset.Name))
		case taskdomain.OpDiff:
			drift, err := driver.Diff(assetCtx, input)
			if err != nil {
				assetErr = err
				break
			}
			if observed, ok := driver.(registry.ObservedStateDriver); ok {
				health, readiness, err := observed.ObserveState(assetCtx, input)
				if err != nil {
					assetErr = err
					break
				}
				if observation := buildAssetObservation(health, readiness); observation != nil {
					assetObservations[asset.Name] = observation
				}
				aggregatedHealth = mergeHealthObservation(aggregatedHealth, health, asset.Name)
				aggregatedApplyReadiness = mergeApplyReadiness(aggregatedApplyReadiness, readiness, asset.Name)
			}
			if drift.Status == "Changed" || len(drift.ChangedAssets) > 0 {
				changedAssets = append(changedAssets, drift.ChangedAssets...)
				msg := fmt.Sprintf("drift detected: %s", drift.Summary)
				result.Logs = append(result.Logs, logEntry("warn", asset.Name, msg))
				log.Printf("[Pusher] DRIFT %s/%s asset=%s reason=%q", t.Partition, t.Intent, asset.Name, drift.Summary)
				telemetry.EmitWarn(assetCtx, runtimeScope, fmt.Sprintf("drift detected for asset %s: %s", asset.Name, drift.Summary))
			} else {
				result.Logs = append(result.Logs, logEntry("info", asset.Name, "no drift detected"))
				telemetry.EmitInfo(assetCtx, runtimeScope, fmt.Sprintf("no drift detected for asset %s", asset.Name))
			}
		case taskdomain.OpApply:
			// Verify the image again immediately before mutation. A healthy
			// reconcile can skip CHECK, so APPLY must not rely on an earlier
			// check having run.
			if scResult, checked, scErr := r.checkSupplyChain(assetCtx, t.Partition, asset, input.Outputs); scErr != nil {
				assetErr = scErr
			} else if checked {
				level := "info"
				switch scResult.Decision.Result {
				case sc.ResultBlock:
					level = "error"
					assetErr = fmt.Errorf("supply-chain policy blocked image %s: %s", imageLabel(input.Outputs, asset.Name), scResult.Message)
				case sc.ResultWarn:
					level = "warn"
					telemetry.EmitWarn(assetCtx, runtimeScope, fmt.Sprintf("supply-chain warning for asset %s: %s", asset.Name, scResult.Message))
				default:
					telemetry.EmitInfo(assetCtx, runtimeScope, fmt.Sprintf("supply-chain verification passed for asset %s", asset.Name))
				}
				result.Logs = append(result.Logs, logEntry(level, asset.Name, "supply-chain: "+scResult.Message))
			}
			if assetErr != nil {
				break
			}
			applied, err := driver.Apply(assetCtx, input)
			if err != nil {
				assetErr = err
				break
			}
			if observed, ok := driver.(registry.ObservedStateDriver); ok {
				health, readiness, err := observed.ObserveState(assetCtx, input)
				if err != nil {
					assetErr = err
					break
				}
				if observation := buildAssetObservation(health, readiness); observation != nil {
					assetObservations[asset.Name] = observation
				}
				aggregatedHealth = mergeHealthObservation(aggregatedHealth, health, asset.Name)
				aggregatedApplyReadiness = mergeApplyReadiness(aggregatedApplyReadiness, readiness, asset.Name)
			}
			result.Logs = append(result.Logs, logEntry("info", asset.Name, "apply succeeded"))
			telemetry.EmitInfo(assetCtx, runtimeScope, fmt.Sprintf("apply succeeded for asset %s", asset.Name))
			result.Logs = append(result.Logs, applied.Logs...)
			for key, value := range applied.Outputs {
				if _, exists := outputs[key]; !exists {
					outputs[key] = value
				}
				outputs[asset.Name+"."+key] = value
			}
		case taskdomain.OpDestroy:
			if err := driver.Destroy(assetCtx, input); err != nil {
				assetErr = err
				break
			}
			result.Logs = append(result.Logs, logEntry("info", asset.Name, "destroy succeeded"))
			telemetry.EmitInfo(assetCtx, runtimeScope, fmt.Sprintf("destroy succeeded for asset %s", asset.Name))
		default:
			assetErr = fmt.Errorf("unsupported operation %q", t.Op)
		}
		if assetErr != nil {
			assetSpan.RecordError(assetErr)
			assetSpan.SetStatus(codes.Error, assetErr.Error())
			assetSpan.End()
			return fail(assetErr)
		}
		assetSpan.SetStatus(codes.Ok, "")
		assetSpan.End()
	}

	if dependencyBlock != nil {
		result.Status = taskdomain.ResultSucceeded
		result.Drift = &taskdomain.DriftReport{Status: "Changed", Summary: fmt.Sprintf("asset %s waiting for dependency %s: %s", dependencyBlock.assetName, dependencyBlock.dependencyName, dependencyBlock.reason), ChangedAssets: []string{dependencyBlock.assetName}}
		result.Health = statedomain.CloneHealthObservation(dependencyBlock.observation.Health)
		result.ApplyReadiness = statedomain.CloneApplyReadiness(dependencyBlock.observation.ApplyReadiness)
		if len(outputs) > 0 {
			result.Outputs = outputs
		}
		if len(assetObservations) > 0 {
			result.AssetObservations = assetObservations
		}
		result.FinishedAt = r.now().UTC()
		annotateRuntimeTaskResultSpan(span, result)
		span.SetStatus(codes.Ok, "dependency blocked")
		telemetry.EmitWarn(ctx, runtimeScope, fmt.Sprintf("stopped %s task %s for %s/%s: dependency %s not ready", strings.ToLower(string(t.Op)), t.TaskID, t.Partition, t.Intent, dependencyBlock.dependencyName))
		return result
	}

	result.Status = taskdomain.ResultSucceeded
	if t.Op == taskdomain.OpDiff || t.Op == taskdomain.OpApply {
		driftStatus := "InSync"
		summary := "no drift detected"
		if len(changedAssets) > 0 {
			driftStatus = "Changed"
			summary = fmt.Sprintf("%d asset(s) changed", len(changedAssets))
		}
		result.Drift = &taskdomain.DriftReport{Status: driftStatus, Summary: summary, ChangedAssets: uniqueStrings(changedAssets)}
		result.Health = aggregatedHealth
		result.ApplyReadiness = aggregatedApplyReadiness
		if len(assetObservations) > 0 {
			result.AssetObservations = assetObservations
		}
	}
	if len(outputs) > 0 {
		result.Outputs = outputs
	}
	result.Logs = append(result.Logs, logEntry("info", "", "task completed"))
	result.FinishedAt = r.now().UTC()
	annotateRuntimeTaskResultSpan(span, result)
	span.SetStatus(codes.Ok, "")
	telemetry.EmitInfo(ctx, runtimeScope, fmt.Sprintf("completed %s task %s for %s/%s", strings.ToLower(string(t.Op)), t.TaskID, t.Partition, t.Intent))
	return result
}

func runtimeInstruments() runtimeInstrumentSet {
	runtimeMetricsOnce.Do(func() {
		meter := otel.Meter(runtimeScope)
		runtimeInstrumentCache.taskCounter, _ = meter.Int64Counter("guardian.pusher.task.executions")
		runtimeInstrumentCache.failCounter, _ = meter.Int64Counter("guardian.pusher.task.failures")
		runtimeInstrumentCache.inFlight, _ = meter.Int64UpDownCounter("guardian.pusher.tasks.in_flight")
		runtimeInstrumentCache.duration, _ = meter.Float64Histogram("guardian.pusher.task.duration.seconds", metricapi.WithUnit("s"))
		runtimeInstrumentCache.pollDuration, _ = meter.Float64Histogram("guardian.pusher.poll.duration.seconds", metricapi.WithUnit("s"))
	})
	return runtimeInstrumentCache
}

func runtimeTaskAttributes(t *taskdomain.Task, workerID string) []attribute.KeyValue {
	assetNames := make([]string, 0, len(t.Assets))
	assetTypes := make([]string, 0, len(t.Assets))
	for _, asset := range t.Assets {
		if asset.Name != "" {
			assetNames = append(assetNames, asset.Name)
		}
		if asset.Type != "" {
			assetTypes = append(assetTypes, asset.Type)
		}
	}

	attrs := []attribute.KeyValue{
		attribute.String("guardian.target.partition", t.Partition),
		attribute.String("guardian.target.intent", t.Intent),
		attribute.String("guardian.operation", string(t.Op)),
		attribute.String("guardian.task.id", t.TaskID),
		attribute.Int("guardian.target.asset.count", len(t.Assets)),
	}
	if strings.TrimSpace(workerID) != "" {
		attrs = append(attrs, attribute.String("guardian.worker.id", workerID))
	}
	if t.CorrelationID != "" {
		attrs = append(attrs, attribute.String("guardian.task.correlation_id", t.CorrelationID))
	}
	if t.PartitionRevision != "" {
		attrs = append(attrs, attribute.String("guardian.target.partition.revision", t.PartitionRevision))
	}
	if t.IntentVersionID != "" {
		attrs = append(attrs, attribute.String("guardian.target.intent.version_id", t.IntentVersionID))
	}
	if t.IntentSpecHash != "" {
		attrs = append(attrs, attribute.String("guardian.target.intent.spec_hash", t.IntentSpecHash))
	}
	if t.TargetPusher != "" {
		attrs = append(attrs, attribute.String("guardian.target.pusher", t.TargetPusher))
	}
	if t.Target.Cluster != "" {
		attrs = append(attrs, attribute.String("guardian.target.cluster", t.Target.Cluster))
	}
	if t.Target.Namespace != "" {
		attrs = append(attrs, attribute.String("guardian.target.namespace", t.Target.Namespace))
	}
	if t.Target.Region != "" {
		attrs = append(attrs, attribute.String("guardian.target.region", t.Target.Region))
	}
	if t.Target.Account != "" {
		attrs = append(attrs, attribute.String("guardian.target.account", t.Target.Account))
	}
	if len(assetNames) > 0 {
		attrs = append(attrs, attribute.StringSlice("guardian.target.asset.names", uniqueSortedStrings(assetNames)))
	}
	if len(assetTypes) > 0 {
		attrs = append(attrs, attribute.StringSlice("guardian.target.asset.types", uniqueSortedStrings(assetTypes)))
	}
	return attrs
}

func annotateRuntimeTaskResultSpan(span trace.Span, result *taskdomain.TaskResult) {
	attrs := []attribute.KeyValue{
		attribute.String("guardian.result.status", string(result.Status)),
		attribute.Int("guardian.result.log_count", len(result.Logs)),
	}
	if result.Error != nil && *result.Error != "" {
		attrs = append(attrs, attribute.String("guardian.result.error", *result.Error))
	}
	if result.Drift != nil {
		attrs = append(attrs,
			attribute.String("guardian.result.drift.status", result.Drift.Status),
			attribute.String("guardian.result.drift.summary", result.Drift.Summary),
		)
		if len(result.Drift.ChangedAssets) > 0 {
			attrs = append(attrs, attribute.StringSlice("guardian.result.changed_assets", uniqueSortedStrings(result.Drift.ChangedAssets)))
		}
	}
	if outputKeys := sortedKeys(result.Outputs); len(outputKeys) > 0 {
		attrs = append(attrs, attribute.StringSlice("guardian.result.output_keys", outputKeys))
	}
	span.SetAttributes(attrs...)
	span.AddEvent("guardian.task.result", trace.WithAttributes(
		attribute.String("guardian.task.result_json", runtimeTaskResultTraceJSON(result)),
	))
}

type runtimeTaskTraceSummary struct {
	TaskID            string                         `json:"taskID"`
	CorrelationID     string                         `json:"correlationID,omitempty"`
	WorkerID          string                         `json:"workerID,omitempty"`
	Partition         string                         `json:"partition"`
	Intent            string                         `json:"intent"`
	Operation         taskdomain.Operation           `json:"op"`
	TargetPusher      string                         `json:"targetPusher,omitempty"`
	Target            runtimeTaskTraceTarget         `json:"target,omitempty"`
	PartitionRevision string                         `json:"partitionRevision,omitempty"`
	IntentVersionID   string                         `json:"intentVersionID,omitempty"`
	IntentSpecHash    string                         `json:"intentSpecHash,omitempty"`
	AssetVersionIDs   map[string]string              `json:"assetVersionIDs,omitempty"`
	AssetVersions     map[string]string              `json:"assetVersions,omitempty"`
	Assets            []runtimeTaskTraceAssetSummary `json:"assets,omitempty"`
	CreatedAt         time.Time                      `json:"createdAt,omitempty"`
}

type runtimeTaskTraceTarget struct {
	Cluster   string `json:"cluster,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Region    string `json:"region,omitempty"`
	Account   string `json:"account,omitempty"`
}

type runtimeTaskTraceAssetSummary struct {
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	Version      string   `json:"version,omitempty"`
	DependsOn    []string `json:"dependsOn,omitempty"`
	PayloadKeys  []string `json:"payloadKeys,omitempty"`
	PropertyKeys []string `json:"propertyKeys,omitempty"`
}

type runtimeTaskResultTraceSummary struct {
	TaskID            string                                  `json:"taskID"`
	Status            taskdomain.ResultStatus                 `json:"status"`
	Error             string                                  `json:"error,omitempty"`
	Drift             *taskdomain.DriftReport                 `json:"drift,omitempty"`
	Health            *taskdomain.HealthObservation           `json:"health,omitempty"`
	ApplyReadiness    *taskdomain.ApplyReadiness              `json:"applyReadiness,omitempty"`
	AssetObservations map[string]*taskdomain.AssetObservation `json:"assetObservations,omitempty"`
	OutputKeys        []string                                `json:"outputKeys,omitempty"`
	Logs              []taskdomain.LogEntry                   `json:"logs,omitempty"`
	FinishedAt        time.Time                               `json:"finishedAt"`
}

func runtimeTaskTraceJSON(t *taskdomain.Task, workerID string) string {
	summary := runtimeTaskTraceSummary{
		TaskID:            t.TaskID,
		CorrelationID:     t.CorrelationID,
		WorkerID:          strings.TrimSpace(workerID),
		Partition:         t.Partition,
		Intent:            t.Intent,
		Operation:         t.Op,
		TargetPusher:      t.TargetPusher,
		Target:            runtimeTaskTraceTarget{Cluster: t.Target.Cluster, Namespace: t.Target.Namespace, Region: t.Target.Region, Account: t.Target.Account},
		PartitionRevision: t.PartitionRevision,
		IntentVersionID:   t.IntentVersionID,
		IntentSpecHash:    t.IntentSpecHash,
		AssetVersionIDs:   cloneStringMap(t.AssetVersionIDs),
		AssetVersions:     cloneStringMap(t.AssetVersions),
		Assets:            make([]runtimeTaskTraceAssetSummary, 0, len(t.Assets)),
		CreatedAt:         t.CreatedAt,
	}
	for _, asset := range t.Assets {
		summary.Assets = append(summary.Assets, runtimeTaskTraceAssetSummary{
			Name:         asset.Name,
			Type:         asset.Type,
			Version:      strings.TrimSpace(t.AssetVersions[asset.Name]),
			DependsOn:    append([]string(nil), asset.DependsOn...),
			PayloadKeys:  sortedKeys(asset.Payload),
			PropertyKeys: sortedKeys(asset.Properties),
		})
	}
	return marshalRuntimeTraceJSON(summary)
}

func runtimeTaskResultTraceJSON(result *taskdomain.TaskResult) string {
	summary := runtimeTaskResultTraceSummary{
		TaskID:     result.TaskID,
		Status:     result.Status,
		OutputKeys: sortedKeys(result.Outputs),
		Logs:       append([]taskdomain.LogEntry(nil), result.Logs...),
		FinishedAt: result.FinishedAt,
	}
	if result.Error != nil {
		summary.Error = *result.Error
	}
	if result.Drift != nil {
		driftCopy := *result.Drift
		summary.Drift = &driftCopy
	}
	if result.Health != nil {
		healthCopy := *result.Health
		summary.Health = &healthCopy
	}
	if result.ApplyReadiness != nil {
		readinessCopy := *result.ApplyReadiness
		summary.ApplyReadiness = &readinessCopy
	}
	if len(result.AssetObservations) > 0 {
		summary.AssetObservations = statedomain.CloneAssetObservationMap(result.AssetObservations)
	}
	return marshalRuntimeTraceJSON(summary)
}

func buildAssetObservation(health *taskdomain.HealthObservation, readiness *taskdomain.ApplyReadiness) *taskdomain.AssetObservation {
	if isEmptyHealthObservation(health) && isEmptyApplyReadiness(readiness) {
		return nil
	}
	return &taskdomain.AssetObservation{
		Health:         statedomain.CloneHealthObservation(health),
		ApplyReadiness: statedomain.CloneApplyReadiness(readiness),
	}
}

func isEmptyHealthObservation(observation *taskdomain.HealthObservation) bool {
	return observation == nil || observation.Status == "" || observation.Status == taskdomain.HealthUnknown
}

func isEmptyApplyReadiness(observation *taskdomain.ApplyReadiness) bool {
	return observation == nil || observation.Status == "" || observation.Status == taskdomain.ApplyReadinessUnknown
}

func mergeHealthObservation(current, next *taskdomain.HealthObservation, assetName string) *taskdomain.HealthObservation {
	if next == nil || next.Status == "" || next.Status == taskdomain.HealthUnknown {
		return current
	}
	if current == nil || healthSeverity(next.Status) > healthSeverity(current.Status) {
		return qualifyHealthObservation(next, assetName)
	}
	if current.Summary == "" && next.Summary != "" {
		return qualifyHealthObservation(next, assetName)
	}
	return current
}

func qualifyHealthObservation(observation *taskdomain.HealthObservation, assetName string) *taskdomain.HealthObservation {
	if observation == nil {
		return nil
	}
	copy := *observation
	if assetName != "" && copy.Summary != "" {
		copy.Summary = assetName + ": " + copy.Summary
	}
	return &copy
}

func mergeApplyReadiness(current, next *taskdomain.ApplyReadiness, assetName string) *taskdomain.ApplyReadiness {
	if next == nil || next.Status == "" || next.Status == taskdomain.ApplyReadinessUnknown {
		return current
	}
	if current == nil || applyReadinessSeverity(next.Status) > applyReadinessSeverity(current.Status) {
		return qualifyApplyReadiness(next, assetName)
	}
	if current.Summary == "" && next.Summary != "" {
		return qualifyApplyReadiness(next, assetName)
	}
	return current
}

func qualifyApplyReadiness(observation *taskdomain.ApplyReadiness, assetName string) *taskdomain.ApplyReadiness {
	if observation == nil {
		return nil
	}
	copy := *observation
	if assetName != "" && copy.Summary != "" {
		copy.Summary = assetName + ": " + copy.Summary
	}
	return &copy
}

func healthSeverity(status taskdomain.HealthStatus) int {
	switch status {
	case taskdomain.HealthHealthy:
		return 1
	case taskdomain.HealthDegraded:
		return 2
	case taskdomain.HealthUnhealthy:
		return 3
	default:
		return 0
	}
}

func applyReadinessSeverity(status taskdomain.ApplyReadinessStatus) int {
	switch status {
	case taskdomain.ApplyReadinessReady:
		return 1
	case taskdomain.ApplyReadinessBlocked:
		return 2
	default:
		return 0
	}
}

type dependencyBlockInfo struct {
	assetName      string
	dependencyName string
	reason         string
	observation    *taskdomain.AssetObservation
}

func blockingDependency(asset taskdomain.AbstractAsset, observations map[string]*taskdomain.AssetObservation) (string, *taskdomain.AssetObservation, string, bool) {
	for _, depName := range asset.DependsOn {
		observation := observations[depName]
		if observation == nil {
			continue
		}
		if observation.ApplyReadiness != nil && observation.ApplyReadiness.Status == taskdomain.ApplyReadinessBlocked {
			reason := strings.TrimSpace(observation.ApplyReadiness.Summary)
			if reason == "" {
				reason = "dependency is blocked"
			}
			return depName, observation, reason, true
		}
		if observation.Health != nil && observation.Health.Status != taskdomain.HealthHealthy {
			reason := strings.TrimSpace(observation.Health.Summary)
			if reason == "" {
				reason = "dependency is not healthy"
			}
			return depName, observation, reason, true
		}
	}
	return "", nil, "", false
}

func marshalRuntimeTraceJSON(value any) string {
	payload, err := json.Marshal(value)
	if err == nil {
		return string(payload)
	}
	fallback, fallbackErr := json.Marshal(map[string]string{"marshalError": err.Error()})
	if fallbackErr != nil {
		return `{"marshalError":"unknown"}`
	}
	return string(fallback)
}

func cloneStringMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	clone := make(map[string]string, len(values))
	for key, value := range values {
		clone[key] = value
	}
	return clone
}

func sortedKeys[T any](values map[string]T) []string {
	if len(values) == 0 {
		return nil
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func uniqueSortedStrings(values []string) []string {
	out := uniqueStrings(values)
	sort.Strings(out)
	return out
}

func uniqueStrings(values []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func logEntry(level, asset, message string) taskdomain.LogEntry {
	return taskdomain.LogEntry{
		Timestamp: time.Now().UTC(),
		Level:     level,
		Asset:     asset,
		Message:   message,
	}
}
