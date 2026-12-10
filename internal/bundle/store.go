package bundle

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	intentdomain "github.com/radryc/guardian/internal/domain/intent"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/pkg/guardianapi"
)

// LoadStore loads one partition bundle from a Guardian logical store. It is the
// store-backed counterpart of Load: it reads config and intent manifests only
// (the files a rollout controller needs) and applies partition/intent values
// the same way the on-disk loader does. Structural validation runs in the
// reconciler, not here.
func LoadStore(ctx context.Context, store guardianapi.ReadStore, partitionName string) (*Bundle, error) {
	if store == nil {
		return nil, fmt.Errorf("bundle: store is required")
	}
	partitionName = strings.TrimSpace(partitionName)
	if partitionName == "" {
		return nil, fmt.Errorf("bundle: partition name is required")
	}

	configPath := paths.PartitionPath(partitionName, "config.yaml")
	configRaw, err := store.ReadFile(ctx, configPath)
	if err != nil && errors.Is(err, os.ErrNotExist) {
		configPath = paths.PartitionPath(partitionName, "partition.yaml")
		configRaw, err = store.ReadFile(ctx, configPath)
	}
	if err != nil {
		return nil, fmt.Errorf("read partition config: %w", err)
	}
	partitionManifest, configContent, err := NormalizePartitionManifest(configRaw, configPath)
	if err != nil {
		return nil, err
	}

	b := &Bundle{
		PartitionName:   partitionManifest.Metadata.Name,
		ConfigContent:   configContent,
		IntentContents:  map[string][]byte{},
		IntentModTimes:  map[string]time.Time{},
		ManagedFiles:    map[string][]byte{},
		IntentManifests: map[string]*intentdomain.Intent{},
	}
	b.ManagedFiles[paths.PartitionConfig(b.PartitionName)] = configContent

	intentFiles, err := loadStoreIntentFiles(ctx, store, partitionName)
	if err != nil {
		return nil, err
	}
	if err := resolveIntentFileValues(partitionManifest.Spec.Values, intentFiles); err != nil {
		return nil, fmt.Errorf("resolve intent values: %w", err)
	}

	knownIntents := make([]string, 0, len(intentFiles))
	for _, intentFile := range intentFiles {
		intentManifest, _, err := NormalizeIntentManifest(intentFile.Content, intentFile.Path, nil)
		if err != nil {
			return nil, fmt.Errorf("intent file %s: %w", intentFile.Path, err)
		}
		knownIntents = append(knownIntents, intentManifest.Metadata.Name)
	}
	sort.Strings(knownIntents)
	knownIntents = uniqueStrings(knownIntents)
	if len(knownIntents) != len(intentFiles) {
		return nil, fmt.Errorf("duplicate intent metadata.name in partition %s", partitionName)
	}

	for _, intentFile := range intentFiles {
		intentManifest, intentContent, err := NormalizeIntentManifest(intentFile.Content, intentFile.Path, knownIntents)
		if err != nil {
			return nil, fmt.Errorf("intent file %s: %w", intentFile.Path, err)
		}
		intentName := intentManifest.Metadata.Name
		b.IntentContents[intentName] = intentContent
		b.IntentModTimes[intentName] = intentFile.ModTime
		b.ManagedFiles[paths.IntentManifest(b.PartitionName, intentName)] = intentContent
		b.IntentManifests[intentName] = intentManifest
	}
	return b, nil
}

func loadStoreIntentFiles(ctx context.Context, store guardianapi.ReadStore, partitionName string) ([]IntentFile, error) {
	entries, err := store.ListDir(ctx, paths.PartitionIntentsDir(partitionName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read intents directory: %w", err)
	}
	files := make([]IntentFile, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir || !strings.HasSuffix(entry.Name, ".yaml") {
			continue
		}
		name := strings.TrimSuffix(entry.Name, ".yaml")
		logicalPath := paths.IntentManifest(partitionName, name)
		content, err := store.ReadFile(ctx, logicalPath)
		if err != nil {
			return nil, fmt.Errorf("read intent file %s: %w", logicalPath, err)
		}
		info, err := store.Stat(ctx, logicalPath)
		if err != nil {
			return nil, fmt.Errorf("stat intent file %s: %w", logicalPath, err)
		}
		files = append(files, IntentFile{Path: logicalPath, ModTime: info.ModTime, Content: content})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}
