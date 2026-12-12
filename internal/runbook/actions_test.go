package runbook

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestProbeRun(t *testing.T) {
	var hits int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits <= 2 && r.Header.Get("X-Trace") != "abc" {
			t.Errorf("header = %q", r.Header.Get("X-Trace"))
		}
		if hits == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	out, err := ProbeRun(context.Background(), server.Client(), map[string]string{
		"url": server.URL, "expectStatus": "200,204", "retries": "1", "header.X-Trace": "abc",
	})
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if hits != 2 || !strings.Contains(out, "status=200") {
		t.Fatalf("hits=%d out=%s", hits, out)
	}

	if _, err := ProbeRun(context.Background(), server.Client(), map[string]string{"url": server.URL, "expectStatus": "500"}); err == nil {
		t.Fatal("expected status mismatch")
	}
	if _, err := ProbeRun(context.Background(), server.Client(), map[string]string{"url": server.URL, "maxLatency": "1ns"}); err == nil {
		t.Fatal("expected latency failure")
	}
	if _, err := ProbeRun(context.Background(), server.Client(), map[string]string{"url": server.URL, "retries": "99"}); err == nil {
		t.Fatal("expected retry validation failure")
	}
	if _, err := ProbeRun(context.Background(), server.Client(), map[string]string{}); err == nil {
		t.Fatal("expected url validation failure")
	}
}

func TestKestrelIssue(t *testing.T) {
	var payload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("authorization = %q", got)
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	out, err := KestrelIssue(context.Background(), server.Client(), map[string]string{
		"url": server.URL, "title": "Run failed", "severity": "critical",
		"tags": "runbook, api", "runId": "run-1",
	}, "secret")
	if err != nil {
		t.Fatalf("kestrel: %v", err)
	}
	if !strings.Contains(out, "201") {
		t.Fatalf("out = %s", out)
	}
	if payload["title"] != "Run failed" || payload["severity"] != "critical" || payload["runId"] != "run-1" {
		t.Fatalf("payload = %+v", payload)
	}
	if tags, _ := payload["tags"].([]any); len(tags) != 2 {
		t.Fatalf("tags = %#v", payload["tags"])
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusBadRequest)
	}))
	defer failing.Close()
	if _, err := KestrelIssue(context.Background(), failing.Client(), map[string]string{"url": failing.URL}, ""); err == nil {
		t.Fatal("expected kestrel failure")
	}
	if _, err := KestrelIssue(context.Background(), server.Client(), map[string]string{"url": server.URL, "severity": "panic"}, ""); err == nil {
		t.Fatal("expected severity validation")
	}
}

func TestParseOptionalDuration(t *testing.T) {
	if _, err := parseOptionalDuration("-1s"); err == nil {
		t.Fatal("negative duration should fail")
	}
	if duration, err := parseOptionalDuration("250ms"); err != nil || duration != 250*time.Millisecond {
		t.Fatalf("duration=%s err=%v", duration, err)
	}
}
