package fs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/radryc/guardian/pkg/guardianapi"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	return store
}

func writeFile(t *testing.T, store *Store, logicalPath, content string) guardianapi.FileVersion {
	t.Helper()
	rev, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{
		Writes: []guardianapi.PathWrite{{LogicalPath: logicalPath, Content: []byte(content)}},
	})
	if err != nil {
		t.Fatalf("UpsertFiles(%s) error = %v", logicalPath, err)
	}
	return rev.Files[0]
}

func corruptMeta(t *testing.T, store *Store, logicalPath string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(store.metaPath(logicalPath)), 0o755); err != nil {
		t.Fatalf("mkdir meta dir: %v", err)
	}
	if err := os.WriteFile(store.metaPath(logicalPath), []byte("{"), 0o644); err != nil {
		t.Fatalf("corrupt meta: %v", err)
	}
}

func TestOpenFailsWhenRootIsFile(t *testing.T) {
	root := filepath.Join(t.TempDir(), "root")
	if err := os.WriteFile(root, []byte("x"), 0o644); err != nil {
		t.Fatalf("seed root file: %v", err)
	}
	if _, err := Open(root); err == nil {
		t.Fatal("Open(file root) error = nil")
	}
}

func TestOpenFailsWhenDataDirIsFile(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".versions", "meta"), 0o755); err != nil {
		t.Fatalf("seed meta dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".versions", "data"), []byte("x"), 0o644); err != nil {
		t.Fatalf("seed data file: %v", err)
	}
	if _, err := Open(root); err == nil {
		t.Fatal("Open(data file) error = nil")
	}
}

func TestContextCancellationIsHonoured(t *testing.T) {
	store := openTestStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := store.ReadFile(ctx, "/a"); !errors.Is(err, context.Canceled) {
		t.Fatalf("ReadFile error = %v", err)
	}
	if _, _, _, err := store.ReadFileVersioned(ctx, "/a"); !errors.Is(err, context.Canceled) {
		t.Fatalf("ReadFileVersioned error = %v", err)
	}
	if _, err := store.ListDir(ctx, "/"); !errors.Is(err, context.Canceled) {
		t.Fatalf("ListDir error = %v", err)
	}
	if _, err := store.Stat(ctx, "/a"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Stat error = %v", err)
	}
	if _, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("UpsertFiles error = %v", err)
	}
	if _, err := store.DeletePaths(ctx, guardianapi.DeleteBatch{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("DeletePaths error = %v", err)
	}
	if _, err := store.ListVersions(ctx, "/a"); !errors.Is(err, context.Canceled) {
		t.Fatalf("ListVersions error = %v", err)
	}
	if _, err := store.GetVersion(ctx, "/a", "v"); !errors.Is(err, context.Canceled) {
		t.Fatalf("GetVersion error = %v", err)
	}
}

func TestReadFileVersionedEdgeCases(t *testing.T) {
	store := openTestStore(t)

	_, _, exists, err := store.ReadFileVersioned(context.Background(), "/missing")
	if err != nil || exists {
		t.Fatalf("ReadFileVersioned(missing) = %v, %v", exists, err)
	}

	writeFile(t, store, "/demo/config.yaml", "one")
	corruptMeta(t, store, "/demo/config.yaml")
	if _, _, _, err := store.ReadFileVersioned(context.Background(), "/demo/config.yaml"); err == nil {
		t.Fatal("ReadFileVersioned(corrupt meta) error = nil")
	}
}

func TestReadFileVersionedMissingDataFile(t *testing.T) {
	store := openTestStore(t)
	version := writeFile(t, store, "/demo/config.yaml", "one")
	if err := os.Remove(filepath.Join(store.versionDataDir("/demo/config.yaml"), version.VersionID)); err != nil {
		t.Fatalf("remove version data: %v", err)
	}
	if _, _, _, err := store.ReadFileVersioned(context.Background(), "/demo/config.yaml"); err == nil {
		t.Fatal("ReadFileVersioned(missing data) error = nil")
	}
}

func TestListDirEdgeCases(t *testing.T) {
	store := openTestStore(t)

	entries, err := store.ListDir(context.Background(), "/")
	if err != nil {
		t.Fatalf("ListDir(/) error = %v", err)
	}
	for _, entry := range entries {
		if entry.Name == ".versions" {
			t.Fatal("ListDir(/) exposed .versions")
		}
	}

	writeFile(t, store, "/demo/config.yaml", "x")
	if _, err := store.ListDir(context.Background(), "/demo/config.yaml"); err == nil {
		t.Fatal("ListDir(file) error = nil, want ENOTDIR")
	}
	if _, err := store.ListDirPage(context.Background(), "/demo/config.yaml", guardianapi.DirListOptions{}); err == nil {
		t.Fatal("ListDirPage(file) error = nil")
	}
}

func TestPaginateDirEntriesValidation(t *testing.T) {
	entries := []guardianapi.DirEntry{{Name: "a"}, {Name: "b"}}
	if _, err := paginateDirEntries(entries, guardianapi.DirListOptions{Offset: -1}); err == nil {
		t.Fatal("negative offset error = nil")
	}
	if _, err := paginateDirEntries(entries, guardianapi.DirListOptions{Limit: -1}); err == nil {
		t.Fatal("negative limit error = nil")
	}
	page, err := paginateDirEntries(entries, guardianapi.DirListOptions{Offset: 5})
	if err != nil {
		t.Fatalf("offset past end error = %v", err)
	}
	if page.HasMore || len(page.Entries) != 0 {
		t.Fatalf("offset past end page = %+v", page)
	}
}

func TestStatMetaErrors(t *testing.T) {
	store := openTestStore(t)
	writeFile(t, store, "/demo/config.yaml", "x")
	corruptMeta(t, store, "/demo/config.yaml")
	if _, err := store.Stat(context.Background(), "/demo/config.yaml"); err == nil {
		t.Fatal("Stat(corrupt meta) error = nil")
	}
}

func TestUpsertFilesWriteFailures(t *testing.T) {
	t.Run("parent path is a file", func(t *testing.T) {
		store := openTestStore(t)
		if err := os.WriteFile(filepath.Join(store.root, "blocked"), []byte("x"), 0o644); err != nil {
			t.Fatalf("seed blocked file: %v", err)
		}
		if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{
			Writes: []guardianapi.PathWrite{{LogicalPath: "/blocked/child", Content: []byte("x")}},
		}); err == nil {
			t.Fatal("UpsertFiles under file error = nil")
		}
	})

	t.Run("target path is a directory", func(t *testing.T) {
		store := openTestStore(t)
		if err := os.MkdirAll(filepath.Join(store.root, "adir"), 0o755); err != nil {
			t.Fatalf("seed dir: %v", err)
		}
		if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{
			Writes: []guardianapi.PathWrite{{LogicalPath: "/adir", Content: []byte("x")}},
		}); err == nil {
			t.Fatal("UpsertFiles to directory error = nil")
		}
	})

	t.Run("version data dir is a file", func(t *testing.T) {
		store := openTestStore(t)
		if err := os.RemoveAll(filepath.Join(store.root, ".versions", "data")); err != nil {
			t.Fatalf("remove data dir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(store.root, ".versions", "data"), []byte("x"), 0o644); err != nil {
			t.Fatalf("seed data file: %v", err)
		}
		if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{
			Writes: []guardianapi.PathWrite{{LogicalPath: "/demo/config.yaml", Content: []byte("x")}},
		}); err == nil {
			t.Fatal("UpsertFiles(version dir file) error = nil")
		}
	})

	t.Run("version data dir is read-only", func(t *testing.T) {
		store := openTestStore(t)
		dir := store.versionDataDir("/demo/config.yaml")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("seed version dir: %v", err)
		}
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatalf("chmod version dir: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{
			Writes: []guardianapi.PathWrite{{LogicalPath: "/demo/config.yaml", Content: []byte("x")}},
		}); err == nil {
			t.Fatal("UpsertFiles(read-only version dir) error = nil")
		}
	})

	t.Run("meta write fails", func(t *testing.T) {
		store := openTestStore(t)
		writeFile(t, store, "/demo/config.yaml", "one")
		metaFile := store.metaPath("/demo/config.yaml")
		if err := os.Chmod(metaFile, 0o444); err != nil {
			t.Fatalf("chmod meta file: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(metaFile, 0o644) })
		if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{
			Writes: []guardianapi.PathWrite{{LogicalPath: "/demo/config.yaml", Content: []byte("two")}},
		}); err == nil {
			t.Fatal("UpsertFiles(read-only meta dir) error = nil")
		}
	})
}

func TestUpsertFilesMetaErrors(t *testing.T) {
	store := openTestStore(t)
	corruptMeta(t, store, "/demo/config.yaml")
	if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{
		Writes: []guardianapi.PathWrite{{LogicalPath: "/demo/config.yaml", Content: []byte("x")}},
	}); err == nil {
		t.Fatal("UpsertFiles(corrupt meta) error = nil")
	}
}

func TestDeletePathsEdgeCases(t *testing.T) {
	store := openTestStore(t)

	// Deleting an absent path records a tombstone.
	rev, err := store.DeletePaths(context.Background(), guardianapi.DeleteBatch{
		Deletes: []guardianapi.PathDelete{{LogicalPath: "/missing", ExpectedVersionID: "absent"}},
	})
	if err != nil {
		t.Fatalf("DeletePaths(absent) error = %v", err)
	}
	if len(rev.Files) != 1 || !rev.Files[0].Tombstone {
		t.Fatalf("revision = %+v, want tombstone", rev)
	}

	// Corrupt metadata surfaces as an error.
	corruptMeta(t, store, "/broken")
	if _, err := store.DeletePaths(context.Background(), guardianapi.DeleteBatch{
		Deletes: []guardianapi.PathDelete{{LogicalPath: "/broken"}},
	}); err == nil {
		t.Fatal("DeletePaths(corrupt meta) error = nil")
	}

	// Version conflicts are rejected.
	version := writeFile(t, store, "/demo/config.yaml", "x")
	if _, err := store.DeletePaths(context.Background(), guardianapi.DeleteBatch{
		Deletes: []guardianapi.PathDelete{{LogicalPath: "/demo/config.yaml", ExpectedVersionID: "stale"}},
	}); !errors.Is(err, guardianapi.ErrConflict) {
		t.Fatalf("DeletePaths(stale) error = %v, want ErrConflict", err)
	}
	if _, err := store.DeletePaths(context.Background(), guardianapi.DeleteBatch{
		Deletes: []guardianapi.PathDelete{{LogicalPath: "/demo/config.yaml", ExpectedVersionID: version.VersionID}},
	}); err != nil {
		t.Fatalf("DeletePaths(current) error = %v", err)
	}
}

func TestDeletePathsMetaWriteFailure(t *testing.T) {
	store := openTestStore(t)
	writeFile(t, store, "/demo/config.yaml", "x")
	metaFile := store.metaPath("/demo/config.yaml")
	if err := os.Chmod(metaFile, 0o444); err != nil {
		t.Fatalf("chmod meta file: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(metaFile, 0o644) })
	if _, err := store.DeletePaths(context.Background(), guardianapi.DeleteBatch{
		Deletes: []guardianapi.PathDelete{{LogicalPath: "/demo/config.yaml"}},
	}); err == nil {
		t.Fatal("DeletePaths(read-only meta dir) error = nil")
	}
}

func TestListVersionsAndGetVersionErrors(t *testing.T) {
	store := openTestStore(t)
	writeFile(t, store, "/demo/config.yaml", "one")
	corruptMeta(t, store, "/demo/config.yaml")
	if _, err := store.ListVersions(context.Background(), "/demo/config.yaml"); err == nil {
		t.Fatal("ListVersions(corrupt meta) error = nil")
	}
	if _, err := store.GetVersion(context.Background(), "/demo/config.yaml", "v"); err == nil {
		t.Fatal("GetVersion(corrupt meta) error = nil")
	}

	// Metadata path that is a directory is a non-not-exist read error.
	if err := os.Remove(store.metaPath("/dir-meta")); err != nil && !os.IsNotExist(err) {
		t.Fatalf("remove meta: %v", err)
	}
	if err := os.MkdirAll(store.metaPath("/dir-meta"), 0o755); err != nil {
		t.Fatalf("mkdir meta: %v", err)
	}
	if _, err := store.ListVersions(context.Background(), "/dir-meta"); err == nil {
		t.Fatal("ListVersions(meta dir) error = nil")
	}
}

func TestGetVersionUnknownAndMissingData(t *testing.T) {
	store := openTestStore(t)
	version := writeFile(t, store, "/demo/config.yaml", "one")
	if _, err := store.GetVersion(context.Background(), "/demo/config.yaml", "unknown"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("GetVersion(unknown) error = %v, want os.ErrNotExist", err)
	}
	if err := os.Remove(filepath.Join(store.versionDataDir("/demo/config.yaml"), version.VersionID)); err != nil {
		t.Fatalf("remove version data: %v", err)
	}
	if _, err := store.GetVersion(context.Background(), "/demo/config.yaml", version.VersionID); err == nil {
		t.Fatal("GetVersion(missing data) error = nil")
	}
}

func TestWatchUnsupported(t *testing.T) {
	store := openTestStore(t)
	if _, err := store.Watch(context.Background(), nil); err == nil {
		t.Fatal("Watch() error = nil, want unsupported")
	}
}

func TestLogicalPathEdgeCases(t *testing.T) {
	store := openTestStore(t)
	// Root maps to the store root itself.
	if got := store.logicalToPhysical("/"); got != store.root {
		t.Fatalf("logicalToPhysical(/) = %q, want %q", got, store.root)
	}
	// Escaping traversal is mapped to a sentinel inside the root.
	got := store.logicalToPhysical("../../../etc/passwd")
	if filepath.Dir(got) != store.root || filepath.Base(got) != "INVALID_PATH" {
		t.Fatalf("logicalToPhysical(traversal) = %q, want INVALID_PATH under root", got)
	}
	// Relative paths are rooted.
	if got := store.logicalToPhysical("demo/config.yaml"); got != filepath.Join(store.root, "demo", "config.yaml") {
		t.Fatalf("logicalToPhysical(relative) = %q", got)
	}
}
