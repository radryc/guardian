package revisions

import (
	"strings"
	"testing"
	"time"
)

func TestPartitionRevisionProperties(t *testing.T) {
	t.Parallel()

	rev := PartitionRevision("cfg1", map[string]string{"a": "1", "b": "2"})
	if !strings.HasPrefix(rev, "part_") {
		t.Fatalf("revision %q lacks part_ prefix", rev)
	}
	if len(rev) != len("part_")+16 {
		t.Fatalf("revision %q has unexpected length %d", rev, len(rev))
	}
	if rev == PartitionRevision("cfg2", map[string]string{"a": "1", "b": "2"}) {
		t.Fatal("revision did not change with config version")
	}
	if rev == PartitionRevision("cfg1", map[string]string{"a": "1", "b": "3"}) {
		t.Fatal("revision did not change with intent versions")
	}
	if PartitionRevision("cfg1", nil) != PartitionRevision("cfg1", map[string]string{}) {
		t.Fatal("nil and empty intent maps should hash identically")
	}
}

func TestAssetVersionID(t *testing.T) {
	t.Parallel()

	spec := map[string]any{"type": "Compute", "cpu": 2}
	first := AssetVersionID("api", spec)
	second := AssetVersionID("api", spec)
	if first != second {
		t.Fatalf("AssetVersionID not deterministic: %q vs %q", first, second)
	}
	if !strings.HasPrefix(first, "asset_") || len(first) != len("asset_")+16 {
		t.Fatalf("unexpected asset version id %q", first)
	}
	if AssetVersionID("worker", spec) == first {
		t.Fatal("asset version id did not change with intent name")
	}
	if AssetVersionID("api", map[string]any{"type": "Compute", "cpu": 4}) == first {
		t.Fatal("asset version id did not change with spec")
	}
}

func TestDerivedAssetVersionAt(t *testing.T) {
	t.Parallel()

	if got := DerivedAssetVersionAt("", time.Now()); got != "" {
		t.Fatalf("empty id = %q", got)
	}
	if got := DerivedAssetVersionAt("asset_", time.Now()); got != "" {
		t.Fatalf("empty suffix = %q", got)
	}
	if got := DerivedAssetVersionAt("asset_abc123", time.Time{}); got != "release-abc123" {
		t.Fatalf("zero time = %q", got)
	}

	modified := time.Date(2026, 11, 29, 10, 30, 0, 0, time.UTC)
	got := DerivedAssetVersionAt("asset_abc123", modified)
	if got != "release-abc123-20261129-1030" {
		t.Fatalf("derived = %q", got)
	}
	if got := DerivedAssetVersionAt("custom", modified); got != "release-custom-20261129-1030" {
		t.Fatalf("non-asset id = %q", got)
	}
}

func TestDeploymentRevisionID(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 11, 29, 10, 30, 0, 0, time.UTC)
	first := DeploymentRevisionID("part_x", "intent_y", at)
	second := DeploymentRevisionID("part_x", "intent_y", at)
	if first != second {
		t.Fatalf("DeploymentRevisionID not deterministic: %q vs %q", first, second)
	}
	if !strings.HasPrefix(first, "dep_") || len(first) != len("dep_")+16 {
		t.Fatalf("unexpected deployment revision %q", first)
	}
	if DeploymentRevisionID("part_x", "intent_z", at) == first {
		t.Fatal("deployment revision did not change with intent version")
	}
	if DeploymentRevisionID("part_x", "intent_y", at.Add(time.Second)) == first {
		t.Fatal("deployment revision did not change with time")
	}
}

func TestIDConstructors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		prefix string
		newID  func() string
	}{
		{"ver", NewVersionID},
		{"task", NewTaskID},
		{"evt", NewEventID},
		{"corr", NewCorrelationID},
		{"batch", NewBatchRevisionID},
	}
	for _, tt := range tests {
		seen := make(map[string]struct{}, 100)
		for i := 0; i < 100; i++ {
			id := tt.newID()
			if !strings.HasPrefix(id, tt.prefix+"_") {
				t.Fatalf("id %q lacks prefix %q", id, tt.prefix)
			}
			if _, ok := seen[id]; ok {
				t.Fatalf("duplicate id %q", id)
			}
			seen[id] = struct{}{}
		}
	}
}
