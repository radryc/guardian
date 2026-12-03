package sets

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/pkg/guardianapi"
)

type setsFaultStore struct {
	guardianapi.Store
	listDirErr     error
	listDirs       map[string][]guardianapi.DirEntry
	readErrs       map[string]error
	readCount      map[string]int
	readFailAfter  map[string]int
	upsertErr      error
	upsertErrPaths map[string]error
	deleteErr      error
}

func newSetsFaultStore() *setsFaultStore {
	return &setsFaultStore{
		Store:          memory.New(),
		listDirs:       map[string][]guardianapi.DirEntry{},
		readErrs:       map[string]error{},
		readCount:      map[string]int{},
		readFailAfter:  map[string]int{},
		upsertErrPaths: map[string]error{},
	}
}

func (f *setsFaultStore) ListDir(ctx context.Context, logicalDir string) ([]guardianapi.DirEntry, error) {
	if f.listDirErr != nil {
		return nil, f.listDirErr
	}
	if entries, ok := f.listDirs[logicalDir]; ok {
		return entries, nil
	}
	return f.Store.ListDir(ctx, logicalDir)
}

func (f *setsFaultStore) ReadFile(ctx context.Context, logicalPath string) ([]byte, error) {
	f.readCount[logicalPath]++
	if limit, ok := f.readFailAfter[logicalPath]; ok && f.readCount[logicalPath] > limit {
		return nil, errors.New("read failed")
	}
	if err, ok := f.readErrs[logicalPath]; ok {
		return nil, err
	}
	return f.Store.ReadFile(ctx, logicalPath)
}

func (f *setsFaultStore) UpsertFiles(ctx context.Context, batch guardianapi.MutationBatch) (guardianapi.BatchRevision, error) {
	for _, write := range batch.Writes {
		if err, ok := f.upsertErrPaths[write.LogicalPath]; ok {
			return guardianapi.BatchRevision{}, err
		}
	}
	if f.upsertErr != nil {
		return guardianapi.BatchRevision{}, f.upsertErr
	}
	return f.Store.UpsertFiles(ctx, batch)
}

func (f *setsFaultStore) DeletePaths(ctx context.Context, batch guardianapi.DeleteBatch) (guardianapi.BatchRevision, error) {
	if f.deleteErr != nil {
		return guardianapi.BatchRevision{}, f.deleteErr
	}
	return f.Store.DeletePaths(ctx, batch)
}

func writeRawSet(t *testing.T, ctx context.Context, store *setsFaultStore, id, content string) {
	t.Helper()
	if _, err := store.Store.UpsertFiles(ctx, guardianapi.MutationBatch{
		Writes:  []guardianapi.PathWrite{{LogicalPath: paths.SetRecord(id), Content: []byte(content)}},
		Context: guardianapi.MutationContext{PrincipalID: "test", Reason: "seed"},
	}); err != nil {
		t.Fatalf("seed set %s: %v", id, err)
	}
}

func TestListHandlesMissingRootAndStoreErrors(t *testing.T) {
	ctx := context.Background()
	missing := newSetsFaultStore()
	missing.listDirErr = os.ErrNotExist
	got, err := New(missing).List(ctx)
	if err != nil || got != nil {
		t.Fatalf("List(missing) = %v, %v; want nil, nil", got, err)
	}

	broken := newSetsFaultStore()
	broken.listDirErr = errors.New("list failed")
	if _, err := New(broken).List(ctx); err == nil {
		t.Fatal("List() error = nil, want store error")
	}
	if _, err := New(broken).FindByName(ctx, "Core"); err == nil {
		t.Fatal("FindByName() error = nil, want list error")
	}
}

func TestListSkipsInvalidEntries(t *testing.T) {
	ctx := context.Background()
	store := newSetsFaultStore()
	writeRawSet(t, ctx, store, "good", `{"id":"good","name":"Good"}`)
	store.listDirs[paths.SetsRoot()] = []guardianapi.DirEntry{
		{Name: "nested", IsDir: true},
		{Name: "notes.txt"},
		{Name: "bad.json"},
		{Name: "good.json"},
	}
	store.readErrs[paths.SetRecord("bad")] = nil
	if _, err := store.Store.UpsertFiles(ctx, guardianapi.MutationBatch{
		Writes:  []guardianapi.PathWrite{{LogicalPath: paths.SetRecord("bad"), Content: []byte("{")}},
		Context: guardianapi.MutationContext{PrincipalID: "test", Reason: "seed"},
	}); err != nil {
		t.Fatalf("seed bad: %v", err)
	}
	sets, err := New(store).List(ctx)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(sets) != 1 || sets[0].ID != "good" {
		t.Fatalf("List() = %+v, want only good", sets)
	}
}

func TestGetInvalidJSONAndDerivedID(t *testing.T) {
	ctx := context.Background()
	store := newSetsFaultStore()
	if _, err := store.Store.UpsertFiles(ctx, guardianapi.MutationBatch{
		Writes:  []guardianapi.PathWrite{{LogicalPath: paths.SetRecord("broken"), Content: []byte("{")}},
		Context: guardianapi.MutationContext{PrincipalID: "test", Reason: "seed"},
	}); err != nil {
		t.Fatalf("seed broken: %v", err)
	}
	if _, err := New(store).Get(ctx, "broken"); err == nil {
		t.Fatal("Get(broken) error = nil, want decode error")
	}

	writeRawSet(t, ctx, store, "derived", `{"name":"Derived"}`)
	set, err := New(store).Get(ctx, "derived")
	if err != nil {
		t.Fatalf("Get(derived) error = %v", err)
	}
	if set.ID != "derived" {
		t.Fatalf("ID = %q, want derived", set.ID)
	}
}

func TestCreateValidationErrors(t *testing.T) {
	ctx := context.Background()
	store := New(memory.New())
	if _, err := store.Create(ctx, nil); err == nil {
		t.Fatal("Create(nil) error = nil")
	}
	if _, err := store.Create(ctx, &Set{}); err == nil {
		t.Fatal("Create(no name) error = nil")
	}
	if _, err := store.Create(ctx, &Set{Name: "Bad ID", ID: "Not_Valid"}); err == nil {
		t.Fatal("Create(invalid id) error = nil")
	}
}

func TestCreateSuffixesDuplicateIDs(t *testing.T) {
	ctx := context.Background()
	store := New(memory.New())
	first, err := store.Create(ctx, &Set{Name: "Core"})
	if err != nil {
		t.Fatalf("Create first: %v", err)
	}
	second, err := store.Create(ctx, &Set{Name: "Core"})
	if err != nil {
		t.Fatalf("Create second: %v", err)
	}
	if second.ID != first.ID+"-2" {
		t.Fatalf("second ID = %q, want %q", second.ID, first.ID+"-2")
	}
}

func TestCreateParentValidation(t *testing.T) {
	ctx := context.Background()
	store := New(memory.New())
	if _, err := store.Create(ctx, &Set{Name: "Child", ParentID: "ghost"}); !errors.Is(err, ErrParentNotFound) {
		t.Fatalf("Create(missing parent) error = %v, want ErrParentNotFound", err)
	}
}

func TestCreateWriteError(t *testing.T) {
	ctx := context.Background()
	store := newSetsFaultStore()
	store.upsertErr = errors.New("write failed")
	if _, err := New(store).Create(ctx, &Set{Name: "Core"}); err == nil {
		t.Fatal("Create() error = nil, want write error")
	}
}

func TestUpdateValidationErrors(t *testing.T) {
	ctx := context.Background()
	store := New(memory.New())
	if _, err := store.Update(ctx, nil); err == nil {
		t.Fatal("Update(nil) error = nil")
	}
	if _, err := store.Update(ctx, &Set{ID: "ghost", Name: "Ghost"}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Update(missing) error = %v, want os.ErrNotExist", err)
	}
	created, _ := store.Create(ctx, &Set{Name: "Core"})
	if _, err := store.Update(ctx, &Set{ID: created.ID}); err == nil {
		t.Fatal("Update(no name) error = nil")
	}
	if _, err := store.Update(ctx, &Set{ID: created.ID, Name: "Core", ParentID: "ghost"}); !errors.Is(err, ErrParentNotFound) {
		t.Fatalf("Update(bad parent) error = %v, want ErrParentNotFound", err)
	}
	faulty := newSetsFaultStore()
	created, _ = New(faulty).Create(ctx, &Set{Name: "Core"})
	faulty.upsertErr = errors.New("write failed")
	if _, err := New(faulty).Update(ctx, &Set{ID: created.ID, Name: "Core"}); err == nil {
		t.Fatal("Update() error = nil, want write error")
	}
}

func TestMoveAndDeleteMissingRecords(t *testing.T) {
	ctx := context.Background()
	store := New(memory.New())
	if _, err := store.Move(ctx, "ghost", ""); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Move(missing) error = %v", err)
	}
	if err := store.Delete(ctx, "ghost"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Delete(missing) error = %v", err)
	}
	faulty := newSetsFaultStore()
	created, _ := New(faulty).Create(ctx, &Set{Name: "Core"})
	faulty.listDirErr = errors.New("list failed")
	if err := New(faulty).Delete(ctx, created.ID); err == nil {
		t.Fatal("Delete() error = nil, want list error")
	}
}

func TestAddPartitionsErrors(t *testing.T) {
	ctx := context.Background()
	base := newSetsFaultStore()
	set, _ := New(base).Create(ctx, &Set{Name: "Core"})

	getErr := newSetsFaultStore()
	getErr.readErrs[paths.SetRecord("ghost")] = errors.New("read failed")
	if _, err := New(getErr).AddPartitions(ctx, "ghost", []string{"p"}, nil, false); err == nil {
		t.Fatal("AddPartitions(read error) error = nil")
	}

	writeErr := newSetsFaultStore()
	writeErr.upsertErr = errors.New("write failed")
	if _, err := New(writeErr).AddPartitions(ctx, set.ID, []string{"p"}, nil, false); err == nil {
		t.Fatal("AddPartitions(write error) error = nil")
	}

	// Removing and re-adding in one call keeps membership and skips clearing.
	store := New(memory.New())
	set, _ = store.Create(ctx, &Set{Name: "Core"})
	if _, err := store.AddPartitions(ctx, set.ID, []string{"p1"}, nil, true); err != nil {
		t.Fatalf("seed membership: %v", err)
	}
	updated, err := store.AddPartitions(ctx, set.ID, []string{"p1"}, []string{"p1"}, true)
	if err != nil {
		t.Fatalf("AddPartitions(re-add) error = %v", err)
	}
	if !containsString(updated.Partitions, "p1") {
		t.Fatalf("partitions = %v, want p1 kept", updated.Partitions)
	}

	// Clearing the primary record can fail.
	clearErr := newSetsFaultStore()
	clearErrSet, _ := New(clearErr).Create(ctx, &Set{Name: "Core"})
	if _, err := New(clearErr).AddPartitions(ctx, clearErrSet.ID, []string{"p1"}, nil, true); err != nil {
		t.Fatalf("seed primary: %v", err)
	}
	clearErr.deleteErr = errors.New("delete failed")
	if _, err := New(clearErr).AddPartitions(ctx, clearErrSet.ID, nil, []string{"p1"}, false); err == nil {
		t.Fatal("AddPartitions(clear primary error) error = nil")
	}

	// Setting the primary record can fail without failing the membership write.
	primaryErr := newSetsFaultStore()
	primaryErrSet, _ := New(primaryErr).Create(ctx, &Set{Name: "Core"})
	primaryErr.upsertErrPaths[paths.SetPrimaryRecord("p1")] = errors.New("primary write failed")
	if _, err := New(primaryErr).AddPartitions(ctx, primaryErrSet.ID, []string{"p1"}, nil, true); err == nil {
		t.Fatal("AddPartitions(set primary error) error = nil")
	}
}

func TestRemovePartitionsErrors(t *testing.T) {
	ctx := context.Background()
	base := newSetsFaultStore()
	set, _ := New(base).Create(ctx, &Set{Name: "Core"})

	getErr := newSetsFaultStore()
	getErr.readErrs[paths.SetRecord("ghost")] = errors.New("read failed")
	if _, err := New(getErr).RemovePartitions(ctx, "ghost", []string{"p"}); err == nil {
		t.Fatal("RemovePartitions(read error) error = nil")
	}

	// Whitespace-only removals are a no-op.
	unchanged, err := New(base).RemovePartitions(ctx, set.ID, []string{"  ", ""})
	if err != nil {
		t.Fatalf("RemovePartitions(empty) error = %v", err)
	}
	if len(unchanged.Partitions) != 0 {
		t.Fatalf("partitions = %v, want empty", unchanged.Partitions)
	}

	writeErr := newSetsFaultStore()
	writeErrSet, _ := New(writeErr).Create(ctx, &Set{Name: "Core"})
	writeErr.upsertErr = errors.New("write failed")
	if _, err := New(writeErr).RemovePartitions(ctx, writeErrSet.ID, []string{"p"}); err == nil {
		t.Fatal("RemovePartitions(write error) error = nil")
	}

	clearErr := newSetsFaultStore()
	clearErrSet, _ := New(clearErr).Create(ctx, &Set{Name: "Core"})
	if _, err := New(clearErr).AddPartitions(ctx, clearErrSet.ID, []string{"p1"}, nil, true); err != nil {
		t.Fatalf("seed primary: %v", err)
	}
	clearErr.deleteErr = errors.New("delete failed")
	if _, err := New(clearErr).RemovePartitions(ctx, clearErrSet.ID, []string{"p1"}); err == nil {
		t.Fatal("RemovePartitions(clear primary error) error = nil")
	}
}

func TestSyncPartitionConfigErrors(t *testing.T) {
	ctx := context.Background()
	store := New(memory.New())
	if err := store.SyncPartitionConfig(ctx, "", []string{"Core"}, ""); err == nil {
		t.Fatal("SyncPartitionConfig(empty partition) error = nil")
	}
	if _, err := store.resolveOrCreate(ctx, "  "); err == nil {
		t.Fatal("resolveOrCreate(empty) error = nil")
	}

	readErr := newSetsFaultStore()
	readErr.readErrs[paths.SetRecord("Core")] = errors.New("read failed")
	if err := New(readErr).SyncPartitionConfig(ctx, "demo", []string{"Core"}, ""); err == nil {
		t.Fatal("SyncPartitionConfig(resolve error) error = nil")
	}

	listErr := newSetsFaultStore()
	listErr.listDirErr = errors.New("list failed")
	if _, err := New(listErr).resolveOrCreate(ctx, "Core"); err == nil {
		t.Fatal("resolveOrCreate(list error) error = nil")
	}

	// The second read of the resolved set (inside ensureMembership) fails.
	memberErr := newSetsFaultStore()
	memberErr.readFailAfter[paths.SetRecord("core")] = 1
	if err := New(memberErr).SyncPartitionConfig(ctx, "demo", []string{"Core"}, ""); err == nil {
		t.Fatal("SyncPartitionConfig(ensure membership error) error = nil")
	}

	updateErr := newSetsFaultStore()
	updateErrSet, _ := New(updateErr).Create(ctx, &Set{Name: "Core"})
	updateErr.upsertErr = errors.New("write failed")
	if err := New(updateErr).SyncPartitionConfig(ctx, "demo", []string{updateErrSet.Name}, ""); err == nil {
		t.Fatal("SyncPartitionConfig(update error) error = nil")
	}

	primaryErr := newSetsFaultStore()
	primaryErrSet, _ := New(primaryErr).Create(ctx, &Set{Name: "Core"})
	primaryErr.readErrs[paths.SetPrimaryRecord("demo")] = errors.New("read failed")
	if err := New(primaryErr).SyncPartitionConfig(ctx, "demo", []string{primaryErrSet.Name}, primaryErrSet.Name); err == nil {
		t.Fatal("SyncPartitionConfig(primary read error) error = nil")
	}
}

func TestPrimarySetErrors(t *testing.T) {
	ctx := context.Background()
	readErr := newSetsFaultStore()
	readErr.readErrs[paths.SetPrimaryRecord("demo")] = errors.New("read failed")
	if _, err := New(readErr).PrimarySet(ctx, "demo"); err == nil {
		t.Fatal("PrimarySet(read error) error = nil")
	}

	badJSON := newSetsFaultStore()
	if _, err := badJSON.Store.UpsertFiles(ctx, guardianapi.MutationBatch{
		Writes:  []guardianapi.PathWrite{{LogicalPath: paths.SetPrimaryRecord("demo"), Content: []byte("{")}},
		Context: guardianapi.MutationContext{PrincipalID: "test", Reason: "seed"},
	}); err != nil {
		t.Fatalf("seed primary: %v", err)
	}
	if _, err := New(badJSON).PrimarySet(ctx, "demo"); err == nil {
		t.Fatal("PrimarySet(bad json) error = nil")
	}
}

func TestClearPrimaryIfSetPrimaryReadError(t *testing.T) {
	ctx := context.Background()
	faulty := newSetsFaultStore()
	set, _ := New(faulty).Create(ctx, &Set{Name: "Core"})
	faulty.readErrs[paths.SetPrimaryRecord("p1")] = errors.New("read failed")
	if err := New(faulty).clearPrimaryIfSet(ctx, set.ID, "p1"); err == nil {
		t.Fatal("clearPrimaryIfSet() error = nil, want read error")
	}
}

func TestValidateParentEdgeCases(t *testing.T) {
	ctx := context.Background()
	store := New(memory.New())
	a, _ := store.Create(ctx, &Set{Name: "A"})
	if err := store.validateParent(ctx, a.ID, a.ID); !errors.Is(err, ErrCycle) {
		t.Fatalf("validateParent(self) error = %v, want ErrCycle", err)
	}
	if err := store.validateParent(ctx, "child", "ghost"); !errors.Is(err, ErrParentNotFound) {
		t.Fatalf("validateParent(missing) error = %v, want ErrParentNotFound", err)
	}

	// A parent whose own parent is missing terminates the walk cleanly.
	faulty := newSetsFaultStore()
	writeRawSet(t, ctx, faulty, "orphan", `{"id":"orphan","name":"Orphan","parentId":"ghost"}`)
	created, err := New(faulty).Create(ctx, &Set{Name: "Child", ParentID: "orphan"})
	if err != nil {
		t.Fatalf("Create(child of orphan) error = %v", err)
	}
	if created.ParentID != "orphan" {
		t.Fatalf("parent = %q", created.ParentID)
	}
}

func TestNormalizeHandlesNilAndLabels(t *testing.T) {
	var nilSet *Set
	nilSet.Normalize()

	set := &Set{Labels: map[string]string{
		" keep ": " value ",
		"":       "x",
		"drop":   "  ",
		" drop ": "  ",
	}}
	set.Normalize()
	if len(set.Labels) != 1 || set.Labels["keep"] != "value" {
		t.Fatalf("labels = %v, want only keep=value", set.Labels)
	}
}
