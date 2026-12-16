package reconciler

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/radryc/guardian/internal/compiler/manifest"
	"github.com/radryc/guardian/internal/compiler/planner"
	historydomain "github.com/radryc/guardian/internal/domain/history"
	intentdomain "github.com/radryc/guardian/internal/domain/intent"
	partitiondomain "github.com/radryc/guardian/internal/domain/partition"
	releasedomain "github.com/radryc/guardian/internal/domain/release"
	statedomain "github.com/radryc/guardian/internal/domain/state"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/historyquery"
	"github.com/radryc/guardian/internal/keyedmutex"
	"github.com/radryc/guardian/internal/orchestrator/common"
	"github.com/radryc/guardian/internal/orchestrator/dispatcher"
	"github.com/radryc/guardian/internal/paths"
	setstore "github.com/radryc/guardian/internal/sets"
	"github.com/radryc/guardian/internal/telemetry"
	"github.com/radryc/guardian/internal/versioning/revisions"
	"github.com/radryc/guardian/pkg/guardianapi"
	"github.com/reugn/go-quartz/quartz"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	metricapi "go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/time/rate"
)

const reconcilerScope = "guardian.reconciler"

var (
	reconcileMetricsOnce sync.Once
	reconcileCounter     metricapi.Int64Counter
	reconcileFailCounter metricapi.Int64Counter
	reconcileDuration    metricapi.Float64Histogram
)

type Reconciler struct {
	store          guardianapi.Store
	dispatcher     *dispatcher.Dispatcher
	intervalStr    string
	staleTaskAfter time.Duration // tasks older than this are treated as dead and re-queued
	parallelism    int
	rateLimit      float64       // partition reconciles started per second; 0 disables pacing
	rateBurst      int           // token-bucket burst; 0 = parallelism
	limiter        *rate.Limiter // guarded by runMu
	adaptive       bool          // pace from queue backlog instead of a fixed rate
	backlogTarget  int           // outstanding tasks considered healthy
	minRateLimit   float64       // adaptive floor in partitions per second
	currentRate    float64       // current adaptive ceiling applied to the limiter
	partitionLocks *keyedmutex.Locks
	reconcileMu    sync.Mutex // serialises full sweeps so paced runs cannot overlap

	// authorize optionally gates externally-triggered partition reconciles
	// (authz epic E2). nil means allow. It is invoked for ReconcilePartition
	// calls (UI/CLI/watcher) and should permit trusted automation while
	// enforcing maintainer/admin on human-initiated requests.
	authorize func(ctx context.Context, partition string) error

	// guarded by runMu; only non-nil while Run() is executing
	runMu                 sync.Mutex
	pool                  *priorityPool
	scheduler             quartz.Scheduler
	scheduledFingerprints map[string]string // partition → "intervalStr|jitterPct"
	shardIndex            int
	shardCount            int

	cdkMemo *cdkMemo // "partition/intent" → generated-stack fingerprint
}

// SetShardConfig configures deterministic consistent-hash partition sharding
// across active-active guardiand replicas. When shardCount <= 1, this replica
// owns all partitions.
func (r *Reconciler) SetShardConfig(shardIndex, shardCount int) {
	r.runMu.Lock()
	r.shardIndex = shardIndex
	r.shardCount = shardCount
	r.runMu.Unlock()
}

// SetParallelism caps how many partitions may reconcile concurrently. Values
// <= 0 restore the CPU-derived default. It should be called before Run because
// the worker-pool capacity is fixed at startup.
func (r *Reconciler) SetParallelism(n int) {
	if n <= 0 {
		n = defaultParallelism()
	}
	r.runMu.Lock()
	r.parallelism = n
	r.rebuildLimiterLocked()
	r.runMu.Unlock()
}

// SetRateLimit paces partition reconcile starts with a token bucket of
// perSecond tokens. perSecond <= 0 disables pacing (leaving only parallelism as
// the bound); burst <= 0 defaults to 1 (strict pacing). Set an explicit burst
// only if you want to allow an initial batch to start together.
func (r *Reconciler) SetRateLimit(perSecond float64, burst int) {
	r.runMu.Lock()
	r.rateLimit = perSecond
	r.rateBurst = burst
	r.currentRate = perSecond
	r.rebuildLimiterLocked()
	r.runMu.Unlock()
}

// SetAdaptiveRateLimit turns the rate limit into an AIMD controller driven by
// the number of outstanding queue tasks (/.queues/*). It starts at
// ReconcileMinRateLimit and ramps toward the configured ReconcileRateLimit
// while the backlog stays at or below the target, shrinking when it grows.
// minRate <= 0 defaults to rateLimit/10 (floor 0.1); target <= 0 defaults to
// 100 outstanding tasks.
func (r *Reconciler) SetAdaptiveRateLimit(enabled bool, target int, minRate float64) {
	r.runMu.Lock()
	r.adaptive = enabled
	if !enabled {
		r.rebuildLimiterLocked()
		r.runMu.Unlock()
		return
	}
	if r.rateLimit <= 0 {
		r.rateLimit = 1
	}
	if target <= 0 {
		target = 100
	}
	if minRate <= 0 {
		minRate = r.rateLimit / 10
		if minRate < 0.1 {
			minRate = 0.1
		}
	}
	if minRate > r.rateLimit {
		minRate = r.rateLimit
	}
	r.backlogTarget = target
	r.minRateLimit = minRate
	r.currentRate = minRate
	r.rebuildLimiterLocked()
	r.runMu.Unlock()
}

// rebuildLimiterLocked must be called with runMu held.
func (r *Reconciler) rebuildLimiterLocked() {
	limit := r.rateLimit
	if r.adaptive {
		limit = r.currentRate
	}
	burst := r.rateBurst
	if burst <= 0 {
		// Strict pacing by default: a burst equal to parallelism would start
		// every partition at once and defeat the rate limit.
		burst = 1
	}
	if limit <= 0 {
		r.limiter = nil
		return
	}
	if burst < 1 {
		burst = 1
	}
	r.limiter = rate.NewLimiter(rate.Limit(limit), burst)
}

// waitRateLimit blocks until the next reconcile slot is available. It is a
// no-op when pacing is disabled.
func (r *Reconciler) waitRateLimit(ctx context.Context) error {
	r.runMu.Lock()
	limiter := r.limiter
	r.runMu.Unlock()
	if limiter == nil {
		return nil
	}
	return limiter.Wait(ctx)
}

const adaptiveSampleInterval = 10 * time.Second

// runAdaptiveController periodically samples outstanding queue tasks and
// adjusts the pacing rate between minRateLimit and rateLimit.
func (r *Reconciler) runAdaptiveController(ctx context.Context) {
	ticker := time.NewTicker(adaptiveSampleInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.adaptRate(ctx)
		}
	}
}

func (r *Reconciler) adaptRate(ctx context.Context) {
	backlog, err := r.backlogCount(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("reconciler: adaptive backlog sample failed: %v", err)
		}
		return
	}

	r.runMu.Lock()
	defer r.runMu.Unlock()
	if !r.adaptive || r.limiter == nil {
		return
	}
	next := nextAdaptiveRate(r.currentRate, r.minRateLimit, r.rateLimit, backlog, r.backlogTarget)
	if next == r.currentRate {
		return
	}
	r.currentRate = next
	r.limiter.SetLimit(rate.Limit(next))
	log.Printf("reconciler: adaptive rate backlog=%d target=%d rate=%.3f/s", backlog, r.backlogTarget, next)
}

// nextAdaptiveRate applies an AIMD step: shrink multiplicatively when the
// backlog exceeds the target, grow additively while it is below the low
// watermark, otherwise hold steady.
func nextAdaptiveRate(current, minRate, maxRate float64, backlog, target int) float64 {
	if maxRate <= 0 {
		return current
	}
	if minRate < 0 {
		minRate = 0
	}
	if minRate > maxRate {
		minRate = maxRate
	}
	if target <= 0 {
		target = 1
	}
	high := float64(target) * 1.25
	low := float64(target) * 0.75
	switch {
	case float64(backlog) > high:
		current *= 0.7
		if current < minRate {
			current = minRate
		}
	case float64(backlog) < low:
		step := (maxRate - minRate) / 10
		if step <= 0 {
			step = 0.01
		}
		current += step
		if current > maxRate {
			current = maxRate
		}
	}
	return current
}

// backlogCount returns the number of queued tasks that have no result yet
// across all pushers. Tasks with a result file are finished (or orphaned) and
// must not throttle reconciliation; otherwise stale queue artifacts left by a
// past outage keep the adaptive limiter pinned at its floor.
func (r *Reconciler) backlogCount(ctx context.Context) (int, error) {
	entries, err := r.store.ListDir(ctx, paths.QueueRoot())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	total := 0
	for _, entry := range entries {
		if !entry.IsDir {
			continue
		}
		queueEntries, err := r.store.ListDir(ctx, paths.QueueDir(entry.Name))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return total, err
		}
		completed := make(map[string]struct{})
		resultEntries, err := r.store.ListDir(ctx, paths.QueueResultsDir(entry.Name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return total, err
		}
		for _, res := range resultEntries {
			if res.IsDir || !strings.HasSuffix(res.Name, ".json") {
				continue
			}
			completed[strings.TrimSuffix(res.Name, ".json")] = struct{}{}
		}
		for _, q := range queueEntries {
			if q.IsDir || strings.HasPrefix(q.Name, ".") {
				continue
			}
			if !strings.HasSuffix(q.Name, ".json") {
				continue
			}
			taskID := strings.TrimSuffix(q.Name, ".json")
			if _, done := completed[taskID]; done {
				continue
			}
			total++
		}
	}
	return total, nil
}

// OwnsPartition reports whether this Reconciler replica owns partitionName
// under the configured shard ring.
func (r *Reconciler) OwnsPartition(partitionName string) bool {
	r.runMu.Lock()
	idx, count := r.shardIndex, r.shardCount
	r.runMu.Unlock()
	if count <= 1 {
		return true
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(partitionName))
	return int(h.Sum32()%uint32(count)) == idx
}

// SetAuthorizer installs a control-plane authorization hook that gates
// ReconcilePartition. Passing nil disables it (allow all).
func (r *Reconciler) SetAuthorizer(fn func(ctx context.Context, partition string) error) {
	r.runMu.Lock()
	r.authorize = fn
	r.runMu.Unlock()
}

// NewReconciler creates a reconciler using a fixed interval. Suitable for
// tests, CLI, and UI handlers that call ReconcilePartition/ReconcileAll
// directly without running the quartz scheduler.
func NewReconciler(store guardianapi.Store, dispatcher *dispatcher.Dispatcher, interval time.Duration) *Reconciler {
	return NewReconcilerWithOptions(store, dispatcher, interval.String(), 0)
}

// NewReconcilerWithOptions creates a reconciler with a string interval that
// can be either a Go duration ("10m") or a quartz cron expression
// ("0 0/10 * * * ?"). Called from the daemon; intervalStr is validated lazily
// in Run() so that startup errors are reported clearly.
func NewReconcilerWithOptions(store guardianapi.Store, dispatcher *dispatcher.Dispatcher, intervalStr string, staleTaskAfter time.Duration) *Reconciler {
	if intervalStr == "" {
		intervalStr = "10m"
	}
	if staleTaskAfter <= 0 {
		staleTaskAfter = 30 * time.Minute
	}
	return &Reconciler{
		store:                 store,
		dispatcher:            dispatcher,
		intervalStr:           intervalStr,
		staleTaskAfter:        staleTaskAfter,
		parallelism:           defaultParallelism(),
		partitionLocks:        keyedmutex.New(),
		scheduledFingerprints: make(map[string]string),
		cdkMemo:               newCDKMemo(),
	}
}

func (r *Reconciler) Run(ctx context.Context) error {
	// Validate the default trigger before allocating any resources.
	if _, err := parseTrigger(r.intervalStr); err != nil {
		return fmt.Errorf("reconciler: invalid interval: %w", err)
	}

	sched, err := quartz.NewStdScheduler()
	if err != nil {
		return fmt.Errorf("reconciler: create scheduler: %w", err)
	}
	r.runMu.Lock()
	parallelism := r.parallelism
	limiter := r.limiter
	r.runMu.Unlock()
	pool := newPriorityPool(parallelism, limiter)
	pool.start(ctx)

	r.runMu.Lock()
	r.pool = pool
	r.scheduler = sched
	r.scheduledFingerprints = make(map[string]string)
	r.runMu.Unlock()

	defer func() {
		sched.Stop()
		pool.Shutdown()
		r.runMu.Lock()
		r.pool = nil
		r.scheduler = nil
		r.scheduledFingerprints = make(map[string]string)
		r.runMu.Unlock()
	}()

	sched.Start(ctx)
	log.Printf("reconciler: starting with default interval=%s parallelism=%d", r.intervalStr, parallelism)

	r.runMu.Lock()
	adaptive := r.adaptive
	startRate := r.currentRate
	backlogTarget := r.backlogTarget
	r.runMu.Unlock()
	if adaptive {
		go r.runAdaptiveController(ctx)
		log.Printf("reconciler: adaptive rate enabled (start=%.3f/s, backlog target=%d)", startRate, backlogTarget)
	}

	// Initial full reconcile (synchronous) so the daemon is current on startup.
	if err := r.reconcileAll(ctx); err != nil {
		log.Printf("reconciler: initial reconcile error (will retry): %v", err)
	}

	// Set up per-partition quartz jobs based on current partition configs.
	if err := r.syncPartitionSchedules(ctx); err != nil {
		log.Printf("reconciler: initial partition schedule sync error: %v", err)
	}

	// Discovery job: keep partition jobs in sync as partitions are added/removed.
	discoveryDetail := quartz.NewJobDetail(
		&discoveryJob{r: r},
		quartz.NewJobKey("guardian.discovery"),
	)
	if err := sched.ScheduleJob(discoveryDetail, quartz.NewSimpleTrigger(30*time.Second)); err != nil {
		return fmt.Errorf("reconciler: schedule discovery job: %w", err)
	}

	<-ctx.Done()
	return ctx.Err()
}

// ReconcileAll performs a single full reconcile cycle across all partitions.
func (r *Reconciler) ReconcileAll(ctx context.Context) error {
	return r.reconcileAll(ctx)
}

func (r *Reconciler) ReconcilePartition(ctx context.Context, partitionName string, force bool) error {
	if !r.OwnsPartition(partitionName) {
		return nil
	}
	r.runMu.Lock()
	authorizer := r.authorize
	r.runMu.Unlock()
	if authorizer != nil {
		if err := authorizer(ctx, partitionName); err != nil {
			return fmt.Errorf("reconcile %s: %w", partitionName, err)
		}
	}
	unlock := r.partitionLocks.Lock(partitionName)
	defer unlock()
	return r.reconcilePartition(ctx, partitionName, force, false)
}

func (r *Reconciler) ForceApplyPartition(ctx context.Context, partitionName string, force bool) error {
	r.runMu.Lock()
	authorizer := r.authorize
	r.runMu.Unlock()
	if authorizer != nil {
		if err := authorizer(ctx, partitionName); err != nil {
			return fmt.Errorf("reconcile %s: %w", partitionName, err)
		}
	}
	unlock := r.partitionLocks.Lock(partitionName)
	defer unlock()
	return r.reconcilePartition(ctx, partitionName, force, true)
}

func readFileWithStat(ctx context.Context, store guardianapi.ReadStore, logicalPath string) ([]byte, guardianapi.FileInfo, error) {
	content, version, exists, err := store.ReadFileVersioned(ctx, logicalPath)
	if err != nil {
		return nil, guardianapi.FileInfo{}, err
	}
	if !exists {
		return nil, guardianapi.FileInfo{}, os.ErrNotExist
	}
	return content, guardianapi.FileInfo{
		Path:      logicalPath,
		Size:      int64(len(content)),
		VersionID: version.VersionID,
		ModTime:   version.CommittedAt,
	}, nil
}

func (r *Reconciler) reconcilePartition(ctx context.Context, partitionName string, force bool, forceApply bool) error {
	attrs := []attribute.KeyValue{attribute.String("guardian.target.partition", partitionName)}
	count, failures, duration := reconcileInstruments()
	if count != nil {
		count.Add(ctx, 1, metricapi.WithAttributes(attrs...))
	}
	ctx, span := otel.Tracer(reconcilerScope).Start(ctx, "guardian.reconciler.partition", trace.WithAttributes(attrs...))
	startedAt := time.Now()
	telemetry.EmitInfo(ctx, reconcilerScope, fmt.Sprintf("reconciling partition %s", partitionName))
	defer func() {
		if duration != nil {
			duration.Record(ctx, time.Since(startedAt).Seconds(), metricapi.WithAttributes(attrs...))
		}
		span.End()
	}()
	fail := func(err error) error {
		if failures != nil {
			failures.Add(ctx, 1, metricapi.WithAttributes(attrs...))
		}
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		telemetry.EmitError(ctx, reconcilerScope, fmt.Sprintf("reconcile partition %s failed: %v", partitionName, err))
		return err
	}

	configPath := paths.PartitionConfig(partitionName)
	configContent, configInfo, err := readFileWithStat(ctx, r.store, configPath)
	if err != nil {
		return fail(err)
	}

	// A deletion marker short-circuits normal reconciliation: intents are
	// destroyed (or orphaned) and the partition subtree is purged once teardown
	// completes.
	if deletion, derr := loadDeletionRequest(ctx, r.store, partitionName); derr == nil {
		if err := r.reconcilePartitionDeletion(ctx, partitionName, deletion, configContent); err != nil {
			return fail(err)
		}
		span.SetStatus(codes.Ok, "")
		return nil
	} else if !errors.Is(derr, os.ErrNotExist) {
		return fail(derr)
	}

	partitionConfig, parseErr := manifest.ParsePartition(configContent)
	if parseErr != nil {
		return fail(parseErr)
	}
	if !partitionConfig.IsEnabled() {
		// Disabled means "ignore this definition". Do not compile, queue or
		// destroy anything; leave the live assets exactly as they are.
		partitionState := &statedomain.PartitionState{
			APIVersion:        "guardian/v1alpha1",
			Kind:              "PartitionState",
			Partition:         partitionName,
			Status:            "Disabled",
			Summary:           "partition definition is disabled; no reconciliation tasks queued",
			ConfigVersionID:   configInfo.VersionID,
			PartitionRevision: "",
			IntentVersions:    map[string]string{},
			LastCompiledAt:    time.Now().UTC(),
			LastReconciledAt:  time.Now().UTC(),
		}
		if err := r.dispatcher.WritePartitionState(ctx, partitionState); err != nil {
			return fail(err)
		}
		log.Printf("reconciler: partition=%s is disabled (spec.enabled=false); skipping reconciliation", partitionName)
		telemetry.EmitInfo(ctx, reconcilerScope, fmt.Sprintf("partition %s is disabled; skipping reconciliation", partitionName))
		span.SetStatus(codes.Ok, "")
		return nil
	}
	if syncErr := setstore.New(r.store).SyncPartitionConfig(ctx, partitionName, partitionConfig.Spec.Sets, partitionConfig.Spec.PrimarySet); syncErr != nil {
		log.Printf("reconciler: partition=%s virtual set sync error: %v", partitionName, syncErr)
	}

	intentEntries, err := r.store.ListDir(ctx, paths.PartitionIntentsDir(partitionName))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fail(err)
	}
	intentContents := map[string][]byte{}
	intentVersions := map[string]string{}
	intentModTimes := map[string]time.Time{}
	for _, entry := range intentEntries {
		if entry.IsDir || len(entry.Name) < 6 || entry.Name[len(entry.Name)-5:] != ".yaml" {
			continue
		}
		name := entry.Name[:len(entry.Name)-5]
		logicalPath := paths.IntentManifest(partitionName, name)
		content, info, err := readFileWithStat(ctx, r.store, logicalPath)
		if err != nil {
			return fail(err)
		}
		intentContents[name] = content
		intentVersions[name] = info.VersionID
		intentModTimes[name] = info.ModTime
	}

	existingStates, err := common.LoadAllIntentStates(ctx, r.store, partitionName)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fail(err)
	}
	if existingStates == nil {
		existingStates = map[string]*statedomain.IntentState{}
	}

	atlasPoolSets, unreachablePushers, unreachablePools, err := r.loadAtlasPoolSets(ctx, partitionConfig)
	if err != nil {
		return fail(err)
	}
	compiled, err := planner.Compile(ctx, planner.CompileInput{
		PartitionName:      partitionName,
		ConfigContent:      configContent,
		IntentContents:     intentContents,
		IntentVersionIDs:   intentVersions,
		IntentModTimes:     intentModTimes,
		ConfigVersionID:    configInfo.VersionID,
		CurrentOutputs:     common.IntentOutputs(existingStates),
		AtlasPoolSets:      atlasPoolSets,
		UnreachablePushers: unreachablePushers,
		UnreachablePools:   unreachablePools,
	})
	if err != nil {
		partitionState := &statedomain.PartitionState{
			APIVersion:        "guardian/v1alpha1",
			Kind:              "PartitionState",
			Partition:         partitionName,
			Status:            "Invalid",
			ConfigVersionID:   configInfo.VersionID,
			PartitionRevision: "",
			IntentVersions:    map[string]string{},
			LastCompiledAt:    time.Now().UTC(),
			LastReconciledAt:  time.Now().UTC(),
			Errors:            []string{err.Error()},
		}
		if writeErr := r.dispatcher.WritePartitionState(ctx, partitionState); writeErr != nil {
			return fail(fmt.Errorf("compile error: %v; state write error: %w", err, writeErr))
		}
		return fail(err)
	}

	partitionState := &statedomain.PartitionState{
		APIVersion:        "guardian/v1alpha1",
		Kind:              "PartitionState",
		Partition:         partitionName,
		Status:            "Compiled",
		ConfigVersionID:   compiled.ConfigVersionID,
		PartitionRevision: compiled.PartitionRevision,
		IntentVersions:    compiled.IntentVersions,
		LastCompiledAt:    time.Now().UTC(),
		LastReconciledAt:  time.Now().UTC(),
		Errors:            nil,
	}
	if err := r.dispatcher.WritePartitionState(ctx, partitionState); err != nil {
		return fail(err)
	}

	partitionSpec := partitionConfig

	// Manual-mode partitions are inventory-only: compile and write state
	// but do not queue any reconciliation tasks unless explicitly forced.
	if partitionSpec.Spec.Reconciliation.Mode == "manual" && !force {
		log.Printf("reconciler: partition %s is manual mode — compiled only, no tasks queued (use Reconcile Now to force)", partitionName)
		telemetry.EmitInfo(ctx, reconcilerScope, fmt.Sprintf("partition %s is manual mode, skipping reconciliation", partitionName))
		span.SetStatus(codes.Ok, "")
		return nil
	}

	if err := r.reconcileRemovedIntents(ctx, partitionName, partitionSpec.Spec.DeletionPolicy, existingStates, compiled.IntentVersions); err != nil {
		return fail(err)
	}

	// Compile spec.implementation=cdk intents into their generated CDK payload
	// before any task is queued. Generation failures block only that intent.
	generationErrs := r.syncGeneratedAWSPayloads(ctx, partitionName, compiled)

	// Snapshot intent statuses before the loop so that in-loop mutations
	// (e.g. queueing a refresh on a dependency) don't block dependents that
	// already had a healthy dependency at the start of this cycle.
	depsSnapshot := make(map[string]*statedomain.IntentState, len(existingStates))
	for k, v := range existingStates {
		snap := *v
		depsSnapshot[k] = &snap
	}

	outputs := common.IntentOutputs(existingStates)
	for _, name := range compiled.IntentOrder {
		compiledIntent := compiled.Intents[name]
		current := existingStates[name]
		activeTask, err := common.HasActiveTask(ctx, r.store, current)
		if err != nil {
			return fail(err)
		}
		// Treat in-flight task as dead if it has been queued longer than
		// staleTaskAfter — the pusher likely crashed without writing a result.
		if activeTask && current != nil && !current.Timestamps.LastQueuedAt.IsZero() {
			elapsed := time.Since(current.Timestamps.LastQueuedAt)
			if elapsed > r.staleTaskAfter {
				log.Printf("reconciler: partition=%s intent=%s task %s is stale (%v > %v), treating as dead",
					partitionName, name, current.LastTaskID, elapsed.Round(time.Second), r.staleTaskAfter)
				activeTask = false
			}
		}
		var base *statedomain.IntentState
		if current == nil {
			current = &statedomain.IntentState{
				APIVersion: "guardian/v1alpha1",
				Kind:       "IntentState",
				Partition:  partitionName,
				Intent:     name,
				Outputs:    map[string]string{},
			}
		} else {
			// Remember the snapshot this pass started from. Writes below merge
			// onto the latest state so concurrent observation updates survive.
			base = statedomain.CloneIntentState(current)
		}
		current.Locked = compiledIntent.Spec.Spec.Locked
		current.IntentType = compiledIntent.Spec.Spec.IntentType
		current.PartitionMode = partitionSpec.Spec.Reconciliation.Mode
		oldSpecHash := current.IntentSpecHash
		inFlightPusher := current.TargetPusher
		inFlightTaskID := current.LastTaskID
		current.IntentVersionID = compiledIntent.IntentVersionID
		current.IntentSpecHash = compiledIntent.IntentSpecHash
		current.PartitionRevision = compiled.PartitionRevision
		current.TargetPusher = compiledIntent.Spec.Spec.TargetPusher
		current.Target = compiledIntent.Spec.Spec.Target
		current.CapacityPoolSet = compiledIntent.CapacityPoolSet
		current.CapacityTargets = cloneCapacityTargets(compiledIntent.CapacityTargets)
		if len(current.CapacityTargets) > 0 {
			current.Labels = nil
			for _, target := range current.CapacityTargets {
				if target.Home {
					current.Labels = copyStringMap(target.Labels)
					break
				}
			}
		}
		if compiledIntent.OutOfSyncPools != nil {
			current.OutOfSyncPools = map[string]bool{}
			for pool, ok := range compiledIntent.OutOfSyncPools {
				current.OutOfSyncPools[pool] = ok
			}
		}
		current.Joins = append([]string(nil), compiledIntent.Spec.Spec.Joins...)
		current.AssetVersionIDs = copyStringMap(compiledIntent.AssetVersionIDs)
		current.AssetVersions = copyStringMap(compiledIntent.AssetVersions)
		if current.Outputs == nil {
			current.Outputs = map[string]string{}
		}
		// Observed intents are report-only. They never enter the task queue;
		// the Guardian observed collector owns their state transitions. The
		// reconciler only keeps their metadata in sync with the manifest.
		if current.IntentType == intentdomain.TypeObserved {
			if err := r.persistIntentState(ctx, base, current); err != nil {
				return fail(err)
			}
			existingStates[name] = current
			outputs[name] = copyStringMap(current.Outputs)
			continue
		}
		if genErr := generationErrs[name]; genErr != nil {
			current.Status = statedomain.StatusBlocked
			message := "generate CDK stack: " + genErr.Error()
			current.LastError = &message
			if err := r.persistIntentState(ctx, base, current); err != nil {
				return fail(err)
			}
			existingStates[name] = current
			outputs[name] = copyStringMap(current.Outputs)
			continue
		}
		// Determine the spec hash the in-flight task actually carries. State may
		// already have advanced to the compiled hash on an earlier pass while the
		// running task still has the previous spec, which would otherwise hide the
		// change and deadlock the rollout until an operator forces an apply.
		if activeTask {
			if inFlight, loadErr := common.LoadQueueTask(ctx, r.store, inFlightPusher, inFlightTaskID); loadErr == nil && inFlight != nil && inFlight.IntentSpecHash != "" {
				oldSpecHash = inFlight.IntentSpecHash
			}
		}

		if !common.DependenciesHealthy(current, depsSnapshot) {
			log.Printf("reconciler: partition=%s intent=%s blocked (dependencies not healthy)", partitionName, name)
			// Only update state for non-in-flight intents. If the intent is
			// currently tied to an active task, the result-processor
			// owns that state transition. Writing Blocked here with the old
			// LastTaskID would corrupt the result-processor's in-progress work,
			// causing subsequent results to be dropped as stale.
			if !activeTask {
				prevStatus := current.Status
				if current.Status != statedomain.StatusHealthy {
					current.Status = statedomain.StatusBlocked
				}
				if err := r.persistIntentState(ctx, base, current); err != nil {
					return fail(err)
				}
				if current.Status != prevStatus {
					var unhealthyJoins []string
					for _, join := range current.Joins {
						joined := depsSnapshot[join]
						if joined == nil || joined.Status != statedomain.StatusHealthy {
							unhealthyJoins = append(unhealthyJoins, join)
						}
					}
					msg := "Waiting for joined intents to become healthy"
					if len(unhealthyJoins) > 0 {
						msg = "Waiting for " + strings.Join(unhealthyJoins, ", ") + " to become healthy"
					}
					_ = r.dispatcher.WriteEvent(ctx, &historydomain.EventRecord{
						Partition: partitionName,
						Intent:    name,
						Type:      "intent.blocked",
						Message:   msg,
						Details: map[string]string{
							"joins":          strings.Join(current.Joins, ","),
							"unhealthyJoins": strings.Join(unhealthyJoins, ","),
						},
					})
				}
			}
			existingStates[name] = current
			continue
		}
		if !activeTask {
			specHashChanged := oldSpecHash != "" && oldSpecHash != compiledIntent.IntentSpecHash
			specNeedsApply := current.LastAppliedSpecHash != "" && current.LastAppliedSpecHash != compiledIntent.IntentSpecHash
			nextOp := taskdomain.OpDiff
			if forceApply {
				nextOp = taskdomain.OpApply
			} else if specNeedsApply {
				nextOp = taskdomain.OpCheck
			}
			if current.Status == statedomain.StatusDrifted ||
				current.Status == statedomain.StatusApplyFailed ||
				current.Status == statedomain.StatusCheckFailed {
				nextOp = taskdomain.OpCheck
			}
			next, err := common.BuildTask(ctx, r.store, current, nextOp, outputs, forceApply)
			if err != nil {
				log.Printf("reconciler: partition=%s intent=%s build task failed: %v", partitionName, name, err)
				current.Status = statedomain.StatusBlocked
				msg := err.Error()
				current.LastError = &msg
			} else if len(compiledIntent.CapacityTargets) > 0 {
				reachable := planner.ReachableCapacityTargets(compiledIntent.CapacityTargets)
				if len(reachable) == 0 {
					current.Status = statedomain.StatusBlocked
					msg := "capacity poolSet has no reachable pools"
					current.LastError = &msg
				} else {
					current.CapacityTasks = map[string]statedomain.CapacityTaskState{}
					for i, target := range reachable {
						task := next
						if i > 0 {
							task = common.BuildTaskFromExisting(next, nextOp)
							task.PriorOutputs = copyStringMap(next.PriorOutputs)
						}
						common.ApplyCapacityTarget(task, target)
						if i == 0 {
							current.LastTaskID = task.TaskID
							current.TargetPusher = task.TargetPusher
							current.Target = task.Target
							current.Labels = copyStringMap(task.Labels)
						}
						current.CapacityTasks[target.Pool] = statedomain.CapacityTaskState{
							TaskID:    task.TaskID,
							Pusher:    task.TargetPusher,
							Pool:      target.Pool,
							Status:    string(common.QueuedStatus(current.Status, nextOp)),
							UpdatedAt: task.CreatedAt,
						}
						log.Printf("reconciler: partition=%s intent=%s queued %s capacity task=%s pusher=%s pool=%s%s", partitionName, name, nextOp, task.TaskID, task.TargetPusher, target.Pool, rolloutLogSuffix(specHashChanged))
						if err := r.dispatcher.QueueTask(ctx, task); err != nil {
							return fail(err)
						}
					}
					current.Status = common.QueuedStatus(current.Status, nextOp)
					current.LastError = nil
					current.Timestamps.LastQueuedAt = next.CreatedAt
					if nextOp == taskdomain.OpCheck {
						current.Timestamps.LastCheckAt = next.CreatedAt
					} else {
						current.Timestamps.LastDiffAt = next.CreatedAt
					}
				}
			} else {
				log.Printf("reconciler: partition=%s intent=%s queued %s task=%s pusher=%s%s", partitionName, name, nextOp, next.TaskID, next.TargetPusher, rolloutLogSuffix(specHashChanged))
				current.Status = common.QueuedStatus(current.Status, nextOp)
				current.LastTaskID = next.TaskID
				current.LastError = nil
				current.Timestamps.LastQueuedAt = next.CreatedAt
				if nextOp == taskdomain.OpCheck {
					current.Timestamps.LastCheckAt = next.CreatedAt
				} else {
					current.Timestamps.LastDiffAt = next.CreatedAt
				}
				if err := r.dispatcher.QueueTask(ctx, next); err != nil {
					return fail(err)
				}
			}
			// Only write state for non-in-flight intents. The merged update
			// preserves fields owned by the result-processor and the observed
			// collector even if they wrote while this pass was running.
			if err := r.persistIntentState(ctx, base, current); err != nil {
				return fail(err)
			}
		} else if oldSpecHash != "" && oldSpecHash != compiledIntent.IntentSpecHash {
			// Spec changed while task in-flight — cancel old task and queue new one.
			log.Printf("reconciler: partition=%s intent=%s spec changed while task in-flight, re-queuing", partitionName, name)
			nextOp := taskdomain.OpDiff
			if forceApply {
				nextOp = taskdomain.OpApply
			} else if current.LastAppliedSpecHash != "" && current.LastAppliedSpecHash != compiledIntent.IntentSpecHash {
				nextOp = taskdomain.OpCheck
			}
			next, err := common.BuildTask(ctx, r.store, current, nextOp, outputs, false)
			if err != nil {
				return fail(err)
			}
			if len(compiledIntent.CapacityTargets) > 0 {
				reachable := planner.ReachableCapacityTargets(compiledIntent.CapacityTargets)
				if len(reachable) == 0 {
					current.Status = statedomain.StatusBlocked
					msg := "capacity poolSet has no reachable pools"
					current.LastError = &msg
				} else {
					current.CapacityTasks = map[string]statedomain.CapacityTaskState{}
					for i, target := range reachable {
						task := next
						if i > 0 {
							task = common.BuildTaskFromExisting(next, nextOp)
							task.PriorOutputs = copyStringMap(next.PriorOutputs)
						}
						common.ApplyCapacityTarget(task, target)
						if i == 0 {
							current.LastTaskID = task.TaskID
							current.TargetPusher = task.TargetPusher
							current.Target = task.Target
							current.Labels = copyStringMap(task.Labels)
						}
						current.CapacityTasks[target.Pool] = statedomain.CapacityTaskState{
							TaskID:    task.TaskID,
							Pusher:    task.TargetPusher,
							Pool:      target.Pool,
							Status:    string(common.QueuedStatus(current.Status, nextOp)),
							UpdatedAt: task.CreatedAt,
						}
						if err := r.dispatcher.QueueTask(ctx, task); err != nil {
							return fail(err)
						}
					}
					current.Status = common.QueuedStatus(current.Status, nextOp)
					current.LastError = nil
					current.Timestamps.LastQueuedAt = next.CreatedAt
					current.Timestamps.LastDiffAt = next.CreatedAt
				}
			} else {
				current.Status = common.QueuedStatus(current.Status, nextOp)
				current.LastTaskID = next.TaskID
				current.LastError = nil
				current.Timestamps.LastQueuedAt = next.CreatedAt
				current.Timestamps.LastDiffAt = next.CreatedAt
				if err := r.dispatcher.QueueTask(ctx, next); err != nil {
					return fail(err)
				}
			}
			if err := r.persistIntentState(ctx, base, current); err != nil {
				return fail(err)
			}
		}
		existingStates[name] = current
		outputs[name] = copyStringMap(current.Outputs)
	}
	if err := r.recoverReleaseLog(ctx, partitionName, existingStates); err != nil {
		return fail(err)
	}
	span.SetStatus(codes.Ok, "")
	log.Printf("reconciler: partition=%s reconcile complete", partitionName)
	telemetry.EmitInfo(ctx, reconcilerScope, fmt.Sprintf("reconciled partition %s", partitionName))
	r.updateScheduleFromSpec(partitionName, partitionSpec.Spec.Reconciliation.Interval, partitionSpec.Spec.Reconciliation.JitterPercent)
	return nil
}

// persistIntentState atomically merges the changes between base and incoming
// into the latest persisted state. The reconciler loads every intent at the
// start of a partition pass and may write one tens of seconds later; merging
// prevents that write from reverting observations (Resources, LastObservedAt)
// persisted concurrently by the observed collector.
func (r *Reconciler) persistIntentState(ctx context.Context, base, incoming *statedomain.IntentState) error {
	if incoming == nil {
		return nil
	}
	_, err := r.dispatcher.UpdateIntentState(ctx, incoming.Partition, incoming.Intent, func(latest *statedomain.IntentState) error {
		statedomain.MergeIntentState(latest, base, incoming)
		return nil
	})
	return err
}

// recoverReleaseLog re-emits the authoritative partition release log when the
// live intent state is strictly ahead of the log. This catches the failure
// mode where an APPLY succeeded, WriteIntentState landed, but a later write
// (ArchiveDeployment or WriteRelease) failed or its result was dropped as
// stale — leaving the UI to surface the previous release.
//
// Gating on Healthy + non-zero DeploymentRevision ensures we only re-emit
// releases that genuinely came from a successful apply; in-flight intent
// states never overwrite the log.
func (r *Reconciler) recoverReleaseLog(ctx context.Context, partitionName string, states map[string]*statedomain.IntentState) error {
	if len(states) == 0 {
		return nil
	}
	recoveryStart := time.Now().UTC()
	latestByIntent, err := historyquery.LoadLatestDeploymentsForPartition(ctx, r.store, partitionName)
	if err != nil {
		return fmt.Errorf("recover release log: %w", err)
	}
	for name, state := range states {
		if state == nil {
			continue
		}
		if state.Status != statedomain.StatusHealthy {
			continue
		}
		if state.DeploymentRevision == "" {
			continue
		}
		if state.Timestamps.LastApplyAt.IsZero() {
			continue
		}
		existing, ok := latestByIntent[name]
		if ok &&
			existing.DeploymentRevision == state.DeploymentRevision &&
			!existing.CreatedAt.Before(state.Timestamps.LastApplyAt) {
			continue
		}
		relRec := &releasedomain.ReleaseRecord{
			APIVersion:         "guardian/v1alpha1",
			Kind:               "ReleaseRecord",
			DeploymentRevision: state.DeploymentRevision,
			Partition:          state.Partition,
			Intent:             name,
			PartitionRevision:  state.PartitionRevision,
			IntentVersionID:    state.IntentVersionID,
			AssetVersionIDs:    copyStringMap(state.AssetVersionIDs),
			AssetVersions:      copyStringMap(state.AssetVersions),
			TaskIDs:            nil,
			SelfHealing:        state.LastAppliedSpecHash != "" && state.LastAppliedSpecHash == state.IntentSpecHash,
			Outputs:            copyStringMap(state.Outputs),
			CreatedAt:          state.Timestamps.LastApplyAt,
		}
		if err := r.dispatcher.WriteRelease(ctx, relRec); err != nil {
			return fmt.Errorf("recover release log %s/%s: %w", partitionName, name, err)
		}
		telemetry.EmitInfo(ctx, reconcilerScope, fmt.Sprintf("recovered release log for %s/%s at %s", partitionName, name, recoveryStart.Format(time.RFC3339)))
	}
	return nil
}

func (r *Reconciler) reconcileRemovedIntents(ctx context.Context, partitionName, deletionPolicy string, existingStates map[string]*statedomain.IntentState, currentIntents map[string]string) error {
	if existingStates == nil {
		return nil
	}
	names := make([]string, 0, len(existingStates))
	for name := range existingStates {
		names = append(names, name)
	}
	sort.Strings(names)
	policy := normalizedDeletionPolicy(deletionPolicy)
	for _, name := range names {
		if _, ok := currentIntents[name]; ok {
			continue
		}
		state := existingStates[name]
		if state == nil {
			delete(existingStates, name)
			continue
		}
		// Observed intents are report-only: removing one never queues DESTROY.
		// Drop the state and record an event instead.
		if state.IntentType == intentdomain.TypeObserved {
			correlationID := revisions.NewCorrelationID()
			if err := r.dispatcher.DeleteIntentState(ctx, partitionName, name, correlationID, "observed intent removed"); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			delete(existingStates, name)
			if err := r.dispatcher.WriteEvent(ctx, &historydomain.EventRecord{
				Partition:     partitionName,
				Intent:        name,
				Type:          "intent.orphaned",
				Message:       "observed intent removed; no destroy task queued",
				TaskID:        state.LastTaskID,
				CorrelationID: correlationID,
			}); err != nil {
				return err
			}
			continue
		}
		switch policy {
		case "destroy":
			if state.Status == statedomain.StatusDestroying || state.Status == statedomain.StatusDestroyed {
				existingStates[name] = state
				continue
			}
			manifestContent, err := r.loadDeletedIntentManifest(ctx, partitionName, name, state)
			if err != nil {
				if !errors.Is(err, os.ErrNotExist) {
					return err
				}
				// Manifest is gone and was never archived — we can't generate a
				// DESTROY task.  Fall back to orphaning the state so the reconciler
				// is not permanently broken by an unresolvable intent.
				correlationID := revisions.NewCorrelationID()
				if delErr := r.dispatcher.DeleteIntentState(ctx, partitionName, name, correlationID, "destroy policy: manifest unresolvable, orphaning state"); delErr != nil && !errors.Is(delErr, os.ErrNotExist) {
					return delErr
				}
				delete(existingStates, name)
				if evtErr := r.dispatcher.WriteEvent(ctx, &historydomain.EventRecord{
					Partition:     partitionName,
					Intent:        name,
					Type:          "intent.orphaned",
					Message:       "intent removed under destroy policy but manifest is unresolvable; state orphaned",
					TaskID:        state.LastTaskID,
					CorrelationID: correlationID,
				}); evtErr != nil {
					return evtErr
				}
				continue
			}
			next, err := common.BuildTaskFromManifest(state, manifestContent, taskdomain.OpDestroy, common.IntentOutputs(existingStates), false)
			if err != nil {
				return err
			}
			base := statedomain.CloneIntentState(state)
			state.Status = statedomain.StatusDestroying
			state.LastTaskID = next.TaskID
			state.LastError = nil
			state.Timestamps.LastQueuedAt = next.CreatedAt
			state.Timestamps.LastApplyAt = next.CreatedAt
			if err := r.dispatcher.QueueTask(ctx, next); err != nil {
				return err
			}
			if err := r.persistIntentState(ctx, base, state); err != nil {
				return err
			}
			existingStates[name] = state
		default:
			if state.Status == statedomain.StatusDestroying {
				existingStates[name] = state
				continue
			}
			correlationID := revisions.NewCorrelationID()
			if err := r.dispatcher.DeleteIntentState(ctx, partitionName, name, correlationID, "orphan deleted intent state"); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			delete(existingStates, name)
			if err := r.dispatcher.WriteEvent(ctx, &historydomain.EventRecord{
				Partition:     partitionName,
				Intent:        name,
				Type:          "intent.orphaned",
				Message:       "intent removed under orphan deletion policy",
				TaskID:        state.LastTaskID,
				CorrelationID: correlationID,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *Reconciler) loadDeletedIntentManifest(ctx context.Context, partitionName, intentName string, state *statedomain.IntentState) ([]byte, error) {
	logicalPath := paths.IntentManifest(partitionName, intentName)
	if state != nil && state.IntentVersionID != "" {
		version, err := r.store.GetVersion(ctx, logicalPath, state.IntentVersionID)
		if err == nil {
			// A tombstone or a store without retained version content yields an
			// empty body; fall through to the archive/live manifest instead.
			if len(strings.TrimSpace(string(version.Content))) > 0 {
				return version.Content, nil
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	if state != nil && state.DeploymentRevision != "" {
		if content, err := r.store.ReadFile(ctx, paths.ArchiveManifest(partitionName, intentName, state.DeploymentRevision)); err == nil {
			return content, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	// Partition deletion still has the live manifest in place; the removed-intent
	// flow has already deleted it and lands on os.ErrNotExist here.
	return r.store.ReadFile(ctx, logicalPath)
}

func (r *Reconciler) reconcileAll(ctx context.Context) error {
	// A full sweep is expensive and paces partition starts. Serialise sweeps so
	// a startup/reconnect sweep cannot overlap the periodic one and produce a
	// write storm against the state store.
	r.reconcileMu.Lock()
	defer r.reconcileMu.Unlock()

	log.Printf("reconciler: starting full reconcile cycle")
	names, err := r.partitionNames(ctx)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return nil
	}
	r.runMu.Lock()
	workerCount := r.parallelism
	r.runMu.Unlock()
	if workerCount <= 0 {
		workerCount = 1
	}
	if workerCount > len(names) {
		workerCount = len(names)
	}
	partitions := make(chan string)
	errCh := make(chan error, len(names))
	var wg sync.WaitGroup
	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for name := range partitions {
				if ctx.Err() != nil {
					return
				}
				if err := r.waitRateLimit(ctx); err != nil {
					if ctx.Err() != nil {
						return
					}
					log.Printf("reconciler: rate limiter error (continuing): %v", err)
				}
				if err := r.ReconcilePartition(ctx, name, false); err != nil {
					log.Printf("reconciler: partition=%s error (continuing): %v", name, err)
					errCh <- err
				}
			}
		}()
	}
	for _, name := range names {
		select {
		case <-ctx.Done():
			close(partitions)
			wg.Wait()
			return ctx.Err()
		case partitions <- name:
		}
	}
	close(partitions)
	wg.Wait()
	close(errCh)
	var firstErr error
	for err := range errCh {
		if firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (r *Reconciler) partitionNames(ctx context.Context) ([]string, error) {
	entries, err := r.store.ListDir(ctx, paths.PartitionsRoot())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir {
			continue
		}
		if !r.OwnsPartition(entry.Name) {
			continue
		}
		if _, err := r.store.Stat(ctx, paths.PartitionConfig(entry.Name)); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		names = append(names, entry.Name)
	}
	sort.Strings(names)
	return names, nil
}

// ─── Scheduler management ─────────────────────────────────────────────────────

// syncPartitionSchedules reconciles the quartz job registry against the live
// partition list: adds jobs for new partitions, updates jobs whose schedule
// config changed, and removes jobs for deleted partitions.
func (r *Reconciler) syncPartitionSchedules(ctx context.Context) error {
	names, err := r.partitionNames(ctx)
	if err != nil {
		return err
	}
	known := make(map[string]bool, len(names))
	for _, name := range names {
		known[name] = true
		configContent, readErr := r.store.ReadFile(ctx, paths.PartitionConfig(name))
		if readErr != nil {
			log.Printf("reconciler: discovery: partition=%s config read error: %v", name, readErr)
			r.schedulePartitionJob(name, r.intervalStr, 0)
			continue
		}
		partition, parseErr := manifest.ParsePartition(configContent)
		if parseErr != nil {
			log.Printf("reconciler: discovery: partition=%s config parse error: %v", name, parseErr)
			r.schedulePartitionJob(name, r.intervalStr, 0)
			continue
		}
		if !partition.IsEnabled() {
			r.removePartitionJob(name)
			continue
		}
		if err := setstore.New(r.store).SyncPartitionConfig(ctx, name, partition.Spec.Sets, partition.Spec.PrimarySet); err != nil {
			log.Printf("reconciler: discovery: partition=%s virtual set sync error: %v", name, err)
		}
		if partition.Spec.Reconciliation.Mode == "manual" {
			// A deletion-marked partition must keep reconciling until teardown
			// completes, even when normal reconciliation is manual.
			if _, derr := loadDeletionRequest(ctx, r.store, name); derr == nil {
				r.schedulePartitionJob(name, r.intervalStr, 0)
				continue
			}
			r.removePartitionJob(name)
			continue
		}
		intervalStr := r.intervalStr
		if partition.Spec.Reconciliation.Interval != "" {
			intervalStr = partition.Spec.Reconciliation.Interval
		}
		r.schedulePartitionJob(name, intervalStr, partition.Spec.Reconciliation.JitterPercent)
	}

	// Remove jobs for partitions that no longer exist.
	r.runMu.Lock()
	var stale []string
	for name := range r.scheduledFingerprints {
		if !known[name] {
			stale = append(stale, name)
		}
	}
	r.runMu.Unlock()
	for _, name := range stale {
		r.removePartitionJob(name)
		log.Printf("reconciler: discovery: partition=%s removed from schedule (partition deleted)", name)
	}
	return nil
}

// schedulePartitionJob creates or updates the quartz job for a single
// partition. It is a no-op when the schedule fingerprint has not changed and
// the job is already registered.
func (r *Reconciler) schedulePartitionJob(name, effectiveInterval string, jitterPct int) {
	fingerprint := fmt.Sprintf("%s|%d", effectiveInterval, jitterPct)

	r.runMu.Lock()
	sched := r.scheduler
	oldFP := r.scheduledFingerprints[name]
	r.runMu.Unlock()

	if sched == nil {
		return
	}

	jobKey := quartz.NewJobKeyWithGroup(name, "partitions")

	// No-op when fingerprint is unchanged and job is live.
	if fingerprint == oldFP {
		if _, err := sched.GetScheduledJob(jobKey); err == nil {
			return
		}
	}

	_ = sched.DeleteJob(jobKey)

	innerTrigger, err := parseTrigger(effectiveInterval)
	if err != nil {
		log.Printf("reconciler: partition=%s invalid interval %q, falling back to default %s: %v",
			name, effectiveInterval, r.intervalStr, err)
		innerTrigger, _ = parseTrigger(r.intervalStr)
	}

	// Add an initial offset only for simple (interval-based) triggers. Cron
	// triggers are wall-clock-anchored so spreading makes no sense for them.
	var trigger quartz.Trigger = innerTrigger
	if _, isCron := innerTrigger.(*quartz.CronTrigger); !isCron {
		if d := intervalDuration(effectiveInterval); d > 0 {
			if offset := partitionOffset(name, jitterPct, d); offset > 0 {
				trigger = &offsetTrigger{inner: innerTrigger, offset: offset}
			}
		}
	}

	jobDetail := quartz.NewJobDetail(&partitionJob{name: name, r: r}, jobKey)
	if err := sched.ScheduleJob(jobDetail, trigger); err != nil {
		log.Printf("reconciler: partition=%s schedule job error: %v", name, err)
		return
	}

	r.runMu.Lock()
	r.scheduledFingerprints[name] = fingerprint
	r.runMu.Unlock()

	log.Printf("reconciler: partition=%s scheduled with interval=%s jitter=%d%%", name, effectiveInterval, jitterPct)
}

// updateScheduleFromSpec is called at the end of each reconcilePartition run
// to pick up any interval/jitter changes in the partition config.
func (r *Reconciler) updateScheduleFromSpec(name, specInterval string, jitterPct int) {
	r.runMu.Lock()
	pool := r.pool
	r.runMu.Unlock()
	if pool == nil {
		return // not running (CLI / test path)
	}
	intervalStr := r.intervalStr
	if specInterval != "" {
		intervalStr = specInterval
	}
	r.schedulePartitionJob(name, intervalStr, jitterPct)
}

// removePartitionJob deletes a partition's quartz job and clears its fingerprint.
func (r *Reconciler) removePartitionJob(name string) {
	r.runMu.Lock()
	sched := r.scheduler
	delete(r.scheduledFingerprints, name)
	r.runMu.Unlock()
	if sched != nil {
		_ = sched.DeleteJob(quartz.NewJobKeyWithGroup(name, "partitions"))
	}
}

// partitionJobPriority inspects current intent statuses to assign a dispatch
// priority: Critical for active rollouts, High for unhealthy intents, Normal
// otherwise.
func (r *Reconciler) partitionJobPriority(ctx context.Context, partitionName string) priority {
	states, err := common.LoadAllIntentStates(ctx, r.store, partitionName)
	if err != nil {
		return priorityNormal
	}
	result := priorityNormal
	for _, s := range states {
		switch s.Status {
		case statedomain.StatusApplying, statedomain.StatusDestroying:
			return priorityCritical
		case statedomain.StatusDrifted, statedomain.StatusDriftedLocked,
			statedomain.StatusApplyFailed, statedomain.StatusCheckFailed, statedomain.StatusDiffFailed:
			result = priorityHigh
		}
	}
	return result
}

func defaultParallelism() int {
	parallelism := runtime.GOMAXPROCS(0) * 4
	if parallelism < 4 {
		parallelism = 4
	}
	if parallelism > 128 {
		parallelism = 128
	}
	return parallelism
}

func cloneCapacityTargets(in []partitiondomain.CapacityTarget) []partitiondomain.CapacityTarget {
	if len(in) == 0 {
		return nil
	}
	out := make([]partitiondomain.CapacityTarget, len(in))
	for i := range in {
		out[i] = in[i]
		out[i].Labels = copyStringMap(in[i].Labels)
	}
	return out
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

func normalizedDeletionPolicy(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "destroy":
		return "destroy"
	default:
		return "orphan"
	}
}

func rolloutLogSuffix(specHashChanged bool) string {
	if specHashChanged {
		return " rollout"
	}
	return ""
}

func reconcileInstruments() (metricapi.Int64Counter, metricapi.Int64Counter, metricapi.Float64Histogram) {
	reconcileMetricsOnce.Do(func() {
		meter := otel.Meter(reconcilerScope)
		var err error
		reconcileCounter, err = meter.Int64Counter("guardian.reconciler.partition.executions")
		if err != nil {
			telemetry.EmitError(context.Background(), reconcilerScope, fmt.Sprintf("create reconcile counter: %v", err))
		}
		reconcileFailCounter, err = meter.Int64Counter("guardian.reconciler.partition.failures")
		if err != nil {
			telemetry.EmitError(context.Background(), reconcilerScope, fmt.Sprintf("create reconcile fail counter: %v", err))
		}
		reconcileDuration, err = meter.Float64Histogram("guardian.reconciler.partition.duration.seconds", metricapi.WithUnit("s"))
		if err != nil {
			telemetry.EmitError(context.Background(), reconcilerScope, fmt.Sprintf("create reconcile duration histogram: %v", err))
		}
	})
	return reconcileCounter, reconcileFailCounter, reconcileDuration
}
