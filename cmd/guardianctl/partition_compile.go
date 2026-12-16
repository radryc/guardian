package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	bundlepkg "github.com/radryc/guardian/internal/bundle"
	"github.com/radryc/guardian/internal/cli/command"
	cliformat "github.com/radryc/guardian/internal/cli/format"
	"github.com/radryc/guardian/internal/cli/output"
	"github.com/radryc/guardian/internal/paths"
)

type partitionCompileResult struct {
	Success      bool              `json:"success"`
	Partition    string            `json:"partition"`
	OutputDir    string            `json:"outputDir,omitempty"`
	Files        map[string]string `json:"files,omitempty"`
	FilesWritten []string          `json:"filesWritten,omitempty"`
}

func partitionCompileCommand(printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("partition compile", flag.ContinueOnError)
	flags.SetOutput(ioDiscard{})
	dir := flags.String("dir", "", "local HCL partition directory")
	out := flags.String("out", "", "optional directory to write canonical config.yaml/intents/*.yaml; otherwise print to stdout")
	var varFiles stringListFlag
	flags.Var(&varFiles, "var-file", "extra tfvars file (repeatable)")
	return &command.Command{Description: "Compile an HCL partition bundle into canonical Guardian manifest YAML", Flags: flags, Run: func(ctx context.Context, args []string) error {
		_ = ctx
		if strings.TrimSpace(*dir) == "" {
			return fmt.Errorf("--dir is required")
		}
		b, err := bundlepkg.Load(filepath.Clean(*dir), bundlepkg.Options{HCLVarFiles: varFiles})
		if err != nil {
			return err
		}
		prefix := paths.PartitionRoot(b.PartitionName) + "/"
		manifestFiles := make([]string, 0)
		for _, logical := range bundlepkg.SortedContentKeys(b.ManagedFiles) {
			rel := strings.TrimPrefix(logical, prefix)
			if rel == "config.yaml" || strings.HasPrefix(rel, "intents/") {
				manifestFiles = append(manifestFiles, rel)
			}
		}
		result := partitionCompileResult{
			Success:   true,
			Partition: b.PartitionName,
			Files:     map[string]string{},
		}
		for _, rel := range manifestFiles {
			content := b.ManagedFiles[prefix+rel]
			result.Files[rel] = string(content)
		}
		if *out == "" {
			if printer.Format == cliformat.FormatJSON {
				printer.PrintJSON(result)
				return nil
			}
			for i, rel := range manifestFiles {
				if i > 0 {
					printer.PrintText("---\n")
				}
				printer.PrintText("# %s\n%s", rel, string(b.ManagedFiles[prefix+rel]))
			}
			return nil
		}
		outDir := filepath.Clean(*out)
		if err := os.MkdirAll(filepath.Join(outDir, "intents"), 0o755); err != nil {
			return err
		}
		for _, rel := range manifestFiles {
			dest := filepath.Join(outDir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(dest, b.ManagedFiles[prefix+rel], 0o644); err != nil {
				return err
			}
			result.FilesWritten = append(result.FilesWritten, rel)
		}
		result.OutputDir = outDir
		if printer.Format == cliformat.FormatJSON {
			printer.PrintJSON(result)
			return nil
		}
		printer.PrintText("compiled partition=%s wrote %d manifest(s) to %s\n", b.PartitionName, len(manifestFiles), outDir)
		return nil
	}}
}
