package registry

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/radryc/guardian/internal/paths"
	memorystore "github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/pkg/guardianapi"
)

type errListStore struct {
	*memorystore.Store
	err error
}

func (s errListStore) ListDir(context.Context, string) ([]guardianapi.DirEntry, error) {
	return nil, s.err
}

type readErrStore struct {
	*memorystore.Store
	err error
}

func (s readErrStore) ReadFile(context.Context, string) ([]byte, error) {
	return nil, s.err
}

type writeErrStore struct {
	*memorystore.Store
	err error
}

func (s writeErrStore) UpsertFiles(context.Context, guardianapi.MutationBatch) (guardianapi.BatchRevision, error) {
	return guardianapi.BatchRevision{}, s.err
}

type deleteErrStore struct {
	*memorystore.Store
	err error
}

func (s deleteErrStore) DeletePaths(context.Context, guardianapi.DeleteBatch) (guardianapi.BatchRevision, error) {
	return guardianapi.BatchRevision{}, s.err
}

type cancelingStore struct {
	*memorystore.Store
	cancel context.CancelFunc
}

func (s cancelingStore) ReadFile(ctx context.Context, logicalPath string) ([]byte, error) {
	if s.cancel != nil {
		s.cancel()
	}
	return s.Store.ReadFile(ctx, logicalPath)
}

// sliceStore is deliberately not comparable so getPusherIndex exercises its
// panic guard.
type sliceStore struct {
	*memorystore.Store
	values []string
}

func putRawPusher(t *testing.T, store *memorystore.Store, name string, p Pusher) {
	t.Helper()
	payload, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{Writes: []guardianapi.PathWrite{{
		LogicalPath: paths.PusherRecord(name), Content: payload,
	}}}); err != nil {
		t.Fatal(err)
	}
}

func TestPusherAndRepoTypesTierA(t *testing.T) {
	var nilPusher *Pusher
	if err := nilPusher.Validate(); err == nil {
		t.Fatal("nil pusher should fail validation")
	}
	pusher := &Pusher{Name: "aws-demo", Account: "123", ObservedAPIURL: "http://x/"}
	if err := pusher.Validate(); err != nil {
		t.Fatalf("validate aws pusher: %v", err)
	}
	if pusher.Provider != "aws" || pusher.ObservedAPIURL != "http://x" {
		t.Fatalf("normalized pusher = %+v", pusher)
	}
	pusher = &Pusher{Name: "gcp-demo"}
	if err := pusher.Validate(); err != nil || pusher.Provider != "gcp" {
		t.Fatalf("gcp pusher = %+v err = %v", pusher, err)
	}
	if pusher.TokenValue() != "" {
		t.Fatalf("empty token value = %q", pusher.TokenValue())
	}
	pusher.Token = " direct "
	if pusher.TokenValue() != "direct" {
		t.Fatalf("token value = %q", pusher.TokenValue())
	}
	t.Setenv("REG_TOKEN", "from-env")
	if got := (&Pusher{TokenEnv: "REG_TOKEN"}).TokenValue(); got != "from-env" {
		t.Fatalf("env token value = %q", got)
	}
	if err := (&Pusher{Name: "local-1", Provider: "docker"}).Validate(); err != nil {
		t.Fatalf("provider without url: %v", err)
	}
	if err := (&Pusher{Name: "bad-1", Provider: "bogus", ObservedAPIURL: "http://x"}).Validate(); err == nil {
		t.Fatal("invalid provider should fail")
	}
	if err := (&Pusher{Name: "aws-1", ObservedAPIURL: "ftp://x"}).Validate(); err == nil {
		t.Fatal("invalid url should fail")
	}
	if err := (&Pusher{Name: "aws-2"}).Validate(); err == nil {
		t.Fatal("aws pusher without url should fail")
	}

	var nilRepo *Repo
	if err := nilRepo.Validate(); err == nil {
		t.Fatal("nil repo should fail validation")
	}
	repo := &Repo{Name: "repo-1", SourceType: "monofs", Source: "relative/path"}
	if err := repo.Validate(); err == nil {
		t.Fatal("relative monofs source should fail")
	}
	repo = &Repo{Name: "repo-1", SourceType: "svn"}
	if err := repo.Validate(); err == nil {
		t.Fatal("invalid source type should fail")
	}
	repo = &Repo{Name: "repo-1", Source: "https://example.com/repo.git", Bindings: []RepoBinding{{Partition: "Bad_Partition"}}}
	if err := repo.Validate(); err == nil {
		t.Fatal("invalid binding partition should fail")
	}
	repo = &Repo{Name: "repo-1", Source: "https://example.com/repo.git", Bindings: []RepoBinding{{Partition: "prod", Path: "relative"}}}
	if err := repo.Validate(); err == nil {
		t.Fatal("relative binding path should fail")
	}
	repo = &Repo{Name: "repo-1", SourceType: "native", Source: "https://ignored", Branch: "main"}
	repo.Normalize()
	if repo.Source != "" || repo.Branch != "" || repo.SourceType != "native" || repo.AssemblySubdir != "cdk.out" {
		t.Fatalf("native repo = %+v", repo)
	}
	repo = &Repo{Name: "repo-2", Source: "/local/path"}
	repo.Normalize()
	if repo.SourceType != "monofs" {
		t.Fatalf("absolute source type = %q", repo.SourceType)
	}
	repo = &Repo{Name: "repo-3", Source: "monofs://bucket/x"}
	repo.Normalize()
	if repo.SourceType != "monofs" {
		t.Fatalf("monofs source type = %q", repo.SourceType)
	}
	repo = &Repo{Name: "repo-4", Source: "https://example.com/x.git"}
	repo.Normalize()
	if repo.SourceType != "git" {
		t.Fatalf("git source type = %q", repo.SourceType)
	}
	repo = &Repo{Name: "repo-5", Bindings: []RepoBinding{
		{Partition: "prod"}, {Partition: "prod"}, {Partition: ""}, {Partition: "staging"},
	}}
	repo.Normalize()
	if len(repo.Bindings) != 2 || repo.Partition != "prod" {
		t.Fatalf("normalized bindings = %+v", repo)
	}
	if got := (&Repo{}).BindingList(); got != nil {
		t.Fatalf("empty binding list = %+v", got)
	}
	if got := (&Repo{Partition: "legacy", Path: "/custom"}).ObservedPartitionPath(); got != "/custom" {
		t.Fatalf("observed path custom = %q", got)
	}
	if got := (&Repo{Partition: "legacy"}).ObservedPartitionPath(); got != "/partitions/legacy/payloads/aws" {
		t.Fatalf("observed path default = %q", got)
	}
	if got := (&Repo{}).ObservedPartitionPath(); got != "" {
		t.Fatalf("observed path empty = %q", got)
	}
	if got := (&Repo{Bindings: []RepoBinding{{Partition: "a"}, {Partition: "a"}, {Partition: "b"}}}).PartitionNames(); len(got) != 2 {
		t.Fatalf("partition names = %#v", got)
	}
	if got := (RepoBinding{}).PartitionDir(); got != "" {
		t.Fatalf("empty partition dir = %q", got)
	}
	if got := (RepoBinding{Partition: "p", Path: "/custom/"}).PayloadDir(); got != "/custom" {
		t.Fatalf("custom payload dir = %q", got)
	}
	if got := (RepoBinding{Partition: "p", SourcePath: "/src"}).SourceDir(); got != "/src" {
		t.Fatalf("source dir = %q", got)
	}
}

func TestIndexHelpersTierA(t *testing.T) {
	if getPusherIndex(nil) != nil {
		t.Fatal("nil store should have no index")
	}
	var idx *pusherIndexCache
	if _, ok := idx.get("x"); ok {
		t.Fatal("nil index get")
	}
	idx.put(Pusher{Name: "x"})
	idx.remove("x")
	if _, ok := idx.snapshotIfFresh(time.Now()); ok {
		t.Fatal("nil index snapshot")
	}
	if _, ok := idx.snapshotIfFresh(time.Now()); ok {
		t.Fatal("nil index snapshot")
	}

	cache := &pusherIndexCache{byName: map[string]Pusher{}}
	cache.put(Pusher{})
	if len(cache.byName) != 0 {
		t.Fatal("empty pusher name should not be cached")
	}
	now := time.Now().UTC()
	if _, ok := cache.snapshotIfFresh(now); ok {
		t.Fatal("unhydrated cache should not be fresh")
	}
	cache.hydratedAt = now
	if _, ok := cache.snapshotIfFresh(now); !ok {
		t.Fatal("fallback cache should be fresh")
	}
	if _, ok := cache.snapshotIfFresh(now.Add(pusherCacheFallbackTTL + time.Second)); ok {
		t.Fatal("fallback cache should expire")
	}
	cache.watching = true
	cache.hydratedAt = now.Add(-pusherCacheSmallFleetMaxAge - time.Second)
	if _, ok := cache.snapshotIfFresh(now); ok {
		t.Fatal("small watched cache should expire")
	}
	cache.byName = make(map[string]Pusher, pusherCacheSmallFleetThreshold)
	for i := 0; i < pusherCacheSmallFleetThreshold; i++ {
		name := "p" + strings.Repeat("x", i%3) + string(rune('a'+i%26)) + strings.Repeat("y", i/26)
		cache.byName[name] = Pusher{Name: name}
	}
	cache.hydratedAt = now.Add(-pusherCacheSmallFleetMaxAge - time.Second)
	if _, ok := cache.snapshotIfFresh(now); !ok {
		t.Fatal("large watched cache should use the large fleet max age")
	}
	cache.hydratedAt = now.Add(-pusherCacheLargeFleetMaxAge - time.Second)
	if _, ok := cache.snapshotIfFresh(now); ok {
		t.Fatal("large watched cache should expire")
	}

	original := Pusher{Name: "clone", Capabilities: []string{"a"}, Labels: map[string]string{"k": "v"}}
	clone := clonePusher(original)
	clone.Capabilities[0] = "changed"
	clone.Labels["k"] = "changed"
	if original.Capabilities[0] != "a" || original.Labels["k"] != "v" {
		t.Fatal("clonePusher shared mutable state")
	}
	if plain := clonePusher(Pusher{Name: "plain"}); plain.Capabilities != nil || plain.Labels != nil {
		t.Fatalf("plain clone = %+v", plain)
	}
}

func TestGetPusherIndexNonComparableStoreTierA(t *testing.T) {
	base := memorystore.New()
	nonComparable := sliceStore{Store: base, values: []string{"x"}}
	if getPusherIndex(nonComparable) != nil {
		t.Fatal("non-comparable store should fall back to no index")
	}
	putRawPusher(t, base, "aws-1", Pusher{Name: "aws-1", ObservedAPIURL: "http://x"})
	list, err := New(nonComparable).ListPushers(context.Background())
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %#v %v", list, err)
	}
	if _, err := New(nonComparable).GetPusher(context.Background(), "aws-1"); err != nil {
		t.Fatalf("get = %v", err)
	}
}

func TestListPushersBulkAndErrorsTierA(t *testing.T) {
	ctx := context.Background()
	store := memorystore.New()
	for i := 0; i < 6; i++ {
		name := "aws-" + string(rune('a'+i))
		putRawPusher(t, store, name, Pusher{Name: name, ObservedAPIURL: "http://x"})
	}
	// A record without a name uses the file name; a malformed record and a
	// nested directory are ignored.
	putRawPusher(t, store, "aws-noname", Pusher{ObservedAPIURL: "http://x"})
	if _, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{Writes: []guardianapi.PathWrite{
		{LogicalPath: paths.PusherRecord("badjson"), Content: []byte("{")},
		{LogicalPath: paths.PushersRoot() + "/ignore.txt", Content: []byte("x")},
		{LogicalPath: paths.PushersRoot() + "/nested/record.json", Content: []byte("{}")},
	}}); err != nil {
		t.Fatal(err)
	}

	registry := New(store)
	list, err := registry.ListPushers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 7 {
		t.Fatalf("list = %#v", list)
	}
	names := map[string]bool{}
	for _, p := range list {
		names[p.Name] = true
	}
	if !names["aws-noname"] {
		t.Fatalf("missing fallback name: %#v", names)
	}
	// The second call is served from the fresh cache.
	if cached, err := registry.ListPushers(ctx); err != nil || len(cached) != 7 {
		t.Fatalf("cached list = %#v %v", cached, err)
	}
	// Expiring the cache forces a re-read.
	registry.now = func() time.Time { return time.Now().UTC().Add(pusherCacheFallbackTTL + time.Minute) }
	if refreshed, err := registry.ListPushers(ctx); err != nil || len(refreshed) != 7 {
		t.Fatalf("refreshed list = %#v %v", refreshed, err)
	}

	empty := New(errListStore{Store: memorystore.New(), err: os.ErrNotExist})
	if list, err := empty.ListPushers(ctx); err != nil || list != nil {
		t.Fatalf("not-exist list = %#v %v", list, err)
	}
	failing := New(errListStore{Store: memorystore.New(), err: errors.New("boom")})
	if _, err := failing.ListPushers(ctx); err == nil {
		t.Fatal("list error should propagate")
	}
	if _, err := failing.SummarizePushers(ctx); err == nil {
		t.Fatal("summary should propagate list errors")
	}
	if _, err := failing.ListPushersPage(ctx, PusherListOptions{}); err == nil {
		t.Fatal("page should propagate list errors")
	}

	cancelCtx, cancel := context.WithCancel(context.Background())
	canceling := New(cancelingStore{Store: store, cancel: cancel})
	if _, err := canceling.ListPushers(cancelCtx); err == nil {
		t.Fatal("canceled bulk read should fail")
	}
}

func TestListPushersSmallFleetErrorsTierA(t *testing.T) {
	store := memorystore.New()
	putRawPusher(t, store, "aws-a", Pusher{Name: "aws-a", ObservedAPIURL: "http://x"})
	if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{Writes: []guardianapi.PathWrite{
		{LogicalPath: paths.PusherRecord("badjson"), Content: []byte("{")},
	}}); err != nil {
		t.Fatal(err)
	}
	list, err := New(store).ListPushers(context.Background())
	if err != nil || len(list) != 1 {
		t.Fatalf("small list = %#v %v", list, err)
	}
}

func TestPutPusherCreatedAtAndErrorPathsTierA(t *testing.T) {
	ctx := context.Background()
	store := memorystore.New()
	registry := New(store)
	created := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	first := &Pusher{Name: "aws-1", ObservedAPIURL: "http://x", CreatedAt: created}
	if err := registry.PutPusher(ctx, first); err != nil {
		t.Fatal(err)
	}
	// A cached CreatedAt avoids a read.
	second := &Pusher{Name: "aws-1", ObservedAPIURL: "http://x"}
	if err := registry.PutPusher(ctx, second); err != nil {
		t.Fatal(err)
	}
	if !second.CreatedAt.Equal(created) {
		t.Fatalf("cached created at = %v", second.CreatedAt)
	}
	// The disk record wins when the cache is cold.
	idx := getPusherIndex(store)
	idx.mu.Lock()
	idx.byName = map[string]Pusher{}
	idx.mu.Unlock()
	third := &Pusher{Name: "aws-1", ObservedAPIURL: "http://x"}
	if err := registry.PutPusher(ctx, third); err != nil {
		t.Fatal(err)
	}
	if !third.CreatedAt.Equal(created) {
		t.Fatalf("disk created at = %v", third.CreatedAt)
	}

	failingRead := New(readErrStore{Store: memorystore.New(), err: errors.New("read failed")})
	if err := failingRead.PutPusher(ctx, &Pusher{Name: "aws-2", ObservedAPIURL: "http://x"}); err == nil {
		t.Fatal("read error should propagate")
	}
	failingWrite := New(writeErrStore{Store: memorystore.New(), err: errors.New("write failed")})
	if err := failingWrite.PutPusher(ctx, &Pusher{Name: "aws-3", ObservedAPIURL: "http://x"}); err == nil {
		t.Fatal("write error should propagate")
	}
	failingDelete := New(deleteErrStore{Store: memorystore.New(), err: errors.New("delete failed")})
	if err := failingDelete.DeletePusher(ctx, "aws-1"); err == nil {
		t.Fatal("delete error should propagate")
	}
	if err := failingDelete.DeleteRepo(ctx, "repo-1"); err == nil {
		t.Fatal("repo delete error should propagate")
	}
}

func TestRepoOperationsTierA(t *testing.T) {
	ctx := context.Background()
	store := memorystore.New()
	registry := New(store)
	if err := registry.PutPusher(ctx, &Pusher{Name: "aws-1", ObservedAPIURL: "http://x"}); err != nil {
		t.Fatal(err)
	}
	repo := &Repo{Name: "strata", Pusher: "aws-1", Bindings: []RepoBinding{{Partition: "prod", Selector: "Prod-*"}}}
	if err := registry.PutRepo(ctx, repo); err != nil {
		t.Fatal(err)
	}
	if err := registry.RecordNotification(ctx, "strata", "deadbeef"); err != nil {
		t.Fatal(err)
	}
	loaded, err := registry.GetRepo(ctx, "strata")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.LastNotifiedCommit != "deadbeef" || loaded.LastNotifiedAt.IsZero() {
		t.Fatalf("notification = %+v", loaded)
	}
	if err := registry.RecordSync(ctx, "strata", "abc", errors.New("sync failed")); err != nil {
		t.Fatal(err)
	}
	loaded, _ = registry.GetRepo(ctx, "strata")
	if loaded.LastSyncError != "sync failed" {
		t.Fatalf("sync error = %+v", loaded)
	}
	if err := registry.RecordSync(ctx, "missing", "abc", nil); err == nil {
		t.Fatal("record sync for a missing repo should fail")
	}
	if err := registry.RecordNotification(ctx, "missing", "abc"); err == nil {
		t.Fatal("record notification for a missing repo should fail")
	}

	// Name fallback and malformed records.
	if _, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{Writes: []guardianapi.PathWrite{
		{LogicalPath: paths.RepoRecord("noname"), Content: []byte(`{"pusher":"aws-1"}`)},
		{LogicalPath: paths.RepoRecord("badjson"), Content: []byte("{")},
		{LogicalPath: paths.ReposRoot() + "/ignore.txt", Content: []byte("x")},
	}}); err != nil {
		t.Fatal(err)
	}
	if got, err := registry.GetRepo(ctx, "noname"); err != nil || got.Name != "noname" {
		t.Fatalf("fallback name = %+v %v", got, err)
	}
	if _, err := registry.GetRepo(ctx, "badjson"); err == nil {
		t.Fatal("malformed repo should fail")
	}
	repos, err := registry.ListRepos(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 2 {
		t.Fatalf("repos = %#v", repos)
	}
	if _, err := New(errListStore{Store: memorystore.New(), err: os.ErrNotExist}).ListRepos(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := New(errListStore{Store: memorystore.New(), err: errors.New("boom")}).ListRepos(ctx); err == nil {
		t.Fatal("list repos error should propagate")
	}

	// Existing repo state is preserved on update.
	repo.CreatedAt = time.Time{}
	repo.LastSyncCommit = ""
	repo.AssemblySubdir = ""
	if err := registry.PutRepo(ctx, repo); err != nil {
		t.Fatal(err)
	}
	updated, _ := registry.GetRepo(ctx, "strata")
	if !updated.CreatedAt.Equal(loaded.CreatedAt) {
		t.Fatalf("created at not preserved: %v vs %v", updated.CreatedAt, loaded.CreatedAt)
	}
	if err := registry.DeleteRepo(ctx, "strata"); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.GetRepo(ctx, "strata"); err == nil {
		t.Fatal("deleted repo should be gone")
	}
}

func TestFilterAndPaginatePushersTierA(t *testing.T) {
	now := time.Now().UTC()
	all := []Pusher{
		{Name: "a", Provider: "aws", Region: "eu", Account: "1", Cluster: "c1", Version: "v1", Status: "error", LastHeartbeat: now},
		{Name: "b", Labels: map[string]string{"kind": "gcp"}, Region: "us", Status: "healthy", LastHeartbeat: now},
		{Name: "c", Status: "degraded", LastHeartbeat: now},
		{Name: "d", Status: "warning", LastHeartbeat: now},
		{Name: "e", Status: "active", LastHeartbeat: now},
		{Name: "f", Status: "unhealthy", LastHeartbeat: now},
		{Name: "g", Status: "healthy", LastHeartbeat: now.Add(-2 * time.Hour), UpdatedAt: now.Add(-time.Hour)},
	}

	names := func(page PusherListPage) []string {
		out := make([]string, 0, len(page.Pushers))
		for _, p := range page.Pushers {
			out = append(out, p.Name)
		}
		return out
	}

	if page := FilterAndPaginatePushers(all, PusherListOptions{Provider: "gcp"}, now); len(page.Pushers) != 1 || page.Pushers[0].Name != "b" {
		t.Fatalf("provider filter = %v", names(page))
	}
	if page := FilterAndPaginatePushers(all, PusherListOptions{Region: "EU"}, now); len(page.Pushers) != 1 || page.Pushers[0].Name != "a" {
		t.Fatalf("region filter = %v", names(page))
	}
	if page := FilterAndPaginatePushers(all, PusherListOptions{Account: "1", Cluster: "c1", Version: "v1"}, now); len(page.Pushers) != 1 {
		t.Fatalf("account filter = %v", names(page))
	}
	if page := FilterAndPaginatePushers(all, PusherListOptions{Status: "error"}, now); len(page.Pushers) != 1 {
		t.Fatalf("status filter = %v", names(page))
	}
	if page := FilterAndPaginatePushers(all, PusherListOptions{Status: "outlier"}, now); len(page.Pushers) != 6 {
		t.Fatalf("outlier filter = %v", names(page))
	}
	if page := FilterAndPaginatePushers(all, PusherListOptions{Query: "US"}, now); len(page.Pushers) != 1 {
		t.Fatalf("query filter = %v", names(page))
	}
	if page := FilterAndPaginatePushers(all, PusherListOptions{UpdatedSince: now.Add(-30 * time.Minute)}, now); containsName(page.Pushers, "g") {
		t.Fatalf("updated since filter = %v", names(page))
	}
	ordered := FilterAndPaginatePushers(all, PusherListOptions{OutliersFirst: true}, now)
	if got := names(ordered); strings.Join(got, ",") != "a,f,c,d,g,b,e" {
		t.Fatalf("outlier order = %v", got)
	}
	page := FilterAndPaginatePushers(all, PusherListOptions{Limit: 2}, now)
	if !page.HasMore || page.NextCursor != "2" || page.Total != 7 || page.Matched != 7 {
		t.Fatalf("page = %+v", page)
	}
	page = FilterAndPaginatePushers(all, PusherListOptions{Cursor: "2", Limit: 2}, now)
	if len(page.Pushers) != 2 || page.Pushers[0].Name != "c" {
		t.Fatalf("cursor page = %v", names(page))
	}
	page = FilterAndPaginatePushers(all, PusherListOptions{Cursor: "bogus", Limit: 1}, now)
	if len(page.Pushers) != 1 || page.Pushers[0].Name != "a" {
		t.Fatalf("invalid cursor = %v", names(page))
	}
	page = FilterAndPaginatePushers(all, PusherListOptions{Cursor: "-1", Limit: 1}, now)
	if len(page.Pushers) != 1 || page.Pushers[0].Name != "a" {
		t.Fatalf("negative cursor = %v", names(page))
	}
	page = FilterAndPaginatePushers(all, PusherListOptions{Cursor: "99"}, now)
	if len(page.Pushers) != 0 || page.HasMore || page.NextCursor != "" {
		t.Fatalf("past-end page = %+v", page)
	}
	page = FilterAndPaginatePushers(all, PusherListOptions{}, now)
	if len(page.Pushers) != 7 || page.HasMore {
		t.Fatalf("unlimited page = %+v", page)
	}
}

func containsName(pushers []Pusher, name string) bool {
	for _, p := range pushers {
		if p.Name == name {
			return true
		}
	}
	return false
}

func TestFleetSummaryBranchesTierA(t *testing.T) {
	now := time.Now().UTC()
	pushers := []Pusher{
		{Name: "healthy", Status: "healthy", LastHeartbeat: now, Region: "eu", Version: "v1"},
		{Name: "empty", LastHeartbeat: now},
		{Name: "stale", Status: "healthy", LastHeartbeat: now.Add(-2 * staleHeartbeatWindow)},
		{Name: "degraded", Status: "degraded"},
		{Name: "warning", Status: "warning"},
		{Name: "offline", Status: "offline"},
		{Name: "labelled", Labels: map[string]string{"kind": "gcp"}, Region: "us", Account: "1"},
	}
	summary := ComputePusherFleetSummary(pushers, now)
	if summary.Total != 7 || summary.StaleHeartbeats != 1 {
		t.Fatalf("summary = %+v", summary)
	}
	if summary.ByStatus["stale"] != 1 || summary.ByProvider["unknown"] != 6 || summary.ByProvider["gcp"] != 1 {
		t.Fatalf("summary = %+v", summary)
	}
	if summary.Degraded != 3 || summary.Offline != 1 {
		t.Fatalf("summary = %+v", summary)
	}
	if summary.ByVersion["v1"] != 1 || summary.ByAccount["1"] != 1 || summary.ByRegion["us"] != 1 {
		t.Fatalf("summary = %+v", summary)
	}
}

func TestStartMetricsTierA(t *testing.T) {
	StartMetrics(context.Background(), nil)

	store := memorystore.New()
	putRawPusher(t, store, "aws-1", Pusher{Name: "aws-1", ObservedAPIURL: "http://x", Provider: "aws", LastHeartbeat: time.Now().UTC()})
	putRawPusher(t, store, "local-1", Pusher{Name: "local-1", ObservedAPIURL: "http://x"})
	ctx, cancel := context.WithCancel(context.Background())
	StartMetrics(ctx, store)
	cancel()

	// An erroring store must not panic in the refresh loop.
	failing := errListStore{Store: memorystore.New(), err: errors.New("boom")}
	ctx, cancel = context.WithCancel(context.Background())
	StartMetrics(ctx, failing)
	cancel()
}

func TestEnsureWatchingTierA(t *testing.T) {
	ctx := context.Background()
	store := memorystore.New()
	registry := New(store)
	if _, err := registry.ListPushers(ctx); err != nil {
		t.Fatal(err)
	}
	idx := getPusherIndex(store)
	if idx == nil {
		t.Fatal("memory store should be indexable")
	}

	// Writes through the underlying store must be projected by the watch,
	// not only by an explicit PutPusher.
	payload, _ := json.Marshal(Pusher{Name: "watched", ObservedAPIURL: "http://x"})
	if _, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{Writes: []guardianapi.PathWrite{{
		LogicalPath: paths.PusherRecord("watched"), Content: payload,
	}}}); err != nil {
		t.Fatal(err)
	}
	if !waitFor(t, func() bool {
		_, ok := idx.get("watched")
		return ok
	}) {
		t.Fatal("watch did not add the pusher")
	}
	if _, err := store.DeletePaths(ctx, guardianapi.DeleteBatch{Deletes: []guardianapi.PathDelete{{
		LogicalPath: paths.PusherRecord("watched"),
	}}}); err != nil {
		t.Fatal(err)
	}
	if !waitFor(t, func() bool {
		_, ok := idx.get("watched")
		return !ok
	}) {
		t.Fatal("watch did not remove the pusher")
	}
}

func waitFor(t *testing.T, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return cond()
}
