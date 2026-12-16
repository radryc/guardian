package bundle

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/radryc/guardian/internal/domain/intent"
	"github.com/radryc/guardian/internal/hcldsl"
	"github.com/radryc/guardian/internal/paths"
)

// loadHCL compiles an HCL partition bundle into the same in-memory Bundle that
// the YAML loader produces. Only canonical manifest YAML is placed in
// ManagedFiles; HCL sources and tfvars stay local and never enter the store.
func loadHCL(dir string, opts Options) (*Bundle, error) {
	for _, yamlName := range []string{"config.yaml", "partition.yaml"} {
		if _, err := os.Stat(filepath.Join(dir, yamlName)); err == nil {
			return nil, fmt.Errorf("partition %s contains partition.hcl and %s; use either HCL or YAML manifests, not both", dir, yamlName)
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	if err := ensureNoYAMLIntents(dir); err != nil {
		return nil, err
	}

	compiled, err := hcldsl.CompileDir(dir, hcldsl.Options{
		VarFiles: opts.HCLVarFiles,
		Vars:     opts.HCLVars,
	})
	if err != nil {
		return nil, err
	}

	partitionManifest, configContent, err := NormalizePartitionManifest(compiled.PartitionYAML, filepath.Join(dir, "partition.hcl"))
	if err != nil {
		return nil, err
	}
	b := &Bundle{
		Dir:             dir,
		PartitionName:   partitionManifest.Metadata.Name,
		ConfigContent:   configContent,
		IntentContents:  map[string][]byte{},
		IntentModTimes:  map[string]time.Time{},
		ManagedFiles:    map[string][]byte{},
		IntentManifests: map[string]*intent.Intent{},
		HCLSourceFiles:  map[string]string{},
	}
	configPath := paths.PartitionConfig(b.PartitionName)
	b.ManagedFiles[configPath] = configContent
	b.HCLSourceFiles[configPath] = "partition.hcl"

	intentNames := make([]string, 0, len(compiled.IntentYAML))
	for name := range compiled.IntentYAML {
		intentNames = append(intentNames, name)
	}
	sort.Strings(intentNames)
	intentFiles := make([]IntentFile, 0, len(intentNames))
	for _, name := range intentNames {
		content := compiled.IntentYAML[name]
		source := compiled.IntentSources[name]
		modTime := time.Time{}
		if source != "" {
			if info, statErr := os.Stat(filepath.Join(dir, filepath.FromSlash(source))); statErr == nil {
				modTime = info.ModTime()
			}
		}
		intentFiles = append(intentFiles, IntentFile{
			Path:    filepath.Join(dir, filepath.FromSlash(source)),
			ModTime: modTime,
			Content: content,
		})
	}
	if err := resolveIntentFileValues(partitionManifest.Spec.Values, intentFiles); err != nil {
		return nil, fmt.Errorf("resolve intent values: %w", err)
	}
	if opts.ResolveIntentRefs != nil {
		if err := opts.ResolveIntentRefs(dir, intentFiles); err != nil {
			return nil, fmt.Errorf("resolve intent image refs: %w", err)
		}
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
		return nil, fmt.Errorf("duplicate intent metadata.name in %s", filepath.Join(dir, "intents"))
	}

	for _, intentFile := range intentFiles {
		intentManifest, intentContent, err := NormalizeIntentManifest(intentFile.Content, intentFile.Path, knownIntents)
		if err != nil {
			return nil, fmt.Errorf("intent file %s: %w", intentFile.Path, err)
		}
		intentName := intentManifest.Metadata.Name
		intentPath := paths.IntentManifest(b.PartitionName, intentName)
		b.IntentContents[intentName] = intentContent
		b.IntentModTimes[intentName] = intentFile.ModTime
		b.ManagedFiles[intentPath] = intentContent
		b.IntentManifests[intentName] = intentManifest
		if source := compiled.IntentSources[intentName]; source != "" {
			b.HCLSourceFiles[intentPath] = source
		}
	}

	extraFiles, err := LoadExtraFiles(dir, b.PartitionName, opts.IncludeSecrets)
	if err != nil {
		return nil, err
	}
	prefix := paths.PartitionRoot(b.PartitionName) + "/"
	for _, source := range compiled.SourceFiles {
		delete(extraFiles, prefix+filepath.ToSlash(source))
	}
	for logicalPath := range extraFiles {
		rel := strings.TrimPrefix(logicalPath, prefix)
		if strings.Contains(rel, "/") {
			continue
		}
		if strings.HasSuffix(rel, ".hcl") || strings.HasSuffix(rel, ".tfvars") || strings.HasSuffix(rel, ".tfvars.json") {
			delete(extraFiles, logicalPath)
		}
	}
	for logicalPath, content := range extraFiles {
		b.ManagedFiles[logicalPath] = content
		b.HCLSourceFiles[logicalPath] = strings.TrimPrefix(logicalPath, prefix)
	}
	if err := b.Validate(); err != nil {
		return nil, err
	}
	return b, nil
}

func ensureNoYAMLIntents(dir string) error {
	entries, err := os.ReadDir(filepath.Join(dir, "intents"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read intents directory: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		lower := strings.ToLower(entry.Name())
		if strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml") {
			return fmt.Errorf("partition %s contains HCL manifests and YAML intent %s; use either HCL or YAML manifests, not both", dir, entry.Name())
		}
	}
	return nil
}
