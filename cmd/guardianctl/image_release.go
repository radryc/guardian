package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/radryc/guardian/internal/cli/command"
)

func imageReleaseCommand() *command.Command {
	flags := flag.NewFlagSet("image release", flag.ContinueOnError)
	flags.SetOutput(ioDiscard{})
	dirFlag := flags.String("dir", "", "path to partition directory")
	allFlag := flags.Bool("all", false, "release images for all partitions")
	registryFlag := flags.String("registry", "", "override target registry")
	dryRun := flags.Bool("dry-run", false, "print commands without executing")

	return &command.Command{
		Description: "Build, push, and stamp images for a partition (or all partitions)",
		Flags:       flags,
		Run: func(ctx context.Context, args []string) error {
			if *allFlag {
				return imageReleaseAll(ctx, *registryFlag, *dryRun)
			}

			if *dirFlag == "" {
				return fmt.Errorf("--dir is required (or use --all)")
			}

			dir := filepath.Clean(*dirFlag)
			return imageReleaseOne(ctx, dir, *registryFlag, *dryRun)
		},
	}
}

func imageReleaseOne(ctx context.Context, dir, registry string, dryRun bool) error {
	fmt.Fprintf(os.Stderr, "=== building images in %s ===\n", dir)

	// Decide from the intent manifests, not .state/images.json: a partition
	// with no ImageBuild assets (for example lb-edge, which only references
	// prebuilt images) can still carry a stale state file from an earlier
	// bootstrap. Pushing that state would target another partition's images.
	assets, err := loadImageBuildAssets(dir)
	if err != nil {
		return fmt.Errorf("load image build assets: %w", err)
	}
	if len(assets) == 0 {
		fmt.Fprintf(os.Stderr, "=== no buildable ImageBuild assets in %s — nothing to push or stamp ===\n", dir)
		return nil
	}

	tag := resolveDevTag(ctx)
	if err := buildImages(ctx, dir, dryRun, tag); err != nil {
		return fmt.Errorf("build: %w", err)
	}

	if _, err := loadImageState(dir); err != nil {
		fmt.Fprintf(os.Stderr, "=== no images to push or stamp — skipping ===\n")
		return nil
	}

	fmt.Fprintf(os.Stderr, "=== pushing images ===\n")
	if err := pushImages(ctx, dir, registry, dryRun, true); err != nil {
		return fmt.Errorf("push: %w", err)
	}

	fmt.Fprintf(os.Stderr, "=== stamping image refs ===\n")
	if err := stampImages(dir, dryRun); err != nil {
		return fmt.Errorf("stamp: %w", err)
	}

	fmt.Fprintf(os.Stderr, "=== %s done ===\n", dir)
	return nil
}

func imageReleaseAll(ctx context.Context, registry string, dryRun bool) error {
	partitions := []string{
		"_bootstrap",
		"agent", "doctor", "guardian-configs", "k8s-top",
		"monitoring", "dev-workspace", "opentelemetry", "lb-agent", "lollipop",
		"pipeline-workers",
	}

	for _, name := range partitions {
		dir := findPartitionDir(name)
		if dir == "" {
			fmt.Fprintf(os.Stderr, "skipping %s: partition dir not found\n", name)
			continue
		}
		assets, err := loadImageBuildAssets(dir)
		if err != nil || len(assets) == 0 {
			fmt.Fprintf(os.Stderr, "skipping %s: no buildable ImageBuild assets\n", name)
			continue
		}
		if err := imageReleaseOne(ctx, dir, registry, dryRun); err != nil {
			return fmt.Errorf("partition %s: %w", name, err)
		}
		fmt.Fprintln(os.Stderr)
	}
	return nil
}
