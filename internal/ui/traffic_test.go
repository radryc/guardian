package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/internal/traffic"
	"github.com/radryc/guardian/pkg/guardianapi"
)

func TestLBRouteRegistered(t *testing.T) {
	server := &Server{store: seedTrafficStore(t), static: http.NotFoundHandler()}
	server.mux = server.routes()

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "/api/traffic/loadbalancers", nil)
	server.mux.ServeHTTP(recorder, request)
	if recorder.Code != 200 {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
}

func TestHandleLBInventory(t *testing.T) {
	t.Setenv("LB_EDGE_URL", "")
	store := seedTrafficStore(t)
	server := &Server{store: store}

	t.Run("all records", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest("GET", "/api/traffic/loadbalancers", nil)
		server.handleLBInventory(recorder, request)
		if recorder.Code != 200 {
			t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
		}
		var inventory traffic.Inventory
		if err := json.Unmarshal(recorder.Body.Bytes(), &inventory); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(inventory.Records) != 1 {
			t.Fatalf("records = %d, want 1: %+v", len(inventory.Records), inventory.Records)
		}
		if inventory.Records[0].Name != "web-edge" {
			t.Errorf("name = %q, want web-edge", inventory.Records[0].Name)
		}
	})

	t.Run("filters", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest("GET", "/api/traffic/loadbalancers?provider=gcp&source=managed", nil)
		server.handleLBInventory(recorder, request)
		if recorder.Code != 200 {
			t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
		}
		var inventory traffic.Inventory
		if err := json.Unmarshal(recorder.Body.Bytes(), &inventory); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(inventory.Records) != 0 {
			t.Fatalf("records = %d, want 0 for provider=gcp", len(inventory.Records))
		}
	})

	t.Run("method not allowed", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest("POST", "/api/traffic/loadbalancers", nil)
		server.handleLBInventory(recorder, request)
		if recorder.Code != 405 {
			t.Fatalf("status = %d, want 405", recorder.Code)
		}
	})
}

func TestHandleLBInventoryEdgeProvider(t *testing.T) {
	edge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/services":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"services": []map[string]any{{
					"account":       "default",
					"service_name":  "edge-web",
					"protocol":      "http",
					"external_port": 8080,
					"backends": []map[string]any{
						{"target_ip": "10.0.0.9", "target_port": 8080},
					},
				}},
			})
		case "/api/overview":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"routes": []map[string]any{{
					"external_port": 8080,
					"health":        "healthy",
					"backends": []map[string]any{
						{"target_ip": "10.0.0.9", "target_port": 8080, "state": "active"},
					},
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer edge.Close()
	t.Setenv("LB_EDGE_URL", edge.URL)

	server := &Server{store: seedTrafficStore(t)}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "/api/traffic/loadbalancers?provider=lb-edge", nil)
	server.handleLBInventory(recorder, request)
	if recorder.Code != 200 {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var inventory traffic.Inventory
	if err := json.Unmarshal(recorder.Body.Bytes(), &inventory); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(inventory.Records) != 1 {
		t.Fatalf("records = %d, want 1: %+v", len(inventory.Records), inventory.Records)
	}
	record := inventory.Records[0]
	if record.Provider != traffic.ProviderLBEdge || record.Name != "edge-web" {
		t.Fatalf("record = %+v", record)
	}
}

func TestHandleLBTrafficAction(t *testing.T) {
	var gotPath string
	edge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "persisted": true})
	}))
	defer edge.Close()
	t.Setenv("LB_EDGE_URL", edge.URL)
	t.Setenv("LB_EDGE_TOKEN", "token")

	server := &Server{store: memory.New()}
	recorder := httptest.NewRecorder()
	body := strings.NewReader(`{"provider":"lb-edge","action":"drain","port":8080,"reason":"maintenance"}`)
	server.handleLBTrafficAction(recorder, httptest.NewRequest(http.MethodPost, "/api/traffic/actions", body))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if gotPath != "/api/routes/8080/drain" {
		t.Errorf("edge path = %q", gotPath)
	}

	recorder = httptest.NewRecorder()
	body = strings.NewReader(`{"provider":"aws","action":"drain","port":8080}`)
	server.handleLBTrafficAction(recorder, httptest.NewRequest(http.MethodPost, "/api/traffic/actions", body))
	if recorder.Code != http.StatusNotImplemented {
		t.Fatalf("aws status = %d, want 501; body=%s", recorder.Code, recorder.Body.String())
	}
}

func seedTrafficStore(t *testing.T) *memory.Store {
	t.Helper()
	store := memory.New()
	files := map[string]string{
		"/partitions/app/config.yaml": `apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: app
spec:
  deletionPolicy: orphan
`,
		"/partitions/app/intents/web.yaml": `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: web
spec:
  intentType: standard
  targetPusher: aws-1
  target:
    region: us-east-1
    account: "111111111111"
  assets:
    - type: LoadBalancer
      name: web-edge
      properties:
        listeners:
          - name: http
            port: 80
            protocol: http
        targets: [web]
`,
		"/partitions/app/.state/intents/web.json": `{
  "status": "Healthy",
  "target": {"region": "us-east-1", "account": "111111111111"},
  "outputs": {"web-edge.dns_name": "web.example.com"}
}`,
	}
	writes := make([]guardianapi.PathWrite, 0, len(files))
	for logicalPath, content := range files {
		writes = append(writes, guardianapi.PathWrite{LogicalPath: logicalPath, Content: []byte(content)})
	}
	if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{
		Writes:  writes,
		Context: guardianapi.MutationContext{PrincipalID: "test", Reason: "seed", CorrelationID: "test"},
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return store
}
