package plan

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/radryc/guardian/internal/bundle"
	"github.com/radryc/guardian/internal/paths"
	memorystore "github.com/radryc/guardian/internal/store/memory"
)

func TestBuildLivePlanHCLMapsDerivedChangesToSources(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "partitions", "demo")
	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("partition.hcl", `
variable "env" {
  type    = string
  default = "dev"
}
partition "demo" {
  deletion_policy = "orphan"
  values = { env = var.env }
  reconciliation {
    mode     = "manual"
    interval = "1m"
  }
}
`)
	writeFile("intents/app.hcl", `
intent "app" {
  target_pusher = "k8s-main"
  target {
    cluster   = "k8s-main"
    namespace = "demo"
  }
  asset "app" {
    type = "Compute"
    properties = { image = "nginx:1.27" }
  }
}
`)
	b, err := bundle.Load(dir, bundle.Options{})
	if err != nil {
		t.Fatalf("bundle.Load: %v", err)
	}
	store := memorystore.New()
	remote := make(map[string][]byte, len(b.ManagedFiles))
	for logicalPath, content := range b.ManagedFiles {
		remote[logicalPath] = content
	}
	writeStore(t, store, remote)

	result, err := Build(context.Background(), Options{
		Root: root, PartitionDir: dir, Partition: "demo", Store: store,
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if result.Updated != 0 || result.Deleted != 0 {
		t.Fatalf("expected no drift, got updated=%d deleted=%d ops=%+v", result.Updated, result.Deleted, result.Operations)
	}

	// Change the HCL source directly.
	writeFile("intents/app.hcl", `
intent "app" {
  target_pusher = "k8s-main"
  target {
    cluster   = "k8s-main"
    namespace = "demo"
  }
  asset "app" {
    type = "Compute"
    properties = { image = "nginx:1.28" }
  }
}
`)
	result, err = Build(context.Background(), Options{
		Root: root, PartitionDir: dir, Partition: "demo", Store: store,
	})
	if err != nil {
		t.Fatalf("Build after edit: %v", err)
	}
	if result.Updated != 1 || result.Deleted != 0 {
		t.Fatalf("expected one source upsert, got updated=%d deleted=%d ops=%+v", result.Updated, result.Deleted, result.Operations)
	}
	want := "partitions/demo/intents/app.hcl"
	if len(result.Operations) != 1 || result.Operations[0].Path != want {
		t.Fatalf("operations = %+v, want upsert %s", result.Operations, want)
	}
	// Sanity check canonical store path is still derived.
	if _, ok := b.ManagedFiles[paths.IntentManifest("demo", "app")]; !ok {
		t.Fatalf("canonical intent missing from bundle")
	}
}
