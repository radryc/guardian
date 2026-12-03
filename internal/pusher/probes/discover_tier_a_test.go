package probes

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	assetdefs "github.com/radryc/guardian/internal/domain/assets"
	intentdomain "github.com/radryc/guardian/internal/domain/intent"
	partitiondomain "github.com/radryc/guardian/internal/domain/partition"
	statedomain "github.com/radryc/guardian/internal/domain/state"
	"github.com/radryc/guardian/internal/paths"
	memorystore "github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/pkg/guardianapi"
)

type errListStore struct {
	*memorystore.Store
	err error
}

func (s errListStore) ListDir(context.Context, string) ([]guardianapi.DirEntry, error) {
	return nil, s.err
}

type hookReadStore struct {
	*memorystore.Store
	hook func(string) error
}

func (s hookReadStore) ReadFile(ctx context.Context, logicalPath string) ([]byte, error) {
	if err := s.hook(logicalPath); err != nil {
		return nil, err
	}
	return s.Store.ReadFile(ctx, logicalPath)
}

type errorResolver struct{}

func (errorResolver) Resolve(context.Context, string) (string, error) {
	return "", fmt.Errorf("resolver unavailable")
}

func writeStore(t *testing.T, store *memorystore.Store, files map[string]string) {
	t.Helper()
	writes := make([]guardianapi.PathWrite, 0, len(files))
	for path, content := range files {
		writes = append(writes, guardianapi.PathWrite{LogicalPath: path, Content: []byte(content)})
	}
	if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{Writes: writes}); err != nil {
		t.Fatal(err)
	}
}

func TestPartitionProbePolicyOverridesTierA(t *testing.T) {
	runner := New(Config{
		Enabled: true, Interval: 30 * time.Second, Timeout: 3 * time.Second, Retries: 2,
		HTTPPaths: []string{"/healthz"}, TCPPorts: []int{80}, AllowExternal: false,
	})
	enabled := false
	retries := 0
	maxTargets := 7
	allowExternal := true
	policy := runner.partitionProbePolicy(partitiondomain.ProbeDefaults{
		Enabled:       &enabled,
		Interval:      "5s",
		Timeout:       "1s",
		Retries:       &retries,
		HTTPPaths:     []string{"/ready"},
		TCPPorts:      []int{443, 8080},
		MaxTargets:    &maxTargets,
		AllowExternal: &allowExternal,
	})
	if policy.Enabled || policy.Interval != 5*time.Second || policy.Timeout != time.Second || policy.Retries != 0 {
		t.Fatalf("policy = %+v", policy)
	}
	if len(policy.HTTPPaths) != 1 || policy.HTTPPaths[0] != "/ready" {
		t.Fatalf("http paths = %#v", policy.HTTPPaths)
	}
	if len(policy.TCPPorts) != 2 || policy.TCPPorts[1] != 8080 || policy.MaxTargets != 7 || !policy.AllowExternal {
		t.Fatalf("policy = %+v", policy)
	}

	// Invalid values fall back to the runner defaults.
	negative := -1
	policy = runner.partitionProbePolicy(partitiondomain.ProbeDefaults{
		Interval: "bogus", Timeout: "0s", Retries: &negative, MaxTargets: &maxTargets,
	})
	if policy.Interval != 30*time.Second || policy.Timeout != 3*time.Second || policy.Retries != 2 || policy.MaxTargets != 7 {
		t.Fatalf("fallback policy = %+v", policy)
	}
	zero := 0
	policy = runner.partitionProbePolicy(partitiondomain.ProbeDefaults{MaxTargets: &zero})
	if policy.MaxTargets != 0 {
		t.Fatalf("zero max targets should be ignored: %+v", policy)
	}
}

func TestDiscoverStorePartitionsTierA(t *testing.T) {
	store := memorystore.New()
	writeStore(t, store, map[string]string{
		paths.PartitionConfig("demo"): `apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: demo
spec:
  defaults:
    targetPusher: k8s-main
    probes:
      enabled: true
      interval: 5s
      timeout: 2s
      retries: 1
      httpPaths: [/ready]
      tcpPorts: [8080]
      maxTargets: 10
      allowExternal: true
`,
		paths.IntentManifest("demo", "api"): `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: api
spec:
  assets:
    - type: Compute
      name: app
      version: "1"
      properties:
        image: example/app:1
    - type: Probe
      name: health
      version: "1"
      properties:
        target: app
        type: http
        path: /ready
`,
		paths.IntentState("demo", "api"): `{"outputs":{"app.address":"127.0.0.1:8080"}}`,
		"/partitions/demo/intents/notes.txt": "ignored",
		"/partitions/demo/intents/broken.yaml": `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: broken
spec: [
`,
		paths.IntentManifest("demo", "other"): `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: other
spec:
  targetPusher: other-pusher
  assets:
    - type: Compute
      name: app
      version: "1"
      properties:
        image: example/app:1
`,
		paths.IntentState("demo", "other"): `{"outputs":{"app.address":"127.0.0.1:8080"}}`,
		paths.IntentManifest("demo", "nostate"): `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: nostate
spec:
  assets:
    - type: Compute
      name: app
      version: "1"
      properties:
        image: example/app:1
`,
		paths.PartitionConfig("disabled"): `apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: disabled
spec:
  defaults:
    targetPusher: k8s-main
    probes:
      enabled: false
`,
		paths.IntentManifest("disabled", "api"): `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: api
spec:
  assets:
    - type: Compute
      name: app
      version: "1"
      properties:
        image: example/app:1
`,
		paths.IntentState("disabled", "api"): `{"outputs":{"app.address":"127.0.0.1:8080"}}`,
		paths.PartitionConfig("badcfg"): `apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: badcfg
spec: [
`,
		paths.PartitionConfig("badstate"): `apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: badstate
spec:
  defaults:
    targetPusher: k8s-main
    probes:
      enabled: true
`,
		paths.IntentManifest("badstate", "api"): `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: api
spec:
  assets:
    - type: Compute
      name: app
      version: "1"
      properties:
        image: example/app:1
`,
		paths.IntentState("badstate", "api"): `not json`,
	})

	runner := New(Config{
		Enabled: true, Pusher: "k8s-main", Interval: 30 * time.Second, Timeout: 3 * time.Second,
		Retries: 2, HTTPPaths: []string{"/healthz"}, TCPPorts: []int{80}, Store: store,
	})
	targets, err := runner.discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 {
		t.Fatalf("targets = %#v", targets)
	}
	target := targets[0]
	if target.Asset != "app" || target.Mode != "explicit" || target.Type != "http" {
		t.Fatalf("target = %+v", target)
	}
	if target.Interval != 5*time.Second || target.Timeout != 2*time.Second || target.Retries != 1 {
		t.Fatalf("target policy = %+v", target)
	}
	if len(target.Paths) != 1 || target.Paths[0] != "/ready" {
		t.Fatalf("target paths = %#v", target.Paths)
	}
}

func TestDiscoverStoreErrorBranchesTierA(t *testing.T) {
	base := memorystore.New()
	runner := New(Config{Enabled: true, Pusher: "k8s-main", Store: errListStore{Store: base, err: os.ErrNotExist}})
	targets, err := runner.discover(context.Background())
	if err != nil || len(targets) != 0 {
		t.Fatalf("not-exist discover = %#v %v", targets, err)
	}
	runner.cfg.Store = errListStore{Store: base, err: errors.New("list failed")}
	if _, err := runner.discover(context.Background()); err == nil {
		t.Fatal("list error should propagate")
	}

	// A partition config read failure keeps the default policy and the
	// partition is still scanned.
	writeStore(t, base, map[string]string{
		paths.PartitionConfig("demo"): `apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: demo
spec:
  defaults:
    targetPusher: k8s-main
`,
		paths.IntentManifest("demo", "api"): `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: api
spec:
  targetPusher: k8s-main
  assets:
    - type: Compute
      name: app
      version: "1"
      properties:
        image: example/app:1
`,
		paths.IntentState("demo", "api"): `{"outputs":{"app.address":"127.0.0.1:8080"}}`,
	})
	runner = New(Config{
		Enabled: true, Pusher: "k8s-main", Interval: 30 * time.Second, Timeout: time.Second,
		HTTPPaths: []string{"/healthz"},
		Store: hookReadStore{Store: base, hook: func(logicalPath string) error {
			if strings.Contains(logicalPath, "config.yaml") {
				return errors.New("config unavailable")
			}
			return nil
		}},
	})
	targets, err = runner.discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].Mode != "auto" {
		t.Fatalf("targets = %#v", targets)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	runner = New(Config{Enabled: true, Pusher: "k8s-main", Store: base})
	if _, err := runner.discover(ctx); err == nil {
		t.Fatal("canceled discover should fail")
	}
}

func TestLoadIntentErrorsTierA(t *testing.T) {
	store := memorystore.New()
	writeStore(t, store, map[string]string{
		paths.IntentManifest("demo", "bad"):   "not a manifest",
		paths.IntentState("demo", "bad"):      "{}",
		paths.IntentState("demo", "badstate"): "not json",
	})
	runner := New(Config{Pusher: "k8s-main", Store: store})
	if _, err := runner.loadIntent(context.Background(), "demo", "bad"); err == nil {
		t.Fatal("invalid intent should fail")
	}
	if _, err := runner.loadIntent(context.Background(), "demo", "missing"); err == nil {
		t.Fatal("missing intent should fail")
	}
	if _, err := runner.loadIntentState(context.Background(), "demo", "badstate"); err == nil {
		t.Fatal("invalid state should fail")
	}
}

func TestFinalizeTargetsTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main"})
	targets := []Target{
		{ID: "a", Partition: "p", Intent: "i", Asset: "a", Name: "n", Type: "http", Service: "s"},
		{ID: "a", Partition: "p", Intent: "i", Asset: "a", Name: "n", Type: "http", Service: "s"},
		{Partition: "p", Intent: "i", Asset: "b", Name: "n", Type: "http", Service: "s"},
		{Partition: "p", Intent: "i", Asset: "b", Name: "n", Type: "http", Service: "s"},
	}
	if got := runner.finalizeTargets(targets); len(got) != 2 {
		t.Fatalf("dedupe = %#v", got)
	}

	runner.cfg.MaxTargets = 1
	if got := New(Config{Pusher: "k8s-main", MaxTargets: 1}).finalizeTargets([]Target{
		{ID: "a", Service: "a"}, {ID: "b", Service: "b"},
	}); len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("max targets = %#v", got)
	}

	sharded := New(Config{Pusher: "k8s-main", ShardIndex: 0, ShardCount: 2})
	var owned, unowned string
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		if sharded.ownsShard(id) {
			owned = id
		} else {
			unowned = id
		}
	}
	got := sharded.finalizeTargets([]Target{{ID: owned}, {ID: unowned}})
	if len(got) != 1 || got[0].ID != owned {
		t.Fatalf("shard filter = %#v", got)
	}
}

func TestExplicitProbePathsTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main", Timeout: 2 * time.Second})
	policy := probePolicy{
		Enabled: true, Interval: 30 * time.Second, Timeout: 2 * time.Second, Retries: 2,
		HTTPPaths: []string{"/healthz"}, TCPPorts: []int{80}, AllowExternal: true,
	}
	intent := &intentView{
		Partition: "demo",
		Name:      "api",
		Spec: intentdomain.IntentSpec{Assets: []intentdomain.AssetSpec{
			{Type: assetdomain.TypeCompute, Name: "app"},
			{Type: assetdomain.TypeCompute, Name: "bare"},
			{Type: assetdomain.TypeCompute, Name: "dnsasset"},
		}},
	}
	outputs := map[string]string{"app.address": "app:8080"}
	state := &statedomain.IntentState{Outputs: outputs}

	asset := assetdomain.Spec{Type: assetdomain.TypeProbe, Name: "health", Properties: map[string]any{
		"target": "app", "url": "https://explicit.example/health", "type": "https",
		"headers": map[string]any{"X-Api": "v"},
	}}
	target, managed, ok := runner.explicitProbe(context.Background(), intent, state, asset, outputs, policy)
	if !ok || !managed || target.URL != "https://explicit.example/health" || target.Type != "https" {
		t.Fatalf("explicit target = %+v managed=%v ok=%v", target, managed, ok)
	}
	if target.Interval != 30*time.Second || target.Timeout != 2*time.Second || target.Retries != 2 {
		t.Fatalf("explicit policy = %+v", target)
	}
	if target.Headers["X-Api"] != "v" {
		t.Fatalf("headers = %#v", target.Headers)
	}

	// Bare host:port URL becomes an address + port.
	asset = assetdomain.Spec{Type: assetdomain.TypeProbe, Name: "bare", Properties: map[string]any{
		"target": "bare", "url": "lb.example:8080",
	}}
	target, _, ok = runner.explicitProbe(context.Background(), intent, state, asset, outputs, policy)
	if !ok || target.URL != "" || target.Address != "lb.example:8080" || target.Port != 8080 {
		t.Fatalf("bare target = %+v", target)
	}

	// DNS probe with only a name resolves against the probe name.
	asset = assetdomain.Spec{Type: assetdomain.TypeProbe, Name: "dnsasset", Properties: map[string]any{
		"target": "dnsasset", "type": "dns", "name": "example.com",
	}}
	target, _, ok = runner.explicitProbe(context.Background(), intent, state, asset, outputs, policy)
	if !ok || target.Address != "example.com" || target.Type != "dns" {
		t.Fatalf("dns target = %+v ok=%v", target, ok)
	}

	// Wrong asset type / unknown spec type.
	if _, _, ok := runner.explicitProbe(context.Background(), intent, state, assetdomain.Spec{
		Type: assetdomain.TypeProbe, Name: "x", Properties: map[string]any{"type": []string{"bad"}},
	}, outputs, policy); ok {
		t.Fatal("malformed probe spec should not produce a target")
	}
	if _, _, ok := runner.explicitProbe(context.Background(), intent, state, assetdomain.Spec{
		Type: assetdomain.TypeProbe, Name: "x", Properties: map[string]any{"port": "not-a-number"},
	}, outputs, policy); ok {
		t.Fatal("non-object properties should not produce a target")
	}

	// Missing resolution and no explicit address never produces a target.
	asset = assetdomain.Spec{Type: assetdomain.TypeProbe, Name: "none", Properties: map[string]any{"target": "missing"}}
	if _, managed, ok := runner.explicitProbe(context.Background(), intent, state, asset, outputs, policy); ok || !managed {
		t.Fatalf("unresolved target managed=%v ok=%v", managed, ok)
	}

	// External targets are rejected unless allowed.
	restricted := policy
	restricted.AllowExternal = false
	asset = assetdomain.Spec{Type: assetdomain.TypeProbe, Name: "ext", Properties: map[string]any{"url": "https://external.example"}}
	if _, managed, ok := runner.explicitProbe(context.Background(), intent, state, asset, outputs, restricted); ok || !managed {
		t.Fatalf("external target managed=%v ok=%v", managed, ok)
	}

	// Journey without any resolvable endpoint is skipped.
	asset = assetdomain.Spec{Type: assetdomain.TypeProbe, Name: "journey", Properties: map[string]any{
		"target": "missing",
		"steps":  []any{map[string]any{"name": "s", "path": "/x"}},
	}}
	if _, _, ok := runner.explicitProbe(context.Background(), intent, state, asset, outputs, policy); ok {
		t.Fatal("unresolvable journey should not produce a target")
	}

	// Secret resolution failures degrade to no headers.
	failing := New(Config{Pusher: "k8s-main", Timeout: time.Second, Resolver: errorResolver{}})
	asset = assetdomain.Spec{Type: assetdomain.TypeProbe, Name: "secret", Properties: map[string]any{
		"target": "app", "headers": map[string]any{"Authorization": map[string]any{"secret_ref": "monofs-secret://demo/x"}},
	}}
	target, _, ok = failing.explicitProbe(context.Background(), intent, state, asset, outputs, policy)
	if !ok || target.Headers != nil {
		t.Fatalf("secret target = %+v ok=%v", target, ok)
	}
}

func TestBuildJourneyStepsTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main", Timeout: time.Second})
	insecure := true
	spec := &assetdefs.ProbeSpec{
		Target: "app",
		Steps: []assetdefs.ProbeStep{
			{Service: "svc", GRPCMethod: "Call"},
			{URL: "https://example.com/x"},
			{Address: "api", Port: 443},
			{Address: "api"},
			{},
			{Path: "/plain"},
			{Name: "insecure", Type: "https", InsecureSkipVerify: &insecure},
		},
	}
	base := Target{Partition: "demo", Intent: "api", Headers: map[string]string{"X-Base": "b"}, Timeout: time.Second}
	steps := runner.buildJourneySteps(context.Background(), spec, base, "http")
	if len(steps) != 7 {
		t.Fatalf("steps = %d", len(steps))
	}
	if steps[0].Type != "grpc" || steps[0].Method != "" || steps[0].Name != "step-1" {
		t.Fatalf("grpc step = %+v", steps[0])
	}
	if steps[1].Type != "https" || steps[1].Method != "GET" {
		t.Fatalf("url step = %+v", steps[1])
	}
	if steps[2].Type != "http" {
		t.Fatalf("base-typed step = %+v", steps[2])
	}
	if steps[3].Type != "http" {
		t.Fatalf("portless step = %+v", steps[3])
	}
	if steps[4].Type != "http" {
		t.Fatalf("default step = %+v", steps[4])
	}
	if steps[0].Headers["X-Base"] != "b" {
		t.Fatalf("inherited headers = %#v", steps[0].Headers)
	}
	if !steps[6].Insecure || steps[6].Type != "https" {
		t.Fatalf("insecure step = %+v", steps[6])
	}

	// A gRPC-typed base with no URL defaults to http, not the base type.
	steps = runner.buildJourneySteps(context.Background(), &assetdefs.ProbeSpec{Steps: []assetdefs.ProbeStep{{}}}, base, "grpc")
	if len(steps) != 1 || steps[0].Type != "http" {
		t.Fatalf("grpc base step = %+v", steps)
	}

	// Header resolution errors are logged and ignored.
	failing := New(Config{Pusher: "k8s-main", Timeout: time.Second, Resolver: errorResolver{}})
	steps = failing.buildJourneySteps(context.Background(), &assetdefs.ProbeSpec{Steps: []assetdefs.ProbeStep{{
		Headers:  map[string]any{"X": map[string]any{"secret_ref": "monofs-secret://demo/x"}},
		Metadata: map[string]any{"m": map[string]any{"secret_ref": "monofs-secret://demo/y"}},
	}}}, base, "http")
	if steps[0].Headers["X-Base"] != "b" || steps[0].Metadata != nil {
		t.Fatalf("resolved failure step = %+v", steps[0])
	}
}

func TestAutoprobeTargetsTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main"})
	intent := &intentView{Partition: "demo", Name: "api", Spec: intentdomain.IntentSpec{Assets: []intentdomain.AssetSpec{
		{Type: assetdomain.TypeCompute, Name: "app"},
	}}}
	policy := probePolicy{
		Enabled: true, Interval: time.Second, Timeout: time.Second, Retries: 1,
		HTTPPaths: []string{"/healthz"}, TCPPorts: []int{80, 0, -1},
	}

	targets := runner.autoprobeTargets(intent, "app", "url", "https://api.example", policy)
	if len(targets) != 1 || targets[0].Type != "https" || targets[0].URL != "https://api.example" {
		t.Fatalf("url targets = %#v", targets)
	}
	if targets[0].AssetType != "Compute" || targets[0].Mode != "auto" || targets[0].FullName == "" {
		t.Fatalf("url target = %+v", targets[0])
	}

	targets = runner.autoprobeTargets(intent, "app", "address", "db:5432", policy)
	if len(targets) != 1 || targets[0].Type != "tcp" || targets[0].Port != 5432 || targets[0].Address != "db:5432" {
		t.Fatalf("address targets = %#v", targets)
	}

	// Host-only TCP outputs expand to the configured TCP ports.
	targets = runner.autoprobeTargets(intent, "app", "address", "hostonly", policy)
	if len(targets) != 1 || targets[0].Port != 80 || !strings.HasSuffix(targets[0].Name, "-80") {
		t.Fatalf("tcp port targets = %#v", targets)
	}
	if targets[0].ID == "" {
		t.Fatal("expanded target has no ID")
	}

	targets = runner.autoprobeTargets(intent, "app", "dns_name", "hostonly", policy)
	if len(targets) != 1 || targets[0].Type != "http" || !strings.Contains(targets[0].Name, "dns_name") {
		t.Fatalf("dns targets = %#v", targets)
	}
	if got := runner.autoprobeTargets(intent, "app", "address", "  ", policy); got != nil {
		t.Fatalf("blank value targets = %#v", got)
	}
}

func TestDiscoverHelperFunctionsTierA(t *testing.T) {
	intent := &intentView{Partition: "p", Name: "i", Spec: intentdomain.IntentSpec{Assets: []intentdomain.AssetSpec{
		{Type: assetdomain.TypeCompute, Name: "app"},
	}}}
	if got := assetTypeFor(intent, "app"); got != "Compute" {
		t.Fatalf("assetTypeFor = %q", got)
	}
	if got := assetTypeFor(intent, "missing"); got != "" {
		t.Fatalf("assetTypeFor missing = %q", got)
	}
	if got := assetTypeFor(nil, "app"); got != "" {
		t.Fatalf("assetTypeFor nil = %q", got)
	}

	if got := inferProbeType("https://x", 0); got != "https" {
		t.Fatalf("infer https = %q", got)
	}
	if got := inferProbeType("http://x", 0); got != "http" {
		t.Fatalf("infer http = %q", got)
	}
	for port, want := range map[int]string{443: "https", 8080: "http", 4317: "grpc", 1234: "tcp"} {
		if got := inferProbeType("", port); got != want {
			t.Fatalf("infer port %d = %q, want %q", port, got, want)
		}
	}

	if got := portFromAddress("http://host:8080/x"); got != 8080 {
		t.Fatalf("portFromAddress url = %d", got)
	}
	if got := portFromAddress("host:9090"); got != 9090 {
		t.Fatalf("portFromAddress host = %d", got)
	}
	if got := portFromAddress("host"); got != 0 {
		t.Fatalf("portFromAddress missing = %d", got)
	}
	if got := portFromAddress("http://host"); got != 0 {
		t.Fatalf("portFromAddress scheme only = %d", got)
	}

	if got := targetValue(Target{URL: "http://x"}); got != "http://x" {
		t.Fatalf("targetValue url = %q", got)
	}
	if got := targetValue(Target{Name: "n"}); got != "n" {
		t.Fatalf("targetValue name = %q", got)
	}
	if got := targetValue(Target{Address: "a", Port: 80}); got != "a:80" {
		t.Fatalf("targetValue address = %q", got)
	}
	if got := targetValue(Target{Address: "a:80"}); got != "a:80" {
		t.Fatalf("targetValue address port = %q", got)
	}

	if parseDuration("", time.Second) != time.Second || parseDuration("bogus", time.Second) != time.Second {
		t.Fatal("parseDuration fallback")
	}
	if parseDuration("0s", time.Second) != time.Second || parseDuration("-1s", time.Second) != time.Second {
		t.Fatal("parseDuration non-positive fallback")
	}
	if parseDuration("2s", time.Second) != 2*time.Second {
		t.Fatal("parseDuration valid")
	}

	if copyAnyMap(nil) != nil || copyAnyMap(map[string]any{"a": 1})["a"] != 1 {
		t.Fatal("copyAnyMap")
	}
	if copyStringMap(nil) != nil || copyStringMap(map[string]string{"a": "b"})["a"] != "b" {
		t.Fatal("copyStringMap")
	}
	if mergeStringMaps(nil, nil) != nil {
		t.Fatal("mergeStringMaps nil")
	}
	if got := mergeStringMaps(map[string]string{"a": "1"}, map[string]string{"a": "2", "b": "3"}); got["a"] != "2" || got["b"] != "3" {
		t.Fatalf("mergeStringMaps = %#v", got)
	}

	spec := &assetdefs.ProbeSpec{URL: "http://explicit"}
	if got := resolveProbeAddress(spec, nil, "app"); got != "http://explicit" {
		t.Fatalf("resolve url = %q", got)
	}
	spec = &assetdefs.ProbeSpec{Address: "address"}
	if got := resolveProbeAddress(spec, nil, "app"); got != "address" {
		t.Fatalf("resolve address = %q", got)
	}
	spec = &assetdefs.ProbeSpec{Type: "tcp"}
	outputs := map[string]string{"app.endpoint": "ep:1", "app.url": "http://u", "app.address": "a:2"}
	if got := resolveProbeAddress(spec, outputs, "app"); got != "ep:1" {
		t.Fatalf("resolve tcp = %q", got)
	}
	spec = &assetdefs.ProbeSpec{Type: "http"}
	if got := resolveProbeAddress(spec, outputs, "app"); got != "http://u" {
		t.Fatalf("resolve http = %q", got)
	}
	if got := resolveProbeAddress(&assetdefs.ProbeSpec{}, nil, "app"); got != "" {
		t.Fatalf("resolve empty = %q", got)
	}

	if targetsHaveExplicitTarget := stepsHaveExplicitTarget([]assetdefs.ProbeStep{{URL: "http://x"}}); !targetsHaveExplicitTarget {
		t.Fatal("stepsHaveExplicitTarget url")
	}
	if stepsHaveExplicitTarget([]assetdefs.ProbeStep{{Path: "/x"}}) {
		t.Fatal("stepsHaveExplicitTarget should be false")
	}
}

func TestTargetsForIntentOutputsTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main"})
	intent := &intentView{Partition: "demo", Name: "api", Spec: intentdomain.IntentSpec{Assets: []intentdomain.AssetSpec{
		{Type: assetdomain.TypeCompute, Name: "app"},
		{Type: assetdomain.TypeCompute, Name: "managed"},
	}}}
	policy := probePolicy{Enabled: true, Interval: time.Second, Timeout: time.Second, HTTPPaths: []string{"/healthz"}}
	state := &statedomain.IntentState{Outputs: map[string]string{
		"app.address":   "app:8080",
		"app.port":      "8080",
		"nodot":         "x",
		"blank.address": "",
		"managed.url":   "http://managed:8080",
	}}
	// An explicit (disabled) probe still owns its asset, suppressing autoprobes.
	intent.Spec.Assets = append(intent.Spec.Assets, intentdomain.AssetSpec{
		Type: assetdomain.TypeProbe, Name: "owner", Properties: map[string]any{"target": "managed", "enabled": false},
	})
	targets := runner.targetsForIntent(context.Background(), intent, state, policy)
	if len(targets) != 1 || targets[0].Asset != "app" {
		t.Fatalf("targets = %#v", targets)
	}
}
