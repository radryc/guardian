package repoimport

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/internal/store/memory"
)

const hclPartition = `
variable "env" {
  type    = string
  default = "prod"
}

partition "prod" {
  deletion_policy = "orphan"
  values = { env = var.env }
  reconciliation {
    mode     = "auto"
    interval = "1m"
  }
}
`

const hclIntent = `
intent "api" {
  target_pusher = "aws-123456789012"
  target {
    account = "123456789012"
    region  = "eu-west-1"
  }
  asset "api" {
    type = "Compute"
    properties = {
      image = "nginx"
    }
  }
}
`

func seedHCLRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeRepoFile(t, root, "guardian/partitions/prod/partition.hcl", hclPartition)
	writeRepoFile(t, root, "guardian/partitions/prod/intents/api.hcl", hclIntent)
	writeRepoFile(t, root, "guardian/partitions/prod/payloads/nginx/index.html", "<h1>hi</h1>")
	return root
}

func TestImportHCLRepoCompilesCanonicalManifests(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	source := NewLocalSource(seedHCLRepo(t))

	result, err := Import(ctx, source, store, Options{RepoName: "strata", Principal: "tester"})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if !result.Changed || result.FilesWritten != 3 {
		t.Fatalf("result = %+v, want 3 changed files", result)
	}
	config, err := store.ReadFile(ctx, paths.PartitionConfig("prod"))
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if !strings.Contains(string(config), "deletionPolicy: orphan") || !strings.Contains(string(config), "env: prod") {
		t.Fatalf("config content = %s", config)
	}
	intent, err := store.ReadFile(ctx, paths.IntentManifest("prod", "api"))
	if err != nil {
		t.Fatalf("read intent: %v", err)
	}
	if !strings.Contains(string(intent), "targetPusher: aws-123456789012") {
		t.Fatalf("intent content = %s", intent)
	}
	if _, err := store.ReadFile(ctx, paths.PartitionRoot("prod")+"/payloads/nginx/index.html"); err != nil {
		t.Fatalf("payload missing: %v", err)
	}
	entries, _ := store.ListDir(ctx, paths.PartitionRoot("prod"))
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name, ".hcl") || strings.HasSuffix(entry.Name, ".tfvars") {
			t.Fatalf("source artifact %s leaked into store", entry.Name)
		}
	}
}

func TestImportHCLRepoPrunesRemovedIntent(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	root := seedHCLRepo(t)
	writeRepoFile(t, root, "guardian/partitions/prod/intents/worker.hcl",
		strings.Replace(hclIntent, `intent "api"`, `intent "worker"`, 1))
	source := NewLocalSource(root)
	opts := Options{RepoName: "strata", Principal: "tester", Source: "https://example/repo", Prune: true}
	if _, err := Import(ctx, source, store, opts); err != nil {
		t.Fatalf("first import: %v", err)
	}
	if _, err := store.ReadFile(ctx, paths.IntentManifest("prod", "worker")); err != nil {
		t.Fatalf("worker missing: %v", err)
	}
	if err := os.Remove(filepath.Join(root, "guardian/partitions/prod/intents/worker.hcl")); err != nil {
		t.Fatal(err)
	}
	result, err := Import(ctx, source, store, opts)
	if err != nil {
		t.Fatalf("second import: %v", err)
	}
	if result.FilesDeleted != 1 {
		t.Fatalf("FilesDeleted = %d, want 1", result.FilesDeleted)
	}
	if _, err := store.ReadFile(ctx, paths.IntentManifest("prod", "worker")); err == nil {
		t.Fatal("worker intent was not pruned")
	}
}

func TestImportRejectsMixedHCLAndYAML(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	root := seedHCLRepo(t)
	writeRepoFile(t, root, "guardian/partitions/prod/config.yaml", partitionYAML)
	_, err := Import(ctx, NewLocalSource(root), store, Options{RepoName: "strata"})
	if err == nil || !strings.Contains(err.Error(), "mixes partition.hcl") {
		t.Fatalf("error = %v, want mixed manifest error", err)
	}
}
