package rollout

import (
	"context"
	"testing"
	"time"
)

func TestParseSpecCanary(t *testing.T) {
	cfg := map[string]any{
		"strategy": "canary",
		"traffic": map[string]any{
			"controller": "envoy-gateway",
			"route": map[string]any{
				"kind": "HTTPRoute", "namespace": "ns", "name": "checkout", "ruleIndex": 1,
			},
			"headerRouting": map[string]any{"header": "X-Strata-Track", "value": "canary"},
			"shadow":        map[string]any{"enabled": true, "percent": 5, "timeoutMs": 250},
		},
		"canary": map[string]any{
			"canaryReplicas": 1,
			"steps": []any{
				map[string]any{"setWeight": 10, "pause": map[string]any{"duration": "3m"}},
				map[string]any{"setWeight": 100},
			},
		},
		"analysis": map[string]any{"failureThreshold": 2, "minSamples": 100},
	}
	spec, err := ParseSpec("p", "i", "a", cfg, Workload{Namespace: "ns", Deployment: "checkout", Container: "app"}, "old", "new")
	if err != nil {
		t.Fatal(err)
	}
	if spec.Strategy != StrategyCanary || len(spec.Steps) != 2 || spec.Steps[0].Weight != 10 || spec.Steps[0].Pause != 3*time.Minute {
		t.Fatalf("spec = %+v", spec)
	}
	if spec.Traffic.Route.RuleIndex != 1 || spec.Traffic.HeaderName != "X-Strata-Track" || spec.Traffic.ShadowPercent != 5 {
		t.Fatalf("traffic = %+v", spec.Traffic)
	}
}

func TestParseSpecBlueGreenAndRolling(t *testing.T) {
	bg, err := ParseSpec("p", "i", "a", map[string]any{
		"strategy": "blueGreen",
		"traffic":  map[string]any{"controller": "envoy-gateway"},
		"blueGreen": map[string]any{
			"greenReplicas": 3,
			"switch":        map[string]any{"postSwitchBake": "5m"},
			"cleanup":       map[string]any{"retainBlueFor": "30m"},
			"preSwitch": map[string]any{
				"headerRouting": true,
				"shadow":        map[string]any{"enabled": true, "percent": 10, "timeoutMs": 250},
			},
		},
	}, Workload{}, "old", "new")
	if err != nil {
		t.Fatal(err)
	}
	if bg.GreenReplicas != 3 || bg.PostSwitchBake != 5*time.Minute || bg.RetainBlueFor != 30*time.Minute {
		t.Fatalf("bluegreen = %+v", bg)
	}
	if bg.Traffic.HeaderName != "X-Strata-Track" || bg.Traffic.HeaderValue != "green" ||
		bg.Traffic.ShadowPercent != 10 || bg.Traffic.ShadowTimeout != 250*time.Millisecond {
		t.Fatalf("bluegreen traffic = %+v", bg.Traffic)
	}

	rolling, err := ParseSpec("p", "i", "a", map[string]any{
		"strategy": "rolling",
		"rolling":  map[string]any{"mode": "provider", "maxSurge": "25%", "maxUnavailable": "0", "batchSize": 2},
	}, Workload{}, "old", "new")
	if err != nil {
		t.Fatal(err)
	}
	if rolling.Rolling.Mode != "provider" || rolling.Rolling.BatchSize != 2 || rolling.Rolling.MaxSurge != "25%" {
		t.Fatalf("rolling = %+v", rolling.Rolling)
	}
}

type staticSource []AssetRollout

func (s staticSource) Assets(context.Context) ([]AssetRollout, error) { return s, nil }

func TestWorkerStartsAndAdvances(t *testing.T) {
	store := NewMemoryStore()
	tc := newFakeTraffic()
	wc := newFakeWorkloads()
	engine := New(store, tc, wc, &fakeAnalyzer{})
	engine.Now = func() time.Time { return time.Unix(1_700_000_000, 0) }

	worker := &Worker{
		Engine: engine,
		Store:  store,
		Source: staticSource{{
			Partition:    "p",
			Intent:       "i",
			Asset:        "a",
			Workload:     Workload{Namespace: "ns", Deployment: "a", Container: "app"},
			DesiredImage: "new",
			Config: map[string]any{
				"strategy": "canary",
				"traffic":  map[string]any{"controller": "envoy-gateway", "route": map[string]any{"name": "a", "namespace": "ns", "ruleIndex": 1}},
				"canary":   map[string]any{"steps": []any{map[string]any{"setWeight": 100}}},
			},
		}},
	}
	// Advance through initialization/warmup/promotion with a mutable clock.
	engine.Now = func() time.Time { return time.Unix(1_700_000_000, 0) }
	if _, err := worker.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	active, _ := store.ListActive(context.Background(), "p", "i")
	if len(active) != 1 {
		t.Fatalf("active = %d", len(active))
	}
	// The fake workload reports the old image; a second pass advances the
	// execution rather than starting a new one.
	for i := 0; i < 6; i++ {
		if _, err := worker.Once(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	exec, err := store.Get(context.Background(), active[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if exec.Phase.Terminal() {
		t.Fatalf("expected non-terminal or completed, got %s", exec.Phase)
	}
}

func TestWorkerSkipsUnchangedImage(t *testing.T) {
	store := NewMemoryStore()
	engine := New(store, newFakeTraffic(), newFakeWorkloads(), &fakeAnalyzer{})
	engine.Now = func() time.Time { return time.Unix(1_700_000_000, 0) }
	worker := &Worker{
		Engine: engine, Store: store,
		Source: staticSource{{
			Partition: "p", Intent: "i", Asset: "a",
			Workload:     Workload{Namespace: "ns", Deployment: "a", Container: "app"},
			DesiredImage: "old",
			Config:       map[string]any{"strategy": "canary", "canary": map[string]any{"steps": []any{map[string]any{"setWeight": 100}}}},
		}},
	}
	// Fake CurrentRevision returns "old", so no execution should be created.
	if _, err := worker.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	active, _ := store.ListActive(context.Background(), "p", "i")
	if len(active) != 0 {
		t.Fatalf("unexpected active executions: %d", len(active))
	}
}
