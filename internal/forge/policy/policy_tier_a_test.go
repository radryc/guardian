package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/radryc/guardian/internal/bundle"
	intentdomain "github.com/radryc/guardian/internal/domain/intent"
)

func TestLoadEdgeCases(t *testing.T) {
	if _, found, err := Load(filepath.Join(t.TempDir(), "missing.yaml")); err != nil || found {
		t.Fatalf("Load(missing) = %v, %v", found, err)
	}

	dir := t.TempDir()
	if _, _, err := Load(dir); err == nil {
		t.Fatal("Load(directory) error = nil, want read error")
	}

	bad := filepath.Join(t.TempDir(), "policy.yaml")
	if err := os.WriteFile(bad, []byte("version: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(bad); err == nil {
		t.Fatal("Load(invalid yaml) error = nil")
	}

	noVersion := filepath.Join(t.TempDir(), "policy.yaml")
	if err := os.WriteFile(noVersion, []byte("allowedPushers: [k8s-main]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, found, err := Load(noVersion)
	if err != nil || !found {
		t.Fatalf("Load(no version) = %v, %v", found, err)
	}
	if loaded.Version != 1 {
		t.Fatalf("Version = %d, want 1", loaded.Version)
	}
}

func TestCheckLoadError(t *testing.T) {
	if _, err := Check(nil, t.TempDir()); err == nil {
		t.Fatal("Check() error = nil, want load error")
	}
}

func TestCheckReportsBundleLoadErrors(t *testing.T) {
	root, _ := setup(t, `version: 1
require:
  labels: [role]
`)
	list, err := Check([]string{filepath.Join(root, "does-not-exist")}, PathFor(root))
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if len(list) != 1 || list[0].Code != "FGE4000" {
		t.Fatalf("diagnostics = %+v, want FGE4000", list)
	}
}

func TestCheckSkipsWorkWithoutPolicy(t *testing.T) {
	_, dir := setup(t, "")
	list, err := Check([]string{dir}, PathFor(t.TempDir()))
	if err != nil || len(list) != 0 {
		t.Fatalf("Check(no policy) = %+v, %v", list, err)
	}
}

func testBundle() *bundle.Bundle {
	return &bundle.Bundle{
		PartitionName: "demo",
		ConfigContent: []byte(`apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: demo
  labels:
    role: web
spec:
  deletionPolicy: orphan
  reconciliation:
    mode: auto
    interval: 30s
  labels:
    team: core
`),
		ManagedFiles: map[string][]byte{
			"/partitions/demo/alerts/health.yaml": []byte("version: 1\n"),
		},
		IntentManifests: map[string]*intentdomain.Intent{
			"api": {
				Metadata: intentdomain.Metadata{Name: "api"},
				Spec: intentdomain.IntentSpec{
					TargetPusher: "k8s-main",
					Assets: []intentdomain.AssetSpec{
						{
							Type: "Compute",
							Name: "web",
							Properties: map[string]any{
								"image":    "ghcr.io/acme/api:latest",
								"replicas": int64(5),
							},
						},
						{
							Type: "Probe",
							Name: "web-probe",
							Properties: map[string]any{
								"target": "web",
							},
						},
						{
							Type: "Config",
							Name: "cfg",
							Properties: map[string]any{
								"replicas": float64(4),
							},
						},
						{
							Type: "Secret",
							Name: "seeded",
							Properties: map[string]any{
								"image":    "exact:1",
								"replicas": "9",
							},
						},
					},
				},
			},
		},
	}
}

func TestEvaluateAllGuardrails(t *testing.T) {
	policy := &Policy{
		AllowedPushers: []string{"other-pusher"},
	}
	policy.Require.Labels = []string{"role", "team"}
	policy.Require.AlertsFor = []string{"Compute"}
	policy.Require.ProbesFor = []string{"Compute"}
	policy.Limits.Replicas = 2
	policy.Deny.AssetTypes = []string{"Config"}
	policy.Deny.Images = []string{"*:latest", "exact:1"}

	out := evaluate(policy, testBundle())
	if len(out) == 0 {
		t.Fatal("evaluate() returned no diagnostics")
	}
	messages := make([]string, 0, len(out))
	for _, d := range out {
		if d.Code != "FGE4001" {
			t.Fatalf("unexpected code %q", d.Code)
		}
		messages = append(messages, d.Message)
	}
	joined := strings.Join(messages, "\n")
	for _, want := range []string{
		"outside allowedPushers",
		`type "Config" is denied`,
		`image "ghcr.io/acme/api:latest" is denied`,
		`image "exact:1" is denied`,
		"replicas 5 exceeds limit 2",
		"replicas 4 exceeds limit 2",
		"replicas 9 exceeds limit 2",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in diagnostics:\n%s", want, joined)
		}
	}
	// The Probe targets web, so no probesFor violation for web.
	if strings.Contains(joined, `asset "web" type "Compute" requires a Probe`) {
		t.Fatalf("unexpected probesFor violation:\n%s", joined)
	}
}

func TestEvaluateRequiresLabelsAndAlerts(t *testing.T) {
	policy := &Policy{}
	policy.Require.Labels = []string{"role", "team"}
	policy.Require.AlertsFor = []string{"Compute"}

	b := &bundle.Bundle{PartitionName: "demo"}
	out := evaluate(policy, b)
	joined := ""
	for _, d := range out {
		joined += d.Message + "\n"
	}
	if !strings.Contains(joined, `missing required label "role"`) {
		t.Fatalf("missing label diagnostic:\n%s", joined)
	}
	if !strings.Contains(joined, "no alert files") {
		t.Fatalf("missing alerts diagnostic:\n%s", joined)
	}
}

func TestEvaluateProbesForViolation(t *testing.T) {
	policy := &Policy{}
	policy.Require.ProbesFor = []string{"Compute"}
	out := evaluate(policy, testBundleWithoutProbe())
	if len(out) != 1 {
		t.Fatalf("diagnostics = %+v, want one probesFor violation", out)
	}
	if !strings.Contains(out[0].Message, "requires a Probe targeting it") {
		t.Fatalf("message = %q", out[0].Message)
	}
}

func testBundleWithoutProbe() *bundle.Bundle {
	return &bundle.Bundle{
		PartitionName: "demo",
		IntentManifests: map[string]*intentdomain.Intent{
			"api": {
				Metadata: intentdomain.Metadata{Name: "api"},
				Spec: intentdomain.IntentSpec{
					TargetPusher: "k8s-main",
					Assets: []intentdomain.AssetSpec{
						{Type: "Compute", Name: "web", Properties: map[string]any{}},
					},
				},
			},
		},
	}
}

func TestCheckSecretsVariants(t *testing.T) {
	policy := &Policy{}
	policy.Require.SecretRefs = true
	b := &bundle.Bundle{
		PartitionName: "demo",
		IntentManifests: map[string]*intentdomain.Intent{
			"api": {
				Metadata: intentdomain.Metadata{Name: "api"},
				Spec: intentdomain.IntentSpec{
					Assets: []intentdomain.AssetSpec{{
						Type: "Compute",
						Name: "web",
						Properties: map[string]any{
							"env": map[string]any{
								"API_TOKEN":   map[string]any{"secret_ref": ""},
								"DB_PASSWORD": map[string]any{"secret_ref": "k8s:db"},
								"PLAIN":       "inline",
								"API_SECRET":  "inline",
								"SAFE_VALUE":  "public",
							},
						},
					}},
				},
			},
		},
	}
	out := evaluate(policy, b)
	if len(out) != 2 {
		t.Fatalf("diagnostics = %+v, want 2 secret violations", out)
	}
	for _, d := range out {
		if d.Code != "FGE6001" {
			t.Fatalf("code = %q, want FGE6001", d.Code)
		}
	}
}

func TestImageMatches(t *testing.T) {
	tests := []struct {
		pattern string
		image   string
		want    bool
	}{
		{"", "ghcr.io/acme/api:1", false},
		{"  ", "ghcr.io/acme/api:1", false},
		{"*:latest", "ghcr.io/acme/api:latest", true},
		{"*:latest", "ghcr.io/acme/api:1", false},
		{"exact:1", "exact:1", true},
		{"exact:1", "exact:2", false},
	}
	for _, tt := range tests {
		if got := imageMatches(tt.pattern, tt.image); got != tt.want {
			t.Errorf("imageMatches(%q, %q) = %v, want %v", tt.pattern, tt.image, got, tt.want)
		}
	}
}

func TestIntProperty(t *testing.T) {
	tests := []struct {
		value any
		want  int
	}{
		{int(3), 3},
		{int64(4), 4},
		{float64(5.9), 5},
		{"6", 6},
		{"not-a-number", 0},
		{nil, 0},
	}
	for _, tt := range tests {
		if got := intProperty(tt.value); got != tt.want {
			t.Errorf("intProperty(%v) = %d, want %d", tt.value, got, tt.want)
		}
	}
}

func TestSensitiveKey(t *testing.T) {
	for _, key := range []string{"API_TOKEN", "db_password", "SECRET", "api_key", "PRIVATE_KEY"} {
		if !sensitiveKey(key) {
			t.Errorf("sensitiveKey(%q) = false, want true", key)
		}
	}
	for _, key := range []string{"IMAGE", "REPLICAS"} {
		if sensitiveKey(key) {
			t.Errorf("sensitiveKey(%q) = true, want false", key)
		}
	}
}

func TestPathFor(t *testing.T) {
	if got := PathFor("/repo"); got != filepath.Join("/repo", ".forge", "policy.yaml") {
		t.Fatalf("PathFor() = %q", got)
	}
}
