package plan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/radryc/guardian/internal/bundle"
	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	"github.com/radryc/guardian/internal/forge/author"
	"github.com/radryc/guardian/internal/paths"
	memorystore "github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/pkg/guardianapi"
)

type failingListStore struct {
	*memorystore.Store
	err error
}

func (s failingListStore) ListDir(context.Context, string) ([]guardianapi.DirEntry, error) {
	return nil, s.err
}

type missingReadStore struct {
	*memorystore.Store
	missing string
}

func (s missingReadStore) ReadFile(ctx context.Context, logicalPath string) ([]byte, error) {
	if logicalPath == s.missing {
		return nil, os.ErrNotExist
	}
	return s.Store.ReadFile(ctx, logicalPath)
}

func newDiskPartition(t *testing.T) (root, dir string) {
	t.Helper()
	root = t.TempDir()
	configPath, err := author.CreatePartition(author.PartitionOptions{Root: root, Name: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.Dir(configPath)
	if _, err := author.CreateIntent(author.IntentOptions{
		PartitionDir: dir, Name: "api", Pusher: "k8s-main", Cluster: "k8s-main", Namespace: "demo",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := author.AddAsset(dir, "api", assetdomain.Spec{
		Type: "Compute", Name: "api", Properties: map[string]any{"image": "x:1"},
	}); err != nil {
		t.Fatal(err)
	}
	return root, dir
}

func writeStore(t *testing.T, store *memorystore.Store, files map[string][]byte) {
	t.Helper()
	writes := make([]guardianapi.PathWrite, 0, len(files))
	for path, content := range files {
		writes = append(writes, guardianapi.PathWrite{LogicalPath: path, Content: content})
	}
	if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{Writes: writes}); err != nil {
		t.Fatal(err)
	}
}

func TestBuildLivePlanTierA(t *testing.T) {
	root, dir := newDiskPartition(t)
	b, err := bundle.Load(dir, bundle.Options{})
	if err != nil {
		t.Fatal(err)
	}
	store := memorystore.New()
	remote := make(map[string][]byte, len(b.ManagedFiles)+3)
	modified := ""
	for logicalPath, content := range b.ManagedFiles {
		remote[logicalPath] = content
		if modified == "" && logicalPath != paths.PartitionConfig("demo") {
			remote[logicalPath] = append(append([]byte(nil), content...), []byte("\n# drift\n")...)
			modified = logicalPath
		}
	}
	if modified == "" {
		t.Fatal("partition has no non-config managed files")
	}
	remote[paths.PartitionRoot("demo")+"/payloads/removed.yaml"] = []byte("gone")
	remote[paths.PartitionRoot("demo")+"/.state/images.json"] = []byte("{}")
	remote[paths.PartitionRoot("demo")+"/secrets/tls.yaml"] = []byte("secret")
	writeStore(t, store, remote)

	result, err := Build(context.Background(), Options{
		Root: root, PartitionDir: dir, Partition: "demo", Store: store,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Success || result.Against != "live" {
		t.Fatalf("result = %+v", result)
	}
	if result.Intents == nil || len(result.Intents) != 1 || result.Intents[0] != "api" {
		t.Fatalf("intents = %v", result.Intents)
	}
	if result.Assets == 0 {
		t.Fatalf("assets = %d", result.Assets)
	}
	if result.Updated != 1 || result.Deleted != 1 {
		t.Fatalf("operations = %+v updated=%d deleted=%d", result.Operations, result.Updated, result.Deleted)
	}
	prefix := "partitions/demo/"
	rel := modified[len(paths.PartitionRoot("demo")+"/"):]
	wantUpsert := prefix + rel
	wantDelete := prefix + "payloads/removed.yaml"
	foundUpsert, foundDelete := false, false
	for _, op := range result.Operations {
		switch {
		case op.Kind == "upsert" && op.Path == wantUpsert:
			foundUpsert = true
		case op.Kind == "delete" && op.Path == wantDelete:
			foundDelete = true
		}
	}
	if !foundUpsert || !foundDelete {
		t.Fatalf("operations = %+v, want upsert %s delete %s", result.Operations, wantUpsert, wantDelete)
	}
}

func TestBuildLivePlanReadNotExistTierA(t *testing.T) {
	root, dir := newDiskPartition(t)
	b, err := bundle.Load(dir, bundle.Options{})
	if err != nil {
		t.Fatal(err)
	}
	store := memorystore.New()
	var target string
	remote := make(map[string][]byte, len(b.ManagedFiles))
	for logicalPath, content := range b.ManagedFiles {
		remote[logicalPath] = content
		if target == "" && logicalPath != paths.PartitionConfig("demo") {
			target = logicalPath
		}
	}
	writeStore(t, store, remote)

	result, err := Build(context.Background(), Options{
		Root: root, PartitionDir: dir, Partition: "demo",
		Store: missingReadStore{Store: store, missing: target},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Updated != 1 || result.Deleted != 0 {
		t.Fatalf("result = %+v", result)
	}
}

func TestBuildLivePlanStoreErrorsTierA(t *testing.T) {
	root, dir := newDiskPartition(t)
	base := memorystore.New()

	_, err := Build(context.Background(), Options{
		Root: root, PartitionDir: dir, Partition: "demo",
		Store: failingListStore{Store: base, err: os.ErrNotExist},
	})
	if err != nil {
		t.Fatalf("not-exist list should be treated as an empty remote: %v", err)
	}

	_, err = Build(context.Background(), Options{
		Root: root, PartitionDir: dir, Partition: "demo",
		Store: failingListStore{Store: base, err: errors.New("list failed")},
	})
	if err == nil {
		t.Fatal("list error should propagate")
	}
}

func TestBuildLivePlanRejectsOutsideRepositoryTierA(t *testing.T) {
	root, _ := newDiskPartition(t)
	otherRoot, otherDir := newDiskPartition(t)
	_ = otherRoot

	_, err := Build(context.Background(), Options{
		Root: root, PartitionDir: otherDir, Partition: "demo", Store: memorystore.New(),
	})
	if err == nil {
		t.Fatal("partition outside the repository should fail")
	}
}

func TestBuildDiskPlanErrorsTierA(t *testing.T) {
	_, err := Build(context.Background(), Options{
		Root: t.TempDir(), PartitionDir: filepath.Join(t.TempDir(), "missing"), Partition: "demo",
	})
	if err == nil {
		t.Fatal("missing partition directory should fail")
	}
}

func TestRelPrefixAndRepoPathForTierA(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "partitions", "demo")
	prefix, err := relPrefix(root, dir)
	if err != nil {
		t.Fatal(err)
	}
	if prefix != filepath.Join("partitions", "demo") {
		t.Fatalf("prefix = %q", prefix)
	}
	if _, err := relPrefix(root, root); err == nil {
		t.Fatal("repository root itself is not a partition directory")
	}
	if _, err := relPrefix(root, filepath.Join(root, "..", "outside")); err == nil {
		t.Fatal("outside directory should be rejected")
	}

	got, err := repoPathFor("partitions/demo", "demo", "/partitions/demo/intents/api.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if got != "partitions/demo/intents/api.yaml" {
		t.Fatalf("repo path = %q", got)
	}
	if _, err := repoPathFor("partitions/demo", "demo", "/other/path.yaml"); err == nil {
		t.Fatal("path outside the partition root should fail")
	}
}
