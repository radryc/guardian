package monofs

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/radryc/guardian/pkg/guardianapi"
)

type MonoFSClient interface {
	UpsertPaths(ctx context.Context, token string, writes []guardianapi.PathWrite, mutationCtx guardianapi.MutationContext) (guardianapi.BatchRevision, error)
	DeletePaths(ctx context.Context, token string, deletes []guardianapi.PathDelete, mutationCtx guardianapi.MutationContext) (guardianapi.BatchRevision, error)
	ListVersions(ctx context.Context, token string, logicalPath string) ([]guardianapi.FileVersion, error)
	GetVersion(ctx context.Context, token string, logicalPath, versionID string) (guardianapi.VersionedFile, error)
	ReadFile(ctx context.Context, mountPath string) ([]byte, error)
	ListDir(ctx context.Context, mountPath string) ([]guardianapi.DirEntry, error)
}

type versionedMonoFSClient interface {
	ReadPathVersioned(ctx context.Context, token, logicalPath string) ([]byte, guardianapi.FileVersion, bool, error)
}

type pagedMonoFSClient interface {
	ListDirPage(ctx context.Context, mountPath string, opts guardianapi.DirListOptions) (guardianapi.DirListPage, error)
}

type statMonoFSClient interface {
	StatAttr(ctx context.Context, mountPath string) (int64, time.Time, error)
	LatestVersion(ctx context.Context, token, logicalPath string) (guardianapi.FileVersion, bool, error)
}

type watcherClient interface {
	Watch(ctx context.Context, prefixes []string) (<-chan guardianapi.ChangeEvent, error)
}

type repoRevisionClient interface {
	RepoCommit(ctx context.Context, displayPath string) (string, error)
}

type Adapter struct {
	client MonoFSClient
	token  string
}

func New(client MonoFSClient, token string) *Adapter {
	return &Adapter{client: client, token: token}
}

// ReadFileVersioned returns a consistent content+version pair. It uses the
// router's ReadGuardianPath RPC when available and falls back to the legacy
// two-call path for older routers/fakes.
func (a *Adapter) ReadFileVersioned(ctx context.Context, logicalPath string) ([]byte, guardianapi.FileVersion, bool, error) {
	if client, ok := a.client.(versionedMonoFSClient); ok {
		return client.ReadPathVersioned(ctx, a.token, logicalPath)
	}
	versions, err := a.client.ListVersions(ctx, a.token, logicalPath)
	if err != nil {
		return nil, guardianapi.FileVersion{}, false, err
	}
	if len(versions) == 0 || versions[0].Tombstone {
		return nil, guardianapi.FileVersion{}, false, nil
	}
	version := versions[0]
	mapped, err := mapLogicalToPhysicalChecked(logicalPath)
	if err != nil {
		return nil, guardianapi.FileVersion{}, false, err
	}
	content, err := a.client.ReadFile(ctx, mapped)
	if err != nil {
		return nil, guardianapi.FileVersion{}, false, err
	}
	return content, version, true, nil
}

func (a *Adapter) ReadFile(ctx context.Context, logicalPath string) ([]byte, error) {
	// Guardian-managed paths have an authoritative version record. Read them
	// through the router's consistent path (content+version) instead of a raw
	// node read: a node can briefly answer NotFound while a just-committed
	// write is still being applied, and the router serves the committed bytes
	// (including its recent-content cache) for that version.
	if isGuardianManagedPath(logicalPath) {
		if client, ok := a.client.(versionedMonoFSClient); ok {
			content, _, found, err := client.ReadPathVersioned(ctx, a.token, logicalPath)
			if err != nil {
				return nil, err
			}
			if !found {
				return nil, os.ErrNotExist
			}
			return content, nil
		}
	}
	mapped, err := mapLogicalToPhysicalChecked(logicalPath)
	if err != nil {
		return nil, err
	}
	return a.client.ReadFile(ctx, mapped)
}

// isGuardianManagedPath reports whether the logical path lives in a namespace
// backed by Guardian version records. Repo display paths (/.repos/...) are
// plain MonoFS content and keep using the raw read.
func isGuardianManagedPath(logicalPath string) bool {
	for _, prefix := range []string{
		"/partitions", "/.queues", "/.archive", "/.scans", "/.runs", "/.runbooks",
		"/.supplychain", "/.registry", "/.access", "/.templates",
	} {
		if logicalPath == prefix || strings.HasPrefix(logicalPath, prefix+"/") {
			return true
		}
	}
	return false
}

func (a *Adapter) ListDir(ctx context.Context, logicalDir string) ([]guardianapi.DirEntry, error) {
	mapped, err := mapLogicalToPhysicalChecked(logicalDir)
	if err != nil {
		return nil, err
	}
	return a.client.ListDir(ctx, mapped)
}

// RepoCommit returns the commit currently projected for a repository display
// path. It is used by the image build driver to tag builds from MonoFS sources.
func (a *Adapter) RepoCommit(ctx context.Context, displayPath string) (string, error) {
	client, ok := a.client.(repoRevisionClient)
	if !ok {
		return "", fmt.Errorf("monofs adapter does not expose repository revisions")
	}
	return client.RepoCommit(ctx, displayPath)
}

func (a *Adapter) ListDirPage(ctx context.Context, logicalDir string, opts guardianapi.DirListOptions) (guardianapi.DirListPage, error) {
	mapped, err := mapLogicalToPhysicalChecked(logicalDir)
	if err != nil {
		return guardianapi.DirListPage{}, err
	}
	if client, ok := a.client.(pagedMonoFSClient); ok {
		return client.ListDirPage(ctx, mapped, opts)
	}
	entries, err := a.client.ListDir(ctx, mapped)
	if err != nil {
		return guardianapi.DirListPage{}, err
	}
	return paginateEntries(entries, opts)
}

func (a *Adapter) Stat(ctx context.Context, logicalPath string) (guardianapi.FileInfo, error) {
	if sc, ok := a.client.(statMonoFSClient); ok {
		mapped, err := mapLogicalToPhysicalChecked(logicalPath)
		if err != nil {
			return guardianapi.FileInfo{}, err
		}
		size, attrModTime, err := sc.StatAttr(ctx, mapped)
		if err != nil {
			return guardianapi.FileInfo{}, err
		}
		ver, found, err := sc.LatestVersion(ctx, a.token, logicalPath)
		if err != nil {
			return guardianapi.FileInfo{}, err
		}
		info := guardianapi.FileInfo{Path: logicalPath, Size: size}
		if found {
			info.VersionID = ver.VersionID
			info.ModTime = ver.CommittedAt
		} else if !attrModTime.IsZero() {
			info.ModTime = attrModTime
		} else {
			info.ModTime = time.Now().UTC()
		}
		return info, nil
	}

	content, err := a.ReadFile(ctx, logicalPath)
	if err != nil {
		return guardianapi.FileInfo{}, err
	}
	versions, err := a.ListVersions(ctx, logicalPath)
	if err != nil {
		return guardianapi.FileInfo{}, err
	}
	info := guardianapi.FileInfo{Path: logicalPath, Size: int64(len(content))}
	if len(versions) > 0 {
		info.VersionID = versions[0].VersionID
		info.ModTime = versions[0].CommittedAt
	} else {
		info.ModTime = time.Now().UTC()
	}
	return info, nil
}

func (a *Adapter) Watch(ctx context.Context, prefixes []string) (<-chan guardianapi.ChangeEvent, error) {
	wc, ok := a.client.(watcherClient)
	if !ok {
		return nil, fmt.Errorf("monofs watch not supported by client")
	}
	ch, err := wc.Watch(ctx, prefixes)
	if err != nil {
		return nil, err
	}
	out := make(chan guardianapi.ChangeEvent)
	go func() {
		defer close(out)
		for {
			select {
			case <-ctx.Done():
				return
			case event, ok := <-ch:
				if !ok {
					return
				}
				if logical, err := mapPhysicalToLogicalChecked(event.LogicalPath); err == nil {
					event.LogicalPath = logical
				}
				out <- event
			}
		}
	}()
	return out, nil
}

func (a *Adapter) UpsertFiles(ctx context.Context, batch guardianapi.MutationBatch) (guardianapi.BatchRevision, error) {
	result, err := a.client.UpsertPaths(ctx, a.token, batch.Writes, batch.Context)
	if err != nil {
		return guardianapi.BatchRevision{}, err
	}
	remapBatchRevision(&result)
	return result, nil
}

func (a *Adapter) DeletePaths(ctx context.Context, batch guardianapi.DeleteBatch) (guardianapi.BatchRevision, error) {
	result, err := a.client.DeletePaths(ctx, a.token, batch.Deletes, batch.Context)
	if err != nil {
		return guardianapi.BatchRevision{}, err
	}
	remapBatchRevision(&result)
	return result, nil
}

func (a *Adapter) ListVersions(ctx context.Context, logicalPath string) ([]guardianapi.FileVersion, error) {
	versions, err := a.client.ListVersions(ctx, a.token, logicalPath)
	if err != nil {
		return nil, err
	}
	for i := range versions {
		if mapped, err := mapPhysicalToLogicalChecked(versions[i].LogicalPath); err == nil {
			versions[i].LogicalPath = mapped
		}
	}
	return versions, nil
}

func paginateEntries(entries []guardianapi.DirEntry, opts guardianapi.DirListOptions) (guardianapi.DirListPage, error) {
	if opts.Offset < 0 {
		return guardianapi.DirListPage{}, fmt.Errorf("offset must be zero or greater")
	}
	if opts.Limit < 0 {
		return guardianapi.DirListPage{}, fmt.Errorf("limit must be zero or greater")
	}
	if opts.Offset >= len(entries) {
		return guardianapi.DirListPage{Entries: nil, NextOffset: opts.Offset, HasMore: false}, nil
	}
	end := len(entries)
	if opts.Limit > 0 && opts.Offset+opts.Limit < end {
		end = opts.Offset + opts.Limit
	}
	page := guardianapi.DirListPage{
		Entries: append([]guardianapi.DirEntry(nil), entries[opts.Offset:end]...),
	}
	if end < len(entries) {
		page.HasMore = true
		page.NextOffset = end
	} else {
		page.NextOffset = end
	}
	return page, nil
}

func (a *Adapter) GetVersion(ctx context.Context, logicalPath, versionID string) (guardianapi.VersionedFile, error) {
	file, err := a.client.GetVersion(ctx, a.token, logicalPath, versionID)
	if err != nil {
		return guardianapi.VersionedFile{}, err
	}
	if mapped, err := mapPhysicalToLogicalChecked(file.Version.LogicalPath); err == nil {
		file.Version.LogicalPath = mapped
	}
	return file, nil
}

func remapBatchRevision(result *guardianapi.BatchRevision) {
	for i := range result.Files {
		logical, err := mapPhysicalToLogicalChecked(result.Files[i].LogicalPath)
		if err == nil {
			result.Files[i].LogicalPath = logical
		}
	}
}

func mapLogicalToPhysicalChecked(logicalPath string) (string, error) {
	if logicalPath == "/partitions" {
		return "guardian", nil
	}
	if strings.HasPrefix(logicalPath, "/partitions/") {
		return "guardian/" + strings.TrimPrefix(logicalPath, "/partitions/"), nil
	}
	if logicalPath == "/.queues" {
		return "guardian-system/.queues", nil
	}
	if strings.HasPrefix(logicalPath, "/.queues/") {
		return "guardian-system/.queues/" + strings.TrimPrefix(logicalPath, "/.queues/"), nil
	}
	if logicalPath == "/.archive" {
		return "guardian-system/.archive", nil
	}
	if strings.HasPrefix(logicalPath, "/.archive/") {
		return "guardian-system/.archive/" + strings.TrimPrefix(logicalPath, "/.archive/"), nil
	}
	if logicalPath == "/.scans" {
		return "guardian-system/.scans", nil
	}
	if strings.HasPrefix(logicalPath, "/.scans/") {
		return "guardian-system/.scans/" + strings.TrimPrefix(logicalPath, "/.scans/"), nil
	}
	if logicalPath == "/.runbooks" {
		return "guardian-system/.runbooks", nil
	}
	if strings.HasPrefix(logicalPath, "/.runbooks/") {
		return "guardian-system/.runbooks/" + strings.TrimPrefix(logicalPath, "/.runbooks/"), nil
	}
	if logicalPath == "/.runs" {
		return "guardian-system/.runs", nil
	}
	if strings.HasPrefix(logicalPath, "/.runs/") {
		return "guardian-system/.runs/" + strings.TrimPrefix(logicalPath, "/.runs/"), nil
	}
	if logicalPath == "/.supplychain" {
		return "guardian-system/.supplychain", nil
	}
	if strings.HasPrefix(logicalPath, "/.supplychain/") {
		return "guardian-system/.supplychain/" + strings.TrimPrefix(logicalPath, "/.supplychain/"), nil
	}
	if logicalPath == "/.registry" {
		return "guardian-system/.registry", nil
	}
	if strings.HasPrefix(logicalPath, "/.registry/") {
		return "guardian-system/.registry/" + strings.TrimPrefix(logicalPath, "/.registry/"), nil
	}
	if logicalPath == "/.access" {
		return "guardian-system/.access", nil
	}
	if strings.HasPrefix(logicalPath, "/.access/") {
		return "guardian-system/.access/" + strings.TrimPrefix(logicalPath, "/.access/"), nil
	}
	// Global template overlays (/.templates/aws/**) let operators extend or
	// override the embedded CDK template catalog from MonoFS.
	if logicalPath == "/.display" {
		return "guardian-system/.display", nil
	}
	if strings.HasPrefix(logicalPath, "/.display/") {
		return "guardian-system/.display/" + strings.TrimPrefix(logicalPath, "/.display/"), nil
	}
	if logicalPath == "/.templates" {
		return "guardian-system/.templates", nil
	}
	if strings.HasPrefix(logicalPath, "/.templates/") {
		return "guardian-system/.templates/" + strings.TrimPrefix(logicalPath, "/.templates/"), nil
	}
	// Repo display paths (ingested repositories) are reachable read-only under
	// /.repos/<display-path>/... so the repo importer can read
	// guardian/partitions/** straight from MonoFS.
	if logicalPath == "/.repos" {
		return "", nil
	}
	if strings.HasPrefix(logicalPath, "/.repos/") {
		trimmed := strings.TrimPrefix(logicalPath, "/.repos/")
		if trimmed == "" || strings.Contains(trimmed, "..") {
			return "", fmt.Errorf("unsupported guardian logical path: %s", logicalPath)
		}
		return trimmed, nil
	}
	return "", fmt.Errorf("unsupported guardian logical path: %s", logicalPath)
}

func mapPhysicalToLogicalChecked(physicalPath string) (string, error) {
	if physicalPath == "guardian" {
		return "/partitions", nil
	}
	if strings.HasPrefix(physicalPath, "guardian/") {
		return "/partitions/" + strings.TrimPrefix(physicalPath, "guardian/"), nil
	}
	if physicalPath == "guardian-system/.queues" {
		return "/.queues", nil
	}
	if strings.HasPrefix(physicalPath, "guardian-system/.queues/") {
		return "/.queues/" + strings.TrimPrefix(physicalPath, "guardian-system/.queues/"), nil
	}
	if physicalPath == "guardian-system/.archive" {
		return "/.archive", nil
	}
	if strings.HasPrefix(physicalPath, "guardian-system/.archive/") {
		return "/.archive/" + strings.TrimPrefix(physicalPath, "guardian-system/.archive/"), nil
	}
	if physicalPath == "guardian-system/.scans" {
		return "/.scans", nil
	}
	if strings.HasPrefix(physicalPath, "guardian-system/.scans/") {
		return "/.scans/" + strings.TrimPrefix(physicalPath, "guardian-system/.scans/"), nil
	}
	if physicalPath == "guardian-system/.runbooks" {
		return "/.runbooks", nil
	}
	if strings.HasPrefix(physicalPath, "guardian-system/.runbooks/") {
		return "/.runbooks/" + strings.TrimPrefix(physicalPath, "guardian-system/.runbooks/"), nil
	}
	if physicalPath == "guardian-system/.runs" {
		return "/.runs", nil
	}
	if strings.HasPrefix(physicalPath, "guardian-system/.runs/") {
		return "/.runs/" + strings.TrimPrefix(physicalPath, "guardian-system/.runs/"), nil
	}
	if physicalPath == "guardian-system/.supplychain" {
		return "/.supplychain", nil
	}
	if strings.HasPrefix(physicalPath, "guardian-system/.supplychain/") {
		return "/.supplychain/" + strings.TrimPrefix(physicalPath, "guardian-system/.supplychain/"), nil
	}
	if physicalPath == "guardian-system/.registry" {
		return "/.registry", nil
	}
	if strings.HasPrefix(physicalPath, "guardian-system/.registry/") {
		return "/.registry/" + strings.TrimPrefix(physicalPath, "guardian-system/.registry/"), nil
	}
	if physicalPath == "guardian-system/.access" {
		return "/.access", nil
	}
	if strings.HasPrefix(physicalPath, "guardian-system/.access/") {
		return "/.access/" + strings.TrimPrefix(physicalPath, "guardian-system/.access/"), nil
	}
	if physicalPath == "guardian-system/.display" {
		return "/.display", nil
	}
	if strings.HasPrefix(physicalPath, "guardian-system/.display/") {
		return "/.display/" + strings.TrimPrefix(physicalPath, "guardian-system/.display/"), nil
	}
	if physicalPath == "guardian-system/.templates" {
		return "/.templates", nil
	}
	if strings.HasPrefix(physicalPath, "guardian-system/.templates/") {
		return "/.templates/" + strings.TrimPrefix(physicalPath, "guardian-system/.templates/"), nil
	}
	return "", fmt.Errorf("unsupported monofs physical path: %s", physicalPath)
}

var _ guardianapi.Store = (*Adapter)(nil)

var _ guardianapi.Store = (*Adapter)(nil)
