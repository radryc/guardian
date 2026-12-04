package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestImageRepository(t *testing.T) {
	tests := []struct {
		ref  string
		want string
	}{
		{"monofs-server:50c5160", "monofs-server"},
		{"registry.strata.local:5000/k8s-fuse-device-plugin:50c5160", "k8s-fuse-device-plugin"},
		{"registry.strata.local:5000/team/app@sha256:abc", "team/app"},
		{"docker.io/bitnamilegacy/minio:latest", "bitnamilegacy/minio"},
		{"localhost:5000/app:dev", "app"},
		{"app", "app"},
	}
	for _, tt := range tests {
		if got := imageRepository(tt.ref); got != tt.want {
			t.Errorf("imageRepository(%q) = %q, want %q", tt.ref, got, tt.want)
		}
	}
}

func TestAliasBuiltImagesForKind(t *testing.T) {
	dir := t.TempDir()
	state := imageState{Images: map[string]imageEntry{
		"fuse": {
			AssetName:  "fuse",
			LocalTag:   "k8s-fuse-device-plugin:50c5160",
			Repository: "k8s-fuse-device-plugin",
		},
	}}
	stateDir := filepath.Join(dir, ".state")
	if err := os.MkdirAll(stateDir, 0755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "images.json"), data, 0644); err != nil {
		t.Fatal(err)
	}

	var calls [][]string
	previous := dockerExecCommand
	t.Cleanup(func() { dockerExecCommand = previous })
	dockerExecCommand = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		calls = append(calls, append([]string{name}, args...))
		if len(args) >= 3 && args[0] == "image" && args[1] == "inspect" {
			return exec.CommandContext(ctx, "false")
		}
		return exec.CommandContext(ctx, "true")
	}

	ref := "registry.strata.local:5000/k8s-fuse-device-plugin:50c5160"
	if err := aliasBuiltImagesForKind(context.Background(), dir, []string{ref}, false); err != nil {
		t.Fatalf("aliasBuiltImagesForKind: %v", err)
	}

	want := []string{"docker", "tag", "k8s-fuse-device-plugin:50c5160", ref}
	if len(calls) != 2 {
		t.Fatalf("expected inspect + tag calls, got %#v", calls)
	}
	if !reflect.DeepEqual(calls[1], want) {
		t.Errorf("tag call = %#v, want %#v", calls[1], want)
	}
}
