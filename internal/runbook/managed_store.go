package runbook

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/radryc/guardian/pkg/guardianapi"
)

// ManagedStore adapts a Guardian versioned store (MonoFS in-cluster, memory or
// filesystem in tests) to the QueueStore contract used by the runbook worker.
//
// Conditional writes use Guardian's ExpectedVersionID semantics: "absent"
// requires a new path, and a concrete version ID or content hash performs a
// compare-and-set. Conflicts are reported as ErrConflict.
type ManagedStore struct {
	Reader      guardianapi.ReadStore
	Writer      guardianapi.WriteStore
	PrincipalID string
	Reason      string
}

// NewManagedStore returns a store using the reader for reads and the writer for
// mutations. When store implements both guardianapi.Store roles may be the same
// value.
func NewManagedStore(reader guardianapi.ReadStore, writer guardianapi.WriteStore, principal, reason string) *ManagedStore {
	if strings.TrimSpace(principal) == "" {
		principal = "guardian-runbook"
	}
	if strings.TrimSpace(reason) == "" {
		reason = "runbook worker"
	}
	return &ManagedStore{Reader: reader, Writer: writer, PrincipalID: principal, Reason: reason}
}

func (s *ManagedStore) ReadFile(ctx context.Context, logicalPath string) ([]byte, error) {
	return s.Reader.ReadFile(ctx, logicalPath)
}

func (s *ManagedStore) Stat(ctx context.Context, logicalPath string) (bool, error) {
	_, _, found, err := s.Reader.ReadFileVersioned(ctx, logicalPath)
	if err != nil {
		return false, err
	}
	return found, nil
}

func (s *ManagedStore) ListDir(ctx context.Context, logicalDir string) ([]string, error) {
	entries, err := s.Reader.ListDir(ctx, logicalDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name)
	}
	return names, nil
}

func (s *ManagedStore) WriteFile(ctx context.Context, logicalPath string, data []byte, expected string) error {
	if expected != "" && expected != "absent" {
		// Resolve a content hash or stale-checksum expectation to the current
		// version. Both forms are accepted so the filesystem store and the
		// versioned store can share caller code.
		_, version, found, err := s.Reader.ReadFileVersioned(ctx, logicalPath)
		if err != nil {
			return err
		}
		if !found {
			return ErrConflict
		}
		if version.VersionID != expected && version.ContentSHA256 != expected {
			return ErrConflict
		}
		expected = version.VersionID
	}
	_, err := s.Writer.UpsertFiles(ctx, guardianapi.MutationBatch{
		Writes: []guardianapi.PathWrite{{
			LogicalPath:       logicalPath,
			Content:           data,
			ExpectedVersionID: expected,
		}},
		Context: guardianapi.MutationContext{
			PrincipalID: s.PrincipalID,
			Reason:      s.Reason,
		},
	})
	return mapConflict(err)
}

func (s *ManagedStore) DeleteFile(ctx context.Context, logicalPath string) error {
	_, err := s.Writer.DeletePaths(ctx, guardianapi.DeleteBatch{
		Deletes: []guardianapi.PathDelete{{LogicalPath: logicalPath}},
		Context: guardianapi.MutationContext{PrincipalID: s.PrincipalID, Reason: s.Reason},
	})
	return mapConflict(err)
}

func mapConflict(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, guardianapi.ErrConflict) {
		return ErrConflict
	}
	message := strings.ToLower(err.Error())
	for _, marker := range []string{"conflict", "precondition", "expected version", "already exists"} {
		if strings.Contains(message, marker) {
			return fmt.Errorf("%w: %v", ErrConflict, err)
		}
	}
	return err
}
