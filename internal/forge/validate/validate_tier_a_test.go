package validate

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/radryc/guardian/internal/bundle"
	intentdomain "github.com/radryc/guardian/internal/domain/intent"
	"github.com/radryc/guardian/internal/forge/diagnostic"
	"github.com/radryc/guardian/internal/forge/workspace"
)

func TestRunDiscoveryError(t *testing.T) {
	result, err := Run(context.Background(), Options{Root: filepath.Join(t.TempDir(), "does-not-exist")})
	if err == nil {
		t.Fatal("Run() error = nil, want discovery error")
	}
	if len(result.Diagnostics) != 1 || result.Diagnostics[0].Code != "FGE7002" {
		t.Fatalf("diagnostics = %+v, want FGE7002", result.Diagnostics)
	}
}

func TestRunHonoursCancelledContext(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "partitions", "demo")
	writeFile(t, filepath.Join(dir, "config.yaml"), config())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, Options{Root: root}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run(cancelled) error = %v, want context.Canceled", err)
	}
}

func TestClassifyLoadErrorVariants(t *testing.T) {
	tests := []struct {
		message string
		code    string
	}{
		{"parse partition config: bad", "FGE1001"},
		{"parse intent api: bad", "FGE1001"},
		{"duplicate intent metadata.name \"api\"", "FGE2005"},
		{"asset payload references missing file", "FGE3003"},
		{"asset \"x\" has unsupported type \"Y\"", "FGE3004"},
		{"invalid partition name \"Bad\"", "FGE2001"},
		{"invalid intent name \"Bad\"", "FGE2001"},
		{"invalid asset name \"Bad\"", "FGE2001"},
		{"target.cluster is required", "FGE2002"},
		{"some other failure", "FGE1000"},
	}
	for _, tt := range tests {
		t.Run(tt.code+"/"+tt.message, func(t *testing.T) {
			got := classifyLoadError(workspace.PartitionRef{Name: "demo"}, errors.New(tt.message))
			if got.Code != tt.code {
				t.Fatalf("classifyLoadError(%q) code = %q, want %q", tt.message, got.Code, tt.code)
			}
			if got.Severity != diagnostic.SeverityError {
				t.Fatalf("severity = %q, want error", got.Severity)
			}
			if got.Partition != "demo" {
				t.Fatalf("partition = %q", got.Partition)
			}
			if tt.code == "FGE1000" && got.Hint == "" {
				t.Fatal("default classification should carry a hint")
			}
		})
	}
}

func TestCheckV1CoverageWarnsForOutOfScopeTypes(t *testing.T) {
	b := &bundle.Bundle{
		PartitionName: "demo",
		IntentManifests: map[string]*intentdomain.Intent{
			"api": {
				Metadata: intentdomain.Metadata{Name: "api"},
				Spec: intentdomain.IntentSpec{Assets: []intentdomain.AssetSpec{
					{Type: "Database", Name: "db"},
					{Type: "Mystery", Name: "unknown"},
					{Type: "Compute", Name: "web"},
				}},
			},
		},
	}
	out := checkV1Coverage(b)
	if len(out) != 2 {
		t.Fatalf("diagnostics = %+v, want 2 warnings", out)
	}
	codes := map[string]bool{}
	for _, d := range out {
		if d.Severity != diagnostic.SeverityWarning {
			t.Fatalf("severity = %q, want warning", d.Severity)
		}
		codes[d.Code] = true
	}
	if !codes["FGE7001"] || !codes["FGE3004"] {
		t.Fatalf("codes = %v, want FGE7001 and FGE3004", codes)
	}
	if assetTypeKnown("Compute") {
		t.Fatal("Compute should not be classified as an out-of-v1 known type")
	}
}

func TestCheckUnresolvedRefs(t *testing.T) {
	b := &bundle.Bundle{
		PartitionName:  "demo",
		IntentContents: map[string][]byte{"api": []byte("image: ${intent.images.outputs.api.imageRef}")},
	}
	out := checkUnresolvedRefs(b)
	if len(out) != 1 || out[0].Code != "FGE3010" {
		t.Fatalf("diagnostics = %+v, want one FGE3010", out)
	}
}

func TestCheckAlertsValidationErrors(t *testing.T) {
	prefix := "/partitions/demo/alerts/"
	b := &bundle.Bundle{
		PartitionName: "demo",
		ManagedFiles: map[string][]byte{
			prefix + "broken.yaml": []byte("groups: [\n"),
			prefix + "version.yaml": []byte(`version: 2
groups: []
`),
			prefix + "rules.yaml": []byte(`version: 1
groups:
  - name: ""
    partition: other
    rules:
      - alert: ""
        expr: ""
      - alert: MissingExpr
        annotations:
          summary: present
`),
			"/partitions/demo/config.yaml": []byte("spec: {}\n"),
		},
	}
	out := checkAlerts(b)
	codes := map[string]int{}
	for _, d := range out {
		codes[d.Code]++
	}
	want := map[string]int{
		"FGE5001": 1, // invalid YAML
		"FGE5005": 1, // wrong version
		"FGE5003": 4, // empty group name, empty alert/expr, missing expr
		"FGE5002": 1, // partition mismatch
		"FGE5004": 1, // first rule lacks annotations.summary
	}
	for code, count := range want {
		if codes[code] != count {
			t.Fatalf("diagnostics codes = %v, want %s x%d", codes, code, count)
		}
	}
}

func TestFinishCountsSeverities(t *testing.T) {
	result := Result{Diagnostics: []diagnostic.Diagnostic{
		{Severity: diagnostic.SeverityError},
		{Severity: diagnostic.SeverityWarning},
		{Severity: diagnostic.SeverityInfo},
	}}
	got, err := finish(result, false)
	if err == nil {
		t.Fatal("finish(with error diagnostic) error = nil")
	}
	if got.Errors != 1 || got.Warnings != 1 || got.Success {
		t.Fatalf("result = %+v", got)
	}

	lenient, err := finish(Result{Diagnostics: []diagnostic.Diagnostic{{Severity: diagnostic.SeverityWarning}}}, false)
	if err != nil {
		t.Fatalf("finish(lenient warning) error = %v", err)
	}
	if !lenient.Success || lenient.Warnings != 1 {
		t.Fatalf("result = %+v", lenient)
	}

	clean, err := finish(Result{Diagnostics: []diagnostic.Diagnostic{{Severity: diagnostic.SeverityWarning}}}, true)
	if err == nil {
		t.Fatal("finish(strict warning) error = nil")
	}
	if clean.Success || clean.Warnings != 1 {
		t.Fatalf("result = %+v", clean)
	}
}
