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
	Tenant      string            `json:"tenant,omitempty"`
	Partition   string            `json:"partition,omitempty"`
	Parameters  map[string]string `json:"parameters,omitempty"`
	RequestedBy string            `json:"requestedBy,omitempty"`
	RequestedAt time.Time         `json:"requestedAt,omitempty"`
}

type claimRecord struct {
	WorkerID  string    `json:"workerId"`
	ClaimedAt time.Time `json:"claimedAt"`
}

const (
	defaultRunbookQueueRoot = "/.queues/runbook"
	defaultRunbookRoot      = "/.pipelines/runbooks"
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
}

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
			continue
		}
		if request.RunID == "" {
			request.RunID = runID
		}
		if request.Tenant == "" {
			request.Tenant = "default"
		}

		run := &Run{
			Version: 1, ID: request.RunID, RunbookID: request.RunbookID,
			Tenant: request.Tenant, Partition: request.Partition,
			State: RunFailed, Parameters: request.Parameters,
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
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
				// The queue request owns the run identity; the engine only
				// mints a local ID for direct CLI use.
				run.ID = request.RunID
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
		}
		run.UpdatedAt = time.Now().UTC()
		if err := w.writeRun(ctx, run); err != nil {
			return false, err
		}
		if err := w.Store.DeleteFile(ctx, requestPath); err != nil {
			w.Logger.Warn("remove completed runbook request failed", "run", request.RunID, "error", err)
		}
		w.Logger.Info("runbook run finished", "run", run.ID, "runbook", run.RunbookID, "state", run.State)
		return true, nil
	}
	return false, nil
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
	// A stale claim may be replaced. A live claim is skipped.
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
	return w.Store.WriteFile(ctx, claimPath, data, "")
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
