package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/radryc/guardian/internal/store/memory"
)

func TestIndexIncludesFlagsPanel(t *testing.T) {
	srv, _ := newRegistryTestServer(t)
	rec := registryRequest(t, srv, http.MethodGet, "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{
		`id="flagsPanel"`,
		`data-tab-target="flagsPanel"`,
		`id="flagsList"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("index HTML missing %q", want)
		}
	}
}

func TestFlagsAPIProxyAndEvaluate(t *testing.T) {
	var gotAuth string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v1/flags":
			if r.URL.Query().Get("tenant") != "acme" || r.URL.Query().Get("partition") != "checkout" {
				t.Errorf("unexpected flag query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"version":7,"flags":[{"key":"checkout.new","variants":{"off":false,"on":true},"defaultVariant":"off","rollout":{"percentage":10},"killSwitch":false,"version":3}],"generatedAt":"2026-12-14T10:00:00Z"}`))
		case "/v1/evaluate":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode evaluate: %v", err)
			}
			if body["flagKey"] != "checkout.new" || body["partition"] != "checkout" {
				t.Errorf("evaluate body = %#v", body)
			}
			ctx, _ := body["context"].(map[string]any)
			if ctx["user_id"] != "alice" {
				t.Errorf("evaluate context = %#v", ctx)
			}
			_, _ = w.Write([]byte(`{"flagKey":"checkout.new","variant":"on","value":true,"reason":"PERCENTAGE"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	srv, err := New(Options{
		Store:               memory.New(),
		PrincipalID:         "ui-test",
		FlagsServiceURL:     upstream.URL,
		FlagsServiceToken:   "read-token",
		FlagsTenant:         "acme",
		FeatureFlagsEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/flags?partition=checkout", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("flags status = %d body=%s", rec.Code, rec.Body.String())
	}
	if gotAuth != "Bearer read-token" {
		t.Fatalf("flags auth = %q", gotAuth)
	}
	var flags FlagsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &flags); err != nil {
		t.Fatal(err)
	}
	if !flags.Configured || !flags.Enabled || flags.Tenant != "acme" || flags.Partition != "checkout" || flags.Version != 7 {
		t.Fatalf("flags response = %+v", flags)
	}
	if len(flags.Flags) != 1 || flags.Flags[0]["key"] != "checkout.new" {
		t.Fatalf("flags = %#v", flags.Flags)
	}

	contextJSON := url.QueryEscape(`{"user_id":"alice"}`)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/flags/evaluate?flagKey=checkout.new&partition=checkout&context="+contextJSON+"&defaultValue=false", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("evaluate status = %d body=%s", rec.Code, rec.Body.String())
	}
	var result struct {
		FlagKey string `json:"flagKey"`
		Variant string `json:"variant"`
		Value   bool   `json:"value"`
		Reason  string `json:"reason"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.FlagKey != "checkout.new" || !result.Value || result.Reason != "PERCENTAGE" {
		t.Fatalf("evaluate result = %+v", result)
	}
}

func TestFlagsAPIDisabledAndDefaults(t *testing.T) {
	srv, err := New(Options{
		Store:               memory.New(),
		PrincipalID:         "ui-test",
		FlagsServiceURL:     "http://flags.invalid",
		FeatureFlagsEnabled: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/flags?partition=payments", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("flags status = %d body=%s", rec.Code, rec.Body.String())
	}
	var flags FlagsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &flags); err != nil {
		t.Fatal(err)
	}
	if flags.Enabled || len(flags.Flags) != 0 || !strings.Contains(flags.Warning, "disabled") {
		t.Fatalf("disabled flags = %+v", flags)
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/flags/evaluate?flagKey=checkout.new&partition=payments&defaultValue=true", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("evaluate status = %d body=%s", rec.Code, rec.Body.String())
	}
	var result struct {
		FlagKey string `json:"flagKey"`
		Value   bool   `json:"value"`
		Reason  string `json:"reason"`
		Warning string `json:"warning"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.FlagKey != "checkout.new" || !result.Value || result.Reason != "DEFAULT" || result.Warning == "" {
		t.Fatalf("disabled evaluate = %+v", result)
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/flags?partition=", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing partition status = %d", rec.Code)
	}
}

func TestFlagsAPIUpstreamFailure(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer upstream.Close()
	srv, err := New(Options{
		Store:               memory.New(),
		PrincipalID:         "ui-test",
		FlagsServiceURL:     upstream.URL,
		FeatureFlagsEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/flags?partition=payments", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("list failure status = %d body=%s", rec.Code, rec.Body.String())
	}
	// Evaluation fails open to the caller default with a warning.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/flags/evaluate?flagKey=x&partition=payments&defaultValue=false", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("evaluate failure status = %d body=%s", rec.Code, rec.Body.String())
	}
	var result struct {
		Value   bool   `json:"value"`
		Warning string `json:"warning"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Value || !strings.Contains(result.Warning, "unavailable") {
		t.Fatalf("evaluate failure = %+v", result)
	}
}
