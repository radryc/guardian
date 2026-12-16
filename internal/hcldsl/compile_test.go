package hcldsl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCompileDirVariablesLocalsFunctionsAndPlaceholders(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "template.tmpl"), `name=${name} tag=${tag}`)
	writeFile(t, filepath.Join(dir, "partition.hcl"), `
variable "env" {
  type    = string
  default = "dev"
}

variable "replicas" {
  type    = number
  default = 1
}

locals {
  prefix = "checkout-${var.env}"
  is_prod = var.env == "prod"
  names = [for s in ["api", "worker"] : "${local.prefix}-${s}"]
  merged = merge({ a = "1" }, { b = "2" })
}

partition "checkout" {
  deletion_policy = "orphan"
  labels = { stack = "k8s" }
  metadata {
    labels = { role = "app" }
  }
  reconciliation {
    mode     = "auto"
    interval = "1m"
  }
  defaults {
    target_pusher = "k8s-main"
    probes {
      enabled    = true
      http_paths = ["/healthz"]
      tcp_ports  = [8080]
    }
  }
}
`)
	writeFile(t, filepath.Join(dir, "intents", "api.hcl"), `intent "api" {
  target_pusher = "k8s-main"
  joins         = compact(["images", local.is_prod ? "secrets" : ""])
  target {
    cluster   = "k8s-main"
    namespace = "checkout"
  }
  asset "api" {
    type = "Compute"
    payload = { k8s = "/partitions/checkout/payloads/api.yaml" }
    properties = {
      image     = "$${intent.images.outputs.api-build.imageRef}"
      replicas  = local.is_prod ? var.replicas * 2 : var.replicas
      appConfig = templatefile("template.tmpl", { name = local.names[0], tag = "v1" })
      envNames  = local.names
      env       = yamldecode("PORT: 8080")
      parsed    = jsondecode("{\"ok\":true}")
      merged    = local.merged
      wrapped   = "$${value.imageTag}"
      "app.yaml" = "port: 8080"
    }
  }
}
`)
	writeFile(t, filepath.Join(dir, "terraform.tfvars"), `env = "prod"`+"\n"+`replicas = 3`)
	writeFile(t, filepath.Join(dir, "intents", "extra.hcl"), `
intent "extra" {
  target_pusher = "k8s-main"
  asset "cfg" {
    type = "Config"
    properties = { format = "text", content = "hello ${var.env}" }
  }
}
`)

	res, err := CompileDir(dir, Options{})
	if err != nil {
		t.Fatalf("CompileDir() error = %v", err)
	}
	if res.PartitionName != "checkout" {
		t.Fatalf("partition = %q, want checkout", res.PartitionName)
	}
	if len(res.IntentYAML) != 2 {
		t.Fatalf("intents = %d, want 2", len(res.IntentYAML))
	}
	partYAML := string(res.PartitionYAML)
	for _, want := range []string{
		"kind: Partition",
		"name: checkout",
		"deletionPolicy: orphan",
		"targetPusher: k8s-main",
		"httpPaths:",
		"role: app",
	} {
		if !strings.Contains(partYAML, want) {
			t.Errorf("partition YAML missing %q:\n%s", want, partYAML)
		}
	}
	intentYAML := string(res.IntentYAML["api"])
	for _, want := range []string{
		"kind: Intent",
		"name: api",
		"joins:",
		"- images",
		"- secrets",
		"${intent.images.outputs.api-build.imageRef}",
		"${value.imageTag}",
		"replicas: 6",
		"name=checkout-prod-api tag=v1",
		"ok: true",
		"PORT: 8080",
		"app.yaml: 'port: 8080'",
	} {
		if !strings.Contains(intentYAML, want) {
			t.Errorf("intent YAML missing %q:\n%s", want, intentYAML)
		}
	}
	if strings.Contains(intentYAML, "$${") {
		t.Errorf("escaped placeholder was not unescaped:\n%s", intentYAML)
	}
	extraYAML := string(res.IntentYAML["extra"])
	if !strings.Contains(extraYAML, "content: hello prod") {
		t.Errorf("extra intent did not evaluate variable:\n%s", extraYAML)
	}
	if len(res.SourceFiles) == 0 {
		t.Errorf("expected source files to be tracked")
	}
}

func TestCompileDirExplicitVarPrecedence(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "partition.hcl"), `
variable "env" {
  type    = string
  default = "dev"
}
partition "demo" {
  values = { env = var.env }
}
`)
	writeFile(t, filepath.Join(dir, "terraform.tfvars"), `env = "auto"`)
	writeFile(t, filepath.Join(dir, "extra.tfvars"), `env = "explicit"`)
	res, err := CompileDir(dir, Options{VarFiles: []string{"extra.tfvars"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.PartitionYAML), "env: explicit") {
		t.Fatalf("explicit var file did not win:\n%s", res.PartitionYAML)
	}
	res, err = CompileDir(dir, Options{VarFiles: []string{"extra.tfvars"}, Vars: map[string]any{"env": "cli"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.PartitionYAML), "env: cli") {
		t.Fatalf("CLI var did not win:\n%s", res.PartitionYAML)
	}
}

func TestCompileDirErrors(t *testing.T) {
	tests := []struct {
		name string
		file string
		want string
	}{
		{
			name: "unsupported attribute",
			file: `partition "p" { bogus = true }`,
			want: `unsupported attribute "bogus"`,
		},
		{
			name: "unsupported block",
			file: `partition "p" {
  unknown {}
}`,
			want: `unsupported block "unknown"`,
		},
		{
			name: "missing required variable",
			file: `variable "x" { type = string }
partition "p" {}`,
			want: `required variable "x" has no value`,
		},
		{
			name: "unescaped runtime placeholder",
			file: `partition "p" {}
intent "i" {
  target_pusher = "k8s-main"
  asset "a" {
    type = "Compute"
    properties = { image = "${intent.images.outputs.x.imageRef}" }
  }
}`,
			want: "escape Guardian runtime placeholders",
		},
		{
			name: "local cycle",
			file: `locals {
  a = local.b
  b = local.a
}
partition "p" {}`,
			want: "local dependency cycle",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if strings.Contains(tt.file, "intent ") {
				writeFile(t, filepath.Join(dir, "partition.hcl"), `partition "p" {}`)
				writeFile(t, filepath.Join(dir, "intents", "i.hcl"), tt.file[strings.Index(tt.file, "intent "):])
			} else {
				writeFile(t, filepath.Join(dir, "partition.hcl"), tt.file)
			}
			_, err := CompileDir(dir, Options{})
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.want)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tt.want)
			}
		})
	}
}

func TestCompileDirFileFunctionRejectsEscape(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "partition.hcl"), `
partition "p" {
  values = { content = file("../outside.txt") }
}
`)
	_, err := CompileDir(dir, Options{})
	if err == nil {
		t.Fatal("expected error for path escape")
	}
	if !strings.Contains(err.Error(), "escapes the partition directory") {
		t.Fatalf("error = %v", err)
	}
}
