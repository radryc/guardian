package ui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/radryc/guardian/internal/cdkgen"
	manifestpkg "github.com/radryc/guardian/internal/compiler/manifest"
	"github.com/radryc/guardian/internal/compiler/planner"
	"github.com/radryc/guardian/internal/compiler/resolver"
	validatorpkg "github.com/radryc/guardian/internal/compiler/validator"
	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	assetdefs "github.com/radryc/guardian/internal/domain/assets"
	historydomain "github.com/radryc/guardian/internal/domain/history"
	intentdomain "github.com/radryc/guardian/internal/domain/intent"
	partitiondomain "github.com/radryc/guardian/internal/domain/partition"
	statedomain "github.com/radryc/guardian/internal/domain/state"
	targetdomain "github.com/radryc/guardian/internal/domain/target"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/historyquery"
	"github.com/radryc/guardian/internal/orchestrator/common"
	"github.com/radryc/guardian/internal/orchestrator/reconciler"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/pkg/guardianapi"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

const uiDataScope = "guardian.ui.data"

type OverviewResponse struct {
	GeneratedAt time.Time          `json:"generatedAt"`
	Summary     DashboardSummary   `json:"summary"`
	Partitions  []PartitionSummary `json:"partitions"`
}

type DashboardSummary struct {
	Partitions        int `json:"partitions"`
	Intents           int `json:"intents"`
	Assets            int `json:"assets"`
	HealthyAssets     int `json:"healthyAssets"`
	AttentionAssets   int `json:"attentionAssets"`
	FailingAssets     int `json:"failingAssets"`
	HealthyIntents    int `json:"healthyIntents"`
	DriftedIntents    int `json:"driftedIntents"`
	FailedIntents     int `json:"failedIntents"`
	ServicesHealthy   int `json:"servicesHealthy"`
	ServicesAttention int `json:"servicesAttention"`
}

type PartitionSummary struct {
	Name          string            `json:"name"`
	Labels        map[string]string `json:"labels,omitempty"`
	Status        string            `json:"status"`
	DisplayStatus string            `json:"displayStatus"`
	Health        string            `json:"health"`
	// Locked is true when any intent in the partition is locked. The sidebar
	// uses it to show a white dot instead of the health color.
	Locked bool `json:"locked,omitempty"`
	// Origin mirrors the partition detail origin (deployed/adopted/observed).
	Origin       string `json:"origin,omitempty"`
	OriginLabel  string `json:"originLabel,omitempty"`
	OriginDetail string `json:"originDetail,omitempty"`
	// LastHealth and LastDisplayStatus reflect the resolved-asset state only
	// (ignoring pending assets). Used in the overview tile so transient
	// "Progressing" flicker is hidden; details still show the live status.
	LastHealth        string    `json:"lastHealth"`
	LastDisplayStatus string    `json:"lastDisplayStatus"`
	DeletionPolicy    string    `json:"deletionPolicy"`
	Reconciliation    string    `json:"reconciliation"`
	IntentCount       int       `json:"intentCount"`
	AssetCount        int       `json:"assetCount"`
	HealthyAssets     int       `json:"healthyAssets"`
	AttentionAssets   int       `json:"attentionAssets"`
	FailingAssets     int       `json:"failingAssets"`
	HealthyIntents    int       `json:"healthyIntents"`
	DriftedIntents    int       `json:"driftedIntents"`
	FailedIntents     int       `json:"failedIntents"`
	ServicesHealthy   int       `json:"servicesHealthy"`
	ServicesAttention int       `json:"servicesAttention"`
	LastReconciledAt  time.Time `json:"lastReconciledAt"`
	LastDeploymentAt  time.Time `json:"lastDeploymentAt"`
	Errors            []string  `json:"errors,omitempty"`
	// RolloutStrategies, RolloutAssets, and RolloutHealthChecks summarize the
	// progressive-delivery configuration so the overview and set views can
	// show which strategy each application uses.
	RolloutStrategies   []string `json:"rolloutStrategies,omitempty"`
	RolloutAssets       int      `json:"rolloutAssets,omitempty"`
	RolloutHealthChecks []string `json:"rolloutHealthChecks,omitempty"`
}

type PartitionDetailResponse struct {
	GeneratedAt   time.Time         `json:"generatedAt"`
	CompilerError string            `json:"compilerError,omitempty"`
	CompilerHint  string            `json:"compilerHint,omitempty"`
	Partition     PartitionDocument `json:"partition"`
	Health        PartitionHealth   `json:"health"`
	Intents       []IntentDocument  `json:"intents"`
	Topology      TopologyData      `json:"topology"`
	RecentEvents  []TimelineEntry   `json:"recentEvents"`
	// Origin summarizes how the partition's desired state is produced:
	// deployed by Guardian (templates), user CDK, adopted existing stack, or
	// observe-only snapshot.
	Origin       string `json:"origin,omitempty"`
	OriginLabel  string `json:"originLabel,omitempty"`
	OriginDetail string `json:"originDetail,omitempty"`
	// Assignments is the partition-scoped ownership view (repos, pushers,
	// canonical paths, warnings).
	Assignments *PartitionAssignments `json:"assignments,omitempty"`
}

type PartitionDocument struct {
	Manifest          partitiondomain.Partition   `json:"manifest"`
	ManifestVersionID string                      `json:"manifestVersionID"`
	State             *statedomain.PartitionState `json:"state,omitempty"`
}

type PartitionHealth struct {
	Status        string          `json:"status"`
	DisplayStatus string          `json:"displayStatus"`
	Summary       string          `json:"summary"`
	Healthy       int             `json:"healthy"`
	Attention     int             `json:"attention"`
	Failing       int             `json:"failing"`
	Pending       int             `json:"pending"`
	Locked        int             `json:"locked"`
	Services      []ServiceHealth `json:"services"`
}

type ServiceHealth struct {
	ID            string    `json:"id"`
	Intent        string    `json:"intent"`
	Asset         string    `json:"asset"`
	Type          string    `json:"type"`
	Status        string    `json:"status"`
	DisplayStatus string    `json:"displayStatus"`
	Summary       string    `json:"summary"`
	Target        string    `json:"target"`
	TaskActive    bool      `json:"taskActive"`
	TaskTimedOut  bool      `json:"taskTimedOut"`
	Ports         []string  `json:"ports,omitempty"`
	Replicas      int       `json:"replicas,omitempty"`
	LastUpdatedAt time.Time `json:"lastUpdatedAt,omitempty"`
}

type IntentDocument struct {
	Name              string                        `json:"name"`
	Manifest          intentdomain.Intent           `json:"manifest"`
	ManifestVersionID string                        `json:"manifestVersionID"`
	State             *statedomain.IntentState      `json:"state,omitempty"`
	ObservedHealth    *taskdomain.HealthObservation `json:"observedHealth,omitempty"`
	ApplyReadiness    *taskdomain.ApplyReadiness    `json:"applyReadiness,omitempty"`
	Status            string                        `json:"status"`
	DisplayStatus     string                        `json:"displayStatus"`
	Health            string                        `json:"health"`
	Summary           string                        `json:"summary"`
	// Origin distinguishes how the desired state is produced: deployed by
	// Guardian from templates, user-authored CDK, adopted existing stack, or
	// observe-only snapshot.
	Origin         string                  `json:"origin,omitempty"`
	OriginLabel    string                  `json:"originLabel,omitempty"`
	OriginDetail   string                  `json:"originDetail,omitempty"`
	TaskActive     bool                    `json:"taskActive"`
	TaskTimedOut   bool                    `json:"taskTimedOut"`
	TargetSummary  string                  `json:"targetSummary"`
	Joined         []string                `json:"joined"`
	Locked         bool                    `json:"locked"`
	Outputs        map[string]string       `json:"outputs,omitempty"`
	OutputHints    []assetdefs.CatalogHint `json:"outputHints,omitempty"`
	Assets         []AssetDocument         `json:"assets"`
	LastDeployment *DeploymentSummary      `json:"lastDeployment,omitempty"`
	LastUpdatedAt  time.Time               `json:"lastUpdatedAt,omitempty"`
}

type AssetDocument struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Version string `json:"version,omitempty"`
	// Synthetic marks assets derived from observation state (for example the
	// per-resource inventory of an observed CloudFormation stack) rather than
	// authored in the intent manifest. Synthetic assets are read-only.
	Synthetic bool `json:"synthetic,omitempty"`
	// Origin records how this asset is applied (generated template, fallback
	// CloudFormation resource, native driver, observed snapshot).
	Origin           string                        `json:"origin,omitempty"`
	OriginLabel      string                        `json:"originLabel,omitempty"`
	Template         string                        `json:"template,omitempty"`
	DependsOn        []string                      `json:"dependsOn"`
	ParentAsset      string                        `json:"parentAsset,omitempty"`
	Relations        []AssetRelation               `json:"relations,omitempty"`
	FlowMetricGroups []string                      `json:"flowMetricGroups,omitempty"`
	FlowState        string                        `json:"flowState,omitempty"`
	FlowSummary      string                        `json:"flowSummary,omitempty"`
	FlowSource       string                        `json:"flowSource,omitempty"`
	FlowUpdatedAt    time.Time                     `json:"flowUpdatedAt,omitempty"`
	ObservedHealth   *taskdomain.HealthObservation `json:"observedHealth,omitempty"`
	ApplyReadiness   *taskdomain.ApplyReadiness    `json:"applyReadiness,omitempty"`
	Status           string                        `json:"status"`
	DisplayStatus    string                        `json:"displayStatus"`
	Health           string                        `json:"health"`
	Summary          string                        `json:"summary"`
	TaskActive       bool                          `json:"taskActive"`
	TaskTimedOut     bool                          `json:"taskTimedOut"`
	Outputs          map[string]string             `json:"outputs,omitempty"`
	QuickFacts       []Fact                        `json:"quickFacts,omitempty"`
	References       []string                      `json:"references,omitempty"`
	Service          bool                          `json:"service"`
	Ports            []string                      `json:"ports,omitempty"`
	Replicas         int                           `json:"replicas,omitempty"`
	Properties       map[string]any                `json:"properties,omitempty"`
	Payload          map[string]string             `json:"payload,omitempty"`
	Hints            []assetdefs.CatalogHint       `json:"hints,omitempty"`
}

type Fact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// AssetRelation is a typed edge from one rendered asset to another. Target is
// an asset name within the same intent.
type AssetRelation struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
	Label  string `json:"label,omitempty"`
}

type DeploymentSummary struct {
	DeploymentRevision string            `json:"deploymentRevision"`
	CreatedAt          time.Time         `json:"createdAt"`
	Target             string            `json:"target"`
	TaskIDs            []string          `json:"taskIDs"`
	Outputs            map[string]string `json:"outputs,omitempty"`
}

type TopologyData struct {
	Partition string         `json:"partition"`
	Nodes     []TopologyNode `json:"nodes"`
	Edges     []TopologyEdge `json:"edges"`
}

type TopologyNode struct {
	ID               string            `json:"id"`
	Label            string            `json:"label"`
	Kind             string            `json:"kind"`
	ParentID         string            `json:"parentID,omitempty"`
	Intent           string            `json:"intent,omitempty"`
	Asset            string            `json:"asset,omitempty"`
	AssetType        string            `json:"assetType,omitempty"`
	Status           string            `json:"status"`
	DisplayStatus    string            `json:"displayStatus"`
	Health           string            `json:"health"`
	FlowState        string            `json:"flowState,omitempty"`
	FlowSource       string            `json:"flowSource,omitempty"`
	FlowUpdatedAt    time.Time         `json:"flowUpdatedAt,omitempty"`
	FlowMetricGroups []string          `json:"flowMetricGroups,omitempty"`
	Level            int               `json:"level"`
	Description      string            `json:"description,omitempty"`
	Meta             map[string]string `json:"meta,omitempty"`
}

type TopologyEdge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Kind  string `json:"kind"`
	Label string `json:"label,omitempty"`
}

type PartitionHistoryResponse struct {
	GeneratedAt time.Time        `json:"generatedAt"`
	Events      []TimelineEntry  `json:"events"`
	Deployments []DeploymentView `json:"deployments"`
}

type PartitionRolloutsResponse struct {
	GeneratedAt time.Time     `json:"generatedAt"`
	Rollouts    []RolloutView `json:"rollouts"`
}

type RolloutView struct {
	DeploymentRevision string             `json:"deploymentRevision"`
	Intent             string             `json:"intent"`
	CreatedAt          time.Time          `json:"createdAt"`
	Target             string             `json:"target"`
	TaskIDs            []string           `json:"taskIDs,omitempty"`
	Current            bool               `json:"current,omitempty"`
	NewIntent          bool               `json:"newIntent,omitempty"`
	SelfHealing        bool               `json:"selfHealing,omitempty"`
	Rollback           bool               `json:"rollback,omitempty"`
	RollbackTo         string             `json:"rollbackTo,omitempty"`
	RollbackReason     string             `json:"rollbackReason,omitempty"`
	HealthStatus       string             `json:"healthStatus,omitempty"`
	HealthText         string             `json:"healthText,omitempty"`
	HealthSummary      string             `json:"healthSummary,omitempty"`
	Summary            string             `json:"summary"`
	Assets             []RolloutAssetView `json:"assets"`
	AppliedAt          time.Time          `json:"appliedAt,omitempty"`
	StatusSince        time.Time          `json:"statusSince,omitempty"`
	LastQueuedAt       time.Time          `json:"lastQueuedAt,omitempty"`
	LastDiffAt         time.Time          `json:"lastDiffAt,omitempty"`
	LastCheckAt        time.Time          `json:"lastCheckAt,omitempty"`
}

type RolloutAssetView struct {
	Name    string `json:"name"`
	Type    string `json:"type,omitempty"`
	Version string `json:"version,omitempty"`
	Change  string `json:"change"`
}

type PartitionHistoryOptions struct {
	LimitPerIntent int
	Since          *time.Time
	Until          *time.Time
}

type TimelineEntry struct {
	Kind               string            `json:"kind"`
	Timestamp          time.Time         `json:"timestamp"`
	Intent             string            `json:"intent,omitempty"`
	Asset              string            `json:"asset,omitempty"`
	Status             string            `json:"status"`
	DisplayStatus      string            `json:"displayStatus"`
	Title              string            `json:"title"`
	Message            string            `json:"message"`
	DeploymentRevision string            `json:"deploymentRevision,omitempty"`
	TaskID             string            `json:"taskID,omitempty"`
	Details            map[string]string `json:"details,omitempty"`
}

type DeploymentView struct {
	DeploymentRevision string            `json:"deploymentRevision"`
	Intent             string            `json:"intent"`
	CreatedAt          time.Time         `json:"createdAt"`
	Target             string            `json:"target"`
	TaskIDs            []string          `json:"taskIDs"`
	ChangedAssets      []string          `json:"changedAssets,omitempty"`
	Outputs            map[string]string `json:"outputs,omitempty"`
	Status             string            `json:"status"`
	DisplayStatus      string            `json:"displayStatus"`
	Assets             []AssetDeployment `json:"assets"`
}

type AssetDeployment struct {
	Asset         string                `json:"asset"`
	Version       string                `json:"version,omitempty"`
	Status        string                `json:"status"`
	DisplayStatus string                `json:"displayStatus"`
	Summary       string                `json:"summary"`
	Logs          []taskdomain.LogEntry `json:"logs"`
	Outputs       map[string]string     `json:"outputs,omitempty"`
}

type IntentActivityResponse struct {
	GeneratedAt    time.Time                     `json:"generatedAt"`
	Partition      string                        `json:"partition"`
	Intent         string                        `json:"intent"`
	Status         string                        `json:"status"`
	DisplayStatus  string                        `json:"displayStatus"`
	Summary        string                        `json:"summary"`
	TaskActive     bool                          `json:"taskActive"`
	TaskTimedOut   bool                          `json:"taskTimedOut"`
	ObservedHealth *taskdomain.HealthObservation `json:"observedHealth,omitempty"`
	ApplyReadiness *taskdomain.ApplyReadiness    `json:"applyReadiness,omitempty"`
	LastError      string                        `json:"lastError,omitempty"`
	LastTaskID     string                        `json:"lastTaskID,omitempty"`
	LastOp         string                        `json:"lastOp,omitempty"`
	Timestamps     *statedomain.StateTimestamps  `json:"timestamps,omitempty"`
	Drift          *taskdomain.DriftReport       `json:"drift,omitempty"`
	Logs           []taskdomain.LogEntry         `json:"logs"`
}

type intentTaskRuntime struct {
	Active   bool
	TimedOut bool
}

const defaultStaleTaskAfter = 5 * time.Minute

// observedSnapshotStaleAfter is the age after which a per-resource card should
// stop claiming healthy/observed. It must be comfortably larger than both the
// observed collector interval (default 5m) and the reconcile interval (default
// 10m): the UI uses the newest of LastObservedAt, LastDiffAt, and the resource
// LiveUpdatedAt, so a healthy intent must not be declared stale simply because
// it is between collection/diff passes. Fifteen minutes tolerates two missed
// collector passes and one slow reconcile cycle.
const observedSnapshotStaleAfter = 15 * time.Minute

type CatalogResponse struct {
	Pushers    []string                    `json:"pushers"`
	AssetTypes []assetdefs.CatalogTemplate `json:"assetTypes"`
}

type AssetTemplate = assetdefs.CatalogTemplate

type BuilderField = assetdefs.CatalogField

type SaveBundleRequest struct {
	Partition                  partitiondomain.Partition `json:"partition"`
	PartitionExpectedVersionID string                    `json:"partitionExpectedVersionID,omitempty"`
	Intents                    []SaveIntentRequest       `json:"intents"`
	RemoveMissingIntents       bool                      `json:"removeMissingIntents,omitempty"`
}

type SaveIntentRequest struct {
	Manifest          intentdomain.Intent `json:"manifest"`
	ExpectedVersionID string              `json:"expectedVersionID,omitempty"`
}

type SaveBundleResponse struct {
	Success            bool              `json:"success"`
	BatchRevisionID    string            `json:"batchRevisionID"`
	PartitionVersionID string            `json:"partitionVersionID,omitempty"`
	IntentVersionIDs   map[string]string `json:"intentVersionIDs,omitempty"`
	RemovedIntents     []string          `json:"removedIntents,omitempty"`
}

type ValidateBundleIssue struct {
	Intent   string `json:"intent,omitempty"`
	Asset    string `json:"asset,omitempty"`
	Field    string `json:"field,omitempty"`
	Message  string `json:"message"`
	Severity string `json:"severity"`
}

type ValidateBundleResponse struct {
	Valid  bool                  `json:"valid"`
	Errors []ValidateBundleIssue `json:"errors,omitempty"`
}

func (s *Server) buildOverview(ctx context.Context) (*OverviewResponse, error) {
	ctx, cancel := withTimeout(ctx)
	defer cancel()

	names, err := s.partitionNames(ctx)
	if err != nil {
		return nil, err
	}
	// Repo-managed access policy: hide partitions the caller cannot see.
	// Disabled or observe-only services return the list unchanged. Machine
	// callers authorized by the internal token must see the full list; the
	// Sentinel Guardian source uses this feed to resolve partition alerts.
	if !isM2MTrusted(ctx) && s.access != nil && s.access.Enabled() {
		names = s.access.FilterPartitions(ctx, names)
	}
	response := &OverviewResponse{
		GeneratedAt: time.Now().UTC(),
		Partitions:  make([]PartitionSummary, 0, len(names)),
	}
	type overviewResult struct {
		summary PartitionSummary
		loaded  bool
	}
	results := make([]overviewResult, len(names))
	parallelism := len(names)
	if parallelism > 8 {
		parallelism = 8
	}
	if parallelism < 1 {
		parallelism = 1
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	for worker := 0; worker < parallelism; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range jobs {
				partitionName := names[index]
				detail, err := s.loadPartitionOverviewDetail(ctx, partitionName)
				if err != nil {
					results[index] = overviewResult{summary: PartitionSummary{
						Name:          partitionName,
						Status:        "Error",
						DisplayStatus: "Unavailable",
						Health:        "failing",
						Errors:        []string{err.Error()},
					}}
					continue
				}
				results[index] = overviewResult{summary: summarizePartition(detail), loaded: true}
			}
		}()
	}
	for index := range names {
		select {
		case jobs <- index:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return nil, ctx.Err()
		}
	}
	close(jobs)
	wg.Wait()
	for _, result := range results {
		response.Partitions = append(response.Partitions, result.summary)
		if !result.loaded {
			continue
		}
		summary := result.summary
		response.Summary.Partitions++
		response.Summary.Intents += summary.IntentCount
		response.Summary.Assets += summary.AssetCount
		response.Summary.HealthyAssets += summary.HealthyAssets
		response.Summary.AttentionAssets += summary.AttentionAssets
		response.Summary.FailingAssets += summary.FailingAssets
		response.Summary.HealthyIntents += summary.HealthyIntents
		response.Summary.DriftedIntents += summary.DriftedIntents
		response.Summary.FailedIntents += summary.FailedIntents
		response.Summary.ServicesHealthy += summary.ServicesHealthy
		response.Summary.ServicesAttention += summary.ServicesAttention
	}
	sort.Slice(response.Partitions, func(i, j int) bool {
		return response.Partitions[i].Name < response.Partitions[j].Name
	})
	return response, nil
}

func summarizePartition(detail *PartitionDetailResponse) PartitionSummary {
	summary := PartitionSummary{
		Name:             detail.Partition.Manifest.Metadata.Name,
		Labels:           mergeStringMaps(detail.Partition.Manifest.Metadata.Labels, detail.Partition.Manifest.Spec.Labels),
		Status:           detail.Health.Status,
		DisplayStatus:    detail.Health.DisplayStatus,
		Health:           detail.Health.Status,
		Origin:           detail.Origin,
		OriginLabel:      detail.OriginLabel,
		OriginDetail:     detail.OriginDetail,
		DeletionPolicy:   detail.Partition.Manifest.Spec.DeletionPolicy,
		Reconciliation:   detail.Partition.Manifest.Spec.Reconciliation.Mode,
		IntentCount:      len(detail.Intents),
		LastReconciledAt: time.Time{},
	}
	if detail.Partition.State != nil {
		summary.LastReconciledAt = detail.Partition.State.LastReconciledAt
		if detail.Partition.State.Status != "" {
			summary.Status = detail.Partition.State.Status
		}
		summary.Errors = append(summary.Errors, detail.Partition.State.Errors...)
	}
	if detail.CompilerError != "" {
		summary.Errors = append(summary.Errors, detail.CompilerError)
	}
	for _, intent := range detail.Intents {
		if intent.Locked {
			summary.Locked = true
		}
		summary.AssetCount += len(intent.Assets)
		switch intent.Health {
		case "healthy":
			summary.HealthyIntents++
		case "attention":
			summary.DriftedIntents++
		case "failing":
			summary.FailedIntents++
		}
		if intent.LastDeployment != nil && intent.LastDeployment.CreatedAt.After(summary.LastDeploymentAt) {
			summary.LastDeploymentAt = intent.LastDeployment.CreatedAt
		}
	}
	summary.HealthyAssets = detail.Health.Healthy
	summary.AttentionAssets = detail.Health.Attention + detail.Health.Pending
	summary.FailingAssets = detail.Health.Failing

	strategies := map[string]struct{}{}
	checks := map[string]struct{}{}
	for _, intent := range detail.Intents {
		for _, asset := range intent.Manifest.Spec.Assets {
			if asset.Rollout == nil {
				continue
			}
			summary.RolloutAssets++
			if strategy, _ := asset.Rollout["strategy"].(string); strategy != "" {
				strategies[strategy] = struct{}{}
			}
			analysis, _ := asset.Rollout["analysis"].(map[string]any)
			metrics, _ := analysis["metrics"].([]any)
			for _, raw := range metrics {
				entry, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				if name, _ := entry["name"].(string); name != "" {
					checks[name] = struct{}{}
				}
			}
		}
	}
	for strategy := range strategies {
		summary.RolloutStrategies = append(summary.RolloutStrategies, strategy)
	}
	sort.Strings(summary.RolloutStrategies)
	for check := range checks {
		summary.RolloutHealthChecks = append(summary.RolloutHealthChecks, check)
	}
	sort.Strings(summary.RolloutHealthChecks)

	// Compute last stable state based on resolved assets only (ignore pending).
	// This is shown in the overview tile so a brief reconcile pass doesn't
	// replace the known good/bad state with "Progressing".
	switch {
	case detail.Health.Failing > 0:
		summary.LastHealth = "failing"
		summary.LastDisplayStatus = "Needs action"
	case detail.Health.Attention > 0:
		summary.LastHealth = "attention"
		summary.LastDisplayStatus = "Attention"
	case detail.Health.Healthy > 0:
		summary.LastHealth = "healthy"
		summary.LastDisplayStatus = "Stable"
	default:
		// No resolved assets at all — keep the live status (first deploy).
		summary.LastHealth = summary.Health
		summary.LastDisplayStatus = summary.DisplayStatus
	}

	for _, service := range detail.Health.Services {
		if service.Status == "healthy" {
			summary.ServicesHealthy++
			continue
		}
		summary.ServicesAttention++
	}
	return summary
}

func (s *Server) loadPartitionDetail(ctx context.Context, partitionName string) (*PartitionDetailResponse, error) {
	return s.loadPartitionDataCached(ctx, partitionName, false, false, false)
}

func (s *Server) loadPartitionDetailEnriched(ctx context.Context, partitionName string) (*PartitionDetailResponse, error) {
	return s.loadPartitionDataCached(ctx, partitionName, true, false, false)
}

func (s *Server) loadPartitionOverviewDetail(ctx context.Context, partitionName string) (*PartitionDetailResponse, error) {
	return s.loadPartitionDataCached(ctx, partitionName, false, false, true)
}

func (s *Server) loadPartitionDataCached(ctx context.Context, partitionName string, includeLatestDeployments, includeRecentEvents, allowStale bool) (*PartitionDetailResponse, error) {
	cacheKey := fmt.Sprintf("%s|latest=%t|events=%t", partitionName, includeLatestDeployments, includeRecentEvents)
	ttl := defaultUIDataCacheTTL
	if s.partitionData != nil {
		ttl = s.partitionData.ttl
	}
	if allowStale {
		ttl = s.partitionData.overviewTTLOrDefault()
	}
	if cached, fresh, ok := s.partitionData.getWithState(cacheKey, time.Now().UTC()); ok {
		if fresh {
			return cached, nil
		}
		if allowStale {
			s.refreshPartitionData(ctx, cacheKey, partitionName, includeLatestDeployments, includeRecentEvents, ttl)
			return cached, nil
		}
	}

	flight, owner := s.acquirePartitionLoad(cacheKey)
	if !owner {
		select {
		case <-flight.done:
			return flight.payload, flight.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return s.runPartitionLoad(ctx, cacheKey, flight, partitionName, includeLatestDeployments, includeRecentEvents, ttl)
}

// refreshPartitionData serves a stale payload while rebuilding it off the
// request path. Only one refresh per cache key runs at a time.
func (s *Server) refreshPartitionData(_ context.Context, cacheKey, partitionName string, includeLatestDeployments, includeRecentEvents bool, ttl time.Duration) {
	flight, owner := s.acquirePartitionLoad(cacheKey)
	if !owner {
		return
	}
	baseCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	go func() {
		defer cancel()
		// Start a new root so the refresh does not extend the HTTP request's
		// trace after the response has already been written.
		ctx, span := otel.Tracer(uiDataScope).Start(baseCtx, "guardian.ui.partition.refresh",
			trace.WithNewRoot(),
			trace.WithAttributes(attribute.String("guardian.target.partition", partitionName)),
		)
		defer span.End()
		_, _ = s.runPartitionLoad(ctx, cacheKey, flight, partitionName, includeLatestDeployments, includeRecentEvents, ttl)
	}()
}

func (s *Server) acquirePartitionLoad(cacheKey string) (*partitionLoad, bool) {
	s.partitionLoadMu.Lock()
	defer s.partitionLoadMu.Unlock()
	if s.partitionLoads == nil {
		s.partitionLoads = make(map[string]*partitionLoad)
	}
	if flight, ok := s.partitionLoads[cacheKey]; ok {
		return flight, false
	}
	flight := &partitionLoad{done: make(chan struct{})}
	s.partitionLoads[cacheKey] = flight
	return flight, true
}

func (s *Server) runPartitionLoad(ctx context.Context, cacheKey string, flight *partitionLoad, partitionName string, includeLatestDeployments, includeRecentEvents bool, ttl time.Duration) (*PartitionDetailResponse, error) {
	data, err := s.loadPartitionData(ctx, partitionName, includeLatestDeployments, includeRecentEvents)
	if err == nil {
		s.partitionData.set(cacheKey, time.Now().UTC(), data, ttl)
	}
	s.partitionLoadMu.Lock()
	flight.payload, flight.err = data, err
	if s.partitionLoads[cacheKey] == flight {
		delete(s.partitionLoads, cacheKey)
	}
	s.partitionLoadMu.Unlock()
	close(flight.done)
	return data, err
}

func (s *Server) loadPartitionData(ctx context.Context, partitionName string, includeLatestDeployments, includeRecentEvents bool) (*PartitionDetailResponse, error) {
	ctx, cancel := withTimeout(ctx)
	defer cancel()

	configPath := paths.PartitionConfig(partitionName)
	configContent, err := s.store.ReadFile(ctx, configPath)
	if err != nil {
		return nil, err
	}
	partitionManifest, err := parsePartition(configContent)
	if err != nil {
		return nil, err
	}
	configInfo, err := s.store.Stat(ctx, configPath)
	if err != nil {
		return nil, err
	}

	intentSources, err := s.intentManifestSources(ctx, partitionName)
	if err != nil {
		return nil, err
	}
	intentNames := make([]string, 0, len(intentSources))
	intentContents := make(map[string][]byte, len(intentSources))
	intentVersions := make(map[string]string, len(intentSources))
	intentModTimes := make(map[string]time.Time, len(intentSources))
	intentManifests := make(map[string]*intentdomain.Intent, len(intentSources))
	for _, source := range intentSources {
		intentNames = append(intentNames, source.Name)
		intentContents[source.Name] = source.Content
		intentVersions[source.Name] = source.VersionID
		intentModTimes[source.Name] = source.ModTime
		intentManifests[source.Name] = source.Manifest
	}

	partitionState, err := loadPartitionState(ctx, s.store, partitionName)
	if err != nil {
		return nil, err
	}
	intentStates, err := loadIntentStates(ctx, s.store, partitionName)
	if err != nil {
		return nil, err
	}
	intentRuntimes, err := s.intentTaskRuntimes(ctx, intentStates, time.Now().UTC())
	if err != nil {
		return nil, err
	}

	atlasPoolSets, _, _, atlasErr := reconciler.LoadAtlasPoolSets(ctx, s.store, partitionManifest)
	var compiled *planner.CompiledPartition
	var compileErr error
	if atlasErr != nil {
		compileErr = fmt.Errorf("load Atlas capacity pool set: %w", atlasErr)
	} else {
		compiled, compileErr = planner.Compile(ctx, planner.CompileInput{
			PartitionName:    partitionName,
			ConfigContent:    configContent,
			IntentContents:   intentContents,
			IntentVersionIDs: intentVersions,
			IntentModTimes:   intentModTimes,
			ConfigVersionID:  configInfo.VersionID,
			CurrentOutputs:   common.IntentOutputs(intentStates),
			AtlasPoolSets:    atlasPoolSets,
		})
	}

	latestDeployments := map[string]*DeploymentView{}
	if includeLatestDeployments {
		latestDeployments, err = s.latestDeploymentsByIntent(ctx, partitionName, intentNames)
		if err != nil {
			return nil, err
		}
	}

	var recentEvents []TimelineEntry
	if includeRecentEvents {
		recentEvents, err = s.recentEvents(ctx, partitionName, 8)
		if err != nil {
			return nil, err
		}
	}

	order := append([]string(nil), intentNames...)
	if compiled != nil && len(compiled.IntentOrder) > 0 {
		order = append([]string(nil), compiled.IntentOrder...)
	}
	intents := make([]IntentDocument, 0, len(order))
	partitionLabels := mergeStringMaps(partitionManifest.Metadata.Labels, partitionManifest.Spec.Labels)
	for _, name := range order {
		manifest := intentManifests[name]
		if manifest == nil {
			continue
		}
		assetOrder := manifestAssetOrder(manifest.Spec.Assets)
		if compiled != nil {
			if compiledIntent := compiled.Intents[name]; compiledIntent != nil && len(compiledIntent.AssetOrder) > 0 {
				assetOrder = mergeAssetOrder(compiledIntent.AssetOrder, manifest.Spec.Assets)
			}
		}
		intents = append(intents, buildIntentDocument(ctx, s.store, *manifest, partitionName, partitionLabels, intentVersions[name], intentStates[name], intentRuntimes[name], assetOrder, latestDeployments[name], intentStates, s.enableFlowTopology, s.flowEvaluator))
	}

	health := buildPartitionHealth(intents, partitionState)
	partitionOriginInfo := partitionOrigin(partitionLabels, intents)
	compileErrorText := errorString(compileErr)
	return &PartitionDetailResponse{
		GeneratedAt:   time.Now().UTC(),
		CompilerError: compileErrorText,
		CompilerHint:  compilerErrorHint(compileErrorText),
		Partition: PartitionDocument{
			Manifest:          *partitionManifest,
			ManifestVersionID: configInfo.VersionID,
			State:             partitionState,
		},
		Health:       health,
		Intents:      intents,
		Topology:     buildTopology(*partitionManifest, intents),
		RecentEvents: recentEvents,
		Origin:       partitionOriginInfo.Origin,
		OriginLabel:  partitionOriginInfo.Label,
		OriginDetail: partitionOriginInfo.Detail,
		Assignments:  s.buildPartitionAssignments(ctx, partitionName, intents),
	}, nil
}

func compilerErrorHint(message string) string {
	lower := strings.ToLower(strings.TrimSpace(message))
	if lower == "" {
		return ""
	}
	switch {
	case strings.Contains(lower, "capacity poolset") && strings.Contains(lower, "not found"):
		return "Seed or create the referenced Atlas CapacityPoolSet (for the chart: atlas.defaultPoolSet.enabled=true or run seed-atlas-default-poolset.sh), mirror /atlas/v1 to this Guardian store or set ATLAS_URL/ATLAS_TOKEN on guardiand, then reconcile the partition."
	case strings.Contains(lower, "has no enabled pool"):
		return "Enable at least one Kubernetes CapacityPool in the referenced CapacityPoolSet, or remove defaults.capacity from the partition."
	case strings.Contains(lower, "guardian_atlas_pools_enabled"):
		return "Set GUARDIAN_ATLAS_POOLS_ENABLED=true on guardiand (the Helm chart does this when atlas.enabled=true), then restart guardiand."
	case strings.Contains(lower, "load atlas capacity pool set"):
		return "Check ATLAS_URL/ATLAS_TOKEN and MonoFS connectivity from guardiand to the Atlas state store, then reconcile again."
	case strings.Contains(lower, "conflicts with defaults.targetpusher"):
		return "Remove defaults.targetPusher from the partition config, or add the atlas.strata.io/allow-capacity-override=true label to opt into a static target."
	case strings.Contains(lower, "invalid") || strings.Contains(lower, "required") || strings.Contains(lower, "validation failed"):
		return "Fix the referenced partition config or intent manifest at the path reported in the message, push the bundle again, and reconcile."
	default:
		return "Review the compiler message above, correct the partition config or intent/payload manifest, then re-push and reconcile the partition."
	}
}

func (s *Server) loadPartitionHistory(ctx context.Context, partitionName string, opts PartitionHistoryOptions) (*PartitionHistoryResponse, error) {
	ctx, cancel := withTimeout(ctx)
	defer cancel()

	if _, err := s.store.Stat(ctx, paths.PartitionConfig(partitionName)); err != nil {
		return nil, err
	}
	intentNames, err := s.intentNames(ctx, partitionName)
	if err != nil {
		return nil, err
	}
	deployments := make([]DeploymentView, 0)
	for _, intent := range intentNames {
		records, err := s.loadIntentDeployments(ctx, partitionName, intent, opts)
		if err != nil {
			return nil, err
		}
		deployments = append(deployments, records...)
	}
	sort.Slice(deployments, func(i, j int) bool {
		return deployments[i].CreatedAt.After(deployments[j].CreatedAt)
	})
	events, err := s.events(ctx, partitionName, opts)
	if err != nil {
		return nil, err
	}
	return &PartitionHistoryResponse{
		GeneratedAt: time.Now().UTC(),
		Events:      events,
		Deployments: deployments,
	}, nil
}

func (s *Server) loadPartitionRollouts(ctx context.Context, partitionName string, opts PartitionHistoryOptions) (*PartitionRolloutsResponse, error) {
	ctx, cancel := withTimeout(ctx)
	defer cancel()

	if _, err := s.store.Stat(ctx, paths.PartitionConfig(partitionName)); err != nil {
		return nil, err
	}
	rollouts, err := historyquery.LoadPartitionRollouts(ctx, s.store, partitionName, historyquery.DeploymentFilter{
		Limit: opts.LimitPerIntent,
		Since: opts.Since,
		Until: opts.Until,
	})
	if err != nil {
		return nil, err
	}
	views := make([]RolloutView, 0, len(rollouts))
	for _, rollout := range rollouts {
		views = append(views, buildRolloutView(rollout))
	}
	intentStates, _ := loadIntentStates(ctx, s.store, partitionName)
	for i := range views {
		if !views[i].Current {
			continue
		}
		istate, ok := intentStates[views[i].Intent]
		if !ok {
			continue
		}
		displayText, statusKey, summary, hasHealth := observedIntentHealthPresentation(istate)
		if hasHealth && statusKey != "" {
			views[i].HealthStatus = statusKey
			views[i].HealthText = displayText
			views[i].HealthSummary = summary
		} else if istate.Status == statedomain.StatusHealthy {
			views[i].HealthStatus = "healthy"
			views[i].HealthText = "Current"
			healthSummary := "Live state matches desired state"
			if istate.Health != nil {
				healthSummary = valueOrDefault(strings.TrimSpace(istate.Health.Summary), healthSummary)
			}
			views[i].HealthSummary = healthSummary
		}
		ts := istate.Timestamps
		if !ts.LastApplyAt.IsZero() {
			views[i].AppliedAt = ts.LastApplyAt
		}
		if !ts.LastQueuedAt.IsZero() {
			views[i].LastQueuedAt = ts.LastQueuedAt
		}
		if !ts.LastDiffAt.IsZero() {
			views[i].LastDiffAt = ts.LastDiffAt
		}
		if !ts.LastCheckAt.IsZero() {
			views[i].LastCheckAt = ts.LastCheckAt
		}
		candidates := []time.Time{ts.LastApplyAt, ts.LastDiffAt, ts.LastCheckAt, ts.LastQueuedAt}
		var latest time.Time
		for _, t := range candidates {
			if !t.IsZero() && t.After(latest) {
				latest = t
			}
		}
		if !latest.IsZero() {
			views[i].StatusSince = latest
		}
	}
	return &PartitionRolloutsResponse{
		GeneratedAt: time.Now().UTC(),
		Rollouts:    views,
	}, nil
}

func (s *Server) loadIntentActivity(ctx context.Context, partitionName, intentName string) (*IntentActivityResponse, error) {
	ctx, cancel := withTimeout(ctx)
	defer cancel()

	var istate *statedomain.IntentState
	var rawState statedomain.IntentState
	rawData, err := s.store.ReadFile(ctx, paths.IntentState(partitionName, intentName))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if jsonErr := json.Unmarshal(rawData, &rawState); jsonErr != nil {
			return nil, jsonErr
		}
		istate = &rawState
	}

	runtime, err := s.intentTaskRuntime(ctx, istate, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	status, displayStatus, _, summary := deriveIntentPresentation(istate, runtime)
	if status == string(statedomain.StatusBlocked) && istate != nil && len(istate.Joins) > 0 {
		deps := map[string]*statedomain.IntentState{}
		for _, join := range istate.Joins {
			raw, err := s.store.ReadFile(ctx, paths.IntentState(partitionName, join))
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				return nil, err
			}
			var depState statedomain.IntentState
			if err := json.Unmarshal(raw, &depState); err != nil {
				return nil, err
			}
			deps[join] = &depState
		}
		if s := blockedSummary(istate, deps); s != "" {
			summary = s
		}
	}
	resp := &IntentActivityResponse{
		GeneratedAt:   time.Now().UTC(),
		Partition:     partitionName,
		Intent:        intentName,
		Status:        status,
		DisplayStatus: displayStatus,
		Summary:       summary,
		TaskActive:    runtime.Active,
		TaskTimedOut:  runtime.TimedOut,
		Logs:          []taskdomain.LogEntry{},
	}
	if istate != nil {
		resp.LastTaskID = istate.LastTaskID
		resp.Timestamps = &istate.Timestamps
		resp.Drift = istate.Drift
		resp.ObservedHealth = statedomain.CloneHealthObservation(istate.Health)
		resp.ApplyReadiness = statedomain.CloneApplyReadiness(istate.ApplyReadiness)
		if istate.LastError != nil {
			resp.LastError = *istate.LastError
		}
		if istate.LastTaskID != "" && istate.TargetPusher != "" {
			var result taskdomain.TaskResult
			resultData, readErr := s.store.ReadFile(ctx, paths.QueueResult(istate.TargetPusher, istate.LastTaskID))
			if readErr == nil {
				if jsonErr := json.Unmarshal(resultData, &result); jsonErr == nil {
					resp.Logs = result.Logs
					resp.LastOp = string(result.Op)
					if result.Drift != nil {
						resp.Drift = result.Drift
					}
				}
			}
		}
	}
	return resp, nil
}

func (s *Server) partitionNames(ctx context.Context) ([]string, error) {
	entries, err := s.store.ListDir(ctx, paths.PartitionsRoot())
	if err != nil {
		return nil, err
	}
	names := make([]string, 0)
	for _, entry := range entries {
		if !entry.IsDir {
			continue
		}
		if _, err := s.store.Stat(ctx, paths.PartitionConfig(entry.Name)); err != nil {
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

func (s *Server) intentNames(ctx context.Context, partitionName string) ([]string, error) {
	sources, err := s.intentManifestSources(ctx, partitionName)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(sources))
	for _, source := range sources {
		names = append(names, source.Name)
	}
	return names, nil
}

func loadPartitionState(ctx context.Context, store guardianapi.ReadStore, partitionName string) (*statedomain.PartitionState, error) {
	state, err := common.LoadPartitionState(ctx, store, partitionName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return state, nil
}

func loadIntentStates(ctx context.Context, store guardianapi.ReadStore, partitionName string) (map[string]*statedomain.IntentState, error) {
	states, err := common.LoadAllIntentStates(ctx, store, partitionName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]*statedomain.IntentState{}, nil
		}
		return nil, err
	}
	if states == nil {
		return map[string]*statedomain.IntentState{}, nil
	}
	return states, nil
}

func (s *Server) intentTaskRuntimes(ctx context.Context, states map[string]*statedomain.IntentState, now time.Time) (map[string]intentTaskRuntime, error) {
	out := make(map[string]intentTaskRuntime, len(states))
	for name, state := range states {
		runtime, err := s.intentTaskRuntime(ctx, state, now)
		if err != nil {
			return nil, err
		}
		out[name] = runtime
	}
	return out, nil
}

func (s *Server) intentTaskRuntime(ctx context.Context, state *statedomain.IntentState, now time.Time) (intentTaskRuntime, error) {
	if state == nil {
		return intentTaskRuntime{}, nil
	}
	// The UI only needs a cheap approximation. HasActiveTask performs up to
	// three queue Stat calls per intent; on a busy queue that makes the
	// overview page take tens of seconds. Derive activity from the intent
	// status and its queue/progress timestamps instead: the reconciler stamps
	// LastQueuedAt and the matching LastCheck/Diff/ApplyAt with the task's
	// CreatedAt when it queues work, and the results processor moves the
	// Last*At timestamp to FinishedAt once the task completes.
	active := common.IsInFlight(state.Status)
	if !active && state.LastTaskID != "" && !state.Timestamps.LastQueuedAt.IsZero() {
		lastProgress := latestProgress(state.Timestamps)
		// Queued work has LastQueuedAt >= the last completed timestamp; a
		// completed task has moved the matching Last*At past LastQueuedAt.
		active = !lastProgress.After(state.Timestamps.LastQueuedAt)
	}
	if !active && state.LastTaskID == "" {
		return intentTaskRuntime{}, nil
	}
	runtime := intentTaskRuntime{Active: active}
	if active && !state.Timestamps.LastQueuedAt.IsZero() {
		timeQueueElapsed := now.Sub(state.Timestamps.LastQueuedAt)
		if timeQueueElapsed > s.staleTaskAfter {
			runtime.TimedOut = true
			log.Printf("[UI] Task for intent '%s' (taskID: %s) evaluates as timed out! Queued at: %v (%v ago), Stale timeout threshold: %v",
				state.Intent, state.LastTaskID, state.Timestamps.LastQueuedAt, timeQueueElapsed, s.staleTaskAfter)
		} else {
			log.Printf("[UI] Task for intent '%s' (taskID: %s) is currently active. Queued at: %v (%v ago), Stale timeout threshold: %v",
				state.Intent, state.LastTaskID, state.Timestamps.LastQueuedAt, timeQueueElapsed, s.staleTaskAfter)
		}
	}
	return runtime, nil
}

// latestProgress returns the most recent completion timestamp recorded on the
// intent state.
func latestProgress(ts statedomain.StateTimestamps) time.Time {
	latest := ts.LastCheckAt
	if ts.LastDiffAt.After(latest) {
		latest = ts.LastDiffAt
	}
	if ts.LastApplyAt.After(latest) {
		latest = ts.LastApplyAt
	}
	if ts.LastObservedAt.After(latest) {
		latest = ts.LastObservedAt
	}
	return latest
}

func blockedSummary(state *statedomain.IntentState, deps map[string]*statedomain.IntentState) string {
	if state == nil || len(state.Joins) == 0 {
		return "Waiting for joined intents to become healthy"
	}
	var unhealthy []string
	for _, join := range state.Joins {
		joined, ok := deps[join]
		if !ok || joined == nil || joined.Status == statedomain.StatusHealthy || joined.Status == statedomain.StatusDestroyed {
			continue
		}
		unhealthy = append(unhealthy, join)
	}
	if len(unhealthy) == 0 {
		return "Waiting for joined intents to become healthy"
	}
	return "Waiting for " + strings.Join(unhealthy, ", ") + " to become healthy"
}

// Origin describes how an intent's or partition's desired state is produced so
// the UI can distinguish stacks deployed by Guardian from adopted existing
// stacks, observe-only snapshots, user-authored CDK and native drivers.
const (
	originAdopted   = "adopted"
	originObserved  = "observed"
	originGenerated = "generated"
	originUserCDK   = "user-cdk"
	originNative    = "native"
)

type originInfo struct {
	Origin string
	Label  string
	Detail string
}

func isObservedIntent(manifest intentdomain.Intent) bool {
	return strings.EqualFold(strings.TrimSpace(manifest.Spec.IntentType), "observed")
}

func adoptedOriginInfo(labels map[string]string) (originInfo, bool) {
	if !strings.EqualFold(strings.TrimSpace(labels["guardian.io/origin"]), "adopted") {
		return originInfo{}, false
	}
	detail := "Existing CloudFormation stack adopted from AWS"
	if stack := strings.TrimSpace(labels["guardian.io/adopted-stack"]); stack != "" {
		detail = fmt.Sprintf("%s: %s", detail, stack)
	}
	return originInfo{Origin: originAdopted, Label: "Adopted from AWS", Detail: detail}, true
}

func intentOrigin(ctx context.Context, store guardianapi.Store, partition string, manifest intentdomain.Intent, partitionLabels map[string]string) originInfo {
	var payload *cdkgen.PayloadManifest
	hasPayload := false
	if isCDKIntent(manifest) {
		payload, hasPayload = generatedPayloadManifestForIntent(ctx, store, partition, manifest)
	}
	return intentOriginResolved(manifest, partitionLabels, payload, hasPayload)
}

func intentOriginResolved(manifest intentdomain.Intent, partitionLabels map[string]string, payload *cdkgen.PayloadManifest, hasPayload bool) originInfo {
	if isObservedIntent(manifest) {
		if adopted, ok := adoptedOriginInfo(partitionLabels); ok {
			return adopted
		}
		return originInfo{Origin: originObserved, Label: "Observe only", Detail: "Snapshot only; Guardian never applies changes"}
	}
	if isCDKIntent(manifest) {
		if hasPayload && payload != nil {
			catalog := strings.TrimSpace(payload.CatalogVersion)
			if catalog == "" {
				catalog = "unknown"
			}
			return originInfo{
				Origin: originGenerated,
				Label:  "Native CDK",
				Detail: fmt.Sprintf("Generated stack %s · %d template(s) · catalog %s", payload.StackName, len(payload.Templates), catalog),
			}
		}
		return originInfo{Origin: originUserCDK, Label: "User CDK", Detail: "CDK app authored in the repository; Guardian deploys it as-is"}
	}
	if hasCDKStackAsset(manifest) {
		return originInfo{Origin: originUserCDK, Label: "User CDK", Detail: "CDK app authored in the repository; Guardian deploys it as-is"}
	}
	return originInfo{Origin: originNative, Label: "Native driver", Detail: "Applied by provider-native drivers (no CloudFormation stack)"}
}

func hasCDKStackAsset(manifest intentdomain.Intent) bool {
	for _, asset := range manifest.Spec.Assets {
		if asset.Type == assetdomain.TypeCDKStack {
			return true
		}
	}
	return false
}

func isCDKIntent(manifest intentdomain.Intent) bool {
	return strings.EqualFold(strings.TrimSpace(manifest.Spec.Implementation), intentdomain.ImplementationCDK)
}

// generatedPayloadManifestForIntent returns the generated CDK payload manifest
// for an intent. Only intents compiled by Guardian's CDK generator can have
// one; probing for every native intent turns a normal "not generated" case
// into a failed read on each overview refresh.
func generatedPayloadManifestForIntent(ctx context.Context, store guardianapi.Store, partition string, manifest intentdomain.Intent) (*cdkgen.PayloadManifest, bool) {
	if !isCDKIntent(manifest) {
		return nil, false
	}
	return readGeneratedPayloadManifest(ctx, store, partition, manifest.Metadata.Name)
}

func readGeneratedPayloadManifest(ctx context.Context, store guardianapi.Store, partition, intent string) (*cdkgen.PayloadManifest, bool) {
	if store == nil {
		return nil, false
	}
	path := paths.GeneratedAWSPayloadDir(partition, intent) + "/" + cdkgen.PayloadManifestFileName
	raw, err := store.ReadFile(ctx, path)
	if err != nil {
		return nil, false
	}
	var payload cdkgen.PayloadManifest
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, false
	}
	return &payload, true
}

// partitionOrigin aggregates the intent origins with the adopted label taking
// precedence, so the partition tile and header show a single mode.
func partitionOrigin(labels map[string]string, intents []IntentDocument) originInfo {
	if adopted, ok := adoptedOriginInfo(labels); ok {
		return adopted
	}
	counts := map[string]int{}
	for _, intent := range intents {
		if origin := strings.TrimSpace(intent.Origin); origin != "" {
			counts[origin]++
		}
	}
	switch len(counts) {
	case 0:
		return originInfo{}
	case 1:
		for origin := range counts {
			switch origin {
			case originGenerated:
				return originInfo{Origin: originGenerated, Label: "Native CDK", Detail: "All intents deploy CDK stacks generated from the template catalog"}
			case originUserCDK:
				return originInfo{Origin: originUserCDK, Label: "User CDK", Detail: "All intents deploy CDK apps authored in the repository"}
			case originObserved:
				return originInfo{Origin: originObserved, Label: "Observe only", Detail: "Snapshot only; Guardian never applies changes"}
			default:
				return originInfo{Origin: originNative, Label: "Native driver", Detail: "Applied by provider-native drivers"}
			}
		}
	}
	parts := make([]string, 0, len(counts))
	for _, origin := range []string{originGenerated, originUserCDK, originObserved, originNative} {
		if counts[origin] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[origin], origin))
		}
	}
	return originInfo{Origin: "mixed", Label: "Mixed", Detail: "Intents: " + strings.Join(parts, " · ")}
}

// assetOrigin classifies how one asset is applied inside an intent.
type assetOrigin struct {
	Origin   string
	Label    string
	Template string
}

func assetOrigins(manifest intentdomain.Intent, payload *cdkgen.PayloadManifest) map[string]assetOrigin {
	origins := make(map[string]assetOrigin, len(manifest.Spec.Assets))
	observed := isObservedIntent(manifest)
	generated := map[string]bool{}
	if payload != nil {
		for _, name := range payload.GeneratedAssets {
			generated[name] = true
		}
	}
	var catalog *cdkgen.Catalog
	if payload != nil {
		catalog = cdkgen.EmbeddedProvider().Catalog()
	}
	for _, asset := range manifest.Spec.Assets {
		switch {
		case observed:
			origins[asset.Name] = assetOrigin{Origin: originObserved, Label: "observed"}
		case payload != nil && generated[asset.Name]:
			entry := assetOrigin{Origin: originGenerated, Label: "template"}
			if catalog != nil {
				if selected, err := catalog.Select(asset.Type, asset.Properties); err == nil && selected != nil {
					entry.Template = selected.ID
				}
			}
			origins[asset.Name] = entry
		case payload != nil && strings.EqualFold(asset.Type, "AWSResource"):
			origins[asset.Name] = assetOrigin{Origin: originGenerated, Label: "fallback", Template: "aws.fallback.cfn-resource"}
		case payload != nil:
			origins[asset.Name] = assetOrigin{Origin: originNative, Label: "native driver"}
		default:
			origins[asset.Name] = assetOrigin{Origin: originUserCDK, Label: "user-cdk"}
		}
	}
	return origins
}

// buildIntentDocument renders one intent for the UI.
func buildIntentDocument(ctx context.Context, store guardianapi.Store, manifest intentdomain.Intent, partitionName string, partitionLabels map[string]string, versionID string, state *statedomain.IntentState, runtime intentTaskRuntime, assetOrder []string, latest *DeploymentView, deps map[string]*statedomain.IntentState, enableFlowTopology bool, evaluator FlowStateEvaluator) IntentDocument {
	status, displayStatus, health, summary := deriveIntentPresentation(state, runtime)
	if status == string(statedomain.StatusBlocked) {
		if s := blockedSummary(state, deps); s != "" {
			summary = s
		}
	}
	lastUpdatedAt := latestStateTimestamp(state)
	outputs := map[string]string{}
	if state != nil {
		outputs = redactIntentOutputsForUI(manifest.Spec.Assets, state.Outputs)
	}
	doc := IntentDocument{
		Name:              manifest.Metadata.Name,
		Manifest:          redactIntentManifestForUI(manifest),
		ManifestVersionID: versionID,
		State:             state,
		ObservedHealth:    statedomain.CloneHealthObservation(stateHealth(state)),
		ApplyReadiness:    statedomain.CloneApplyReadiness(stateApplyReadiness(state)),
		Status:            status,
		DisplayStatus:     displayStatus,
		Health:            health,
		Summary:           summary,
		TaskActive:        runtime.Active,
		TaskTimedOut:      runtime.TimedOut,
		TargetSummary:     formatTarget(resolveTarget(state, manifest.Spec.Target)),
		Joined:            append([]string(nil), manifest.Spec.Joins...),
		Locked:            manifest.Spec.Locked,
		Outputs:           outputs,
		OutputHints:       assetdefs.ResolveIntentOutputHints(manifest.Spec.Hints),
		LastUpdatedAt:     lastUpdatedAt,
	}
	if latest != nil {
		doc.LastDeployment = &DeploymentSummary{
			DeploymentRevision: latest.DeploymentRevision,
			CreatedAt:          latest.CreatedAt,
			Target:             latest.Target,
			TaskIDs:            append([]string(nil), latest.TaskIDs...),
			Outputs:            redactIntentOutputsForUI(manifest.Spec.Assets, latest.Outputs),
		}
		if latest.CreatedAt.After(doc.LastUpdatedAt) {
			doc.LastUpdatedAt = latest.CreatedAt
		}
	}

	specByName := map[string]assetdomain.Spec{}
	for _, asset := range manifest.Spec.Assets {
		specByName[asset.Name] = asset
	}
	orderedAssets := append([]string(nil), assetOrder...)
	idx := indexObservedState(state)
	synthetic := map[string]bool{}
	payloadManifest, hasPayload := generatedPayloadManifestForIntent(ctx, store, partitionName, manifest)
	origin := intentOriginResolved(manifest, partitionLabels, payloadManifest, hasPayload)
	doc.Origin = origin.Origin
	doc.OriginLabel = origin.Label
	doc.OriginDetail = origin.Detail
	origins := assetOrigins(manifest, payloadManifest)
	logicalAssets := map[string]string{}
	observedResources := map[string]statedomain.ResourceObservation{}
	if state != nil && len(state.Resources) > 0 {
		existing := make(map[string]struct{}, len(specByName)+len(orderedAssets))
		for name := range specByName {
			existing[name] = struct{}{}
		}
		for _, name := range orderedAssets {
			existing[name] = struct{}{}
		}
		logicalAssets = make(map[string]string, len(state.Resources))
		for _, resource := range state.Resources {
			if resource.AssetName != "" {
				logicalAssets[resource.LogicalID] = resource.AssetName
			}
		}
		latestRevision := map[string]statedomain.ResourceObservation{}
		for _, resource := range state.Resources {
			if !resource.Ephemeral || strings.TrimSpace(resource.Parent) == "" {
				continue
			}
			current, ok := latestRevision[resource.Parent]
			if !ok || resource.LiveUpdatedAt.After(current.LiveUpdatedAt) {
				latestRevision[resource.Parent] = resource
			}
		}
		for _, resource := range state.Resources {
			name := strings.TrimSpace(resource.AssetName)
			if name == "" || resource.Ephemeral {
				continue
			}
			if _, exists := existing[name]; exists {
				continue
			}
			var properties map[string]any
			specType := assetdomain.TypeAWSResource
			switch strings.ToLower(strings.TrimSpace(resource.Provider)) {
			case "gcp", "kubernetes":
				specType = assetdomain.TypeObservedResource
				properties = map[string]any{
					"provider":     strings.ToLower(strings.TrimSpace(resource.Provider)),
					"resourceType": resource.CfnType,
					"resourceName": firstNonEmpty(resource.PhysicalID, resource.Name, resource.LogicalID),
					"state":        resource.LiveStatus,
					"existing":     true,
				}
				if resource.Location != "" {
					properties["location"] = resource.Location
					properties["namespace"] = resource.Location
				}
				if revision, ok := latestRevision[resource.LogicalID]; ok {
					properties["latestRevision"] = firstNonEmpty(revision.Name, revision.PhysicalID, revision.LogicalID)
				}
			default:
				properties = map[string]any{
					"cfnType":   resource.CfnType,
					"logicalId": resource.LogicalID,
					"existing":  true,
				}
				if resource.Condition != "" {
					properties["condition"] = resource.Condition
				}
				if resource.DriftStatus != "" {
					properties["driftStatus"] = resource.DriftStatus
				}
			}
			if resource.PhysicalID != "" {
				properties["physicalId"] = resource.PhysicalID
			}
			if resource.LiveStatus != "" {
				properties["liveStatus"] = resource.LiveStatus
			}
			dependsOn := make([]string, 0, len(resource.DependsOn))
			for _, logicalID := range resource.DependsOn {
				if dependency, ok := logicalAssets[logicalID]; ok {
					dependsOn = append(dependsOn, dependency)
				}
			}
			specByName[name] = assetdomain.Spec{
				Type:       specType,
				Name:       name,
				DependsOn:  dependsOn,
				Properties: properties,
			}
			orderedAssets = append(orderedAssets, name)
			existing[name] = struct{}{}
			synthetic[name] = true
			origins[name] = assetOrigin{Origin: originObserved, Label: "observed resource"}
			observedResources[name] = resource
		}
	}
	for _, name := range orderedAssets {
		spec, ok := specByName[name]
		if !ok {
			continue
		}
		assetDoc := buildAssetDocument(ctx, partitionName, manifest.Metadata.Name, spec, origins[spec.Name], manifest.Spec.Hints, state, runtime, latest, deps, enableFlowTopology, evaluator, idx)
		assetDoc.Synthetic = synthetic[spec.Name]
		if resource, ok := observedResources[spec.Name]; ok {
			if parent := strings.TrimSpace(logicalAssets[resource.Parent]); parent != "" {
				assetDoc.ParentAsset = parent
			}
			for _, relation := range resource.Relations {
				target := strings.TrimSpace(logicalAssets[relation.Target])
				if target == "" {
					continue
				}
				assetDoc.Relations = append(assetDoc.Relations, AssetRelation{
					Kind:   relation.Kind,
					Target: target,
					Label:  relation.Label,
				})
			}
		}
		doc.Assets = append(doc.Assets, assetDoc)
	}
	return doc
}

func buildAssetDocument(ctx context.Context, partitionName, intentName string, spec assetdomain.Spec, origin assetOrigin, intentHints []assetdomain.Hint, state *statedomain.IntentState, runtime intentTaskRuntime, latest *DeploymentView, deps map[string]*statedomain.IntentState, enableFlowTopology bool, evaluator FlowStateEvaluator, idx *observedStateIndex) AssetDocument {
	status, displayStatus, health, summary := deriveAssetPresentation(state, spec.Name, runtime, idx)
	if status == string(statedomain.StatusBlocked) {
		if s := blockedSummary(state, deps); s != "" {
			summary = s
		}
	}
	assetSummary, facts, service, ports, replicas := assetFacts(spec, assetOutputs(state, spec.Name))
	if summary == "" {
		summary = assetSummary
	}
	if summary == "" {
		summary = strings.ToLower(spec.Type) + " asset"
	}
	version := latestAssetVersion(latest, spec.Name)
	if version == "" {
		version = strings.TrimSpace(spec.Version)
	}
	if version != "" {
		facts = append([]Fact{{Label: "Release", Value: version}}, facts...)
	}
	refs := uniqueRefs(spec.Properties)
	flowMetricGroups := normalizeFlowMetricGroups(spec.FlowMetricGroups)
	flowState := ""
	flowSummary := ""
	flowSource := ""
	var flowUpdatedAt time.Time
	if enableFlowTopology && len(flowMetricGroups) > 0 {
		flowState = "unknown"
		flowSummary = "Awaiting flow telemetry"
		if evaluator != nil {
			flow := evaluator.Evaluate(ctx, FlowAssetContext{
				Partition:      partitionName,
				Intent:         intentName,
				Asset:          spec.Name,
				IntentState:    state,
				Runtime:        runtime,
				MetricGroups:   flowMetricGroups,
				ObservedHealth: stateAssetHealth(state, spec.Name),
				ApplyReadiness: stateAssetApplyReadiness(state, spec.Name),
				Now:            time.Now().UTC(),
			})
			if v := strings.TrimSpace(flow.State); v != "" {
				flowState = v
			}
			if v := strings.TrimSpace(flow.Summary); v != "" {
				flowSummary = v
			}
			flowSource = strings.TrimSpace(flow.Source)
			flowUpdatedAt = flow.UpdatedAt
		}
	}
	return AssetDocument{
		ID:               intentName + "/" + spec.Name,
		Name:             spec.Name,
		Type:             spec.Type,
		Version:          version,
		Origin:           origin.Origin,
		OriginLabel:      origin.Label,
		Template:         origin.Template,
		DependsOn:        append([]string(nil), spec.DependsOn...),
		FlowMetricGroups: append([]string(nil), flowMetricGroups...),
		FlowState:        flowState,
		FlowSummary:      flowSummary,
		FlowSource:       flowSource,
		FlowUpdatedAt:    flowUpdatedAt,
		ObservedHealth:   statedomain.CloneHealthObservation(stateAssetHealth(state, spec.Name)),
		ApplyReadiness:   statedomain.CloneApplyReadiness(stateAssetApplyReadiness(state, spec.Name)),
		Status:           status,
		DisplayStatus:    displayStatus,
		Health:           health,
		Summary:          summary,
		TaskActive:       runtime.Active,
		TaskTimedOut:     runtime.TimedOut,
		Outputs:          redactAssetOutputsForUI(spec.Type, assetOutputs(state, spec.Name)),
		QuickFacts:       facts,
		References:       refs,
		Service:          service,
		Ports:            ports,
		Replicas:         replicas,
		Properties:       redactSecretPropertiesForUI(spec.Type, spec.Properties),
		Payload:          copyStringMap(spec.Payload),
		Hints:            assetdefs.ResolveAssetHints(spec.Type, spec.Name, spec.Hints, intentHints),
	}
}

func buildPartitionHealth(intents []IntentDocument, partitionState *statedomain.PartitionState) PartitionHealth {
	services := make([]ServiceHealth, 0)
	health := PartitionHealth{}
	assetCount := 0
	intentAttention := 0
	intentFailing := 0
	intentLocked := 0
	for _, intent := range intents {
		switch intent.Health {
		case "attention", "drifted":
			intentAttention++
		case "drifted-locked":
			intentLocked++
		case "failing":
			intentFailing++
		}
		for _, asset := range intent.Assets {
			assetCount++
			if asset.Service {
				service := ServiceHealth{
					ID:            intent.Name + "/" + asset.Name,
					Intent:        intent.Name,
					Asset:         asset.Name,
					Type:          asset.Type,
					Status:        asset.Health,
					DisplayStatus: asset.DisplayStatus,
					Summary:       asset.Summary,
					Target:        intent.TargetSummary,
					TaskActive:    asset.TaskActive,
					TaskTimedOut:  asset.TaskTimedOut,
					Ports:         append([]string(nil), asset.Ports...),
					Replicas:      asset.Replicas,
					LastUpdatedAt: intent.LastUpdatedAt,
				}
				services = append(services, service)
			}
			switch asset.Health {
			case "healthy":
				health.Healthy++
			case "attention", "drifted":
				health.Attention++
			case "drifted-locked":
				health.Locked++
			case "failing":
				health.Failing++
			default:
				health.Pending++
			}
		}
	}
	sort.Slice(services, func(i, j int) bool {
		if services[i].Intent == services[j].Intent {
			return services[i].Asset < services[j].Asset
		}
		return services[i].Intent < services[j].Intent
	})
	health.Services = services

	switch {
	case health.Failing > 0 || intentFailing > 0:
		health.Status = "failing"
		health.DisplayStatus = "Needs action"
	case health.Attention > 0 || intentAttention > 0:
		health.Status = "attention"
		health.DisplayStatus = "Attention"
	case health.Pending > 0:
		health.Status = "pending"
		health.DisplayStatus = "Progressing"
	case health.Locked > 0 || intentLocked > 0:
		health.Status = "locked"
		health.DisplayStatus = "Locked"
	default:
		health.Status = "healthy"
		health.DisplayStatus = "Stable"
	}
	if partitionState != nil && len(partitionState.Errors) > 0 {
		health.Status = "failing"
		health.DisplayStatus = "Invalid"
	}
	switch {
	case partitionState != nil && len(partitionState.Errors) > 0:
		health.Summary = formatCountSummary(len(partitionState.Errors), "partition error", "requires", "require", "attention")
	case assetCount == 0:
		health.Summary = "No assets modeled yet."
	case health.Status == "failing" && health.Failing == 0 && intentFailing > 0:
		health.Summary = formatCountSummary(intentFailing, "intent", "reports", "report", "an unhealthy live state")
	case health.Status == "attention" && health.Attention == 0 && intentAttention > 0:
		health.Summary = formatCountSummary(intentAttention, "intent", "needs", "need", "attention")
	case health.Status == "healthy":
		health.Summary = formatCountSummary(assetCount, "asset", "matches", "match", "desired state")
	case health.Status == "pending":
		health.Summary = formatCountSummary(health.Pending, "asset", "is", "are", "still progressing")
	case health.Status == "attention":
		health.Summary = formatCountSummary(health.Attention, "asset", "needs", "need", "attention")
	default:
		health.Summary = formatCountSummary(health.Failing, "asset", "is", "are", "failing")
	}
	return health
}

func formatCountSummary(count int, noun, singularVerb, pluralVerb, phrase string) string {
	if count == 1 {
		return fmt.Sprintf("1 %s %s %s.", noun, singularVerb, phrase)
	}
	return fmt.Sprintf("%d %ss %s %s.", count, noun, pluralVerb, phrase)
}

func topologyTier(provider, resourceType string) string {
	resourceType = strings.TrimSpace(resourceType)
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "gcp":
		switch {
		case strings.HasPrefix(resourceType, "run.googleapis.com/"),
			strings.HasPrefix(resourceType, "storage.googleapis.com/"),
			strings.HasPrefix(resourceType, "secretmanager.googleapis.com/"),
			strings.HasPrefix(resourceType, "sqladmin.googleapis.com/"):
			return "application"
		case strings.HasPrefix(resourceType, "logging.googleapis.com/"),
			strings.HasPrefix(resourceType, "monitoring.googleapis.com/"):
			return "observability"
		default:
			return "infrastructure"
		}
	case "kubernetes":
		switch {
		case strings.EqualFold(resourceType, "ConfigMap"),
			strings.EqualFold(resourceType, "Secret"),
			strings.EqualFold(resourceType, "NetworkPolicy"),
			strings.EqualFold(resourceType, "PersistentVolumeClaim"),
			strings.EqualFold(resourceType, "ServiceAccount"):
			return "infrastructure"
		default:
			return "application"
		}
	}
	switch {
	case strings.HasPrefix(resourceType, "AWS::EC2::"),
		strings.HasPrefix(resourceType, "AWS::IAM::"),
		strings.HasPrefix(resourceType, "AWS::SSM::"),
		strings.HasPrefix(resourceType, "AWS::CloudFormation::"):
		return "infrastructure"
	case strings.HasPrefix(resourceType, "AWS::Logs::"):
		return "observability"
	default:
		return "application"
	}
}

func buildTopology(partition partitiondomain.Partition, intents []IntentDocument) TopologyData {
	partitionNodeID := "partition:" + partition.Metadata.Name
	intentLevels := computeIntentLevels(intents)
	nodes := []TopologyNode{{
		ID:            partitionNodeID,
		Label:         partition.Metadata.Name,
		Kind:          "partition",
		Status:        "healthy",
		DisplayStatus: "Partition",
		Health:        "healthy",
		Level:         0,
		Description:   "Guardian partition",
		Meta: map[string]string{
			"deletionPolicy": partition.Spec.DeletionPolicy,
			"reconciliation": partition.Spec.Reconciliation.Mode,
		},
	}}
	edges := make([]TopologyEdge, 0)
	for _, intent := range intents {
		intentNodeID := "intent:" + intent.Name
		nodes = append(nodes, TopologyNode{
			ID:            intentNodeID,
			Label:         intent.Name,
			Kind:          "intent",
			ParentID:      partitionNodeID,
			Intent:        intent.Name,
			Status:        intent.Status,
			DisplayStatus: intent.DisplayStatus,
			Health:        intent.Health,
			Level:         intentLevels[intent.Name] + 1,
			Description:   intent.Summary,
			Meta: map[string]string{
				"target": intent.TargetSummary,
				"locked": fmt.Sprintf("%t", intent.Locked),
			},
		})
		edges = append(edges, TopologyEdge{From: partitionNodeID, To: intentNodeID, Kind: "contains"})
		for _, join := range intent.Joined {
			edges = append(edges, TopologyEdge{
				From: "intent:" + join,
				To:   intentNodeID,
				Kind: "join",
			})
		}
		assetLevels := computeAssetLevels(intent.Assets)
		assetNames := make(map[string]struct{}, len(intent.Assets))
		parentByName := make(map[string]string, len(intent.Assets))
		for _, asset := range intent.Assets {
			assetNames[asset.Name] = struct{}{}
			parentByName[asset.Name] = asset.ParentAsset
		}
		assetDepth := make(map[string]int, len(intent.Assets))
		var depthOf func(string, map[string]bool) int
		depthOf = func(name string, visiting map[string]bool) int {
			if depth, ok := assetDepth[name]; ok {
				return depth
			}
			parent := parentByName[name]
			if parent == "" || visiting[parent] {
				return 0
			}
			if _, ok := assetNames[parent]; !ok {
				return 0
			}
			visiting[name] = true
			depth := depthOf(parent, visiting) + 1
			delete(visiting, name)
			assetDepth[name] = depth
			return depth
		}
		for _, asset := range intent.Assets {
			depthOf(asset.Name, map[string]bool{})
		}
		for _, asset := range intent.Assets {
			assetNodeID := "asset:" + intent.Name + ":" + asset.Name
			parentNodeID := intentNodeID
			if parent := strings.TrimSpace(asset.ParentAsset); parent != "" && parent != asset.Name {
				if _, ok := assetNames[parent]; ok {
					parentNodeID = "asset:" + intent.Name + ":" + parent
				}
			}
			assetMeta := map[string]string{
				"type": asset.Type,
			}
			for _, key := range []string{
				"cfnType", "logicalId", "physicalId", "liveStatus", "driftStatus",
				"provider", "resourceType", "resourceName", "location", "latestRevision", "state",
			} {
				if value, ok := asset.Properties[key].(string); ok && strings.TrimSpace(value) != "" {
					assetMeta[key] = value
				}
			}
			resourceType := firstNonEmpty(assetMeta["resourceType"], assetMeta["cfnType"])
			if resourceType != "" {
				assetMeta["tier"] = topologyTier(assetMeta["provider"], resourceType)
			}
			if asset.FlowSummary != "" {
				assetMeta["flowSummary"] = asset.FlowSummary
			}
			if asset.FlowSource != "" {
				assetMeta["flowSource"] = asset.FlowSource
			}
			nodes = append(nodes, TopologyNode{
				ID:               assetNodeID,
				Label:            asset.Name,
				Kind:             "asset",
				ParentID:         parentNodeID,
				Intent:           intent.Name,
				Asset:            asset.Name,
				AssetType:        asset.Type,
				Status:           asset.Status,
				DisplayStatus:    asset.DisplayStatus,
				Health:           asset.Health,
				FlowState:        asset.FlowState,
				FlowSource:       asset.FlowSource,
				FlowUpdatedAt:    asset.FlowUpdatedAt,
				FlowMetricGroups: append([]string(nil), asset.FlowMetricGroups...),
				Level:            intentLevels[intent.Name] + assetLevels[asset.Name] + assetDepth[asset.Name] + 2,
				Description:      asset.Summary,
				Meta:             assetMeta,
			})
			edges = append(edges, TopologyEdge{From: parentNodeID, To: assetNodeID, Kind: "contains"})
			// Observed synthetic assets already carry semantic relations from
			// the template. Their raw DependsOn set includes deployment-order
			// and IAM/VPC noise, so keep it only for authored assets.
			if !asset.Synthetic {
				for _, dep := range asset.DependsOn {
					edges = append(edges, TopologyEdge{
						From: "asset:" + intent.Name + ":" + dep,
						To:   assetNodeID,
						Kind: "dependsOn",
					})
				}
			}
			for _, relation := range asset.Relations {
				if _, ok := assetNames[relation.Target]; !ok {
					continue
				}
				edges = append(edges, TopologyEdge{
					From:  assetNodeID,
					To:    "asset:" + intent.Name + ":" + relation.Target,
					Kind:  relation.Kind,
					Label: relation.Label,
				})
			}
			for _, ref := range uniqueRefs(asset.Properties) {
				sourceIntent := strings.SplitN(ref, ".", 2)[0]
				edges = append(edges, TopologyEdge{
					From:  "intent:" + sourceIntent,
					To:    assetNodeID,
					Kind:  "outputRef",
					Label: ref,
				})
			}
		}
	}
	return TopologyData{
		Partition: partition.Metadata.Name,
		Nodes:     nodes,
		Edges:     edges,
	}
}

func normalizeFlowMetricGroups(groups []string) []string {
	if len(groups) == 0 {
		return nil
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(groups))
	for _, raw := range groups {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	if len(out) == 0 {
		return nil
	}
	sort.Strings(out)
	return out
}

func computeIntentLevels(intents []IntentDocument) map[string]int {
	docs := map[string]IntentDocument{}
	for _, intent := range intents {
		docs[intent.Name] = intent
	}
	levels := map[string]int{}
	var visit func(name string, stack map[string]struct{}) int
	visit = func(name string, stack map[string]struct{}) int {
		if level, ok := levels[name]; ok {
			return level
		}
		if _, ok := stack[name]; ok {
			return 0
		}
		stack[name] = struct{}{}
		level := 0
		if intent, ok := docs[name]; ok {
			for _, dep := range intent.Joined {
				if candidate := visit(dep, stack) + 1; candidate > level {
					level = candidate
				}
			}
		}
		delete(stack, name)
		levels[name] = level
		return level
	}
	for name := range docs {
		visit(name, map[string]struct{}{})
	}
	return levels
}

func computeAssetLevels(assets []AssetDocument) map[string]int {
	docs := map[string]AssetDocument{}
	for _, asset := range assets {
		docs[asset.Name] = asset
	}
	levels := map[string]int{}
	var visit func(name string, stack map[string]struct{}) int
	visit = func(name string, stack map[string]struct{}) int {
		if level, ok := levels[name]; ok {
			return level
		}
		if _, ok := stack[name]; ok {
			return 0
		}
		stack[name] = struct{}{}
		level := 0
		if asset, ok := docs[name]; ok {
			for _, dep := range asset.DependsOn {
				if candidate := visit(dep, stack) + 1; candidate > level {
					level = candidate
				}
			}
		}
		delete(stack, name)
		levels[name] = level
		return level
	}
	for name := range docs {
		visit(name, map[string]struct{}{})
	}
	return levels
}

func (s *Server) latestDeploymentsByIntent(ctx context.Context, partitionName string, intentNames []string) (map[string]*DeploymentView, error) {
	out := make(map[string]*DeploymentView, len(intentNames))
	for _, intentName := range intentNames {
		deployments, err := s.loadIntentDeployments(ctx, partitionName, intentName, PartitionHistoryOptions{LimitPerIntent: 1})
		if err != nil {
			return nil, err
		}
		if len(deployments) > 0 {
			deployment := deployments[0]
			out[intentName] = &deployment
		}
	}
	return out, nil
}

func (s *Server) loadIntentDeployments(ctx context.Context, partitionName, intentName string, opts PartitionHistoryOptions) ([]DeploymentView, error) {
	records, err := historyquery.LoadDeploymentRecords(ctx, s.store, partitionName, intentName, historyquery.DeploymentFilter{
		Limit: opts.LimitPerIntent,
		Since: opts.Since,
		Until: opts.Until,
	})
	if err != nil {
		return nil, err
	}
	deployments := make([]DeploymentView, 0, len(records))
	for _, record := range records {
		logs, err := readLogEntries(ctx, s.store, paths.ArchiveLogs(partitionName, intentName, record.DeploymentRevision))
		if err != nil {
			return nil, err
		}
		deployments = append(deployments, buildDeploymentView(record, logs))
	}
	return deployments, nil
}

func buildDeploymentView(record historydomain.DeploymentRecord, logs []taskdomain.LogEntry) DeploymentView {
	assets := map[string]*AssetDeployment{}
	for _, assetName := range sortedMapKeys(record.AssetVersionIDs) {
		assets[assetName] = &AssetDeployment{
			Asset:         assetName,
			Version:       strings.TrimSpace(record.AssetVersions[assetName]),
			Status:        "healthy",
			DisplayStatus: "Pushed",
			Summary:       "Apply completed",
			Logs:          []taskdomain.LogEntry{},
			Outputs:       map[string]string{},
		}
	}
	for _, entry := range logs {
		if strings.TrimSpace(entry.Asset) == "" {
			continue
		}
		item, ok := assets[entry.Asset]
		if !ok {
			item = &AssetDeployment{
				Asset:         entry.Asset,
				Version:       strings.TrimSpace(record.AssetVersions[entry.Asset]),
				Status:        "healthy",
				DisplayStatus: "Pushed",
				Summary:       entry.Message,
				Logs:          []taskdomain.LogEntry{},
				Outputs:       map[string]string{},
			}
			assets[entry.Asset] = item
		}
		item.Logs = append(item.Logs, entry)
		item.Summary = entry.Message
		if strings.EqualFold(entry.Level, "error") {
			item.Status = "failing"
			item.DisplayStatus = "Error"
		}
	}
	for key, value := range record.Outputs {
		assetName, outputKey, ok := splitAssetOutputKey(key)
		if !ok {
			continue
		}
		item, ok := assets[assetName]
		if !ok {
			item = &AssetDeployment{
				Asset:         assetName,
				Version:       strings.TrimSpace(record.AssetVersions[assetName]),
				Status:        "healthy",
				DisplayStatus: "Pushed",
				Summary:       "Apply completed",
				Logs:          []taskdomain.LogEntry{},
				Outputs:       map[string]string{},
			}
			assets[assetName] = item
		}
		if isSensitiveAssetOutputForUI(outputKey) {
			item.Outputs[outputKey] = redactedSecretValue
			continue
		}
		item.Outputs[outputKey] = value
	}
	items := make([]AssetDeployment, 0, len(assets))
	for _, name := range sortedAssetDeploymentKeys(assets) {
		item := assets[name]
		if item == nil {
			continue
		}
		items = append(items, AssetDeployment{
			Asset:         item.Asset,
			Version:       item.Version,
			Status:        item.Status,
			DisplayStatus: item.DisplayStatus,
			Summary:       item.Summary,
			Logs:          append([]taskdomain.LogEntry(nil), item.Logs...),
			Outputs:       copyStringMap(item.Outputs),
		})
	}
	status, displayStatus := deploymentStatusFromAssets(items)
	return DeploymentView{
		DeploymentRevision: record.DeploymentRevision,
		Intent:             record.Intent,
		CreatedAt:          record.CreatedAt,
		Target:             formatTarget(record.Target),
		TaskIDs:            append([]string(nil), record.TaskIDs...),
		ChangedAssets:      append([]string(nil), record.ChangedAssets...),
		Outputs:            redactOutputMapForUI(record.Outputs),
		Status:             status,
		DisplayStatus:      displayStatus,
		Assets:             items,
	}
}

func deploymentStatusFromAssets(assets []AssetDeployment) (string, string) {
	if len(assets) == 0 {
		return "healthy", "Ready"
	}
	hasFailing := false
	hasAttention := false
	hasPending := false
	for _, asset := range assets {
		switch asset.Status {
		case "failing":
			hasFailing = true
		case "attention":
			hasAttention = true
		case "pending":
			hasPending = true
		}
	}
	switch {
	case hasFailing:
		return "failing", "Error"
	case hasAttention:
		return "attention", "Degraded"
	case hasPending:
		return "pending", "Progressing"
	default:
		return "healthy", "Ready"
	}
}

func buildRolloutView(record historyquery.RolloutRecord) RolloutView {
	assets := make([]RolloutAssetView, 0, len(record.Assets))
	for _, asset := range record.Assets {
		assets = append(assets, RolloutAssetView{
			Name:    asset.Name,
			Type:    asset.Type,
			Version: asset.Version,
			Change:  asset.Change,
		})
	}
	return RolloutView{
		DeploymentRevision: record.DeploymentRevision,
		Intent:             record.Intent,
		CreatedAt:          record.CreatedAt,
		Target:             formatTarget(record.Target),
		TaskIDs:            append([]string(nil), record.TaskIDs...),
		Current:            record.Current,
		NewIntent:          record.NewIntent,
		SelfHealing:        record.SelfHealing,
		Rollback:           record.Rollback,
		RollbackTo:         record.RollbackTo,
		RollbackReason:     record.RollbackReason,
		Summary:            record.Summary,
		Assets:             assets,
	}
}

func latestAssetVersion(latest *DeploymentView, assetName string) string {
	if latest == nil {
		return ""
	}
	for _, asset := range latest.Assets {
		if asset.Asset == assetName {
			return strings.TrimSpace(asset.Version)
		}
	}
	return ""
}

func (s *Server) recentEvents(ctx context.Context, partitionName string, limit int) ([]TimelineEntry, error) {
	entries, err := s.store.ListDir(ctx, paths.StateEventsDir(partitionName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir || !strings.HasSuffix(entry.Name, ".json") {
			continue
		}
		files = append(files, entry.Name)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	if limit > 0 && len(files) > limit {
		files = files[:limit]
	}
	timeline := make([]TimelineEntry, 0, len(files))
	for _, name := range files {
		var event historydomain.EventRecord
		if err := readJSON(ctx, s.store, paths.EventState(partitionName, strings.TrimSuffix(name, ".json")), &event); err != nil {
			return nil, err
		}
		timeline = append(timeline, buildEventTimeline(event))
	}
	sort.Slice(timeline, func(i, j int) bool {
		return timeline[i].Timestamp.After(timeline[j].Timestamp)
	})
	return timeline, nil
}

func (s *Server) events(ctx context.Context, partitionName string, opts PartitionHistoryOptions) ([]TimelineEntry, error) {
	filter := historyquery.DeploymentFilter{Since: opts.Since, Until: opts.Until}
	entries, err := s.store.ListDir(ctx, paths.StateEventsDir(partitionName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	timeline := make([]TimelineEntry, 0)
	for _, entry := range entries {
		if entry.IsDir || !strings.HasSuffix(entry.Name, ".json") {
			continue
		}
		var event historydomain.EventRecord
		if err := readJSON(ctx, s.store, paths.EventState(partitionName, strings.TrimSuffix(entry.Name, ".json")), &event); err != nil {
			return nil, err
		}
		if !filter.Match(event.CreatedAt) {
			continue
		}
		timeline = append(timeline, buildEventTimeline(event))
	}
	sort.Slice(timeline, func(i, j int) bool {
		return timeline[i].Timestamp.After(timeline[j].Timestamp)
	})
	return timeline, nil
}

func buildEventTimeline(event historydomain.EventRecord) TimelineEntry {
	status, display := classifyEvent(event)
	return TimelineEntry{
		Kind:               "event",
		Timestamp:          event.CreatedAt,
		Intent:             event.Intent,
		Status:             status,
		DisplayStatus:      display,
		Title:              humanizeWords(event.Type),
		Message:            event.Message,
		DeploymentRevision: event.DeploymentRevision,
		TaskID:             event.TaskID,
		Details:            copyStringMap(event.Details),
	}
}

func classifyEvent(event historydomain.EventRecord) (string, string) {
	switch event.Type {
	case "task.failed":
		return "failing", "Failed"
	case "drift.detected":
		return "attention", "Drift"
	case "deploy.completed":
		return "healthy", "Pushed"
	case "intent.blocked":
		return "attention", "Blocked"
	case "intent.unblocked":
		return "healthy", "Unblocked"
	case "partition.pushed":
		if event.Details["is_new"] == "true" {
			return "pending", "Started"
		}
		return "neutral", "Updated"
	case "partition.status.updated":
		return classifyPartitionStatus(event.Details["status"], event.Details["displayStatus"])
	case "rollback.triggered", "rollback.applied":
		return "attention", "Rollback"
	}
	status := strings.ToLower(strings.TrimSpace(event.Details["status"]))
	switch {
	case strings.Contains(status, "failed") || strings.Contains(strings.ToLower(event.Type), "error"):
		return "failing", "Error"
	case strings.Contains(status, "drifted") || strings.Contains(strings.ToLower(event.Type), "orphaned"):
		return "attention", "Attention"
	case strings.Contains(strings.ToLower(event.Type), "queued"):
		return "pending", "Queued"
	case strings.Contains(status, "healthy") || strings.Contains(strings.ToLower(event.Type), "archived"):
		return "healthy", "Stable"
	default:
		return "neutral", "Event"
	}
}

func classifyPartitionStatus(status, displayStatus string) (string, string) {
	status = strings.ToLower(strings.TrimSpace(status))
	display := strings.TrimSpace(displayStatus)
	if display == "" {
		display = humanizeWords(status)
	}
	switch {
	case status == "healthy" || strings.EqualFold(displayStatus, "Stable"):
		return "healthy", "Ready"
	case status == "progressing" || strings.EqualFold(displayStatus, "Progressing"):
		return "pending", "Progressing"
	case status == "failing" || strings.EqualFold(displayStatus, "Needs action"):
		return "failing", display
	case status == "attention":
		return "attention", display
	case status == "invalid":
		return "failing", display
	case status == "compiled":
		return "pending", display
	default:
		return "neutral", display
	}
}

func deriveIntentPresentation(state *statedomain.IntentState, runtime intentTaskRuntime) (string, string, string, string) {
	if state == nil {
		return "Unknown", "Waiting", "pending", "Waiting for first reconcile"
	}
	idx := indexObservedState(state)
	if runtime.TimedOut {
		return "TimedOut", "Attention", "attention", "The latest reconcile task exceeded the worker lease window"
	}
	switch state.Status {
	case statedomain.StatusHealthy:
		if displayStatus, health, summary, ok := observedIntentHealthPresentation(state, idx); ok {
			return string(state.Status), displayStatus, health, summary
		}
		return string(state.Status), "No diff", "healthy", "Desired and live state match"
	case statedomain.StatusChecking:
		if displayStatus, health, summary, ok := observedIntentHealthPresentation(state, idx); ok {
			return string(state.Status), displayStatus, health, summary
		}
		return string(state.Status), "Checking", "pending", "Validating that drift can be applied safely"
	case statedomain.StatusDiffing:
		if displayStatus, health, summary, ok := observedIntentHealthPresentation(state, idx); ok {
			return string(state.Status), displayStatus, health, summary
		}
		return string(state.Status), "Comparing", "pending", "Comparing desired and live state"
	case statedomain.StatusApplying:
		if displayStatus, health, summary, ok := observedIntentHealthPresentation(state, idx); ok {
			return string(state.Status), displayStatus, health, summary
		}
		return string(state.Status), "Pushing", "pending", "Applying the latest blueprint"
	case statedomain.StatusDiffFailed, statedomain.StatusCheckFailed, statedomain.StatusApplyFailed:
		return string(state.Status), "Error", "failing", valueOrDefault(observedFailureSummary(state), valueOrDefault(pointerString(state.LastError), "The last task failed"))
	case statedomain.StatusDrifted:
		detail := driftDetail(state.Drift)
		if _, _, observedSummary, ok := observedIntentHealthPresentation(state, idx); ok {
			return string(state.Status), "Diff found", "drifted", combineDriftSummary(combineDriftSummary("Drift detected and waiting for push", detail), observedSummary)
		}
		if detail != "" {
			return string(state.Status), "Diff found", "drifted", combineDriftSummary("Drift detected and waiting for push", detail)
		}
		return string(state.Status), "Diff found", "drifted", "Drift detected and waiting for push"
	case statedomain.StatusDriftedLocked:
		detail := driftDetail(state.Drift)
		if _, _, observedSummary, ok := observedIntentHealthPresentation(state, idx); ok {
			return string(state.Status), "Locked drift", "drifted-locked", combineDriftSummary(combineDriftSummary("Drift detected but the intent is locked", detail), observedSummary)
		}
		if detail != "" {
			return string(state.Status), "Locked drift", "drifted-locked", combineDriftSummary("Drift detected but the intent is locked", detail)
		}
		return string(state.Status), "Locked drift", "drifted-locked", "Drift detected but the intent is locked"
	case statedomain.StatusObserved:
		if displayStatus, health, summary, ok := observedIntentHealthPresentation(state, idx); ok {
			return string(state.Status), displayStatus, health, summary
		}
		return string(state.Status), "Observed", "healthy", "Live state matches the desired CDK app"
	case statedomain.StatusObservedDrifted:
		detail := driftDetail(state.Drift)
		if _, _, observedSummary, ok := observedIntentHealthPresentation(state, idx); ok {
			return string(state.Status), "Observed drift", "attention", combineDriftSummary(combineDriftSummary("Live state differs from the desired CDK app", detail), observedSummary)
		}
		if detail != "" {
			return string(state.Status), "Observed drift", "attention", combineDriftSummary("Live state differs from the desired CDK app", detail)
		}
		return string(state.Status), "Observed drift", "attention", "Live state differs from the desired CDK app"
	case statedomain.StatusBlocked:
		return string(state.Status), "Blocked", "attention", "Waiting for joined intents to become healthy"
	case statedomain.StatusDestroying:
		return string(state.Status), "Removing", "pending", "Destroying provisioned assets"
	case statedomain.StatusDestroyed:
		return string(state.Status), "Removed", "pending", "Intent was destroyed"
	default:
		return string(state.Status), humanizeWords(string(state.Status)), "pending", humanizeWords(string(state.Status))
	}
}

// observedStateIndex precomputes the expensive parts of observed-health
// presentation once per intent. deriveAssetPresentation is called for every
// asset and used to rescan every resource on each call (O(assets × resources)).
type observedStateIndex struct {
	age         time.Duration
	stale       bool
	hasObserved bool
	assets      map[string]struct{}
}

func indexObservedState(state *statedomain.IntentState) *observedStateIndex {
	idx := &observedStateIndex{}
	if state == nil {
		return idx
	}
	observedAt := state.Timestamps.LastObservedAt
	if state.Timestamps.LastDiffAt.After(observedAt) {
		observedAt = state.Timestamps.LastDiffAt
	}
	idx.assets = make(map[string]struct{}, len(state.Resources))
	for _, resource := range state.Resources {
		if resource.LiveUpdatedAt.After(observedAt) {
			observedAt = resource.LiveUpdatedAt
		}
		if name := strings.TrimSpace(resource.AssetName); name != "" {
			idx.assets[strings.ToLower(name)] = struct{}{}
		}
	}
	if !observedAt.IsZero() {
		idx.hasObserved = true
		idx.age = time.Since(observedAt)
		idx.stale = idx.age > observedSnapshotStaleAfter
	}
	return idx
}

func (i *observedStateIndex) isObservedAsset(name string) bool {
	if i == nil || name == "" {
		return false
	}
	_, ok := i.assets[strings.ToLower(strings.TrimSpace(name))]
	return ok
}

func (i *observedStateIndex) snapshotAge() (time.Duration, bool) {
	if i == nil || !i.hasObserved {
		return 0, false
	}
	return i.age, i.stale
}

func observedIndex(state *statedomain.IntentState, indexes []*observedStateIndex) *observedStateIndex {
	if len(indexes) > 0 && indexes[0] != nil {
		return indexes[0]
	}
	return indexObservedState(state)
}

func observedIntentHealthPresentation(state *statedomain.IntentState, indexes ...*observedStateIndex) (string, string, string, bool) {
	if state == nil {
		return "", "", "", false
	}
	if state.Health != nil {
		summary := valueOrDefault(strings.TrimSpace(state.Health.Summary), "Live target health is unknown")
		switch state.Health.Status {
		case taskdomain.HealthUnhealthy:
			return "Unhealthy", "failing", summary, true
		case taskdomain.HealthDegraded:
			return "Attention", "attention", summary, true
		}
	}
	if len(state.Resources) > 0 {
		if age, stale := observedIndex(state, indexes).snapshotAge(); stale {
			summary := fmt.Sprintf("No fresh observed snapshot for %s", humanizeDuration(age))
			if state.Health != nil {
				if parent := strings.TrimSpace(state.Health.Summary); parent != "" {
					summary += "; " + parent
				}
			}
			return "Stale", "attention", summary, true
		}
	}
	return "", "", "", false
}

func observedAssetHealthPresentation(state *statedomain.IntentState, assetName string, indexes ...*observedStateIndex) (string, string, string, bool) {
	observation := stateAssetObservation(state, assetName)
	if observation != nil {
		if observation.Health != nil {
			summary := valueOrDefault(strings.TrimSpace(observation.Health.Summary), "Live target health is unknown")
			switch observation.Health.Status {
			case taskdomain.HealthUnhealthy:
				return "Unhealthy", "failing", summary, true
			case taskdomain.HealthDegraded:
				return "Attention", "attention", summary, true
			}
		}
		if observation.ApplyReadiness != nil && observation.ApplyReadiness.Status == taskdomain.ApplyReadinessBlocked {
			return "Blocked", "attention", valueOrDefault(strings.TrimSpace(observation.ApplyReadiness.Summary), "Asset dependencies are not ready"), true
		}
	}
	idx := observedIndex(state, indexes)
	// Synthetic observed resources do not have their own AssetObservation. They
	// must inherit the stack health, otherwise a stack in DELETE_IN_PROGRESS or
	// DELETE_FAILED still renders every resource as healthy/observed.
	if !idx.isObservedAsset(assetName) {
		return "", "", "", false
	}
	if state.Health != nil {
		summary := valueOrDefault(strings.TrimSpace(state.Health.Summary), "Parent stack health is unknown")
		switch state.Health.Status {
		case taskdomain.HealthUnhealthy:
			return "Unhealthy", "failing", summary + " (inherited from parent stack)", true
		case taskdomain.HealthDegraded:
			return "Attention", "attention", summary + " (inherited from parent stack)", true
		}
	}
	if age, stale := idx.snapshotAge(); stale {
		summary := fmt.Sprintf("No fresh observed snapshot for %s", humanizeDuration(age))
		if state.Health != nil {
			if parent := strings.TrimSpace(state.Health.Summary); parent != "" {
				summary += "; " + parent
			}
		}
		return "Stale", "attention", summary, true
	}
	return "", "", "", false
}

func humanizeDuration(value time.Duration) string {
	if value < time.Minute {
		return fmt.Sprintf("%ds", int(value.Seconds()))
	}
	if value < time.Hour {
		return fmt.Sprintf("%dm", int(value.Minutes()))
	}
	if value < 24*time.Hour {
		return fmt.Sprintf("%dh", int(value.Hours()))
	}
	return fmt.Sprintf("%dd", int(value.Hours()/24))
}

func observedFailureSummary(state *statedomain.IntentState) string {
	if state == nil || state.ApplyReadiness == nil {
		return ""
	}
	if state.ApplyReadiness.Status != taskdomain.ApplyReadinessBlocked {
		return ""
	}
	return strings.TrimSpace(state.ApplyReadiness.Summary)
}

func stateHealth(state *statedomain.IntentState) *taskdomain.HealthObservation {
	if state == nil {
		return nil
	}
	return state.Health
}

func stateAssetObservation(state *statedomain.IntentState, assetName string) *taskdomain.AssetObservation {
	if state == nil || len(state.AssetObservations) == 0 {
		return nil
	}
	return state.AssetObservations[assetName]
}

func stateAssetHealth(state *statedomain.IntentState, assetName string) *taskdomain.HealthObservation {
	observation := stateAssetObservation(state, assetName)
	if observation == nil {
		return nil
	}
	return observation.Health
}

func stateAssetApplyReadiness(state *statedomain.IntentState, assetName string) *taskdomain.ApplyReadiness {
	observation := stateAssetObservation(state, assetName)
	if observation == nil {
		return nil
	}
	return observation.ApplyReadiness
}

func stateApplyReadiness(state *statedomain.IntentState) *taskdomain.ApplyReadiness {
	if state == nil {
		return nil
	}
	return state.ApplyReadiness
}

func deriveAssetPresentation(state *statedomain.IntentState, assetName string, runtime intentTaskRuntime, indexes ...*observedStateIndex) (string, string, string, string) {
	idx := observedIndex(state, indexes)
	if state == nil {
		return "Unknown", "Planned", "pending", "No reconcile state yet"
	}
	if runtime.TimedOut {
		return "TimedOut", "Attention", "attention", "The latest reconcile task timed out before this asset was revalidated"
	}
	changed := state.Drift != nil && containsString(state.Drift.ChangedAssets, assetName)
	switch state.Status {
	case statedomain.StatusHealthy:
		if displayStatus, health, summary, ok := observedAssetHealthPresentation(state, assetName, idx); ok {
			return string(state.Status), displayStatus, health, summary
		}
		return string(state.Status), "No diff", "healthy", "Matches desired state"
	case statedomain.StatusChecking:
		if displayStatus, health, summary, ok := observedAssetHealthPresentation(state, assetName, idx); ok {
			return string(state.Status), displayStatus, health, summary
		}
		return string(state.Status), "Checking", "pending", "Validating that drift can be applied safely"
	case statedomain.StatusDiffing:
		if displayStatus, health, summary, ok := observedAssetHealthPresentation(state, assetName, idx); ok {
			return string(state.Status), displayStatus, health, summary
		}
		return string(state.Status), "Comparing", "pending", "Inspecting live drift"
	case statedomain.StatusApplying:
		if displayStatus, health, summary, ok := observedAssetHealthPresentation(state, assetName, idx); ok {
			return string(state.Status), displayStatus, health, summary
		}
		return string(state.Status), "Pushing", "pending", "Applying the asset"
	case statedomain.StatusDiffFailed, statedomain.StatusCheckFailed, statedomain.StatusApplyFailed:
		if displayStatus, health, summary, ok := observedAssetHealthPresentation(state, assetName, idx); ok {
			return string(state.Status), displayStatus, health, summary
		}
		return string(state.Status), "Error", "failing", valueOrDefault(pointerString(state.LastError), "Last task failed")
	case statedomain.StatusDrifted:
		if changed {
			detail := driftDetail(state.Drift)
			if _, _, observedSummary, ok := observedAssetHealthPresentation(state, assetName, idx); ok {
				return string(state.Status), "Diff found", "drifted", combineDriftSummary(combineDriftSummary("Live state differs from blueprint", detail), observedSummary)
			}
			if detail != "" {
				return string(state.Status), "Diff found", "drifted", combineDriftSummary("Live state differs from blueprint", detail)
			}
			return string(state.Status), "Diff found", "drifted", "Live state differs from blueprint"
		}
		if displayStatus, health, summary, ok := observedAssetHealthPresentation(state, assetName, idx); ok {
			return string(state.Status), displayStatus, health, summary
		}
		return string(state.Status), "No diff", "healthy", "No current drift on this asset"
	case statedomain.StatusDriftedLocked:
		if changed {
			detail := driftDetail(state.Drift)
			if _, _, observedSummary, ok := observedAssetHealthPresentation(state, assetName, idx); ok {
				return string(state.Status), "Locked drift", "drifted-locked", combineDriftSummary(combineDriftSummary("Drift exists but push is locked", detail), observedSummary)
			}
			if detail != "" {
				return string(state.Status), "Locked drift", "drifted-locked", combineDriftSummary("Drift exists but push is locked", detail)
			}
			return string(state.Status), "Locked drift", "drifted-locked", "Drift exists but push is locked"
		}
		if displayStatus, health, summary, ok := observedAssetHealthPresentation(state, assetName, idx); ok {
			return string(state.Status), displayStatus, health, summary
		}
		return string(state.Status), "No diff", "healthy", "No current drift on this asset"
	case statedomain.StatusObserved:
		if displayStatus, health, summary, ok := observedAssetHealthPresentation(state, assetName, idx); ok {
			return string(state.Status), displayStatus, health, summary
		}
		return string(state.Status), "Observed", "healthy", "Live state matches the desired CDK app"
	case statedomain.StatusObservedDrifted:
		if changed {
			detail := driftDetail(state.Drift)
			if _, _, observedSummary, ok := observedAssetHealthPresentation(state, assetName, idx); ok {
				return string(state.Status), "Observed drift", "attention", combineDriftSummary(combineDriftSummary("Live state differs from the desired CDK app", detail), observedSummary)
			}
			if detail != "" {
				return string(state.Status), "Observed drift", "attention", combineDriftSummary("Live state differs from the desired CDK app", detail)
			}
			return string(state.Status), "Observed drift", "attention", "Live state differs from the desired CDK app"
		}
		if displayStatus, health, summary, ok := observedAssetHealthPresentation(state, assetName, idx); ok {
			return string(state.Status), displayStatus, health, summary
		}
		return string(state.Status), "Observed", "healthy", "Live state matches the desired CDK app"
	case statedomain.StatusDestroying:
		return string(state.Status), "Removing", "pending", "Destroy in progress"
	case statedomain.StatusDestroyed:
		return string(state.Status), "Removed", "pending", "Asset was destroyed"
	case statedomain.StatusBlocked:
		if displayStatus, health, summary, ok := observedAssetHealthPresentation(state, assetName, idx); ok {
			return string(state.Status), displayStatus, health, summary
		}
		return string(state.Status), "Blocked", "attention", "Waiting for intent dependencies"
	default:
		return string(state.Status), humanizeWords(string(state.Status)), "pending", humanizeWords(string(state.Status))
	}
}

func combineDriftSummary(base, observed string) string {
	base = strings.TrimSpace(base)
	observed = strings.TrimSpace(observed)
	if observed == "" {
		return base
	}
	if base == "" {
		return observed
	}
	return base + ": " + observed
}

func driftDetail(drift *taskdomain.DriftReport) string {
	if drift == nil {
		return ""
	}
	summary := strings.TrimSpace(drift.Summary)
	if len(drift.ChangedAssets) > 0 {
		assets := strings.Join(drift.ChangedAssets, ", ")
		if summary != "" {
			return summary + " [" + assets + "]"
		}
		return "changed: " + assets
	}
	return summary
}

func assetFacts(spec assetdomain.Spec, outputs map[string]string) (string, []Fact, bool, []string, int) {
	typed, _, err := assetdefs.Decode(spec)
	if err != nil {
		return strings.ToLower(spec.Type) + " asset", nil, false, nil, 0
	}
	switch value := typed.(type) {
	case *assetdefs.ComputeSpec:
		ports := computePortLabels(value.Ports)
		replicas := 1
		if value.Replicas != nil {
			replicas = *value.Replicas
		}
		facts := []Fact{
			{Label: "Image", Value: value.Image},
			{Label: "Scale", Value: fmt.Sprintf("%d pods", replicas)},
		}
		if r := value.Resources; r != nil {
			if r.Requests.CPU != "" || r.Limits.CPU != "" {
				cpuVal := r.Requests.CPU
				if r.Limits.CPU != "" {
					if cpuVal != "" {
						cpuVal += " / " + r.Limits.CPU
					} else {
						cpuVal = r.Limits.CPU
					}
				}
				facts = append(facts, Fact{Label: "CPU", Value: cpuVal})
			}
			if r.Requests.Memory != "" || r.Limits.Memory != "" {
				memVal := r.Requests.Memory
				if r.Limits.Memory != "" {
					if memVal != "" {
						memVal += " / " + r.Limits.Memory
					} else {
						memVal = r.Limits.Memory
					}
				}
				facts = append(facts, Fact{Label: "Memory", Value: memVal})
			}
		}
		if len(value.Env) > 0 {
			facts = append(facts, Fact{Label: "Env", Value: fmt.Sprintf("%d vars", len(value.Env))})
		}
		if len(value.ConfigMounts) > 0 {
			facts = append(facts, Fact{Label: "Config", Value: fmt.Sprintf("%d mounts", len(value.ConfigMounts))})
		}
		if len(value.VolumeMounts) > 0 {
			facts = append(facts, Fact{Label: "Storage", Value: fmt.Sprintf("%d mounts", len(value.VolumeMounts))})
		}
		if len(ports) > 0 {
			facts = append(facts, Fact{Label: "Ports", Value: strings.Join(ports, ", ")})
		}
		if value.HealthCheck != nil {
			facts = append(facts, Fact{Label: "Health", Value: "Configured"})
		}
		facts = appendOutputsFact(facts, computeOutputKeys(value))
		return "Compute service", facts, true, ports, replicas
	case *assetdefs.VolumeSpec:
		facts := []Fact{}
		if value.Size != "" {
			facts = append(facts, Fact{Label: "Size", Value: value.Size})
		}
		if value.AccessMode != "" {
			facts = append(facts, Fact{Label: "Access", Value: value.AccessMode})
		}
		if value.Ephemeral != nil && *value.Ephemeral {
			facts = append(facts, Fact{Label: "Mode", Value: "Ephemeral"})
		}
		facts = appendOutputsFact(facts, []string{"name"})
		return "Storage volume", facts, false, nil, 0
	case *assetdefs.ConfigSpec:
		facts := []Fact{}
		if value.Format != "" {
			facts = append(facts, Fact{Label: "Format", Value: value.Format})
		}
		if value.Content != "" {
			facts = append(facts, Fact{Label: "Inline", Value: "Yes"})
		}
		if len(value.Data) > 0 {
			facts = append(facts, Fact{Label: "Files", Value: describeConfigFiles(value.Data)})
		}
		facts = appendOutputsFact(facts, []string{"name"})
		return "Config files", facts, false, nil, 0
	case *assetdefs.ObjectStoreSpec:
		facts := []Fact{{Label: "Engine", Value: value.Engine}}
		if value.Endpoint != "" {
			facts = append(facts,
				Fact{Label: "Mode", Value: "External"},
				Fact{Label: "Endpoint", Value: value.Endpoint},
			)
		} else {
			facts = append(facts, Fact{Label: "Mode", Value: "Managed"})
		}
		if len(value.Buckets) > 0 {
			facts = append(facts, Fact{Label: "Buckets", Value: strings.Join(value.Buckets, ", ")})
		}
		facts = appendOutputsFact(facts, []string{"id", "endpoint"})
		if value.Endpoint != "" {
			return "External object store", facts, true, nil, 1
		}
		return "Object storage service", facts, true, nil, 1
	case *assetdefs.SQLDatabaseSpec:
		facts := []Fact{{Label: "Engine", Value: value.Engine}}
		if value.Version != "" {
			facts = append(facts, Fact{Label: "Version", Value: value.Version})
		}
		if value.Database != "" {
			facts = append(facts, Fact{Label: "Database", Value: value.Database})
		}
		if value.Port != nil {
			facts = append(facts, Fact{Label: "Port", Value: fmt.Sprintf("%d", *value.Port)})
		}
		ports := []string{}
		if value.Port != nil {
			ports = append(ports, fmt.Sprintf("%d", *value.Port))
		}
		facts = appendOutputsFact(facts, []string{"id", "engine", "url"})
		return "SQL database", facts, true, ports, 1
	case *assetdefs.LoadBalancerSpec:
		facts := []Fact{
			{Label: "Targets", Value: fmt.Sprintf("%d", len(value.Targets))},
			{Label: "Listeners", Value: fmt.Sprintf("%d", len(value.Listeners))},
		}
		if value.Config != "" {
			facts = append(facts, Fact{Label: "Config", Value: value.Config})
		}
		ports := make([]string, 0, len(value.Listeners))
		for _, listener := range value.Listeners {
			if listener.Port == nil {
				continue
			}
			label := fmt.Sprintf("%d", *listener.Port)
			if listener.Name != "" {
				label = listener.Name + ":" + label
			}
			ports = append(ports, label)
		}
		facts = appendOutputsFact(facts, []string{"id", "address"})
		return "Load balancer", facts, true, ports, 1
	case *assetdefs.ObservabilitySpec:
		facts := []Fact{}
		if value.Provider != "" {
			facts = append(facts, Fact{Label: "Provider", Value: value.Provider})
		}
		if value.Endpoint != "" {
			facts = append(facts, Fact{Label: "Endpoint", Value: value.Endpoint})
		}
		if len(value.Receivers) > 0 {
			facts = append(facts, Fact{Label: "Receivers", Value: strings.Join(value.Receivers, ", ")})
		}
		if len(value.Exporters) > 0 {
			facts = append(facts, Fact{Label: "Exporters", Value: strings.Join(value.Exporters, ", ")})
		}
		facts = appendOutputsFact(facts, []string{"id", "endpoint"})
		return "Observability service", facts, true, nil, 1
	case *assetdefs.ImageBuildSpec:
		facts := []Fact{
			{Label: "Repository", Value: value.Repository},
		}
		if value.Registry != "" {
			facts = append(facts, Fact{Label: "Registry", Value: value.Registry})
		}
		if value.BuildContext != "" {
			facts = append(facts, Fact{Label: "Source", Value: "build"})
		}
		// Show resolved build source from outputs (registry / tar / build)
		if src := strings.TrimSpace(outputs["source"]); src != "" {
			facts = append(facts, Fact{Label: "Status", Value: imageBuildSourceLabel(src)})
		}
		facts = appendOutputsFact(facts, []string{"imageRef", "source"})
		return "Container image", facts, true, nil, 1
	case *assetdefs.AWSResourceSpec:
		facts := []Fact{}
		if value.CfnType != "" {
			facts = append(facts, Fact{Label: "CFN type", Value: value.CfnType})
		}
		if value.LogicalID != "" {
			facts = append(facts, Fact{Label: "Logical ID", Value: value.LogicalID})
		}
		if value.Condition != "" {
			facts = append(facts, Fact{Label: "Condition", Value: value.Condition})
		}
		if value.Existing {
			facts = append(facts, Fact{Label: "Mode", Value: "Observed"})
		}
		return "CloudFormation resource", facts, false, nil, 0
	case *assetdefs.ObservedResourceSpec:
		facts := []Fact{}
		switch strings.ToLower(strings.TrimSpace(value.Provider)) {
		case "gcp":
			if value.ResourceType != "" {
				facts = append(facts, Fact{Label: "GCP type", Value: value.ResourceType})
			}
			if value.ResourceName != "" {
				facts = append(facts, Fact{Label: "Resource", Value: value.ResourceName})
			}
			if value.Location != "" {
				facts = append(facts, Fact{Label: "Location", Value: value.Location})
			}
			if value.State != "" {
				facts = append(facts, Fact{Label: "State", Value: value.State})
			}
			if value.LatestRevision != "" {
				facts = append(facts, Fact{Label: "Latest revision", Value: value.LatestRevision})
			}
			return "Google Cloud resource", facts, false, nil, 0
		case "kubernetes":
			if value.ResourceType != "" {
				facts = append(facts, Fact{Label: "Kind", Value: value.ResourceType})
			}
			if value.ResourceName != "" {
				facts = append(facts, Fact{Label: "Resource", Value: value.ResourceName})
			}
			if value.Namespace != "" {
				facts = append(facts, Fact{Label: "Namespace", Value: value.Namespace})
			}
			if value.State != "" {
				facts = append(facts, Fact{Label: "State", Value: value.State})
			}
			return "Kubernetes resource", facts, false, nil, 0
		default:
			if value.ResourceType != "" {
				facts = append(facts, Fact{Label: "Type", Value: value.ResourceType})
			}
			return "Observed resource", facts, false, nil, 0
		}
	default:
		return strings.ToLower(spec.Type) + " asset", nil, false, nil, 0
	}
}

func computePortLabels(ports []assetdefs.PortSpec) []string {
	labels := make([]string, 0, len(ports))
	for _, port := range ports {
		value := preferredPort(port.ServicePort, port.HostPort, port.Port, port.ContainerPort)
		if value == nil {
			continue
		}
		label := fmt.Sprintf("%d", *value)
		if port.Name != "" {
			label = port.Name + ":" + label
		}
		labels = append(labels, label)
	}
	return labels
}

func preferredPort(values ...*int) *int {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}

func computeOutputKeys(spec *assetdefs.ComputeSpec) []string {
	keys := []string{"id", "image", "running"}
	if len(computePortLabels(spec.Ports)) > 0 {
		keys = append(keys, "address")
	}
	return keys
}

func describeConfigFiles(files map[string]string) string {
	keys := make([]string, 0, len(files))
	for key := range files {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if len(keys) <= 3 {
		return strings.Join(keys, ", ")
	}
	return strings.Join(keys[:3], ", ") + fmt.Sprintf(" +%d", len(keys)-3)
}

func imageBuildSourceLabel(source string) string {
	switch source {
	case "registry":
		return "cached"
	case "tar":
		return "loading tar"
	case "build":
		return "building"
	case "stamp":
		return "stamping"
	default:
		return source
	}
}

func appendOutputsFact(facts []Fact, keys []string) []Fact {
	if len(keys) == 0 {
		return facts
	}
	return append(facts, Fact{Label: "Outputs", Value: strings.Join(keys, ", ")})
}

func uniqueRefs(properties map[string]any) []string {
	refs := resolver.FindRefs(properties)
	values := make([]string, 0, len(refs))
	for _, ref := range refs {
		values = append(values, ref.IntentName+"."+ref.OutputKey)
	}
	sort.Strings(values)
	return uniqueStrings(values)
}

func assetOutputs(state *statedomain.IntentState, assetName string) map[string]string {
	if state == nil || len(state.Outputs) == 0 {
		return nil
	}
	out := map[string]string{}
	for key, value := range state.Outputs {
		prefix := assetName + "."
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		out[strings.TrimPrefix(key, prefix)] = value
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

const redactedSecretValue = "******"

// redactSecretPropertiesForUI masks inline Secret material before manifests or
// asset documents are returned to the browser. Secret references remain
// visible: they are names, not values.
func redactSecretPropertiesForUI(assetType string, properties map[string]any) map[string]any {
	out := cloneMap(properties)
	if !strings.EqualFold(strings.TrimSpace(assetType), string(assetdomain.TypeSecret)) {
		return out
	}
	if _, ok := out["value"]; ok {
		out["value"] = redactedSecretValue
	}
	return out
}

func redactIntentManifestForUI(manifest intentdomain.Intent) intentdomain.Intent {
	out := manifest
	out.Spec.Assets = make([]assetdomain.Spec, len(manifest.Spec.Assets))
	for i, asset := range manifest.Spec.Assets {
		out.Spec.Assets[i] = asset
		out.Spec.Assets[i].Properties = redactSecretPropertiesForUI(asset.Type, asset.Properties)
	}
	return out
}

func isSensitiveAssetOutputForUI(outputKey string) bool {
	return strings.EqualFold(strings.TrimSpace(outputKey), "value")
}

func redactAssetOutputsForUI(assetType string, outputs map[string]string) map[string]string {
	if len(outputs) == 0 {
		return nil
	}
	out := copyStringMap(outputs)
	if !strings.EqualFold(strings.TrimSpace(assetType), string(assetdomain.TypeSecret)) {
		return out
	}
	for key := range out {
		if isSensitiveAssetOutputForUI(key) {
			out[key] = redactedSecretValue
		}
	}
	return out
}

func redactIntentOutputsForUI(assets []assetdomain.Spec, outputs map[string]string) map[string]string {
	if len(outputs) == 0 {
		return nil
	}
	secretAssets := map[string]struct{}{}
	for _, spec := range assets {
		if strings.EqualFold(strings.TrimSpace(spec.Type), string(assetdomain.TypeSecret)) {
			secretAssets[strings.TrimSpace(spec.Name)] = struct{}{}
		}
	}
	out := copyStringMap(outputs)
	for key := range out {
		assetName, outputKey, ok := splitAssetOutputKey(key)
		if !ok {
			continue
		}
		if _, isSecret := secretAssets[assetName]; isSecret && isSensitiveAssetOutputForUI(outputKey) {
			out[key] = redactedSecretValue
		}
	}
	return out
}

func redactOutputMapForUI(outputs map[string]string) map[string]string {
	if len(outputs) == 0 {
		return nil
	}
	out := copyStringMap(outputs)
	for key, value := range out {
		if _, outputKey, ok := splitAssetOutputKey(key); ok && isSensitiveAssetOutputForUI(outputKey) {
			out[key] = redactedSecretValue
			continue
		}
		out[key] = value
	}
	return out
}

func latestStateTimestamp(state *statedomain.IntentState) time.Time {
	if state == nil {
		return time.Time{}
	}
	out := state.Timestamps.LastApplyAt
	out = maxTime(out, state.Timestamps.LastDiffAt)
	out = maxTime(out, state.Timestamps.LastCheckAt)
	out = maxTime(out, state.Timestamps.LastQueuedAt)
	return out
}

func resolveTarget(state *statedomain.IntentState, fallback targetdomain.Placement) targetdomain.Placement {
	if state != nil {
		if !isZeroPlacement(state.Target) {
			return state.Target
		}
	}
	return fallback
}

func isZeroPlacement(value targetdomain.Placement) bool {
	return strings.TrimSpace(value.Cluster) == "" &&
		strings.TrimSpace(value.Namespace) == "" &&
		strings.TrimSpace(value.Region) == "" &&
		strings.TrimSpace(value.Account) == ""
}

func formatTarget(target targetdomain.Placement) string {
	parts := make([]string, 0, 4)
	if target.Cluster != "" {
		parts = append(parts, target.Cluster)
	}
	if target.Namespace != "" {
		parts = append(parts, target.Namespace)
	}
	if target.Region != "" {
		parts = append(parts, target.Region)
	}
	if target.Account != "" {
		parts = append(parts, target.Account)
	}
	if len(parts) == 0 {
		return "Unassigned"
	}
	return strings.Join(parts, " / ")
}

func manifestAssetOrder(assets []assetdomain.Spec) []string {
	names := make([]string, 0, len(assets))
	for _, asset := range assets {
		names = append(names, asset.Name)
	}
	return names
}

func mergeAssetOrder(preferred []string, assets []assetdomain.Spec) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(assets))
	for _, name := range preferred {
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	for _, asset := range assets {
		if _, ok := seen[asset.Name]; ok {
			continue
		}
		seen[asset.Name] = struct{}{}
		out = append(out, asset.Name)
	}
	return out
}

func readJSON(ctx context.Context, store guardianapi.ReadStore, logicalPath string, out any) error {
	data, err := store.ReadFile(ctx, logicalPath)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func readLogEntries(ctx context.Context, store guardianapi.ReadStore, logicalPath string) ([]taskdomain.LogEntry, error) {
	content, err := store.ReadFile(ctx, logicalPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	scanner := bufio.NewScanner(bytes.NewReader(content))
	entries := make([]taskdomain.LogEntry, 0)
	for scanner.Scan() {
		var entry taskdomain.LogEntry
		if err := json.Unmarshal(scanner.Bytes(), &entry); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, scanner.Err()
}

func parsePartition(content []byte) (*partitiondomain.Partition, error) {
	return manifestpkg.ParsePartition(content)
}

func validatePartition(partition *partitiondomain.Partition) error {
	return validatorpkg.ValidatePartition(partition)
}

func parseIntent(content []byte) (*intentdomain.Intent, error) {
	return manifestpkg.ParseIntent(content)
}

func validateIntent(intent *intentdomain.Intent, knownIntents []string, knownPushers []string) error {
	return validatorpkg.ValidateIntent(intent, knownIntents, knownPushers)
}

func splitAssetOutputKey(key string) (string, string, bool) {
	parts := strings.SplitN(key, ".", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func humanizeWords(value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	value = strings.ReplaceAll(value, ".", " ")
	value = strings.ReplaceAll(value, "_", " ")
	value = strings.ReplaceAll(value, "-", " ")
	parts := strings.Fields(value)
	for i, part := range parts {
		if part == "" {
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + strings.ToLower(part[1:])
	}
	return strings.Join(parts, " ")
}

func containsString(values []string, needle string) bool {
	for _, value := range values {
		if value == needle {
			return true
		}
	}
	return false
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

func valueOrDefault(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func pointerString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func copyStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func mergeStringMaps(values ...map[string]string) map[string]string {
	count := 0
	for _, value := range values {
		count += len(value)
	}
	if count == 0 {
		return nil
	}
	out := make(map[string]string, count)
	for _, value := range values {
		for key, item := range value {
			out[key] = item
		}
	}
	return out
}

func cloneMap(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func sortedMapKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedAssetDeploymentKeys(values map[string]*AssetDeployment) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (s *Server) buildCatalog() CatalogResponse {
	pushers := append([]string(nil), s.pushers...)
	if len(pushers) == 0 {
		pushers = []string{"local"}
	}
	return CatalogResponse{
		Pushers:    pushers,
		AssetTypes: assetdefs.Catalog(),
	}
}
