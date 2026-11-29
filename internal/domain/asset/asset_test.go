package asset

import (
	"sort"
	"strings"
	"testing"
)

func TestNormalizeConfigFormat(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"":        "text",
		"  ":      "text",
		"text":    "text",
		"TXT":     "text",
		" yaml ":  "yaml",
		"yml":     "yaml",
		"JSON":    "json",
		"binary":  "binary",
		"BIN":     "binary",
		"toml":    "toml",
		"ini":     "ini",
		"cfg":     "cfg",
		"conf":    "cfg",
		"unknown": "unknown",
	}
	for in, want := range tests {
		if got := NormalizeConfigFormat(in); got != want {
			t.Fatalf("NormalizeConfigFormat(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsBinaryConfigFormat(t *testing.T) {
	t.Parallel()

	if !IsBinaryConfigFormat("BIN") {
		t.Fatal("BIN should be binary")
	}
	if !IsBinaryConfigFormat("binary") {
		t.Fatal("binary should be binary")
	}
	if IsBinaryConfigFormat("yaml") {
		t.Fatal("yaml should not be binary")
	}
}

func TestKnownTypes(t *testing.T) {
	t.Parallel()

	types := KnownTypes()
	if len(types) == 0 {
		t.Fatal("KnownTypes is empty")
	}
	seen := make(map[string]bool, len(types))
	for _, typ := range types {
		if typ == "" {
			t.Fatal("KnownTypes contains an empty type")
		}
		if seen[typ] {
			t.Fatalf("KnownTypes contains %q twice", typ)
		}
		seen[typ] = true
	}
	for _, want := range []string{TypeCompute, TypeConfig, TypeSecret, TypeK8sResource} {
		if !seen[want] {
			t.Fatalf("KnownTypes missing %q: %v", want, types)
		}
	}
	// Internal-only asset types are intentionally excluded.
	for _, excluded := range []string{TypeAWSResource, TypeObservedResource, TypeGeneratedStack} {
		if seen[excluded] {
			t.Fatalf("KnownTypes should not include internal type %q", excluded)
		}
	}

	sorted := append([]string(nil), types...)
	sort.Strings(sorted)
	if len(sorted) != len(types) {
		t.Fatal("KnownTypes length changed during sort")
	}
	if strings.Join(types, ",") != strings.Join(KnownTypes(), ",") {
		t.Fatal("KnownTypes is not stable between calls")
	}
}
