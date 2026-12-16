package paths

import (
	"errors"
	"fmt"
	"path"
	"strings"
)

// ErrPathEscapesRoot is returned by NormalizeChecked when a component would
// resolve above the logical root it was joined to.
var ErrPathEscapesRoot = errors.New("logical path escapes its root")

// normalize joins parts into a cleaned absolute logical path. The first part is
// treated as the root: any ".." component that would resolve above that root is
// rejected and clamped instead of silently collapsing to a sibling/parent (for
// example normalize("/partitions/demo", "../other") yields
// "/partitions/demo/other", never "/partitions/other"). Callers that must
// surface the rejection should use NormalizeChecked.
func normalize(parts ...string) string {
	cleaned, err := normalizeChecked(parts...)
	if err != nil {
		// Defense in depth: never return a path outside the requested root.
		root := logicalRoot(parts)
		return cleanWithinRoot(root, parts[1:])
	}
	return cleaned
}

// NormalizeChecked is like normalize but returns ErrPathEscapesRoot when a
// component attempts to traverse above the first (root) part.
func NormalizeChecked(parts ...string) (string, error) {
	return normalizeChecked(parts...)
}

func normalizeChecked(parts ...string) (string, error) {
	if len(parts) == 0 {
		return "/", nil
	}
	root := logicalRoot(parts)
	rel := parts[1:]

	// Reject obvious traversal before path.Join silently collapses it. An
	// absolute-looking relative component is still joined below the root, so it
	// only becomes an escape when ".." pops above the root depth.
	depth := 0
	for _, part := range rel {
		for _, segment := range strings.Split(part, "/") {
			switch segment {
			case "", ".":
				continue
			case "..":
				depth--
			default:
				depth++
			}
			if depth < 0 {
				return "", fmt.Errorf("%w: %q", ErrPathEscapesRoot, path.Join(parts...))
			}
		}
	}

	joined := path.Join(append([]string{root}, rel...)...)
	cleaned := path.Clean(joined)
	if cleaned != root && !strings.HasPrefix(cleaned, root+"/") {
		return "", fmt.Errorf("%w: %q", ErrPathEscapesRoot, cleaned)
	}
	return cleaned, nil
}

// logicalRoot returns the cleaned absolute root from the first component.
func logicalRoot(parts []string) string {
	root := "/"
	if len(parts) > 0 {
		root = strings.TrimSpace(parts[0])
		if root == "" {
			root = "/"
		}
		if !strings.HasPrefix(root, "/") {
			root = "/" + root
		}
		root = path.Clean(root)
	}
	return root
}

// cleanWithinRoot resolves parts below root, dropping any ".." that would
// ascend above it. It is the sanitized fallback used by normalize.
func cleanWithinRoot(root string, parts []string) string {
	root = logicalRoot([]string{root})
	stack := make([]string, 0, 8)
	if root != "/" {
		for _, segment := range strings.Split(strings.TrimPrefix(root, "/"), "/") {
			if segment != "" && segment != "." {
				stack = append(stack, segment)
			}
		}
	}
	rootDepth := len(stack)
	for _, part := range parts {
		for _, segment := range strings.Split(part, "/") {
			switch segment {
			case "", ".":
				continue
			case "..":
				if len(stack) > rootDepth {
					stack = stack[:len(stack)-1]
				}
			default:
				stack = append(stack, segment)
			}
		}
	}
	if len(stack) == 0 {
		return "/"
	}
	return "/" + strings.Join(stack, "/")
}

func PartitionsRoot() string { return "/partitions" }

func PartitionRoot(partition string) string { return normalize("/partitions", partition) }

// PartitionRootChecked rejects a partition name that would escape
// /partitions. Prefer this form when the partition name comes from an
// untrusted caller.
func PartitionRootChecked(partition string) (string, error) {
	return normalizeChecked("/partitions", partition)
}

// PartitionPath builds a logical path under a partition from a bundle-relative
// path such as "intents/app.yaml". Traversal above the partition root is
// clamped; use PartitionPathChecked when the relative path is untrusted.
func PartitionPath(partition, relative string) string {
	return normalize(PartitionRoot(partition), relative)
}

// PartitionPathChecked builds a partition path and rejects traversal above the
// partition root.
func PartitionPathChecked(partition, relative string) (string, error) {
	root, err := PartitionRootChecked(partition)
	if err != nil {
		return "", err
	}
	return normalizeChecked(root, relative)
}

func PartitionConfig(partition string) string {
	return normalize(PartitionRoot(partition), "config.yaml")
}

func PartitionIntentsDir(partition string) string {
	return normalize(PartitionRoot(partition), "intents")
}

func IntentManifest(partition, intent string) string {
	return normalize(PartitionIntentsDir(partition), intent+".yaml")
}

// GeneratedAWSPayloadDir holds the TypeScript CDK app that Guardian generates
// for an intent using spec.implementation=cdk. The AWS pusher stages this tree
// from the store and deploys it as one CloudFormation stack.
func GeneratedAWSPayloadDir(partition, intent string) string {
	return normalize(PartitionRoot(partition), "payloads", "aws-generated", intent)
}

func PartitionState(partition string) string {
	return normalize(PartitionRoot(partition), ".state", "partition.json")
}

// PartitionDeletion marks a partition for deferred deletion. While present,
// the reconciler destroys the partition's intents according to deletionPolicy
// and purges the subtree once teardown completes.
func PartitionDeletion(partition string) string {
	return normalize(PartitionRoot(partition), ".deletion.json")
}

// AtlasPoolSet and AtlasPool point at the Atlas MonoFS state mirrored into the
// Guardian store for CapacityPoolSet resolution.
func AtlasPoolSet(name string) string { return normalize("/atlas/v1/poolsets", name+".yaml") }
func AtlasPool(name string) string    { return normalize("/atlas/v1/pools", name+".yaml") }

func StateRoot(partition string) string { return normalize(PartitionRoot(partition), ".state") }

func StateIntentsDir(partition string) string { return normalize(StateRoot(partition), "intents") }

func IntentState(partition, intent string) string {
	return normalize(StateIntentsDir(partition), intent+".json")
}

// TaskSpecDir holds an immutable audit copy of every queued task. Queue files
// are deleted after processing; the audit copy is retained under .state.
func TaskSpecDir(partition string) string { return normalize(StateRoot(partition), "tasks") }

func TaskSpec(partition, taskID string) string {
	return normalize(TaskSpecDir(partition), taskID+".json")
}

// TaskArchiveChain is the hash chain for the task-spec archive. Each entry
// binds a task spec to its predecessor so deletion or tampering is detectable.
func TaskArchiveChain(partition string) string {
	return normalize(TaskSpecDir(partition), ".chain.json")
}

// RepoImportManifest records which files were written by the repo importer so
// a later import can prune removed intents/payloads without deleting files
// authored outside the repository.
func RepoImportManifest(partition string) string {
	return normalize(StateRoot(partition), "repo-import.json")
}

func StateAssetsDir(partition string) string { return normalize(StateRoot(partition), "assets") }

func AssetState(partition, intent, asset string) string {
	return normalize(StateAssetsDir(partition), intent+"--"+asset+".json")
}

func StateEventsDir(partition string) string { return normalize(StateRoot(partition), "events") }

func EventState(partition, eventID string) string {
	return normalize(StateEventsDir(partition), eventID+".json")
}

// PartitionReleaseLog is the per-partition authoritative pointer to the
// latest release of each intent. Kept under .state/ alongside runtime.json.
func PartitionReleaseLog(partition string) string {
	return normalize(StateRoot(partition), "releases.json")
}

// ObservedRoot holds Guardian-captured observed state for AWS observed
// intents. It lives beside .state but is written by the observed collector,
// not the orchestrator dispatcher.
func ObservedRoot(partition string) string {
	return normalize(PartitionRoot(partition), ".observed")
}

func ObservedIntentDir(partition, intent string) string {
	return normalize(ObservedRoot(partition), intent)
}

func ObservedSnapshot(partition, intent, asset string) string {
	return normalize(ObservedIntentDir(partition, intent), asset+".json")
}

func ObservedEventsDir(partition, intent string) string {
	return normalize(ObservedIntentDir(partition, intent), "events")
}

func ObservedEvent(partition, intent, eventID string) string {
	return normalize(ObservedEventsDir(partition, intent), eventID+".json")
}

// RegistryRoot holds Guardian platform registrations (AWS pushers and their
// source repositories). It is store-backed so the UI, CLI and guardiand all
// read the same records.
func RegistryRoot() string { return "/.registry" }

func PushersRoot() string { return normalize(RegistryRoot(), "pushers") }

func PusherRecord(name string) string { return normalize(PushersRoot(), name+".json") }

func ReposRoot() string { return normalize(RegistryRoot(), "repos") }

func RepoRecord(name string) string { return normalize(ReposRoot(), name+".json") }

// OnboardingRoot holds the last onboarding descriptor pulled from each pusher.
// It is an audit record; the SSM parameter remains the source of truth.
func OnboardingRoot() string { return normalize(RegistryRoot(), "onboarding") }

func OnboardingDir(pusher string) string { return normalize(OnboardingRoot(), pusher) }

func OnboardingRecord(pusher, stack string) string {
	return normalize(OnboardingDir(pusher), stack+".json")
}

// DashboardsRoot holds generated Grafana dashboard JSON per partition.
func DashboardsRoot() string { return normalize(RegistryRoot(), "dashboards") }

func DashboardRecord(partition string) string {
	return normalize(DashboardsRoot(), partition+".json")
}

// ProbesRoot holds the latest probe snapshots written by pushers. History
// lives in telemetry, not in MonoFS.
func ProbesRoot() string { return normalize(RegistryRoot(), "probes") }

func ProbesDir(pusher string) string { return normalize(ProbesRoot(), pusher) }

func ProbeSnapshot(pusher, partition string) string {
	return normalize(ProbesDir(pusher), partition+".json")
}

// SetsRoot holds the virtual navigation sets. Sets are metadata only; they do
// not affect partitions, deployments, or MonoFS paths.
func SetsRoot() string { return normalize(RegistryRoot(), "sets") }

func SetRecord(id string) string { return normalize(SetsRoot(), id+".json") }

// SetPrimaryRoot records the optional primary set for a partition.
func SetPrimaryRoot() string { return normalize(RegistryRoot(), "set-primary") }

func SetPrimaryRecord(partition string) string {
	return normalize(SetPrimaryRoot(), partition+".json")
}

func QueueRoot() string { return "/.queues" }

func QueueDir(pusher string) string { return normalize(QueueRoot(), pusher) }

func QueueTask(pusher, taskID string) string { return normalize(QueueDir(pusher), taskID+".json") }

func QueueClaimsDir(pusher string) string { return normalize(QueueDir(pusher), ".claims") }

func QueueClaim(pusher, taskID string) string {
	return normalize(QueueClaimsDir(pusher), taskID+".json")
}

func QueueResultsDir(pusher string) string { return normalize(QueueDir(pusher), ".results") }

func QueueResult(pusher, taskID string) string {
	return normalize(QueueResultsDir(pusher), taskID+".json")
}

func ScansRoot() string { return "/.scans" }

func ScanDir(pusher string) string { return normalize(ScansRoot(), pusher) }

func ScanRequestsDir(pusher string) string { return normalize(ScanDir(pusher), "requests") }

func ScanRequest(pusher, scanID string) string {
	return normalize(ScanRequestsDir(pusher), scanID+".json")
}

func ScanClaimsDir(pusher string) string { return normalize(ScanDir(pusher), ".claims") }

func ScanClaim(pusher, scanID string) string {
	return normalize(ScanClaimsDir(pusher), scanID+".json")
}

func ScanResultsDir(pusher string) string { return normalize(ScanDir(pusher), ".results") }

func ScanResult(pusher, scanID string) string {
	return normalize(ScanResultsDir(pusher), scanID+".json")
}

// AccessRoot holds the repo-managed access policy: the raw ACL published per
// environment plus the compiled bundle that MonoFS and Doctor consume.
func AccessRoot() string { return "/.access" }

// AccessPolicyPath is the raw ACL for one environment (access.yaml published
// by CI into the store).
func AccessPolicyPath(env string) string {
	return normalize(AccessRoot(), "envs", env+".yaml")
}

// AccessCompiledPath is the compiled policy bundle served by guardiand.
func AccessCompiledPath() string {
	return normalize(AccessRoot(), "compiled", "policy.json")
}

// AccessPartitionsDir holds repo-owned, partition-scoped ACLs imported from
// guardian/partitions/<partition>/access.yaml. The platform policy remains the
// authority for defaults and cross-partition grants.
func AccessPartitionsDir() string {
	return normalize(AccessRoot(), "partitions")
}

// AccessPartitionPolicy is the imported ACL for one partition.
func AccessPartitionPolicy(partition string) string {
	return normalize(AccessPartitionsDir(), partition+".yaml")
}

// AccessPartitionMeta records where an imported partition ACL came from so the
// compiler can scope monofs patterns to the owning repository.
func AccessPartitionMeta(partition string) string {
	return normalize(AccessPartitionsDir(), partition+".json")
}

func ArchiveRoot() string { return "/.archive" }

func ArchiveIntentRoot(partition, intent string) string {
	return normalize(ArchiveRoot(), partition, intent)
}

func ArchiveIndex(partition, intent string) string {
	return normalize(ArchiveIntentRoot(partition, intent), "index.json")
}

func ArchiveManifest(partition, intent, deployment string) string {
	return normalize(ArchiveIntentRoot(partition, intent), deployment, "manifest.yaml")
}

func ArchiveState(partition, intent, deployment string) string {
	return normalize(ArchiveIntentRoot(partition, intent), deployment, "state.json")
}

func ArchiveLogs(partition, intent, deployment string) string {
	return normalize(ArchiveIntentRoot(partition, intent), deployment, "logs.ndjson")
}

func PartitionFromLogicalPath(logicalPath string) (string, bool) {
	clean := path.Clean(logicalPath)
	if !strings.HasPrefix(clean, "/partitions/") {
		return "", false
	}
	rest := strings.TrimPrefix(clean, "/partitions/")
	if rest == "" {
		return "", false
	}
	segs := strings.Split(rest, "/")
	if len(segs) == 0 || segs[0] == "" {
		return "", false
	}
	return segs[0], true
}
