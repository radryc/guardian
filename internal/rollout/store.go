package rollout

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// ErrConflict is returned when an optimistic-concurrency update loses.
var ErrConflict = errors.New("rollout: version conflict")

// MemoryStore is an in-memory Store for tests and local dry runs.
type MemoryStore struct {
	mu    sync.Mutex
	execs map[string]*Execution
}

// NewMemoryStore creates an empty store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{execs: make(map[string]*Execution)}
}

// Create implements Store.
func (s *MemoryStore) Create(_ context.Context, exec *Execution) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.execs[exec.ID]; ok {
		return fmt.Errorf("rollout: execution %q already exists", exec.ID)
	}
	exec.Version = 1
	s.execs[exec.ID] = cloneExecution(exec)
	return nil
}

// Get implements Store.
func (s *MemoryStore) Get(_ context.Context, id string) (*Execution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	exec, ok := s.execs[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return cloneExecution(exec), nil
}

// Update implements Store.
func (s *MemoryStore) Update(_ context.Context, exec *Execution, expectedVersion int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.execs[exec.ID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, exec.ID)
	}
	if current.Version != expectedVersion {
		return fmt.Errorf("%w: %s expected %d got %d", ErrConflict, exec.ID, expectedVersion, current.Version)
	}
	next := cloneExecution(exec)
	next.Version = expectedVersion + 1
	s.execs[exec.ID] = next
	return nil
}

// ListActive implements Store.
func (s *MemoryStore) ListActive(_ context.Context, partition, intent string) ([]*Execution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Execution
	for _, exec := range s.execs {
		if exec.Phase.Terminal() {
			continue
		}
		if partition != "" && exec.Partition != partition {
			continue
		}
		if intent != "" && exec.Intent != intent {
			continue
		}
		out = append(out, cloneExecution(exec))
	}
	sortExecutions(out)
	return out, nil
}

// FileStore persists executions as JSON files for local/ops use.
type FileStore struct {
	Dir string
	mu  sync.Mutex
}

// NewFileStore creates a file store rooted at dir.
func NewFileStore(dir string) (*FileStore, error) {
	if dir == "" {
		return nil, fmt.Errorf("rollout: state directory is required")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &FileStore{Dir: dir}, nil
}

func (s *FileStore) path(id string) string {
	return filepath.Join(s.Dir, id+".json")
}

// Create implements Store.
func (s *FileStore) Create(_ context.Context, exec *Execution) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := s.path(exec.ID)
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("rollout: execution %q already exists", exec.ID)
	}
	exec.Version = 1
	return writeExecution(path, exec)
}

// Get implements Store.
func (s *FileStore) Get(_ context.Context, id string) (*Execution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path(id))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		return nil, err
	}
	var exec Execution
	if err := json.Unmarshal(data, &exec); err != nil {
		return nil, err
	}
	return &exec, nil
}

// Update implements Store.
func (s *FileStore) Update(_ context.Context, exec *Execution, expectedVersion int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.readLocked(exec.ID)
	if err != nil {
		return err
	}
	if current.Version != expectedVersion {
		return fmt.Errorf("%w: %s expected %d got %d", ErrConflict, exec.ID, expectedVersion, current.Version)
	}
	next := cloneExecution(exec)
	next.Version = expectedVersion + 1
	return writeExecution(s.path(exec.ID), next)
}

// Delete removes a terminal execution record.
func (s *FileStore) Delete(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.path(id)); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		return err
	}
	return nil
}

// ListActive implements Store.
func (s *FileStore) ListActive(ctx context.Context, partition, intent string) ([]*Execution, error) {
	return s.list(ctx, partition, intent, false)
}

// ListAll returns active and terminal executions.
func (s *FileStore) ListAll(ctx context.Context, partition, intent string) ([]*Execution, error) {
	return s.list(ctx, partition, intent, true)
}

func (s *FileStore) list(_ context.Context, partition, intent string, includeTerminal bool) ([]*Execution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return nil, err
	}
	var out []*Execution
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		exec, err := s.readLocked(entry.Name()[:len(entry.Name())-5])
		if err != nil {
			continue
		}
		if !includeTerminal && exec.Phase.Terminal() {
			continue
		}
		if partition != "" && exec.Partition != partition {
			continue
		}
		if intent != "" && exec.Intent != intent {
			continue
		}
		out = append(out, exec)
	}
	sortExecutions(out)
	return out, nil
}

func (s *FileStore) readLocked(id string) (*Execution, error) {
	data, err := os.ReadFile(s.path(id))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		return nil, err
	}
	var exec Execution
	if err := json.Unmarshal(data, &exec); err != nil {
		return nil, err
	}
	return &exec, nil
}

func writeExecution(path string, exec *Execution) error {
	data, err := json.MarshalIndent(exec, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func sortExecutions(execs []*Execution) {
	sort.Slice(execs, func(i, j int) bool {
		if execs[i].Partition != execs[j].Partition {
			return execs[i].Partition < execs[j].Partition
		}
		if execs[i].Intent != execs[j].Intent {
			return execs[i].Intent < execs[j].Intent
		}
		return execs[i].CreatedAt.After(execs[j].CreatedAt)
	})
}
