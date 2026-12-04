package main

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// aliasBuiltImagesForKind gives locally built images the exact reference the
// bootstrap config will deploy. Partition builds tag images by their bare
// repository (for example k8s-fuse-device-plugin:50c5160), while the config
// may reference the same build through the local registry
// (registry.strata.local:5000/k8s-fuse-device-plugin:50c5160). kind can only
// load the reference the pod spec uses, so create that alias before loading.
func aliasBuiltImagesForKind(ctx context.Context, dir string, refs []string, dryRun bool) error {
	state, err := loadImageState(dir)
	if err != nil {
		// The legacy build path does not write image state; nothing to alias.
		return nil
	}

	byRepository := make(map[string]string, len(state.Images))
	for _, entry := range state.Images {
		if entry.Repository == "" || entry.LocalTag == "" {
			continue
		}
		byRepository[entry.Repository] = entry.LocalTag
	}

	for _, ref := range refs {
		if ref == "" || imageExists(ctx, ref, dryRun) {
			continue
		}
		localTag, ok := byRepository[imageRepository(ref)]
		if !ok {
			continue
		}
		fmt.Fprintf(os.Stderr, "+ docker tag %s %s\n", localTag, ref)
		if dryRun {
			continue
		}
		cmd := dockerExecCommand(ctx, "docker", "tag", localTag, ref)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("tagging %s as %s: %w", localTag, ref, err)
		}
	}
	return nil
}

func imageExists(ctx context.Context, ref string, dryRun bool) bool {
	if dryRun {
		return true
	}
	return dockerExecCommand(ctx, "docker", "image", "inspect", ref).Run() == nil
}

// imageRepository strips a tag/digest and a registry host from an image
// reference, leaving the repository used by the local build tag.
func imageRepository(ref string) string {
	name := ref
	if i := strings.Index(name, "@"); i >= 0 {
		name = name[:i]
	}
	slash := strings.LastIndex(name, "/")
	if i := strings.LastIndex(name, ":"); i > slash {
		name = name[:i]
	}
	if i := strings.Index(name, "/"); i >= 0 {
		host := name[:i]
		if strings.ContainsAny(host, ".:") || host == "localhost" {
			name = name[i+1:]
		}
	}
	return name
}
