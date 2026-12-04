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
	byRepository := map[string]string{}
	if state, err := loadImageState(dir); err == nil {
		for _, entry := range state.Images {
			if entry.Repository == "" || entry.LocalTag == "" {
				continue
			}
			byRepository[entry.Repository] = entry.LocalTag
		}
	}

	for _, ref := range refs {
		if ref == "" || imageExists(ctx, ref, dryRun) {
			continue
		}
		repository := imageRepository(ref)
		localTag, ok := byRepository[repository]
		if !ok {
			// The legacy build path has no state. Fall back to the bare
			// repository with the same tag.
			if tag := imageTag(ref); tag != "" {
				candidate := repository + ":" + tag
				if imageExists(ctx, candidate, dryRun) {
					localTag, ok = candidate, true
				}
			}
		}
		if !ok || localTag == ref {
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
		return false
	}
	return dockerExecCommand(ctx, "docker", "image", "inspect", ref).Run() == nil
}

func imageTag(ref string) string {
	if strings.Contains(ref, "@") {
		return ""
	}
	slash := strings.LastIndex(ref, "/")
	if i := strings.LastIndex(ref, ":"); i > slash {
		return ref[i+1:]
	}
	return ""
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
