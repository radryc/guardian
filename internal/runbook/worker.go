package runbook

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// QueueStore is the small storage surface the runbook worker needs. The
// filesystem implementation is used by the CLI and tests; a MonoFS adapter can
// implement the same methods for the in-cluster worker.
type QueueStore interface {
	ReadFile(ctx context.Context, logicalPath string) ([]byte, error)
	Stat(ctx context.Context, logicalPath string) (bool, error)
	ListDir(ctx context.Context, logicalDir string) ([]string, error)
	WriteFile(ctx context.Context, logicalPath string, data []byte, expected string) error
	DeleteFile(ctx context.Context, logicalPath string) error
}

// ErrConflict reports a failed compare-and-set write.
var ErrConflict = errors.New("runbook: version conflict")

// RunRequest is queued under /.queues/runbook/<run>.json.
type RunRequest struct {
	RunID       string            `json:"runId"`
	RunbookID   string            `json:"runbookId"`
	IncidentID  string            `json:"incidentId,omitempty"`
	Tenant      string            `json:"tenant,omitempty"`
	Partition   string            `json:"partition,omitempty"`
	Parameters  map[string]string `json:"parameters,omitempty"`
	RequestedBy string            `json:"requestedBy,omitempty"`
	RequestedAt time.Time         `json:"requestedAt,omitempty"`
	// ApprovedBy turns this request into an approval event for an existing run
	// instead of a new run. The worker resumes the run from its approval gate.
	ApprovedBy string `json:"approvedBy,omitempty"`
}

type claimRecord struct {
	WorkerID  string    `json:"workerId"`
	ClaimedAt time.Time `json:"claimedAt"`
}

const (
	defaultRunbookQueueRoot = "/.queues/runbook"
	defaultRunbookRoot      = "/.runbooks"
	defaultRunbookStateRoot = "/.runs/runbook"
	defaultRunbookLease     = 5 * time.Minute
)

// Worker claims queued run requests, executes them with the runbook engine,
// and persists the resulting run under the state root.
type Worker struct {
	Store       QueueStore
	Engine      *Engine
	QueueRoot   string
	RunbookRoot string
	StateRoot   string
	WorkerID    string
	Lease       time.Duration
	Logger      *slog.Logger
	// AutoApproveNonProd releases approval gates for runbooks whose guards do
	// not declare environment=production.
	AutoApproveNonProd bool
	// IncidentHook mirrors run start/finish onto an incident timeline.
	IncidentHook IncidentHook
}

// IncidentHook is called for a run tied to an incident.
type IncidentHook func(ctx context.Context, run *Run, event string) error

func (w *Worker) defaults() {
	if strings.TrimSpace(w.QueueRoot) == "" {
		w.QueueRoot = defaultRunbookQueueRoot
	}
	if strings.TrimSpace(w.RunbookRoot) == "" {
		w.RunbookRoot = defaultRunbookRoot
	}
	if strings.TrimSpace(w.StateRoot) == "" {
		w.StateRoot = defaultRunbookStateRoot
	}
	if w.Lease <= 0 {
		w.Lease = defaultRunbookLease
	}
	if strings.TrimSpace(w.WorkerID) == "" {
		w.WorkerID = fmt.Sprintf("runbook-worker-%d", time.Now().UnixNano())
	}
	if w.Logger == nil {
		w.Logger = slog.New(slog.DiscardHandler)
	}
}

// RunOnce claims and executes at most one queued request. The bool reports
// whether a request was processed.
func (w *Worker) RunOnce(ctx context.Context) (bool, error) {
	w.defaults()
	if w.Store == nil {
		return false, errors.New("runbook: worker store is required")
	}
	entries, err := w.Store.ListDir(ctx, w.QueueRoot)
	if err != nil {
		return false, err
	}
	sort.Strings(entries)
	for _, name := range entries {
		if !strings.HasSuffix(name, ".json") || strings.Contains(name, "/") {
			continue
		}
		requestPath := w.QueueRoot + "/" + name
		runID := strings.TrimSuffix(name, ".json")
		if err := w.claim(ctx, runID); err != nil {
			if errors.Is(err, ErrConflict) {
				continue
			}
			return false, err
		}
		requestData, err := w.Store.ReadFile(ctx, requestPath)
		if err != nil {
			return false, err
		}
		var request RunRequest
		if err := json.Unmarshal(requestData, &request); err != nil {
			w.Logger.Warn("runbook request is invalid", "path", requestPath, "error", err)
			_ = w.Store.DeleteFile(ctx, requestPath)
			_ = w.Store.DeleteFile(ctx, w.QueueRoot+"/"+runID+".claim")
			continue
		}
		if request.RunID == "" {
			request.RunID = runID
		}
		if request.Tenant == "" {
			request.Tenant = "default"
		}

		if request.ApprovedBy != "" {
			if _, err := w.Approve(ctx, request.RunID, request.ApprovedBy); err != nil {
				w.Logger.Warn("runbook approval failed", "run", request.RunID, "error", err)
				_ = w.Store.DeleteFile(ctx, requestPath)
				_ = w.Store.DeleteFile(ctx, w.QueueRoot+"/"+runID+".claim")
				return true, nil
			}
			if err := w.Store.DeleteFile(ctx, requestPath); err != nil {
				w.Logger.Warn("remove approval request failed", "run", request.RunID, "error", err)
			}
			_ = w.Store.DeleteFile(ctx, w.QueueRoot+"/"+runID+".claim")
			return true, nil
		}

		run := &Run{
			Version: 1, ID: request.RunID, RunbookID: request.RunbookID,
			Tenant: request.Tenant, Partition: request.Partition,
			State: RunFailed, Parameters: request.Parameters,
			RequestedBy: request.RequestedBy,
			CreatedAt:   time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}
		rb, err := w.loadRunbook(ctx, request.RunbookID)
		if err != nil {
			run.Results = append(run.Results, StepResult{
				StepID: "load", State: "failed", Error: err.Error(),
				StartedAt: run.CreatedAt, EndedAt: time.Now().UTC(),
			})
			w.Logger.Warn("runbook load failed", "runbook", request.RunbookID, "error", err)
		} else {
			engine := w.Engine
			if engine == nil {
				engine = &Engine{}
			}
			executed, runErr := engine.Start(ctx, *rb, request.Parameters)
			if executed != nil {
				run = executed
				// The queue request owns the run identity and provenance; the
				// engine only mints a local ID and copies placeholders from the
				// runbook for direct CLI use.
				run.ID = request.RunID
				run.IncidentID = request.IncidentID
				run.RequestedBy = request.RequestedBy
				if request.Tenant != "" {
					run.Tenant = request.Tenant
				}
				if request.Partition != "" {
					run.Partition = request.Partition
				}
			}
			if runErr != nil && run.State != RunFailed {
				run.Results = append(run.Results, StepResult{
					StepID: "start", State: "failed", Error: runErr.Error(),
					StartedAt: run.CreatedAt, EndedAt: time.Now().UTC(),
				})
				run.State = RunFailed
			}
			if runErr != nil {
				w.Logger.Warn("runbook execution failed", "run", request.RunID, "error", runErr)
			}
			w.notifyIncident(ctx, run, "started")
			if run.State == RunAwaitingApproval && w.autoApprove(ctx, rb, run) {
				if approveErr := engine.Approve(ctx, *rb, run, "auto"); approveErr != nil {
					w.Logger.Warn("runbook auto-approval failed", "run", request.RunID, "error", approveErr)
				} else {
					w.Logger.Info("runbook run auto-approved", "run", run.ID, "runbook", run.RunbookID)
				}
			}
		}
		w.notifyIncident(ctx, run, string(run.State))
		run.UpdatedAt = time.Now().UTC()
		if err := w.writeRun(ctx, run); err != nil {
			return false, err
		}
		if err := w.Store.DeleteFile(ctx, requestPath); err != nil {
			w.Logger.Warn("remove completed runbook request failed", "run", request.RunID, "error", err)
		}
		_ = w.Store.DeleteFile(ctx, w.QueueRoot+"/"+runID+".claim")
		w.Logger.Info("runbook run finished", "run", run.ID, "runbook", run.RunbookID, "state", run.State)
		return true, nil
	}
	return false, nil
}

func (w *Worker) notifyIncident(ctx context.Context, run *Run, event string) {
	if w.IncidentHook == nil || run == nil || strings.TrimSpace(run.IncidentID) == "" {
		return
	}
	if err := w.IncidentHook(ctx, run, event); err != nil {
		w.Logger.Warn("runbook incident hook failed", "run", run.ID, "incident", run.IncidentID, "error", err)
	}
}

// autoApprove applies the policy document when present, otherwise the worker
// flag. Production runs are always gated.
func (w *Worker) autoApprove(ctx context.Context, rb *Runbook, run *Run) bool {
	if strings.EqualFold(strings.TrimSpace(rb.Guards.Environment), "production") {
		return false
	}
	data, err := w.Store.ReadFile(ctx, w.RunbookRoot+"/policy.yaml")
	if err != nil || len(data) == 0 {
		return w.AutoApproveNonProd
	}
	policy, err := ParseAutoApprovePolicy(data)
	if err != nil {
		// A malformed policy must fail closed.
		w.Logger.Warn("runbook auto-approval policy is invalid", "error", err)
		return false
	}
	partition := run.Partition
	if strings.TrimSpace(partition) == "" {
		partition = rb.Partition
	}
	return policy.Allows(partition, run.RunbookID)
}

// Run polls the queue until the context is cancelled.
func (w *Worker) Run(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	for {
		processed, err := w.RunOnce(ctx)
		if err != nil {
			w.Logger.Warn("runbook worker iteration failed", "error", err)
		}
		if processed {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(interval):
		}
	}
}

func (w *Worker) claim(ctx context.Context, runID string) error {
	claimPath := w.QueueRoot + "/" + runID + ".claim"
	claim := claimRecord{WorkerID: w.WorkerID, ClaimedAt: time.Now().UTC()}
	data, _ := json.Marshal(claim)
	if err := w.Store.WriteFile(ctx, claimPath, data, "absent"); err == nil {
		return nil
	} else if !errors.Is(err, ErrConflict) && !isExists(err) {
		return err
	}
	// A stale claim may be replaced. A live claim is skipped. Replace with a
	// compare-and-set on the claim we read so two workers cannot both take over
	// the same stale lease.
	existing, err := w.Store.ReadFile(ctx, claimPath)
	if err != nil {
		return err
	}
	var previous claimRecord
	if err := json.Unmarshal(existing, &previous); err != nil {
		return ErrConflict
	}
	if time.Since(previous.ClaimedAt) < w.Lease {
		return ErrConflict
	}
	data, _ = json.Marshal(claim)
	return w.Store.WriteFile(ctx, claimPath, data, Checksum(existing))
}

func isExists(err error) bool {
	return err != nil && (errors.Is(err, os.ErrExist) || strings.Contains(err.Error(), "file exists") || strings.Contains(err.Error(), "already exists"))
}

func (w *Worker) loadRunbook(ctx context.Context, runbookID string) (*Runbook, error) {
	if strings.TrimSpace(runbookID) == "" {
		return nil, errors.New("runbook id is required")
	}
	for _, ext := range []string{".yaml", ".yml", ".json"} {
		path := w.RunbookRoot + "/" + runbookID + ext
		data, err := w.Store.ReadFile(ctx, path)
		if err != nil {
			continue
		}
		var rb Runbook
		if err := yaml.Unmarshal(data, &rb); err != nil {
			return nil, fmt.Errorf("parse runbook %s: %w", runbookID, err)
		}
		if err := rb.Validate(); err != nil {
			return nil, err
		}
		return &rb, nil
	}
	return nil, fmt.Errorf("runbook %q not found", runbookID)
}

func (w *Worker) writeRun(ctx context.Context, run *Run) error {
	data, err := json.Marshal(run)
	if err != nil {
		return err
	}
	return w.Store.WriteFile(ctx, w.StateRoot+"/"+run.ID+".json", data, "")
}

// LoadRunbook reads and validates a runbook from the runbook root.
func (w *Worker) LoadRunbook(ctx context.Context, runbookID string) (*Runbook, error) {
	w.defaults()
	if w.Store == nil {
		return nil, errors.New("runbook: worker store is required")
	}
	return w.loadRunbook(ctx, runbookID)
}

// LoadRun reads one persisted run.
func (w *Worker) LoadRun(ctx context.Context, runID string) (*Run, error) {
	w.defaults()
	if w.Store == nil {
		return nil, errors.New("runbook: worker store is required")
	}
	if err := validRunID(runID); err != nil {
		return nil, err
	}
	data, err := w.Store.ReadFile(ctx, w.StateRoot+"/"+runID+".json")
	if err != nil {
		return nil, err
	}
	var run Run
	if err := json.Unmarshal(data, &run); err != nil {
		return nil, fmt.Errorf("decode run %s: %w", runID, err)
	}
	return &run, nil
}

// ListRuns returns every persisted run newest-first.
func (w *Worker) ListRuns(ctx context.Context) ([]Run, error) {
	return w.listRuns(ctx, 0)
}

// ListRecentRuns returns at most limit runs newest-first. Run files are named
// by run ID (normally run-<unixnano>), so only the newest names are read; this
// keeps the UI poll from turning into a full-history read on every refresh.
func (w *Worker) ListRecentRuns(ctx context.Context, limit int) ([]Run, error) {
	return w.listRuns(ctx, limit)
}

func (w *Worker) listRuns(ctx context.Context, limit int) ([]Run, error) {
	w.defaults()
	if w.Store == nil {
		return nil, errors.New("runbook: worker store is required")
	}
	entries, err := w.Store.ListDir(ctx, w.StateRoot)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, name := range entries {
		if strings.HasSuffix(name, ".json") && !strings.Contains(name, "/") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if limit > 0 && len(names) > limit {
		names = names[len(names)-limit:]
	}
	runs := make([]Run, 0, len(names))
	for _, name := range names {
		data, err := w.Store.ReadFile(ctx, w.StateRoot+"/"+name)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		var run Run
		if err := json.Unmarshal(data, &run); err != nil {
			continue
		}
		runs = append(runs, run)
	}
	sort.Slice(runs, func(i, j int) bool {
		if runs[i].CreatedAt.Equal(runs[j].CreatedAt) {
			return runs[i].ID > runs[j].ID
		}
		return runs[i].CreatedAt.After(runs[j].CreatedAt)
	})
	return runs, nil
}

// ListRunbooks returns every valid runbook in the runbook root.
func (w *Worker) ListRunbooks(ctx context.Context) ([]Runbook, error) {
	w.defaults()
	if w.Store == nil {
		return nil, errors.New("runbook: worker store is required")
	}
	entries, err := w.Store.ListDir(ctx, w.RunbookRoot)
	if err != nil {
		return nil, err
	}
	sort.Strings(entries)
	seen := map[string]bool{}
	runbooks := make([]Runbook, 0, len(entries))
	for _, name := range entries {
		if strings.Contains(name, "/") {
			continue
		}
		ext := filepath.Ext(name)
		switch ext {
		case ".yaml", ".yml", ".json":
		default:
			continue
		}
		id := strings.TrimSuffix(name, ext)
		if seen[id] {
			continue
		}
		rb, err := w.loadRunbook(ctx, id)
		if err != nil {
			w.Logger.Warn("skipping invalid runbook", "runbook", id, "error", err)
			continue
		}
		seen[id] = true
		runbooks = append(runbooks, *rb)
	}
	return runbooks, nil
}

// Submit enqueues a run request. The caller supplies the runbook ID and
// parameters; Submit assigns the run ID and request timestamp.
func (w *Worker) Submit(ctx context.Context, request RunRequest) (*RunRequest, error) {
	w.defaults()
	if w.Store == nil {
		return nil, errors.New("runbook: worker store is required")
	}
	if strings.TrimSpace(request.RunbookID) == "" {
		return nil, errors.New("runbook: runbook id is required")
	}
	if request.RunID == "" {
		request.RunID = fmt.Sprintf("run-%d", time.Now().UTC().UnixNano())
	}
	if err := validRunID(request.RunID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(request.Tenant) == "" {
		request.Tenant = "default"
	}
	request.RequestedAt = time.Now().UTC()
	data, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	if err := w.Store.WriteFile(ctx, w.QueueRoot+"/"+request.RunID+".json", data, "absent"); err != nil {
		return nil, err
	}
	return &request, nil
}

// SubmitApproval queues an approval event so the worker (which owns action
// execution) resumes the run. It is the asynchronous counterpart to Approve.
func (w *Worker) SubmitApproval(ctx context.Context, runID, approver string) (*RunRequest, error) {
	if strings.TrimSpace(approver) == "" {
		return nil, errors.New("runbook: approver is required")
	}
	run, err := w.LoadRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	if run.State != RunAwaitingApproval {
		return nil, fmt.Errorf("runbook: run %s is %s, not awaiting approval", runID, run.State)
	}
	if err := w.checkSegregation(ctx, run, approver); err != nil {
		return nil, err
	}
	request := RunRequest{
		RunID: run.ID, RunbookID: run.RunbookID, Tenant: run.Tenant,
		Partition: run.Partition, ApprovedBy: approver,
		RequestedAt: time.Now().UTC(),
	}
	data, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	if err := w.Store.WriteFile(ctx, w.QueueRoot+"/"+request.RunID+".json", data, ""); err != nil {
		return nil, err
	}
	return &request, nil
}

// checkSegregation enforces approver != requester for production runbooks.
func (w *Worker) checkSegregation(ctx context.Context, run *Run, approver string) error {
	rb, err := w.loadRunbook(ctx, run.RunbookID)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(rb.Guards.Environment), "production") {
		return nil
	}
	requester := strings.TrimSpace(run.RequestedBy)
	if requester != "" && strings.EqualFold(requester, strings.TrimSpace(approver)) {
		return fmt.Errorf("runbook: production runs require an approver other than the requester (%s)", requester)
	}
	return nil
}

// Approve resumes a run waiting at an approval gate and persists the result.
func (w *Worker) Approve(ctx context.Context, runID, approver string) (*Run, error) {
	if strings.TrimSpace(approver) == "" {
		return nil, errors.New("runbook: approver is required")
	}
	run, err := w.LoadRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	if run.State != RunAwaitingApproval {
		return run, fmt.Errorf("runbook: run %s is %s, not awaiting approval", runID, run.State)
	}
	if err := w.checkSegregation(ctx, run, approver); err != nil {
		return run, err
	}
	rb, err := w.loadRunbook(ctx, run.RunbookID)
	if err != nil {
		return run, err
	}
	engine := w.Engine
	if engine == nil {
		engine = &Engine{}
	}
	if err := engine.Approve(ctx, *rb, run, approver); err != nil {
		return run, err
	}
	run.UpdatedAt = time.Now().UTC()
	if err := w.writeRun(ctx, run); err != nil {
		return run, err
	}
	w.Logger.Info("runbook run approved", "run", run.ID, "runbook", run.RunbookID, "approver", approver, "state", run.State)
	return run, nil
}

// Deny rejects a run waiting at an approval gate.
func (w *Worker) Deny(ctx context.Context, runID, actor string) (*Run, error) {
	if strings.TrimSpace(actor) == "" {
		return nil, errors.New("runbook: actor is required")
	}
	run, err := w.LoadRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	engine := w.Engine
	if engine == nil {
		engine = &Engine{}
	}
	if err := engine.Deny(run, actor); err != nil {
		return run, err
	}
	if err := w.writeRun(ctx, run); err != nil {
		return run, err
	}
	w.Logger.Info("runbook run denied", "run", run.ID, "runbook", run.RunbookID, "actor", actor)
	return run, nil
}

// Cancel stops a running or waiting run.
func (w *Worker) Cancel(ctx context.Context, runID, actor string) (*Run, error) {
	if strings.TrimSpace(actor) == "" {
		return nil, errors.New("runbook: actor is required")
	}
	run, err := w.LoadRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	switch run.State {
	case RunSucceeded, RunFailed, RunCancelled, RunDenied, RunTimedOut:
		return run, fmt.Errorf("runbook: run %s is already %s", runID, run.State)
	}
	engine := w.Engine
	if engine == nil {
		engine = &Engine{}
	}
	engine.Cancel(run, actor)
	if err := w.writeRun(ctx, run); err != nil {
		return run, err
	}
	w.Logger.Info("runbook run cancelled", "run", run.ID, "runbook", run.RunbookID, "actor", actor)
	return run, nil
}

func validRunID(runID string) error {
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return errors.New("runbook: run id is required")
	}
	if runID == "." || runID == ".." || strings.ContainsAny(runID, "/\\") {
		return fmt.Errorf("runbook: invalid run id %q", runID)
	}
	for _, r := range runID {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.':
		default:
			return fmt.Errorf("runbook: invalid run id %q", runID)
		}
	}
	return nil
}

// FSStore is a filesystem-backed QueueStore for the CLI and tests. Paths are
// slash-separated logical paths rooted at Dir.
type FSStore struct {
	Dir string
}

func (s *FSStore) resolve(logicalPath string) string {
	clean := strings.TrimPrefix(filepath.ToSlash(logicalPath), "/")
	return filepath.Join(s.Dir, filepath.FromSlash(clean))
}

func (s *FSStore) ReadFile(_ context.Context, logicalPath string) ([]byte, error) {
	return os.ReadFile(s.resolve(logicalPath))
}

func (s *FSStore) Stat(_ context.Context, logicalPath string) (bool, error) {
	_, err := os.Stat(s.resolve(logicalPath))
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

func (s *FSStore) ListDir(_ context.Context, logicalDir string) ([]string, error) {
	entries, err := os.ReadDir(s.resolve(logicalDir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names, nil
}

func (s *FSStore) WriteFile(_ context.Context, logicalPath string, data []byte, expected string) error {
	full := s.resolve(logicalPath)
	if expected == "absent" {
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		file, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			if errors.Is(err, os.ErrExist) {
				return ErrConflict
			}
			return err
		}
		defer file.Close()
		_, err = file.Write(data)
		return err
	}
	if expected != "" {
		current, err := os.ReadFile(full)
		if err != nil {
			return err
		}
		if Checksum(current) != expected {
			return ErrConflict
		}
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	return os.WriteFile(full, data, 0o644)
}

func (s *FSStore) DeleteFile(_ context.Context, logicalPath string) error {
	err := os.Remove(s.resolve(logicalPath))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Checksum returns the sha256 hex of data, used as the FS CAS version.
func Checksum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
