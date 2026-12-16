package bundle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeHCLTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadHCLBundle(t *testing.T) {
	dir := t.TempDir()
	writeHCLTestFile(t, filepath.Join(dir, "partition.hcl"), `
variable "env" {
  type    = string
  default = "dev"
}

partition "hcl-demo" {
  deletion_policy = "orphan"
  labels = { env = var.env }
  reconciliation {
    mode     = "manual"
    interval = "1m"
  }
}
`)
	writeHCLTestFile(t, filepath.Join(dir, "intents", "app.hcl"), `
intent "app" {
  target_pusher = "k8s-main"
  target {
    cluster   = "k8s-main"
    namespace = "hcl-demo"
  }
  asset "app" {
    type = "Compute"
    properties = {
      image    = "nginx:1.27"
      replicas = 1
    }
  }
}
`)
	writeHCLTestFile(t, filepath.Join(dir, "terraform.tfvars"), `env = "test"`+"\n")

	b, err := Load(dir, Options{})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if b.PartitionName != "hcl-demo" {
		t.Fatalf("partition = %q", b.PartitionName)
	}
	if _, ok := b.IntentManifests["app"]; !ok {
		t.Fatalf("missing intent app: %v", b.IntentManifests)
	}
	if !strings.Contains(string(b.ConfigContent), "env: test") {
		t.Errorf("tfvars not applied:\n%s", b.ConfigContent)
	}
	wantManaged := []string{
		"/partitions/hcl-demo/config.yaml",
		"/partitions/hcl-demo/intents/app.yaml",
	}
	for _, path := range wantManaged {
		if _, ok := b.ManagedFiles[path]; !ok {
			t.Errorf("managed files missing %s; got %v", path, SortedContentKeys(b.ManagedFiles))
		}
	}
	for path := range b.ManagedFiles {
		if strings.HasSuffix(path, ".hcl") || strings.HasSuffix(path, ".tfvars") {
			t.Errorf("source file %s leaked into managed files", path)
		}
	}
}

func TestLoadHCLBundleRejectsMixedManifests(t *testing.T) {
	dir := t.TempDir()
	writeHCLTestFile(t, filepath.Join(dir, "partition.hcl"), `partition "mixed" {}`)
	writeHCLTestFile(t, filepath.Join(dir, "config.yaml"), "kind: Partition\n")
	if _, err := Load(dir, Options{}); err == nil || !strings.Contains(err.Error(), "not both") {
		t.Fatalf("Load() error = %v, want mixed-manifest error", err)
	}

	dir2 := t.TempDir()
	writeHCLTestFile(t, filepath.Join(dir2, "partition.hcl"), `partition "mixed2" {}`)
	writeHCLTestFile(t, filepath.Join(dir2, "intents", "app.yaml"), "kind: Intent\n")
	if _, err := Load(dir2, Options{}); err == nil || !strings.Contains(err.Error(), "not both") {
		t.Fatalf("Load() error = %v, want mixed intent error", err)
	}
}

func TestLoadHCLBundleValidationErrorIncludesSource(t *testing.T) {
	dir := t.TempDir()
	writeHCLTestFile(t, filepath.Join(dir, "partition.hcl"), `
partition "bad" {
  reconciliation {
    mode     = "manual"
    interval = "1m"
  }
}
`)
	writeHCLTestFile(t, filepath.Join(dir, "intents", "app.hcl"), `
intent "app" {
  target_pusher = "k8s-main"
  target {
    cluster   = "k8s-main"
    namespace = "bad"
  }
  asset "app" {
    type = "NotAType"
  }
}
`)
	_, err := Load(dir, Options{})
	if err == nil {
		t.Fatal("expected validation error")
	}
	if !strings.Contains(err.Error(), "unsupported type") && !strings.Contains(err.Error(), "NotAType") {
		t.Fatalf("unexpected error: %v", err)
	}
}
