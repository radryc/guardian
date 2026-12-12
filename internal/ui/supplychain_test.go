package ui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/radryc/guardian/internal/store/memory"
)

func TestSupplyChainAttestationAPI(t *testing.T) {
	srv, err := New(Options{Store: memory.New(), PrincipalID: "test", AllowUnpolicedMutations: true, AccessPolicyToken: "internal"})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"version":1,"tenant":"demo","repo":"acme/app","digest":"sha256:abc","sbom":{"digest":"sha256:abc","format":"spdx-json"},"signature":"ci"}`
	req := httptest.NewRequest(http.MethodPost, "/api/supplychain/attestations", bytes.NewReader([]byte(body)))
	req.Header.Set("X-Guardian-Internal-Token", "internal")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("post = %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/supplychain/attestations?tenant=demo&repo=acme/app&digest=sha256:abc", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	var att map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &att); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || att["digest"] != "sha256:abc" {
		t.Fatalf("get = %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/supplychain/attestations", bytes.NewReader([]byte(body)))
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unauthenticated post = %d", rec.Code)
	}
}

func TestSupplyChainPolicyAndWaiverAPI(t *testing.T) {
	srv, err := New(Options{Store: memory.New(), PrincipalID: "test", AllowUnpolicedMutations: true, AccessPolicyToken: "internal"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/supplychain/policy", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"mode": "report"`) {
		t.Fatalf("policy = %d %s", rec.Code, rec.Body.String())
	}

	waiver := `{"cve":"CVE-2026-1","reason":"accepted","expires":"2026-12-31","approvedBy":"alice"}`
	req = httptest.NewRequest(http.MethodPost, "/api/supplychain/waivers", bytes.NewReader([]byte(waiver)))
	req.Header.Set("X-Guardian-Internal-Token", "internal")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("waiver = %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/api/supplychain/policy", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	var policy map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &policy); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rec.Body.String(), "CVE-2026-1") {
		t.Fatalf("policy missing waiver: %s", rec.Body.String())
	}
}
