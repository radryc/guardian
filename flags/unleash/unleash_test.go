package unleash

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/radryc/guardian/flags/provider"
)

func TestProviderFeaturesAndCache(t *testing.T) {
	calls := 0
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		auth = r.Header.Get("Authorization")
		if r.URL.Path != "/api/client/features" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"features":[
			{"name":"checkout.new","enabled":true,"variants":[{"name":"on","payload":{"type":"string","value":"blue"}},{"name":"off","payload":{"type":"boolean","value":"false"}}]},
			{"name":"plain","enabled":true},
			{"name":"disabled","enabled":false},
			{"name":"","enabled":true}
		]}`))
	}))
	defer srv.Close()
	p := New(srv.URL+"/api", "secret", srv.Client())
	p.now = func() time.Time { return time.Unix(100, 0) }
	flags, err := p.Flags(context.Background())
	if err != nil || len(flags) != 3 || auth != "secret" {
		t.Fatalf("flags = %+v, %v auth=%q", flags, err, auth)
	}
	// Cached within TTL.
	if _, err := p.Flags(context.Background()); err != nil || calls != 1 {
		t.Fatalf("cache calls = %d err=%v", calls, err)
	}
	res, err := p.Evaluate(context.Background(), "checkout.new", provider.EvalContext{}, "fallback")
	if err != nil || res.Value != "blue" || res.Variant != "on" {
		t.Fatalf("variant eval = %+v, %v", res, err)
	}
	res, _ = p.Evaluate(context.Background(), "plain", provider.EvalContext{}, "fallback")
	if res.Value != true {
		t.Fatalf("plain eval = %+v", res)
	}
	res, _ = p.Evaluate(context.Background(), "disabled", provider.EvalContext{}, "fallback")
	if res.Value != false || res.Variant != "off" {
		t.Fatalf("disabled eval = %+v", res)
	}
	res, _ = p.Evaluate(context.Background(), "missing", provider.EvalContext{}, "fallback")
	if res.Value != "fallback" || res.Reason != provider.ReasonDefault {
		t.Fatalf("unknown eval = %+v", res)
	}
	if p.Name() != "unleash" {
		t.Fatalf("name = %s", p.Name())
	}
}

func TestProviderFailuresAndStaleSnapshot(t *testing.T) {
	if _, err := New("", "", nil).Flags(context.Background()); err == nil {
		t.Fatal("empty URL should fail")
	}
	status := http.StatusOK
	body := `{"features":[{"name":"f","enabled":true}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	p := New(srv.URL, "", srv.Client())
	p.now = func() time.Time { return time.Unix(100, 0) }
	if _, err := p.Flags(context.Background()); err != nil {
		t.Fatalf("initial: %v", err)
	}
	// Expire cache; HTTP error returns stale snapshot.
	p.now = func() time.Time { return time.Unix(200, 0) }
	status = http.StatusInternalServerError
	flags, err := p.Flags(context.Background())
	if err != nil || len(flags) != 1 {
		t.Fatalf("stale flags = %+v, %v", flags, err)
	}
	// No snapshot + failure returns caller default with warning.
	p2 := New(srv.URL, "", srv.Client())
	res, err := p2.Evaluate(context.Background(), "f", provider.EvalContext{}, "fallback")
	if err != nil || res.Value != "fallback" || !strings.Contains(res.Warning, "HTTP 500") {
		t.Fatalf("unavailable eval = %+v, %v", res, err)
	}
	status = http.StatusOK
	body = `{`
	if _, err := p2.Flags(context.Background()); err == nil {
		t.Fatal("bad json should fail")
	}
	if got := parsePayloadValue("42"); got != float64(42) {
		t.Fatalf("parse number = %#v", got)
	}
	if got := parsePayloadValue(`{"a":1}`); got == nil {
		t.Fatal("parse json object")
	}
}
