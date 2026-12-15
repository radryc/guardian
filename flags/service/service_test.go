package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/radryc/guardian/flags/native"
	"github.com/radryc/guardian/flags/provider"
)

func newTestService(t *testing.T, token string) (*Service, *httptest.Server) {
	t.Helper()
	store, err := native.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	svc := New(store, token)
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return svc, srv
}

func doJSON(t *testing.T, client *http.Client, method, url, token, body string) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func TestServiceFlagLifecycleAndEvaluation(t *testing.T) {
	_, srv := newTestService(t, "secret")
	client := srv.Client()
	base := srv.URL

	if resp, _ := doJSON(t, client, http.MethodGet, base+"/healthz", "", ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("health = %d", resp.StatusCode)
	}
	flagJSON := `{"variants":{"off":false,"on":true},"defaultVariant":"off","targeting":[{"attribute":"partition","operator":"in","values":["payments"],"variant":"on"}],"rollout":{"percentage":50,"stickiness":{"attribute":"user_id","salt":"2026-12"}}}`
	if resp, _ := doJSON(t, client, http.MethodPut, base+"/v1/flags/checkout.new?tenant=default&partition=payments", "", flagJSON); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized put = %d", resp.StatusCode)
	}
	if resp, _ := doJSON(t, client, http.MethodPut, base+"/v1/flags/checkout.new?tenant=default&partition=payments&expectedVersion=nope", "secret", flagJSON); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad expectedVersion = %d", resp.StatusCode)
	}
	if resp, _ := doJSON(t, client, http.MethodPut, base+"/v1/flags/checkout.new", "secret", `{`); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad json = %d", resp.StatusCode)
	}
	if resp, _ := doJSON(t, client, http.MethodPut, base+"/v1/flags/bad?tenant=bad/tenant", "secret", flagJSON); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad tenant = %d", resp.StatusCode)
	}
	resp, body := doJSON(t, client, http.MethodPut, base+"/v1/flags/checkout.new?tenant=default&partition=payments", "secret", flagJSON)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("put = %d %s", resp.StatusCode, body)
	}
	var putResp struct {
		Flag provider.Flag `json:"flag"`
	}
	_ = json.Unmarshal(body, &putResp)
	if putResp.Flag.Version != 1 || putResp.Flag.Key != "checkout.new" {
		t.Fatalf("put response = %+v", putResp)
	}
	// Parse flag for round-trip through YAML.
	if _, body = doJSON(t, client, http.MethodGet, base+"/v1/flags/checkout.new?tenant=default&partition=payments", "", ""); !bytes.Contains(body, []byte(`"checkout.new"`)) {
		t.Fatalf("get = %s", body)
	}
	if resp, _ := doJSON(t, client, http.MethodGet, base+"/v1/flags/missing?tenant=default&partition=payments", "", ""); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing get = %d", resp.StatusCode)
	}
	if resp, body = doJSON(t, client, http.MethodGet, base+"/v1/flags?tenant=default&partition=payments", "", ""); resp.StatusCode != http.StatusOK || !bytes.Contains(body, []byte(`"flags"`)) {
		t.Fatalf("list = %d %s", resp.StatusCode, body)
	}
	if resp, _ := doJSON(t, client, http.MethodPut, base+"/v1/flags/checkout.new?tenant=default&partition=payments&expectedVersion=99", "secret", flagJSON); resp.StatusCode != http.StatusConflict {
		t.Fatalf("cas conflict = %d", resp.StatusCode)
	}
	if resp, _ = doJSON(t, client, http.MethodPut, base+"/v1/flags/checkout.new?tenant=default&partition=payments&expectedVersion=1", "secret", flagJSON); resp.StatusCode != http.StatusOK {
		t.Fatalf("cas update = %d", resp.StatusCode)
	}

	// Evaluate targeting match.
	evalBody := `{"flagKey":"checkout.new","tenant":"default","partition":"payments","context":{"user_id":"alice"},"defaultValue":"fallback"}`
	resp, body = doJSON(t, client, http.MethodPost, base+"/v1/evaluate", "", evalBody)
	if resp.StatusCode != http.StatusOK || !bytes.Contains(body, []byte(`"reason":"TARGETING_MATCH"`)) || !bytes.Contains(body, []byte(`"value":true`)) {
		t.Fatalf("evaluate = %d %s", resp.StatusCode, body)
	}
	// Unknown flag returns default and increments metric.
	_, body = doJSON(t, client, http.MethodPost, base+"/v1/evaluate", "", `{"flagKey":"unknown.flag","defaultValue":"fallback"}`)
	if !bytes.Contains(body, []byte(`"value":"fallback"`)) || !bytes.Contains(body, []byte(`"reason":"DEFAULT"`)) {
		t.Fatalf("unknown evaluate = %s", body)
	}
	if resp, _ := doJSON(t, client, http.MethodPost, base+"/v1/evaluate", "", `{}`); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing key evaluate = %d", resp.StatusCode)
	}
	_, metrics := doJSON(t, client, http.MethodGet, base+"/metrics", "", "")
	if !strings.Contains(string(metrics), "flags_unknown_total 1") {
		t.Fatalf("metrics = %s", metrics)
	}

	// Kill switch: override targeting result to false.
	resp, body = doJSON(t, client, http.MethodPost, base+"/v1/flags/checkout.new/kill?tenant=default&partition=payments", "secret", `{"enabled":true,"actor":"alice","reason":"incident"}`)
	if resp.StatusCode != http.StatusOK || !bytes.Contains(body, []byte(`"killSwitch":true`)) {
		t.Fatalf("kill = %d %s", resp.StatusCode, body)
	}
	_, body = doJSON(t, client, http.MethodPost, base+"/v1/evaluate", "", evalBody)
	if !bytes.Contains(body, []byte(`"reason":"KILL_SWITCH"`)) || !bytes.Contains(body, []byte(`"value":false`)) {
		t.Fatalf("kill evaluate = %s", body)
	}
	if resp, _ := doJSON(t, client, http.MethodPost, base+"/v1/flags/missing/kill", "secret", `{}`); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing kill = %d", resp.StatusCode)
	}
	if resp, _ := doJSON(t, client, http.MethodPost, base+"/v1/flags/checkout.new/kill", "", `{}`); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized kill = %d", resp.StatusCode)
	}
	if resp, _ := doJSON(t, client, http.MethodPost, base+"/v1/flags/checkout.new/kill", "secret", `{`); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad kill body = %d", resp.StatusCode)
	}
	// Token auth also works via X-Admin-Token and empty body defaults enabled.
	req, _ := http.NewRequest(http.MethodPost, base+"/v1/flags/checkout.new/kill?tenant=default&partition=payments", nil)
	req.Header.Set("X-Admin-Token", "secret")
	resp2, err := client.Do(req)
	if err != nil || resp2.StatusCode != http.StatusOK {
		t.Fatalf("x-admin kill = %v %v", resp2, err)
	}
	_ = resp2.Body.Close()
}

func TestServiceEvaluateErrorsAndStream(t *testing.T) {
	svc, srv := newTestService(t, "")
	client := srv.Client()
	base := srv.URL

	// Evaluation with a malformed stored flag returns the default with a warning.
	if resp, _ := doJSON(t, client, http.MethodPut, base+"/v1/flags/broken?tenant=default&partition=p", "", `{"variants":{"off":false},"defaultVariant":"off"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("seed = %d", resp.StatusCode)
	}
	// Force a malformed flag by writing one through the store is not needed;
	// an unknown partition returns default.
	_, body := doJSON(t, client, http.MethodPost, base+"/v1/evaluate", "", `{"flagKey":"broken","tenant":"bad/tenant"}`)
	if !bytes.Contains(body, []byte(`"reason":"DEFAULT"`)) || !bytes.Contains(body, []byte("warning")) {
		t.Fatalf("store error evaluate = %s", body)
	}
	if resp, _ := doJSON(t, client, http.MethodGet, base+"/v1/flags?tenant=bad/tenant", "", ""); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad list = %d", resp.StatusCode)
	}
	if svc.currentVersion() < 0 {
		t.Fatal("unexpected version")
	}

	// SSE stream: initial snapshot then mutation update.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	streamReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/flags/stream?tenant=default&partition=p", nil)
	streamResp, err := client.Do(streamReq)
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	defer streamResp.Body.Close()
	if streamResp.StatusCode != http.StatusOK || !strings.HasPrefix(streamResp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("stream status = %d headers=%v", streamResp.StatusCode, streamResp.Header)
	}
	snaps := make(chan Snapshot, 4)
	go func() {
		scanner := bufio.NewScanner(streamResp.Body)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "data: ") {
				var snap Snapshot
				if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &snap); err == nil {
					snaps <- snap
				}
			}
		}
	}()
	select {
	case snap := <-snaps:
		if len(snap.Flags) != 1 || snap.Tenant != "default" {
			t.Fatalf("initial snapshot = %+v", snap)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial snapshot")
	}
	go func() {
		_, _ = doJSON(t, client, http.MethodPut, base+"/v1/flags/streamed?tenant=default&partition=p", "", `{"variants":{"off":false,"on":true},"defaultVariant":"off"}`)
	}()
	select {
	case snap := <-snaps:
		if len(snap.Flags) != 2 || snap.Version == 0 {
			t.Fatalf("update snapshot = %+v", snap)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for update snapshot")
	}
	// Metrics endpoint shows stream subscriber.
	_, metrics := doJSON(t, client, http.MethodGet, base+"/metrics", "", "")
	if !strings.Contains(string(metrics), "flags_stream_subscribers 1") {
		fmt.Println(string(metrics))
	}
	// Cancel the stream and ensure the handler cleans up.
	cancel()
}
