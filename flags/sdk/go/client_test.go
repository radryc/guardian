package flagsdk

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/radryc/guardian/flags/provider"
)

func TestClientEvaluateAndRefresh(t *testing.T) {
	flags := []provider.Flag{{
		Key: "checkout.new", Variants: map[string]any{"off": false, "on": true},
		DefaultVariant: "off", Targeting: []provider.TargetingRule{{Attribute: "partition", Operator: "in", Values: []string{"payments"}, Variant: "on"}},
	}}
	snapshotVersion := 7
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/v1/flags" || r.URL.Query().Get("tenant") != "default" || r.URL.Query().Get("partition") != "payments" {
			t.Errorf("unexpected request %s", r.URL.String())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"version":%d,"flags":[{"key":"checkout.new","variants":{"off":false,"on":true},"defaultVariant":"off","targeting":[{"attribute":"partition","operator":"in","values":["payments"],"variant":"on"}]}]}`, snapshotVersion)
	}))
	defer srv.Close()
	client := NewClient(srv.URL, "tok", "default", "payments")
	client.HTTPClient = srv.Client()
	if err := client.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if client.Version() != 7 || len(client.Flags()) != 1 {
		t.Fatalf("snapshot = %d %+v", client.Version(), client.Flags())
	}
	res := client.Evaluate("checkout.new", provider.EvalContext{Partition: "payments"}, "fallback")
	if res.Value != true || res.Reason != provider.ReasonTargetingMatch {
		t.Fatalf("evaluate = %+v", res)
	}
	res = client.Evaluate("missing", provider.EvalContext{}, "fallback")
	if res.Value != "fallback" || res.Reason != provider.ReasonDefault {
		t.Fatalf("unknown = %+v", res)
	}
	// Offline snapshot evaluation.
	client.SetSnapshot(flags, 8)
	if res := client.Evaluate("checkout.new", provider.EvalContext{Partition: "other"}, "fallback"); res.Value != false {
		t.Fatalf("offline = %+v", res)
	}
	if err := NewClient("", "", "", "").Refresh(context.Background()); err == nil {
		t.Fatal("empty base URL refresh should fail")
	}
	if err := NewClient("://bad", "", "", "").Refresh(context.Background()); err == nil {
		t.Fatal("bad URL refresh should fail")
	}
	// Polling updates the snapshot within the configured interval.
	snapshotVersion = 8
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	poller := NewClient(srv.URL, "", "default", "payments")
	poller.HTTPClient = srv.Client()
	poller.PollInterval = 20 * time.Millisecond
	poller.StartPolling(ctx)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && poller.Version() != 8 {
		time.Sleep(10 * time.Millisecond)
	}
	if poller.Version() != 8 {
		t.Fatalf("polling did not update: %d", poller.Version())
	}
	if requests == 0 {
		t.Fatal("no requests recorded")
	}
}

func TestClientWatchSSEAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/flags/stream" {
			http.NotFound(w, r)
			return
		}
		flusher, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "event: snapshot\ndata: {\"version\":2,\"flags\":[{\"key\":\"k\",\"variants\":{\"off\":false,\"on\":true},\"defaultVariant\":\"on\"}]}\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer srv.Close()
	client := NewClient(srv.URL, "", "default", "p")
	client.HTTPClient = srv.Client()
	ctx, cancel := context.WithCancel(context.Background())
	// Cancel after the first snapshot has been applied.
	go func() {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if client.Version() == 2 {
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	_ = client.Watch(ctx)
	if client.Version() != 2 {
		t.Fatalf("watch version = %d", client.Version())
	}
	if res := client.Evaluate("k", provider.EvalContext{}, false); res.Value != true {
		t.Fatalf("watch evaluate = %+v", res)
	}
	if err := NewClient("", "", "", "").Watch(context.Background()); err == nil {
		t.Fatal("empty base URL watch should fail")
	}
	// Stream HTTP error triggers reconnect loop; cancel quickly.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer bad.Close()
	c2 := NewClient(bad.URL, "", "", "")
	c2.HTTPClient = bad.Client()
	c2.RetryDelay = 5 * time.Millisecond
	ctx2, cancel2 := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel2()
	_ = c2.Watch(ctx2)
	// Refresh error path.
	c3 := NewClient(bad.URL, "", "", "")
	c3.HTTPClient = bad.Client()
	if err := c3.Refresh(context.Background()); err == nil {
		t.Fatal("refresh against 500 should fail")
	}
	// Bad JSON response path.
	badJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{`))
	}))
	defer badJSON.Close()
	c4 := NewClient(badJSON.URL, "", "", "")
	c4.HTTPClient = badJSON.Client()
	if err := c4.Refresh(context.Background()); err == nil {
		t.Fatal("refresh bad JSON should fail")
	}
}
