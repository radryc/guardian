package rollout

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/radryc/guardian/pkg/guardianapi"
)

// RolloutRoot is the logical Guardian path holding rollout execution records.
// It lives under the versioned .registry namespace, which MonoFS already maps
// to guardian-system/.registry and exposes through the version store.
const RolloutRoot = "/.registry/rollouts"

func rolloutLogicalPath(id string) string {
	return RolloutRoot + "/" + id + ".json"
}

// KVSStore persists executions in the Guardian versioned store. It relies on
// ExpectedVersionID compare-and-swap, so several guardiand replicas can share
// the same rollout state safely.
type KVSStore struct {
	Read  guardianapi.ReadStore
	Write guardianapi.WriteStore
}

// NewKVSStore creates a store backed by the Guardian logical filesystem.
func NewKVSStore(read guardianapi.ReadStore, write guardianapi.WriteStore) (*KVSStore, error) {
	if read == nil || write == nil {
		return nil, fmt.Errorf("rollout: read and write stores are required")
	}
	return &KVSStore{Read: read, Write: write}, nil
}

// Create implements Store.
func (s *KVSStore) Create(ctx context.Context, exec *Execution) error {
	exec.Version = 1
	data, err := json.Marshal(exec)
	if err != nil {
		return err
	}
	_, err = s.Write.UpsertFiles(ctx, guardianapi.MutationBatch{
		Writes: []guardianapi.PathWrite{{
			LogicalPath:       rolloutLogicalPath(exec.ID),
			Content:           data,
			ExpectedVersionID: "absent",
		}},
		Context: guardianapi.MutationContext{
			PrincipalID: "guardiand",
			Reason:      "rollout execution created",
		},
	})
	if errors.Is(err, guardianapi.ErrConflict) {
		return fmt.Errorf("rollout: execution %q already exists", exec.ID)
	}
	return err
}

// Get implements Store.
func (s *KVSStore) Get(ctx context.Context, id string) (*Execution, error) {
	data, _, exists, err := s.Read.ReadFileVersioned(ctx, rolloutLogicalPath(id))
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	var exec Execution
	if err := json.Unmarshal(data, &exec); err != nil {
		return nil, err
	}
	return &exec, nil
}

// Update implements Store.
func (s *KVSStore) Update(ctx context.Context, exec *Execution, expectedVersion int) error {
	logicalPath := rolloutLogicalPath(exec.ID)
	data, version, exists, err := s.Read.ReadFileVersioned(ctx, logicalPath)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%w: %s", ErrNotFound, exec.ID)
	}
	var current Execution
	if err := json.Unmarshal(data, &current); err != nil {
		return err
	}
	if current.Version != expectedVersion {
		return fmt.Errorf("%w: %s expected %d got %d", ErrConflict, exec.ID, expectedVersion, current.Version)
	}
	next := cloneExecution(exec)
	next.Version = expectedVersion + 1
	nextData, err := json.Marshal(next)
	if err != nil {
		return err
	}
	_, err = s.Write.UpsertFiles(ctx, guardianapi.MutationBatch{
		Writes: []guardianapi.PathWrite{{
			LogicalPath:       logicalPath,
			Content:           nextData,
			ExpectedVersionID: version.VersionID,
		}},
		Context: guardianapi.MutationContext{
			PrincipalID: "guardiand",
			Reason:      "rollout execution advanced",
		},
	})
	if errors.Is(err, guardianapi.ErrConflict) {
		return fmt.Errorf("%w: %s", ErrConflict, exec.ID)
	}
	return err
}

// Delete removes a terminal execution record.
func (s *KVSStore) Delete(ctx context.Context, id string) error {
	logicalPath := rolloutLogicalPath(id)
	_, version, exists, err := s.Read.ReadFileVersioned(ctx, logicalPath)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	_, err = s.Write.DeletePaths(ctx, guardianapi.DeleteBatch{
		Deletes: []guardianapi.PathDelete{{
			LogicalPath:       logicalPath,
			ExpectedVersionID: version.VersionID,
		}},
		Context: guardianapi.MutationContext{
			PrincipalID: "guardiand",
			Reason:      "rollout execution deleted",
		},
	})
	if errors.Is(err, guardianapi.ErrConflict) {
		return fmt.Errorf("%w: %s", ErrConflict, id)
	}
	return err
}

// ListActive implements Store.
func (s *KVSStore) ListActive(ctx context.Context, partition, intent string) ([]*Execution, error) {
	return s.list(ctx, partition, intent, false)
}

// ListAll returns active and terminal executions, newest first. It backs the
// operator API/CLI history view.
func (s *KVSStore) ListAll(ctx context.Context, partition, intent string) ([]*Execution, error) {
	return s.list(ctx, partition, intent, true)
}

func (s *KVSStore) list(ctx context.Context, partition, intent string, includeTerminal bool) ([]*Execution, error) {
	entries, err := s.Read.ListDir(ctx, RolloutRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []*Execution
	for _, entry := range entries {
		if entry.IsDir || !strings.HasSuffix(entry.Name, ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name, ".json")
		exec, err := s.Get(ctx, id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return nil, err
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
	sort.Slice(out, func(i, j int) bool {
		if out[i].Partition != out[j].Partition {
			return out[i].Partition < out[j].Partition
		}
		if out[i].Intent != out[j].Intent {
			return out[i].Intent < out[j].Intent
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}
