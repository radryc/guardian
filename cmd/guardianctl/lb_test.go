package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	cliformat "github.com/radryc/guardian/internal/cli/format"
	"github.com/radryc/guardian/internal/cli/output"
	"github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/internal/traffic"
	"github.com/radryc/guardian/pkg/guardianapi"
)

func TestLBListCommandText(t *testing.T) {
	store := seedLBStore(t)
	var buffer bytes.Buffer
	printer := &output.Printer{Writer: &buffer}

	cmd := lbListCommand(store, printer)
	if err := cmd.Flags.Parse(nil); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	if err := cmd.Run(context.Background(), nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	out := buffer.String()
	for _, want := range []string{"PROVIDER", "aws", "web-edge", "alb", "managed", "80"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestLBListCommandJSONFilters(t *testing.T) {
	store := seedLBStore(t)
	var buffer bytes.Buffer
	printer := &output.Printer{Format: cliformat.FormatJSON, Writer: &buffer}

	cmd := lbListCommand(store, printer)
	if err := cmd.Flags.Parse([]string{"--provider", "gcp"}); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	if err := cmd.Run(context.Background(), nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	var inventory traffic.Inventory
	if err := json.Unmarshal(buffer.Bytes(), &inventory); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(inventory.Records) != 0 {
		t.Fatalf("records = %d, want 0", len(inventory.Records))
	}
}

func TestLBShowCommand(t *testing.T) {
	store := seedLBStore(t)
	var buffer bytes.Buffer
	printer := &output.Printer{Writer: &buffer}

	cmd := lbShowCommand(store, printer)
	if err := cmd.Flags.Parse(nil); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	if err := cmd.Run(context.Background(), []string{"web-edge"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	out := buffer.String()
	for _, want := range []string{"web-edge", "aws", "web.example.com", "http:80", "partition=app"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestLBShowCommandNotFound(t *testing.T) {
	store := seedLBStore(t)
	cmd := lbShowCommand(store, &output.Printer{Writer: &bytes.Buffer{}})
	if err := cmd.Flags.Parse(nil); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	if err := cmd.Run(context.Background(), []string{"missing"}); err == nil {
		t.Fatal("expected not found error")
	}
}

func TestLBDrainCommand(t *testing.T) {
	var gotPath string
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
			_ = json.NewEncoder(w).Encode(map[string]any{"routes": []any{}})
		default:
			gotPath = r.URL.Path
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "persisted": true})
		}
	}))
	defer edge.Close()
	t.Setenv("LB_EDGE_URL", edge.URL)
	t.Setenv("LB_EDGE_TOKEN", "")

	var buffer bytes.Buffer
	printer := &output.Printer{Writer: &buffer}
	cmd := lbActionCommand("drain", memory.New(), printer)
	if err := cmd.Flags.Parse(nil); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	if err := cmd.Run(context.Background(), []string{"edge-web"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if gotPath != "/api/routes/8080/drain" {
		t.Errorf("edge path = %q", gotPath)
	}
	if !strings.Contains(buffer.String(), "drain route 8080") {
		t.Errorf("output = %q", buffer.String())
	}
}

func TestParseBackendTarget(t *testing.T) {
	host, port, err := parseBackendTarget("10.0.0.9:8080")
	if err != nil || host != "10.0.0.9" || port != 8080 {
		t.Fatalf("parse = %q %d %v", host, port, err)
	}
	if _, _, err := parseBackendTarget("bad"); err == nil {
		t.Fatal("expected invalid backend error")
	}
}

func seedLBStore(t *testing.T) *memory.Store {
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
