package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/radryc/guardian/internal/bootstrap"
	"github.com/radryc/guardian/internal/cli/command"
	"github.com/radryc/guardian/internal/cli/output"
)

func releaseCommand(printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("release", flag.ContinueOnError)
	flags.SetOutput(ioDiscard{})
	partition := flags.String("partition", "", "partition name to release")
	allFlag := flags.Bool("all", false, "release all partitions")
	dirFlag := flags.String("dir", "", "path to partition directory")
	build := flags.Bool("build", false, "build and push images before releasing (runs image release)")
	bump := flags.Bool("bump", false, "bump asset versions before releasing")
	includeSecrets := flags.Bool("include-secrets", false, "include files under secrets/ when pushing partition bundle")
	breakGlass := flags.Bool("break-glass", false, "allow a direct write to a repo-managed partition (audited)")
	waitFlag := flags.Bool("wait", false, "wait for partition convergence")
	reconcile := flags.Bool("reconcile", false, "run reconcile after push")
	dryRun := flags.Bool("dry-run", false, "print commands without executing")
	registry := flags.String("registry", "", "target container registry for image push")
	monofsRouter := flags.String("monofs-router", os.Getenv("GUARDIAN_MONOFS_ROUTER"), "MonoFS router address for partition push")
	monofsToken := flags.String("monofs-token", os.Getenv("GUARDIAN_MONOFS_TOKEN"), "MonoFS token for partition push")

	return &command.Command{
		Description: "Release a partition: [build images →] bump versions → push to Guardian → optional reconcile/wait",
		Flags:       flags,
		Run: func(ctx context.Context, args []string) error {
			// Propagate the token through the environment instead of argv so
			// child commands and the "+ guardianctl ..." trace do not disclose
			// it. Child processes inherit this environment.
			if token := strings.TrimSpace(*monofsToken); token != "" {
				if err := os.Setenv("GUARDIAN_MONOFS_TOKEN", token); err != nil {
					return fmt.Errorf("set GUARDIAN_MONOFS_TOKEN: %w", err)
				}
			}
			storeArgs := storeFlags(*monofsRouter)
			if *allFlag {
				return releaseAll(ctx, printer, *build, *bump, *includeSecrets, *breakGlass, *waitFlag, *reconcile, *dryRun, *registry, storeArgs)
			}

			if *partition == "" && *dirFlag == "" {
				return fmt.Errorf("--partition or --dir is required (or use --all)")
			}

			partDir := *dirFlag
			partName := *partition
			if partDir == "" {
				partDir = findPartitionDir(partName)
			}
			if partName == "" {
				partName = partitionNameFromDir(partDir)
			}
			if partDir == "" {
				return fmt.Errorf("partition directory not found (set ST_ROOT or use --dir)")
			}

			return releaseOne(ctx, printer, partName, partDir, *build, *bump, *includeSecrets, *breakGlass, *waitFlag, *reconcile, *dryRun, *registry, storeArgs)
		},
	}
}

func releaseOne(ctx context.Context, printer *output.Printer, name, dir string, build, bump, includeSecrets, breakGlass, wait, reconcile, dryRun bool, registry string, storeArgs []string) error {
	fmt.Fprintf(os.Stderr, "=== releasing partition %s ===\n", name)

	self := selfBinary()

	if build {
		fmt.Fprintf(os.Stderr, "=== building images ===\n")
		imgArgs := []string{"image", "release", "--dir", dir}
		if registry != "" {
			imgArgs = append(imgArgs, "--registry", registry)
		}
		if dryRun {
			imgArgs = append(imgArgs, "--dry-run")
		}
		if err := bootstrap.Run(ctx, dryRun, self, imgArgs...); err != nil {
			return fmt.Errorf("image release: %w", err)
		}
	}

	if bump {
		fmt.Fprintf(os.Stderr, "=== bumping versions ===\n")
		intentFiles, _ := loadIntentFiles(dir)
		if len(intentFiles) == 0 {
			fmt.Fprintf(os.Stderr, "=== no intent manifests under %s; skipping version bump ===\n", filepath.Join(dir, "intents"))
		} else if err := bootstrap.Run(ctx, dryRun, self, "partition", "tag", "--dir", dir); err != nil {
			return fmt.Errorf("bump: %w", err)
		}
	}

	if _, err := loadImageState(dir); err == nil {
		fmt.Fprintf(os.Stderr, "=== stamping image refs ===\n")
		stampArgs := []string{"image", "stamp", "--dir", dir}
		if dryRun {
			stampArgs = append(stampArgs, "--dry-run")
		}
		if err := bootstrap.Run(ctx, dryRun, self, stampArgs...); err != nil {
			return fmt.Errorf("image stamp: %w", err)
		}
	}

	fmt.Fprintf(os.Stderr, "=== pushing partition to Guardian ===\n")
	pushArgs := append([]string{self}, storeArgs...)
	pushArgs = append(pushArgs, "partition", "push", "--dir", dir)
	if includeSecrets || name == "shared" {
		pushArgs = append(pushArgs, "--include-secrets")
	}
	if breakGlass {
		pushArgs = append(pushArgs, "--break-glass")
	}
	if err := bootstrap.Run(ctx, dryRun, pushArgs[0], pushArgs[1:]...); err != nil {
		return fmt.Errorf("partition push: %w", err)
	}

	if reconcile {
		fmt.Fprintf(os.Stderr, "=== reconciling partition %s ===\n", name)
		recArgs := append([]string{self}, storeArgs...)
		recArgs = append(recArgs, "partition", "reconcile", "--partition", name)
		if err := bootstrap.Run(ctx, dryRun, recArgs[0], recArgs[1:]...); err != nil {
			return fmt.Errorf("partition reconcile: %w", err)
		}
	}

	if wait {
		fmt.Fprintf(os.Stderr, "=== waiting for partition %s ===\n", name)
		waitArgs := append([]string{self}, storeArgs...)
		waitArgs = append(waitArgs, "partition", "wait", "--partition", name)
		if err := bootstrap.Run(ctx, dryRun, waitArgs[0], waitArgs[1:]...); err != nil {
			return fmt.Errorf("partition wait: %w", err)
		}
	}

	fmt.Fprintf(os.Stderr, "=== partition %s released ===\n", name)
	return nil
}

func releaseAll(ctx context.Context, printer *output.Printer, build, bump, includeSecrets, breakGlass, wait, reconcile, dryRun bool, registry string, storeArgs []string) error {
	partitions := []string{
		"shared",
		"guardian-configs", "opentelemetry", "k8s-top",
		"doctor", "monitoring", "dev-workspace", "agent", "nightwatch", "lollipop",
		"pipeline-workers",
	}

	for _, name := range partitions {
		dir := findPartitionDir(name)
		if dir == "" {
			fmt.Fprintf(os.Stderr, "skipping %s: partition dir not found\n", name)
			continue
		}
		if err := releaseOne(ctx, printer, name, dir, build, bump, includeSecrets, breakGlass, wait, reconcile, dryRun, registry, storeArgs); err != nil {
			return fmt.Errorf("partition %s: %w", name, err)
		}
		fmt.Fprintln(os.Stderr)
	}
	return nil
}

func findPartitionDir(name string) string {
	root := findRootDir()
	if root != "." {
		dir := filepath.Join(root, "partitions", name)
		if _, err := os.Stat(dir); err == nil {
			return dir
		}
	}
	cwd, _ := os.Getwd()
	for dir := cwd; ; {
		for _, pattern := range []string{
			filepath.Join(dir, "partitions", name),
			filepath.Join(dir, "stratatools", "partitions", name),
			filepath.Join(dir, "strata", "stratatools", "partitions", name),
			filepath.Join(dir, "projects", "stratatools", "partitions", name),
			filepath.Join(dir, "src", "stratatools", "partitions", name),
		} {
			if _, err := os.Stat(pattern); err == nil {
				return pattern
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

func partitionNameFromDir(dir string) string {
	if dir == "" {
		return ""
	}
	return filepath.Base(dir)
}

// storeFlags builds connection flags for child guardianctl commands. The token
// is deliberately excluded: it travels via GUARDIAN_MONOFS_TOKEN so it never
// appears in argv, process listings, or the printed command trace.
func storeFlags(router string) []string {
	var args []string
	if router != "" {
		args = append(args, "--monofs-router", router)
	}
	return args
}

func selfBinary() string {
	if exe, err := os.Executable(); err == nil {
		return exe
	}
	return "guardianctl"
}
