package traffic

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/radryc/guardian/internal/store/memory"
)

func TestEdgeAction(t *testing.T) {
	var gotPath string
	var gotBody map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "persisted": true})
	}))
	defer server.Close()

	result, err := EdgeAction(context.Background(), EdgeConfig{URL: server.URL, Token: "token"}, EdgeActionRequest{
		Action: "drain",
		Port:   8080,
		Reason: "maintenance",
		TTL:    "2h",
	})
	if err != nil {
		t.Fatalf("EdgeAction: %v", err)
	}
	if gotPath != "/api/routes/8080/drain" {
		t.Errorf("path = %q", gotPath)
	}
	if gotBody["reason"] != "maintenance" || gotBody["ttl"] != "2h" {
		t.Errorf("body = %+v", gotBody)
	}
	if result["status"] != "ok" {
		t.Errorf("result = %+v", result)
	}

	gotBody = nil
	if _, err := EdgeAction(context.Background(), EdgeConfig{URL: server.URL, Token: "token"}, EdgeActionRequest{
		Action:      "restore",
		Port:        8080,
		BackendIP:   "10.0.0.1",
		BackendPort: 8081,
	}); err != nil {
		t.Fatalf("EdgeAction backend: %v", err)
	}
	if gotPath != "/api/routes/8080/backends/10.0.0.1/8081/restore" {
		t.Errorf("backend path = %q", gotPath)
	}
}

func TestEdgeActionError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "route not found"})
	}))
	defer server.Close()

	_, err := EdgeAction(context.Background(), EdgeConfig{URL: server.URL}, EdgeActionRequest{
		Action: "drain",
		Port:   8080,
	})
	if err == nil || !strings.Contains(err.Error(), "route not found") {
		t.Fatalf("error = %v, want route not found", err)
	}
}

func TestEdgeActionValidates(t *testing.T) {
	if _, err := EdgeAction(context.Background(), EdgeConfig{}, EdgeActionRequest{Action: "drain"}); err == nil {
		t.Fatal("expected port validation error")
	}
	if _, err := EdgeAction(context.Background(), EdgeConfig{}, EdgeActionRequest{Action: "nope", Port: 1}); err == nil {
		t.Fatal("expected action validation error")
	}
	if _, err := EdgeAction(context.Background(), EdgeConfig{URL: "http://x"}, EdgeActionRequest{
		Action: "drain", Port: 1, BackendIP: "10.0.0.1",
	}); err == nil {
		t.Fatal("expected backend port validation error")
	}
}

func TestEdgeProvider(t *testing.T) {
	const token = "edge-token"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+token {
			t.Errorf("authorization = %q", got)
		}
		switch r.URL.Path {
		case "/services":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"services": []map[string]any{{
					"account":       "tenant-a",
					"service_name":  "web",
					"protocol":      "http",
					"description":   "public web",
					"external_port": 8080,
					"backends": []map[string]any{
						{"target_ip": "10.0.0.1", "target_port": 8080},
					},
				}},
			})
		case "/api/overview":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"routes": []map[string]any{{
					"external_port":      8080,
					"health":             "healthy",
					"active_connections": 3,
					"tls":                true,
					"backends": []map[string]any{{
						"target_ip":   "10.0.0.1",
						"target_port": 8080,
						"state":       "active",
					}},
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	inventory, err := List(context.Background(), memory.New(), Options{
		Edge: &EdgeConfig{URL: server.URL, Token: token},
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(inventory.Records) != 1 {
		t.Fatalf("records = %d, want 1: %+v", len(inventory.Records), inventory.Records)
	}
	record := inventory.Records[0]
	if record.Provider != ProviderLBEdge || record.Source != SourceRegistry || record.Kind != KindEdgeRoute {
		t.Fatalf("record = %+v", record)
	}
	if record.Status != "Healthy" || record.Scope != "tenant-a" || record.Name != "web" {
		t.Errorf("record identity/status = %+v", record)
	}
	if !strings.HasSuffix(record.Endpoint, ":8080") {
		t.Errorf("endpoint = %q", record.Endpoint)
	}
	if len(record.Listeners) != 1 || record.Listeners[0].Port != 8080 || !record.Listeners[0].TLS {
		t.Errorf("listeners = %+v", record.Listeners)
	}
	if len(record.Backends) != 1 || record.Backends[0].Target != "10.0.0.1:8080" || record.Backends[0].State != "active" {
		t.Errorf("backends = %+v", record.Backends)
	}
	if !strings.Contains(record.Detail, "public web") || !strings.Contains(record.Detail, "connections=3") {
		t.Errorf("detail = %q", record.Detail)
	}
}

func TestEdgeOverviewFailureKeepsServices(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/services" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"services": []map[string]any{{
					"account":       "default",
					"service_name":  "web",
					"external_port": 9000,
					"backends":      []map[string]any{},
				}},
			})
			return
		}
		http.Error(w, "overview down", http.StatusBadGateway)
	}))
	defer server.Close()

	inventory, err := List(context.Background(), memory.New(), Options{
		Edge: &EdgeConfig{URL: server.URL},
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(inventory.Records) != 1 {
		t.Fatalf("records = %d, want 1", len(inventory.Records))
	}
	if len(inventory.Errors) != 1 || !strings.Contains(inventory.Errors[0], "lb-edge overview") {
		t.Fatalf("errors = %v", inventory.Errors)
	}
	if inventory.Records[0].Status != "Registered" {
		t.Errorf("status = %q, want Registered", inventory.Records[0].Status)
	}
}

func TestEdgeServicesFailureIsReported(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer server.Close()

	inventory, err := List(context.Background(), memory.New(), Options{
		Edge: &EdgeConfig{URL: server.URL},
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(inventory.Records) != 0 {
		t.Fatalf("records = %+v", inventory.Records)
	}
	if len(inventory.Errors) != 1 || !strings.Contains(inventory.Errors[0], "lb-edge services") {
		t.Fatalf("errors = %v", inventory.Errors)
	}
}

func TestEdgeProviderSkipsWhenFiltered(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_ = json.NewEncoder(w).Encode(map[string]any{"services": []any{}})
	}))
	defer server.Close()

	_, err := List(context.Background(), memory.New(), Options{
		Providers: ParseProviders([]string{"aws"}),
		Edge:      &EdgeConfig{URL: server.URL},
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if requests != 0 {
		t.Fatalf("edge requests = %d, want 0", requests)
	}
}
