package probes

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
)

func TestConfigFromEnvTierA(t *testing.T) {
	t.Setenv("GUARDIAN_PROBES_ENABLED", "false")
	t.Setenv("GUARDIAN_PROBE_INTERVAL", "7s")
	t.Setenv("GUARDIAN_PROBE_DISCOVERY_INTERVAL", "9s")
	t.Setenv("GUARDIAN_PROBE_TIMEOUT", "4s")
	t.Setenv("GUARDIAN_PROBE_RETRIES", "3")
	t.Setenv("GUARDIAN_PROBE_CONCURRENCY", "2")
	t.Setenv("GUARDIAN_PROBE_MAX_TARGETS", "5")
	t.Setenv("GUARDIAN_PROBE_HISTORY_LIMIT", "6")
	t.Setenv("GUARDIAN_PROBE_ALLOW_EXTERNAL", "true")
	t.Setenv("GUARDIAN_PROBE_HTTP_PATHS", " /a , ,/b ")
	t.Setenv("GUARDIAN_PROBE_TCP_PORTS", "80, 443, bad, -1")
	t.Setenv("GUARDIAN_OTEL_HTTP_ENDPOINT", " http://collector:4318 ")

	cfg := ConfigFromEnv()
	if cfg.Enabled || cfg.Interval != 7*time.Second || cfg.DiscoveryInterval != 9*time.Second {
		t.Fatalf("cfg = %+v", cfg)
	}
	if cfg.Timeout != 4*time.Second || cfg.Retries != 3 || cfg.Concurrency != 2 || cfg.MaxTargets != 5 || cfg.HistoryLimit != 6 {
		t.Fatalf("numeric cfg = %+v", cfg)
	}
	if !cfg.AllowExternal {
		t.Fatalf("allow external = false")
	}
	if strings.Join(cfg.HTTPPaths, ",") != "/a,/b" {
		t.Fatalf("http paths = %#v", cfg.HTTPPaths)
	}
	if len(cfg.TCPPorts) != 2 || cfg.TCPPorts[0] != 80 || cfg.TCPPorts[1] != 443 {
		t.Fatalf("tcp ports = %#v", cfg.TCPPorts)
	}
	if cfg.OTLPEndpoint != "http://collector:4318" {
		t.Fatalf("otlp endpoint = %q", cfg.OTLPEndpoint)
	}
}

func TestConfigFromEnvDefaultsAndClampsTierA(t *testing.T) {
	for _, key := range []string{
		"GUARDIAN_PROBES_ENABLED", "GUARDIAN_PROBE_INTERVAL", "GUARDIAN_PROBE_DISCOVERY_INTERVAL",
		"GUARDIAN_PROBE_TIMEOUT", "GUARDIAN_PROBE_RETRIES", "GUARDIAN_PROBE_CONCURRENCY",
		"GUARDIAN_PROBE_MAX_TARGETS", "GUARDIAN_PROBE_HISTORY_LIMIT", "GUARDIAN_PROBE_ALLOW_EXTERNAL",
		"GUARDIAN_PROBE_HTTP_PATHS", "GUARDIAN_PROBE_TCP_PORTS", "GUARDIAN_OTEL_HTTP_ENDPOINT",
	} {
		t.Setenv(key, "")
	}
	cfg := ConfigFromEnv()
	if !cfg.Enabled || cfg.Interval != 30*time.Second || cfg.DiscoveryInterval != 60*time.Second {
		t.Fatalf("defaults = %+v", cfg)
	}
	if cfg.Timeout != 3*time.Second || cfg.Retries != 2 || cfg.Concurrency != 8 {
		t.Fatalf("defaults = %+v", cfg)
	}
	if cfg.MaxTargets != 200 || cfg.HistoryLimit != 20 || cfg.AllowExternal {
		t.Fatalf("defaults = %+v", cfg)
	}
	if len(cfg.HTTPPaths) != 5 || len(cfg.TCPPorts) != 3 {
		t.Fatalf("defaults paths = %#v ports = %#v", cfg.HTTPPaths, cfg.TCPPorts)
	}

	t.Setenv("GUARDIAN_PROBE_INTERVAL", "0s")
	t.Setenv("GUARDIAN_PROBE_DISCOVERY_INTERVAL", "-1s")
	t.Setenv("GUARDIAN_PROBE_TIMEOUT", "-2s")
	t.Setenv("GUARDIAN_PROBE_CONCURRENCY", "0")
	t.Setenv("GUARDIAN_PROBE_MAX_TARGETS", "0")
	t.Setenv("GUARDIAN_PROBE_HISTORY_LIMIT", "-1")
	cfg = ConfigFromEnv()
	if cfg.Interval != 30*time.Second || cfg.DiscoveryInterval != 60*time.Second || cfg.Timeout != 3*time.Second {
		t.Fatalf("clamped durations = %+v", cfg)
	}
	if cfg.Concurrency != 1 || cfg.MaxTargets != 200 || cfg.HistoryLimit != 0 {
		t.Fatalf("clamped numbers = %+v", cfg)
	}
}

func TestEnvHelpersTierA(t *testing.T) {
	t.Setenv("TA_BOOL", "not-a-bool")
	if !envBool("TA_BOOL", true) || envBool("TA_BOOL", false) {
		t.Fatal("envBool should fall back on parse error")
	}
	t.Setenv("TA_BOOL", "1")
	if !envBool("TA_BOOL", false) {
		t.Fatal("envBool should parse 1")
	}
	t.Setenv("TA_INT", "x")
	if envInt("TA_INT", 7) != 7 {
		t.Fatal("envInt should fall back")
	}
	t.Setenv("TA_INT", "9")
	if envInt("TA_INT", 7) != 9 {
		t.Fatal("envInt should parse")
	}
	t.Setenv("TA_DUR", "bogus")
	if envDuration("TA_DUR", time.Second) != time.Second {
		t.Fatal("envDuration should fall back")
	}
	t.Setenv("TA_DUR", "2m")
	if envDuration("TA_DUR", time.Second) != 2*time.Minute {
		t.Fatal("envDuration should parse")
	}
	t.Setenv("TA_LIST", " , ")
	if got := envList("TA_LIST", []string{"fallback"}); len(got) != 1 || got[0] != "fallback" {
		t.Fatalf("empty envList = %#v", got)
	}
	t.Setenv("TA_LIST", "a,, b ")
	if got := envList("TA_LIST", nil); strings.Join(got, ",") != "a,b" {
		t.Fatalf("envList = %#v", got)
	}
	t.Setenv("TA_INTS", "bad,0,-3")
	if got := envIntList("TA_INTS", []int{42}); len(got) != 1 || got[0] != 42 {
		t.Fatalf("envIntList fallback = %#v", got)
	}
	t.Setenv("TA_INTS", "1,2")
	if got := envIntList("TA_INTS", nil); len(got) != 2 || got[1] != 2 {
		t.Fatalf("envIntList = %#v", got)
	}
}

func TestRunDisabledAndUnconfiguredTierA(t *testing.T) {
	ctx := context.Background()
	if err := New(Config{Enabled: false, Pusher: "p"}).Run(ctx); err != nil {
		t.Fatalf("disabled Run = %v", err)
	}
	if err := New(Config{Enabled: true, Pusher: "p"}).Run(ctx); err != nil {
		t.Fatalf("storeless Run = %v", err)
	}
	if err := New(Config{Enabled: true}).Run(ctx); err != nil {
		t.Fatalf("pusherless Run = %v", err)
	}
}

func TestRunLoopAndCancelTierA(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	runner := New(Config{
		Enabled:           true,
		Pusher:            "k8s-main",
		Interval:          time.Hour,
		DiscoveryInterval: time.Hour,
		Timeout:           time.Second,
		Concurrency:       1,
		ExternalTargets: func(context.Context) ([]Target, error) {
			return []Target{{
				ID: "ext-1", Partition: "demo", Intent: "api", Asset: "app",
				Name: "auto-http", Type: "http", URL: server.URL, Interval: time.Hour,
			}}, nil
		},
	})
	discovered := make(chan struct{}, 1)
	runner.cfg.ExternalTargets = func(context.Context) ([]Target, error) {
		return nil, nil
	}
	runner.cfg.Store = nil
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runner.Run(ctx) }()
	runner.mu.Lock()
	runner.targets = nil
	runner.mu.Unlock()
	select {
	case discovered <- struct{}{}:
	default:
	}
	// Run refreshes synchronously before entering the ticker loop, so after a
	// short settle it is parked on ctx.Done.
	time.Sleep(100 * time.Millisecond)
	cancel()
	if err := <-done; err != context.Canceled {
		t.Fatalf("Run err = %v", err)
	}
	runner.closeTransports()
}

func TestRefreshPrunesAndReportsErrorsTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main", ShardCount: 1})
	runner.cfg.ExternalTargets = func(context.Context) ([]Target, error) {
		return nil, fmt.Errorf("boom")
	}
	runner.previous["gone"] = Result{ProbeID: "gone", Partition: "demo", Status: "up"}
	runner.lastRun["gone"] = time.Now()
	runner.history["gone"] = []Result{{ProbeID: "gone"}}
	runner.refresh(context.Background())
	if _, ok := runner.previous["gone"]; !ok {
		t.Fatal("refresh error should leave previous state intact")
	}

	runner.cfg.ExternalTargets = func(context.Context) ([]Target, error) {
		return []Target{{ID: "keep", Partition: "demo", Type: "http"}}, nil
	}
	runner.refresh(context.Background())
	if _, ok := runner.previous["gone"]; ok {
		t.Fatal("refresh should prune inactive probe state")
	}

	runner2 := New(Config{Pusher: "k8s-main"})
	runner2.targets = []Target{{ID: "stale"}}
	runner2.refresh(context.Background())
	if len(runner2.targets) != 0 {
		t.Fatalf("storeless refresh targets = %#v", runner2.targets)
	}
}

func TestRunDueHonoursIntervalsTierA(t *testing.T) {
	var hits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	runner := New(Config{Pusher: "k8s-main", Interval: time.Hour, Timeout: time.Second, Concurrency: 1})
	runner.targets = []Target{{
		ID: "t1", Partition: "demo", Intent: "api", Asset: "app", Name: "auto-http",
		Type: "http", URL: server.URL, Interval: time.Hour,
	}}
	runner.runDue(context.Background())
	runner.runDue(context.Background())
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("hits = %d, want 1", got)
	}
	if len(runner.Latest()) != 1 {
		t.Fatalf("latest = %#v", runner.Latest())
	}
}

func TestRunDueRecordsConsecutiveFailuresTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main", Timeout: 100 * time.Millisecond, Concurrency: 1})
	runner.targets = []Target{{
		ID: "t1", Partition: "demo", Intent: "api", Asset: "app", Name: "auto-http",
		Type: "http", Address: "127.0.0.1:1", Retries: 0, Interval: time.Millisecond,
	}}
	runner.runDue(context.Background())
	runner.lastRun = map[string]time.Time{}
	runner.runDue(context.Background())
	latest := runner.Latest()
	if len(latest) != 1 || latest[0].Success || latest[0].ConsecutiveFailures != 2 {
		t.Fatalf("latest = %#v", latest)
	}
	if runner.statusMap()["t1"] != "down" {
		t.Fatalf("status map = %#v", runner.statusMap())
	}
}

func TestRunDueEmptyAndCanceledTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main", Concurrency: 1})
	runner.runDue(context.Background())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	runner.targets = []Target{{ID: "t1", Type: "http", Address: "127.0.0.1:1", Interval: time.Millisecond}}
	runner.cfg.Concurrency = 1
	// The canceled context races with the free semaphore slot, so the run may
	// either skip or fail the probe; it must never block.
	runner.runDue(ctx)
}

func TestCloseTransportsReleasesIdleConnectionsTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main"})
	_ = runner.httpClient(false)
	_ = runner.httpClient(true)
	runner.closeTransports()
	if runner.httpSecure == nil || runner.httpInsecure == nil {
		t.Fatal("clients were not initialised")
	}
}

func TestProbeTCPTierA(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	if _, _, err := probeTCP(context.Background(), Target{Address: listener.Addr().String()}); err != nil {
		t.Fatalf("probeTCP listen address: %v", err)
	}
	if _, _, err := probeTCP(context.Background(), Target{URL: "tcp://" + listener.Addr().String()}); err != nil {
		t.Fatalf("probeTCP url: %v", err)
	}
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	var portNum int
	_, _ = fmt.Sscanf(port, "%d", &portNum)
	if _, _, err := probeTCP(context.Background(), Target{Address: host, Port: portNum}); err != nil {
		t.Fatalf("probeTCP port: %v", err)
	}
	if _, _, err := probeTCP(context.Background(), Target{Address: "127.0.0.1:1"}); err == nil {
		t.Fatal("probeTCP should fail on a closed port")
	}
	if _, _, err := probeTCP(context.Background(), Target{Address: "127.0.0.1"}); err == nil {
		t.Fatal("probeTCP should fail on default port")
	}
}

func TestProbeDNSTierA(t *testing.T) {
	if err := probeDNS(context.Background(), Target{}); err == nil {
		t.Fatal("empty dns probe should fail")
	}
	addresses, err := net.DefaultResolver.LookupHost(context.Background(), "localhost")
	if err != nil || len(addresses) == 0 {
		t.Skipf("localhost does not resolve: %v", err)
	}
	if err := probeDNS(context.Background(), Target{Address: "localhost"}); err != nil {
		t.Fatalf("dns localhost: %v", err)
	}
	if err := probeDNS(context.Background(), Target{Address: "localhost", ExpectIPs: addresses}); err != nil {
		t.Fatalf("dns expected ips: %v", err)
	}
	if err := probeDNS(context.Background(), Target{Address: "localhost", ExpectIPs: []string{"192.0.2.1"}}); err == nil {
		t.Fatal("dns should fail when no expected ip matches")
	}
	if err := probeDNS(context.Background(), Target{URL: "http://localhost:8080/x"}); err != nil {
		t.Fatalf("dns url: %v", err)
	}
}

func TestProbeTLSTierA(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	address := server.Listener.Addr().String()

	if err := probeTLS(context.Background(), Target{Address: address, Insecure: true}); err != nil {
		t.Fatalf("insecure tls: %v", err)
	}
	if err := probeTLS(context.Background(), Target{Address: address}); err == nil {
		t.Fatal("tls with an untrusted cert should fail")
	}
	if err := probeTLS(context.Background(), Target{URL: "https://" + address, Insecure: true}); err != nil {
		t.Fatalf("tls url: %v", err)
	}
	host, port, _ := net.SplitHostPort(address)
	var portNum int
	_, _ = fmt.Sscanf(port, "%d", &portNum)
	if err := probeTLS(context.Background(), Target{Address: host, Port: portNum, Insecure: true}); err != nil {
		t.Fatalf("tls with port: %v", err)
	}
	if err := probeTLS(context.Background(), Target{Address: "127.0.0.1"}); err == nil {
		t.Fatal("tls should fail on default port")
	}
}

func TestProbeOnceDispatchesTierA(t *testing.T) {
	runner := New(Config{Timeout: 50 * time.Millisecond, Concurrency: 1})
	if _, _, err := runner.probeOnce(context.Background(), Target{Type: "dns", Address: "localhost"}); err != nil {
		t.Fatalf("dns dispatch: %v", err)
	}
	if _, _, err := runner.probeOnce(context.Background(), Target{Type: "tls", Address: "127.0.0.1:1"}); err == nil {
		t.Fatal("tls dispatch should fail")
	}
	if _, _, err := runner.probeOnce(context.Background(), Target{Type: "TCP", Address: "127.0.0.1:1"}); err == nil {
		t.Fatal("tcp dispatch should fail")
	}
}

func TestExecuteSingleRetriesUntilSuccessTierA(t *testing.T) {
	var attempts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if atomic.AddInt32(&attempts, 1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	runner := New(Config{Pusher: "k8s-main", Timeout: time.Second, Concurrency: 1})
	target := Target{
		ID: "retry", Partition: "demo", Intent: "api", Asset: "app", Name: "auto-http",
		Type: "http", URL: server.URL, Retries: 1, Timeout: time.Second,
	}
	result := runner.execute(context.Background(), target)
	if !result.Success {
		t.Fatalf("result = %+v", result)
	}
	if got := atomic.LoadInt32(&attempts); got != 2 {
		t.Fatalf("attempts = %d", got)
	}
}

func TestExecuteSingleCanceledRetryTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main", Timeout: time.Second, Concurrency: 1})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	target := Target{
		ID: "cancel", Partition: "demo", Intent: "api", Asset: "app", Name: "auto-http",
		Type: "http", Address: "127.0.0.1:1", Retries: 3, Timeout: time.Second,
	}
	result := runner.execute(ctx, target)
	if result.Success || !strings.Contains(result.Error, "context canceled") {
		t.Fatalf("result = %+v", result)
	}
}

func TestExecuteHTTPBodyEncodingErrorTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main", Timeout: time.Second, Concurrency: 1})
	target := Target{
		ID: "bad-body", Type: "http", Address: "127.0.0.1:1", Body: func() {},
		ExpectStatus: []int{200}, Timeout: time.Second,
	}
	result := runner.execute(context.Background(), target)
	if result.Success {
		t.Fatalf("result = %+v", result)
	}
}

func TestHTTPHelpersTierA(t *testing.T) {
	if urlHasPath("http://%zz") {
		t.Fatal("invalid url should not report a path")
	}
	if urlHasPath("http://x/") || !urlHasPath("http://x/a") {
		t.Fatal("urlHasPath mismatch")
	}
	if got := httpURL(Target{}, "x"); got != "" {
		t.Fatalf("empty target httpURL = %q", got)
	}
	if got := httpURL(Target{Type: "https", Address: "host", Port: 8443}, "path"); got != "https://host:8443/path" {
		t.Fatalf("httpURL = %q", got)
	}
	if got := httpURL(Target{Address: "host:9090"}, ""); got != "http://host:9090/" {
		t.Fatalf("httpURL default path = %q", got)
	}
	if got := httpURL(Target{URL: "http://x/base", Path: "/p"}, "/next"); got != "http://x/next" {
		t.Fatalf("httpURL replaces path = %q", got)
	}
	if got := httpURL(Target{URL: "http://%zz"}, ""); got != "" {
		t.Fatalf("httpURL invalid = %q", got)
	}
	if !expectedStatus(204, nil) || expectedStatus(500, nil) {
		t.Fatal("default expectedStatus mismatch")
	}
	if !expectedStatus(418, []int{418}) || expectedStatus(200, []int{418}) {
		t.Fatal("explicit expectedStatus mismatch")
	}
	if firstNonNil(nil, nil) != nil {
		t.Fatal("firstNonNil nil")
	}
	if err := firstNonNil(nil, fmt.Errorf("x")); err == nil {
		t.Fatal("firstNonNil should return the first error")
	}
	if got := hostOnly("host:123"); got != "host" {
		t.Fatalf("hostOnly = %q", got)
	}
	if got := hostOnly("bare"); got != "bare" {
		t.Fatalf("hostOnly bare = %q", got)
	}
}

func TestSortHelpersTierA(t *testing.T) {
	base := Result{Service: "s", Partition: "p", Intent: "i", Asset: "a", Name: "n", Type: "http", Target: "t", Pusher: "x", ProbeID: "1"}
	if resultLess(base, base) {
		t.Fatal("identical results should not be less")
	}
	for _, other := range []Result{
		{Service: "t", Partition: "p", Intent: "i", Asset: "a", Name: "n", Type: "http", Target: "t", Pusher: "x", ProbeID: "1"},
		{Service: "s", Partition: "q", Intent: "i", Asset: "a", Name: "n", Type: "http", Target: "t", Pusher: "x", ProbeID: "1"},
		{Service: "s", Partition: "p", Intent: "j", Asset: "a", Name: "n", Type: "http", Target: "t", Pusher: "x", ProbeID: "1"},
		{Service: "s", Partition: "p", Intent: "i", Asset: "b", Name: "n", Type: "http", Target: "t", Pusher: "x", ProbeID: "1"},
		{Service: "s", Partition: "p", Intent: "i", Asset: "a", Name: "o", Type: "http", Target: "t", Pusher: "x", ProbeID: "1"},
		{Service: "s", Partition: "p", Intent: "i", Asset: "a", Name: "n", Type: "https", Target: "t", Pusher: "x", ProbeID: "1"},
		{Service: "s", Partition: "p", Intent: "i", Asset: "a", Name: "n", Type: "http", Target: "u", Pusher: "x", ProbeID: "1"},
		{Service: "s", Partition: "p", Intent: "i", Asset: "a", Name: "n", Type: "http", Target: "t", Pusher: "y", ProbeID: "1"},
		{Service: "s", Partition: "p", Intent: "i", Asset: "a", Name: "n", Type: "http", Target: "t", Pusher: "x", ProbeID: "2"},
	} {
		if !resultLess(base, other) {
			t.Fatalf("resultLess did not order %+v", other)
		}
	}

	targets := []Target{
		{ID: "b", Mode: "auto", Type: "tcp", Service: "s", Partition: "p", Intent: "i", Asset: "a", Name: "n"},
		{ID: "a", Mode: "auto", Type: "tcp", Service: "s", Partition: "p", Intent: "i", Asset: "a", Name: "n"},
	}
	sortTargets(targets)
	if targets[0].ID != "a" {
		t.Fatalf("sortTargets tiebreak = %+v", targets)
	}
	targets = []Target{
		{ID: "1", Mode: "auto", Type: "http", Service: "s", Partition: "p", Intent: "i", Asset: "b"},
		{ID: "2", Mode: "auto", Type: "http", Service: "s", Partition: "p", Intent: "i", Asset: "a"},
	}
	sortTargets(targets)
	if targets[0].ID != "2" {
		t.Fatalf("sortTargets asset order = %+v", targets)
	}
	targets = []Target{
		{ID: "1", Mode: "auto", Type: "http", Service: "s", Partition: "p", Intent: "i", Asset: "a", Name: "b"},
		{ID: "2", Mode: "auto", Type: "http", Service: "s", Partition: "p", Intent: "i", Asset: "a", Name: "a"},
	}
	sortTargets(targets)
	if targets[0].ID != "2" {
		t.Fatalf("sortTargets name order = %+v", targets)
	}
	targets = []Target{
		{ID: "1", Mode: "auto", Type: "http", Service: "s", Partition: "p", Intent: "i", Asset: "a", Name: "n"},
		{ID: "2", Mode: "auto", Type: "https", Service: "s", Partition: "p", Intent: "i", Asset: "a", Name: "n"},
	}
	sortTargets(targets)
	if targets[0].ID != "1" {
		t.Fatalf("sortTargets type order = %+v", targets)
	}
	targets = []Target{
		{ID: "1", Mode: "auto", Type: "http", Service: "s", Partition: "p", Intent: "i", Asset: "a", Name: "n", URL: "http://z"},
		{ID: "2", Mode: "auto", Type: "http", Service: "s", Partition: "p", Intent: "i", Asset: "a", Name: "n", URL: "http://a"},
	}
	sortTargets(targets)
	if targets[0].ID != "2" {
		t.Fatalf("sortTargets target order = %+v", targets)
	}

	if targetPriority(Target{Mode: "explicit"}) != 0 || targetPriority(Target{Type: "https"}) != 1 ||
		targetPriority(Target{Type: "grpc"}) != 2 || targetPriority(Target{Type: "tcp"}) != 3 {
		t.Fatal("targetPriority mismatch")
	}
}

func TestTelemetryHelpersTierA(t *testing.T) {
	cases := map[string]string{
		"":                                "",
		"http://collector:4317":           "http://collector:4318",
		"https://collector:4317":          "https://collector:4318",
		"http://collector:9999/":          "http://collector:9999",
		"collector:4317":                  "http://collector:4318",
		"collector":                       "http://collector:4318",
		"http://%zz":                      "",
		"http://[::1]:4317":               "http://[::1]:4318",
		"https://collector.example/path/": "https://collector.example/path",
	}
	for input, want := range cases {
		if got := HTTPEndpoint(input); got != want {
			t.Fatalf("HTTPEndpoint(%q) = %q, want %q", input, got, want)
		}
	}

	t.Setenv("GUARDIAN_OTEL_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://otlp:4317")
	if got := firstEnv("GUARDIAN_OTEL_ENDPOINT", "OTEL_EXPORTER_OTLP_ENDPOINT"); got != "http://otlp:4317" {
		t.Fatalf("firstEnv = %q", got)
	}
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	if got := firstEnv("GUARDIAN_OTEL_ENDPOINT", "OTEL_EXPORTER_OTLP_ENDPOINT"); got != "" {
		t.Fatalf("firstEnv empty = %q", got)
	}

	histogram := metricExponentialHistogram("h", "1", 2, 3, 1, []uint64{4, 5}, 9, 1.5, time.Unix(1, 0), nil)
	payload, _ := json.Marshal(histogram)
	for _, want := range []string{`"exponentialHistogram"`, `"scale":2`, `"zeroCount":"3"`, `"bucketCounts":["4","5"]`} {
		if !strings.Contains(string(payload), want) {
			t.Fatalf("exponential histogram missing %s: %s", want, payload)
		}
	}
	if metricTarget(" http://host:8080/x?y=1 ") != "host:8080" || metricTarget("host:80") != "host:80" {
		t.Fatal("metricTarget mismatch")
	}
	if timestampSeconds(time.Time{}) != 0 || timestampSeconds(time.Unix(5, 0)) != 5 {
		t.Fatal("timestampSeconds mismatch")
	}
	if spanStatus(true) != 1 || spanStatus(false) != 2 || boolFloat(true) != 1 || boolFloat(false) != 0 {
		t.Fatal("span/bool helpers mismatch")
	}
	if len(randomHex(4)) != 8 {
		t.Fatal("randomHex length")
	}
}

func TestOTELSendPathsTierA(t *testing.T) {
	if err := (*otelExporter)(nil).send(context.Background(), "/v1/metrics", map[string]any{}); err != nil {
		t.Fatalf("nil exporter send = %v", err)
	}
	if err := newOTELExporter("", "").send(context.Background(), "/v1/metrics", map[string]any{}); err != nil {
		t.Fatalf("empty endpoint send = %v", err)
	}
	exporter := &otelExporter{endpoint: "http://127.0.0.1:1", client: &http.Client{Timeout: 200 * time.Millisecond}}
	if err := exporter.send(context.Background(), "/v1/metrics", map[string]any{}); err == nil {
		t.Fatal("connection refused should error")
	}
	if err := exporter.send(context.Background(), "/v1/metrics", func() {}); err == nil {
		t.Fatal("unmarshalable payload should error")
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	exporter = &otelExporter{endpoint: server.URL, client: server.Client()}
	if err := exporter.send(context.Background(), "/v1/logs", map[string]any{}); err == nil {
		t.Fatal("5xx should error")
	}
}

func TestOTELExporterBearerToken(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()
	exporter := newOTELExporter(server.URL, "ingest-secret")
	if exporter.token != "ingest-secret" {
		t.Fatalf("token = %q", exporter.token)
	}
	if err := exporter.send(context.Background(), "/v1/metrics", map[string]any{}); err != nil {
		t.Fatalf("send: %v", err)
	}
	if gotAuth != "Bearer ingest-secret" {
		t.Fatalf("Authorization = %q, want Bearer ingest-secret", gotAuth)
	}
}

func TestOTELResourceVariantsTierA(t *testing.T) {
	resource := otelResource(Result{Service: "svc", Partition: "p", Intent: "i", Asset: "a"}, Config{})
	payload, _ := json.Marshal(resource)
	for _, want := range []string{`"stringValue":"local"`, `"stringValue":"external"`} {
		if !strings.Contains(string(payload), want) {
			t.Fatalf("resource missing %s: %s", want, payload)
		}
	}
	resource = otelResource(Result{
		Service: "svc", FullName: "svc", Partition: "p", Intent: "i", Asset: "a",
		AssetType: "Compute", Cluster: "c",
	}, Config{Provider: "gcp"})
	payload, _ = json.Marshal(resource)
	for _, want := range []string{`"stringValue":"managed"`, `"guardian.cluster"`, `"guardian.asset.type"`, `"guardian.service.truncated"`} {
		if !strings.Contains(string(payload), want) {
			t.Fatalf("resource missing %s: %s", want, payload)
		}
	}
}

func TestObserveProbeRunCountsTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main"})
	runs, failures, buckets, count, sum := runner.observeProbeRun(Result{ProbeID: "a", Success: true, DurationMs: 20000})
	if runs != 1 || failures != 0 || count != 1 || sum != 20 {
		t.Fatalf("first observe = %d %d %d %v", runs, failures, count, sum)
	}
	if len(buckets) != len(probeDurationBounds)+1 || buckets[len(buckets)-1] != 1 {
		t.Fatalf("buckets = %#v", buckets)
	}
	runs, failures, _, count, _ = runner.observeProbeRun(Result{ProbeID: "a", Success: false, DurationMs: 1})
	if runs != 2 || failures != 1 || count != 2 {
		t.Fatalf("second observe = %d %d %d", runs, failures, count)
	}

	fresh := &Runner{}
	if runs, _, _, _, _ := fresh.observeProbeRun(Result{ProbeID: "b"}); runs != 1 {
		t.Fatalf("fresh runner runs = %d", runs)
	}
}

func TestGRPCHelperFunctionsTierA(t *testing.T) {
	cache := newGRPCCache()
	if cache.get("missing") != nil {
		t.Fatal("unexpected cached files")
	}
	cache.set("k", nil)
	if cache.get("k") != nil {
		t.Fatal("nil files should not be cached")
	}
	var nilCache *grpcDescriptorCache
	if nilCache.get("k") != nil {
		t.Fatal("nil cache get")
	}
	nilCache.set("k", nil)

	if expectedGRPCCode(codes.OK, nil) != true || expectedGRPCCode(codes.Unavailable, nil) != false {
		t.Fatal("default grpc code expectation")
	}
	if !expectedGRPCCode(codes.Unimplemented, []int{12}) || expectedGRPCCode(codes.OK, []int{12}) {
		t.Fatal("explicit grpc code expectation")
	}

	header := metadata.New(map[string]string{"x-header": "h"})
	trailer := metadata.New(map[string]string{"x-trailer": "t"})
	getter := metadataGetter(header, trailer)
	if value, ok := getter("X-Header"); !ok || value != "h" {
		t.Fatalf("header getter = %q %v", value, ok)
	}
	if value, ok := getter("x-trailer"); !ok || value != "t" {
		t.Fatalf("trailer getter = %q %v", value, ok)
	}
	if _, ok := getter("missing"); ok {
		t.Fatal("missing metadata should not resolve")
	}

	ctx := context.Background()
	unchanged, err := metadataContext(ctx, nil, newJourneyVars(Target{}))
	if err != nil || unchanged != ctx {
		t.Fatalf("empty metadata context = %v %v", unchanged, err)
	}
	withMeta, err := metadataContext(ctx, map[string]string{" X-Key ": "v"}, newJourneyVars(Target{}))
	if err != nil {
		t.Fatal(err)
	}
	md, ok := metadata.FromOutgoingContext(withMeta)
	if !ok || md.Get("x-key")[0] != "v" {
		t.Fatalf("outgoing metadata = %#v", md)
	}
	if _, err := metadataContext(ctx, map[string]string{"x": "${missing}"}, newJourneyVars(Target{})); err == nil {
		t.Fatal("metadata expansion error expected")
	}
}

func TestResolveGRPCTargetTierA(t *testing.T) {
	vars := newJourneyVars(Target{URL: "http://base:1234"})
	cases := []struct {
		name     string
		base     Target
		step     Step
		wantAddr string
		wantTLS  bool
		wantErr  bool
	}{
		{name: "url with https", step: Step{URL: "https://example.com:443/svc"}, wantAddr: "example.com:443", wantTLS: true},
		{name: "grpcs scheme", step: Step{URL: "grpcs://example.com"}, wantAddr: "example.com:443", wantTLS: true},
		{name: "http scheme", step: Step{URL: "http://example.com:9090"}, wantAddr: "example.com:9090"},
		{name: "grpc scheme", step: Step{URL: "grpc://example.com"}, wantAddr: "example.com:80"},
		{name: "bare host port", step: Step{URL: "example.com:8080"}, wantAddr: "example.com:8080"},
		{name: "address with base port", base: Target{Address: "10.0.0.1", Port: 50051}, wantAddr: "10.0.0.1:50051"},
		{name: "ipv6 brackets", step: Step{Address: "[::1]"}, wantAddr: "[::1]:80"},
		{name: "existing tls port", step: Step{Address: "example.com:443"}, wantAddr: "example.com:443", wantTLS: true},
		{name: "base url", base: Target{URL: "https://example.com"}, wantAddr: "example.com:443", wantTLS: true},
		{name: "missing", wantErr: true},
		{name: "expand error", step: Step{URL: "${missing}"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveGRPCTarget(tc.base, tc.step, vars)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.address != tc.wantAddr || got.tls != tc.wantTLS {
				t.Fatalf("target = %+v, want addr=%s tls=%v", got, tc.wantAddr, tc.wantTLS)
			}
		})
	}
}

func TestGRPCHealthStatusPathsTierA(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	healthServer := health.NewServer()
	healthServer.SetServingStatus("svc", healthpb.HealthCheckResponse_NOT_SERVING)
	healthpb.RegisterHealthServer(server, healthServer)
	go func() { _ = server.Serve(listener) }()
	defer server.Stop()

	runner := New(Config{Pusher: "k8s-main", Timeout: time.Second})
	down, err := runner.runGRPCStep(context.Background(), Target{Address: listener.Addr().String()}, Step{
		Type: "grpc", Service: "svc",
	}, newJourneyState(Target{}))
	if err == nil || !strings.Contains(err.Error(), "NOT_SERVING") {
		t.Fatalf("not serving error = %v (%+v)", err, down)
	}

	// No health service registered: expect an unimplemented status explicitly.
	plainListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	plain := grpc.NewServer()
	go func() { _ = plain.Serve(plainListener) }()
	defer plain.Stop()

	expected, err := runner.runGRPCStep(context.Background(), Target{Address: plainListener.Addr().String()}, Step{
		Type: "grpc", ExpectStatus: []int{int(codes.Unimplemented)},
	}, newJourneyState(Target{}))
	if err != nil {
		t.Fatalf("expected unimplemented to satisfy expectation: %v", err)
	}
	if expected.Code != codes.Unimplemented {
		t.Fatalf("code = %v", expected.Code)
	}
}

func TestResolveGRPCMethodReflectionErrorTierA(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	plain := grpc.NewServer()
	go func() { _ = plain.Serve(listener) }()
	defer plain.Stop()

	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := resolveGRPCMethod(context.Background(), conn, listener.Addr().String(), "x.Service", "Method", newGRPCCache()); err == nil {
		t.Fatal("reflection without a reflection server should fail")
	}
}

func TestHTTPClientConcurrencyTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main"})
	var wg sync.WaitGroup
	clients := make([]*http.Client, 8)
	for i := range clients {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			clients[idx] = runner.httpClient(idx%2 == 0)
		}(i)
	}
	wg.Wait()
	for i := 1; i < len(clients); i++ {
		if (i%2 == 0) != (clients[i] == clients[0]) {
			t.Fatal("httpClient did not return stable instances")
		}
	}
}
