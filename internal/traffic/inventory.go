package traffic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"

	intentdomain "github.com/radryc/guardian/internal/domain/intent"
	statedomain "github.com/radryc/guardian/internal/domain/state"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/pkg/guardianapi"
	"gopkg.in/yaml.v3"
)

// List reads every partition (or the requested subset) and returns the merged
// load-balancer inventory. Per-partition read errors are reported in
// Inventory.Errors instead of failing the whole view.
func List(ctx context.Context, store guardianapi.ReadStore, opts Options) (Inventory, error) {
	inv := Inventory{GeneratedAt: opts.now(), Records: []Record{}}
	if store == nil {
		return inv, errors.New("traffic: a store is required")
	}

	partitions, err := listPartitions(ctx, store)
	if err != nil {
		return inv, err
	}

	pusherProviders := loadPusherProviders(ctx, store)
	requested := stringSet(opts.Partitions)
	records := make([]Record, 0, len(partitions))
	for _, partition := range partitions {
		if len(requested) > 0 && !requested[partition] {
			continue
		}
		if opts.Allow != nil && !opts.Allow(partition) {
			continue
		}
		partitionRecords, errs := readPartition(ctx, store, partition, pusherProviders)
		inv.Errors = append(inv.Errors, errs...)
		records = append(records, partitionRecords...)
	}

	if opts.Edge != nil && acceptsProvider(opts.Providers, ProviderLBEdge) && acceptsSource(opts.Sources, SourceRegistry) {
		edgeRecords, warnings, edgeErr := fetchEdgeRecords(ctx, *opts.Edge)
		inv.Errors = append(inv.Errors, warnings...)
		if edgeErr != nil {
			inv.Errors = append(inv.Errors, edgeErr.Error())
		} else {
			records = append(records, edgeRecords...)
		}
	}

	records = dedupeRecords(records)
	enrichAWSRecords(records, loadAWSLoadBalancers(ctx, store))
	filtered := make([]Record, 0, len(records))
	for _, record := range records {
		if matches(record, opts) {
			filtered = append(filtered, record)
		}
	}
	sortRecords(filtered)
	inv.Records = filtered
	inv.Sources = CountSources(filtered)
	return inv, nil
}

func listPartitions(ctx context.Context, store guardianapi.ReadStore) ([]string, error) {
	entries, err := store.ListDir(ctx, paths.PartitionsRoot())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("list partitions: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir {
			continue
		}
		if _, err := store.Stat(ctx, paths.PartitionConfig(entry.Name)); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("stat partition %s: %w", entry.Name, err)
		}
		names = append(names, entry.Name)
	}
	sort.Strings(names)
	return names, nil
}

func readPartition(ctx context.Context, store guardianapi.ReadStore, partition string, pusherProviders map[string]string) ([]Record, []string) {
	intents, err := loadIntents(ctx, store, partition)
	if err != nil {
		return nil, []string{fmt.Sprintf("partition %s: %v", partition, err)}
	}
	records := make([]Record, 0, len(intents))
	var errs []string
	for _, intent := range intents {
		state, err := loadIntentState(ctx, store, partition, intent.Metadata.Name)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fmt.Sprintf("partition %s intent %s: %v", partition, intent.Metadata.Name, err))
		}
		provider := providerForIntent(intent, pusherProviders)
		records = append(records, managedRecords(partition, intent, state, provider)...)
		records = append(records, observedRecords(partition, intent, state, provider)...)
	}
	return records, errs
}

func loadIntents(ctx context.Context, store guardianapi.ReadStore, partition string) ([]*intentdomain.Intent, error) {
	dir := paths.PartitionIntentsDir(partition)
	entries, err := store.ListDir(ctx, dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}

	type loadedIntent struct {
		path   string
		intent *intentdomain.Intent
	}
	byName := make(map[string]loadedIntent, len(entries))
	for _, entry := range entries {
		if entry.IsDir || !isIntentFileName(entry.Name) {
			continue
		}
		logicalPath := paths.PartitionPath(partition, "intents/"+entry.Name)
		content, err := store.ReadFile(ctx, logicalPath)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", logicalPath, err)
		}
		var intent intentdomain.Intent
		if err := yaml.Unmarshal(content, &intent); err != nil {
			return nil, fmt.Errorf("decode %s: %w", logicalPath, err)
		}
		name := strings.TrimSpace(intent.Metadata.Name)
		if name == "" {
			return nil, fmt.Errorf("intent manifest %s is missing metadata.name", logicalPath)
		}
		current := loadedIntent{path: logicalPath, intent: &intent}
		existing, ok := byName[name]
		if !ok {
			byName[name] = current
			continue
		}
		// Prefer .yaml over .yml, matching the UI loader.
		if strings.HasSuffix(logicalPath, ".yaml") && !strings.HasSuffix(existing.path, ".yaml") {
			byName[name] = current
		}
	}

	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]*intentdomain.Intent, 0, len(names))
	for _, name := range names {
		out = append(out, byName[name].intent)
	}
	return out, nil
}

func loadIntentState(ctx context.Context, store guardianapi.ReadStore, partition, intent string) (*statedomain.IntentState, error) {
	logicalPath := paths.IntentState(partition, intent)
	content, err := store.ReadFile(ctx, logicalPath)
	if err != nil {
		return nil, err
	}
	var state statedomain.IntentState
	if err := json.Unmarshal(content, &state); err != nil {
		return nil, fmt.Errorf("decode %s: %w", logicalPath, err)
	}
	return &state, nil
}

func loadPusherProviders(ctx context.Context, store guardianapi.ReadStore) map[string]string {
	out := map[string]string{}
	entries, err := store.ListDir(ctx, paths.PushersRoot())
	if err != nil {
		return out
	}
	for _, entry := range entries {
		if entry.IsDir || !strings.HasSuffix(entry.Name, ".json") {
			continue
		}
		name := strings.TrimSuffix(entry.Name, ".json")
		content, err := store.ReadFile(ctx, paths.PusherRecord(name))
		if err != nil {
			continue
		}
		var record struct {
			Provider string `json:"provider"`
		}
		if err := json.Unmarshal(content, &record); err == nil {
			if provider := strings.TrimSpace(record.Provider); provider != "" {
				out[name] = provider
			}
		}
	}
	return out
}

func dedupeRecords(records []Record) []Record {
	index := make(map[string]int, len(records))
	out := make([]Record, 0, len(records))
	for _, record := range records {
		key := dedupeKey(record)
		position, ok := index[key]
		if !ok {
			index[key] = len(out)
			out = append(out, record)
			continue
		}
		kept := &out[position]
		if sourceRank(record.Source) > sourceRank(kept.Source) {
			fillMissing(&record, *kept)
			*kept = record
			continue
		}
		fillMissing(kept, record)
	}
	return out
}

func dedupeKey(record Record) string {
	if identity := strings.TrimSpace(record.Identity); identity != "" {
		return string(record.Provider) + "|" + identity
	}
	return strings.Join([]string{
		string(record.Provider), record.Scope, record.Location, record.Name,
	}, "|")
}

func sourceRank(source Source) int {
	switch source {
	case SourceManaged:
		return 3
	case SourceObserved:
		return 2
	default:
		return 1
	}
}

func fillMissing(dst *Record, src Record) {
	if dst.Endpoint == "" {
		dst.Endpoint = src.Endpoint
	}
	if dst.Detail == "" {
		dst.Detail = src.Detail
	}
	if len(dst.Listeners) == 0 {
		dst.Listeners = src.Listeners
	}
	if len(dst.Backends) == 0 {
		dst.Backends = src.Backends
	}
	if dst.UpdatedAt == nil {
		dst.UpdatedAt = src.UpdatedAt
	}
	if dst.Status == "" {
		dst.Status = src.Status
	}
	if len(src.Links) > 0 {
		if dst.Links == nil {
			dst.Links = make(map[string]string, len(src.Links))
		}
		for key, value := range src.Links {
			if _, ok := dst.Links[key]; !ok {
				dst.Links[key] = value
			}
		}
	}
}

func matches(record Record, opts Options) bool {
	if len(opts.Providers) > 0 && !containsProvider(opts.Providers, record.Provider) {
		return false
	}
	if len(opts.Sources) > 0 && !containsSource(opts.Sources, record.Source) {
		return false
	}
	if len(opts.Partitions) > 0 && !containsString(opts.Partitions, record.Partition) {
		return false
	}
	query := strings.ToLower(strings.TrimSpace(opts.Query))
	if query == "" {
		return true
	}
	haystack := strings.ToLower(strings.Join([]string{
		record.Name, string(record.Provider), record.Scope, record.Location,
		record.Endpoint, record.Partition, record.Intent, record.Asset,
	}, " "))
	return strings.Contains(haystack, query)
}

func sortRecords(records []Record) {
	sort.Slice(records, func(i, j int) bool {
		left, right := records[i], records[j]
		if left.Provider != right.Provider {
			return left.Provider < right.Provider
		}
		if left.Scope != right.Scope {
			return left.Scope < right.Scope
		}
		if left.Location != right.Location {
			return left.Location < right.Location
		}
		if left.Name != right.Name {
			return left.Name < right.Name
		}
		return left.ID < right.ID
	})
}

func recordID(record Record) string {
	parts := []string{string(record.Provider)}
	if record.Scope != "" {
		parts = append(parts, record.Scope)
	}
	if record.Location != "" {
		parts = append(parts, record.Location)
	}
	parts = append(parts, firstNonEmpty(record.Identity, record.Name))
	return strings.Join(parts, "/")
}

func guardianLinks(partition string) map[string]string {
	if strings.TrimSpace(partition) == "" {
		return nil
	}
	return map[string]string{
		"guardian": "/?partition=" + url.QueryEscape(partition),
	}
}

func isIntentFileName(name string) bool {
	return strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")
}

func lastSegment(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	parts := strings.Split(value, "/")
	return parts[len(parts)-1]
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func stringSet(values []string) map[string]bool {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]bool, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			out[value] = true
		}
	}
	return out
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func containsProvider(values []Provider, want Provider) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func containsSource(values []Source, want Source) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func acceptsProvider(values []Provider, want Provider) bool {
	return len(values) == 0 || containsProvider(values, want)
}

func acceptsSource(values []Source, want Source) bool {
	return len(values) == 0 || containsSource(values, want)
}
