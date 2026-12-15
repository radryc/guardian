package flags

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/radryc/guardian/flags/provider"
	"github.com/radryc/guardian/internal/rollout"
)

func TestGateActionForState(t *testing.T) {
	cases := []struct {
		state   string
		action  string
		warning bool
	}{
		{"healthy", rollout.GateProceed, false},
		{"slow_burn", rollout.GateProceed, true},
		{"fast_burn", rollout.GatePause, false},
		{"exhausted", rollout.GateAbort, false},
		{"error", rollout.GateAbort, false},
		{"no_data", rollout.GateHold, false},
		{"paused", rollout.GateHold, false},
		{"", rollout.GateHold, false},
		{"unexpected", rollout.GateHold, false},
	}
	for _, tc := range cases {
		action, warning := GateActionForState(tc.state)
		if action != tc.action || warning != tc.warning {
			t.Errorf("state %q = %s/%v, want %s/%v", tc.state, action, warning, tc.action, tc.warning)
		}
	}
}

func TestDoctorSLOGateStatesAndPartitionLookup(t *testing.T) {
	state := "healthy"
	var statusNil bool
	var auth string
	var sawList bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		if r.URL.Path == "/v1/slos" {
			sawList = true
			_, _ = w.Write([]byte(`{"slos":[{"slo":{"id":"slo-pay"}}]}`))
			return
		}
		if r.URL.Path != "/v1/slos/slo-pay" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.URL.Query().Get("tenant") != "default" || r.URL.Query().Get("partition") != "payments" {
			t.Errorf("unexpected query %s", r.URL.RawQuery)
		}
		if statusNil {
			_, _ = w.Write([]byte(`{"slo":{"id":"slo-pay"}}`))
			return
		}
		_, _ = fmt.Fprintf(w, `{"slo":{"id":"slo-pay"},"status":{"state":%q}}`, state)
	}))
	defer srv.Close()
	gate := NewDoctorSLOGate(srv.URL, "tok", "", srv.Client())
	now := time.Unix(100, 0)
	req := rollout.GateRequest{
		Execution: &rollout.Execution{Partition: "payments"},
		Policy:    rollout.SLOGatePolicy{SLOID: "", Mode: "enforce"},
		Now:       now,
	}
	for _, st := range []string{"healthy", "slow_burn", "fast_burn", "exhausted", "error", "no_data", "paused"} {
		state = st
		dec, err := gate.Evaluate(context.Background(), req)
		if err != nil {
			t.Fatalf("state %s: %v", st, err)
		}
		wantAction, wantWarn := GateActionForState(st)
		if dec.Action != wantAction || dec.Warning != wantWarn || dec.State != st || dec.SLOID != "slo-pay" || dec.Mode != "enforce" || !dec.CheckedAt.Equal(now) {
			t.Fatalf("state %s decision = %+v", st, dec)
		}
	}
	if !sawList || auth != "Bearer tok" {
		t.Fatalf("sawList=%v auth=%q", sawList, auth)
	}

	// Explicit SLO ID skips the list request and nil status becomes no_data hold.
	sawList = false
	statusNil = true
	req.Policy.SLOID = "slo-pay"
	dec, err := gate.Evaluate(context.Background(), req)
	if err != nil {
		t.Fatalf("nil status: %v", err)
	}
	if sawList || dec.Action != rollout.GateHold || dec.State != "no_data" || dec.Message == "" {
		t.Fatalf("nil status decision = %+v sawList=%v", dec, sawList)
	}

	// Empty partition SLO list holds with no_data.
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"slos":[]}`))
	}))
	defer empty.Close()
	dec, err = NewDoctorSLOGate(empty.URL, "", "default", empty.Client()).Evaluate(context.Background(), rollout.GateRequest{
		Execution: &rollout.Execution{Partition: "empty"}, Policy: rollout.SLOGatePolicy{Mode: "observe", RequireSLO: true},
	})
	if err != nil || dec.Action != rollout.GateHold || dec.State != "no_data" || dec.Mode != "observe" {
		t.Fatalf("empty partition requiring SLO = %+v, %v", dec, err)
	}
	dec, err = NewDoctorSLOGate(empty.URL, "", "default", empty.Client()).Evaluate(context.Background(), rollout.GateRequest{
		Execution: &rollout.Execution{Partition: "empty"}, Policy: rollout.SLOGatePolicy{Mode: "enforce"},
	})
	if err != nil || dec.Action != rollout.GateProceed || !dec.Warning || dec.State != "no_slo" {
		t.Fatalf("empty partition optional SLO = %+v, %v", dec, err)
	}
}

func TestDoctorSLOGateErrors(t *testing.T) {
	if _, err := NewDoctorSLOGate("", "", "", nil).Evaluate(context.Background(), rollout.GateRequest{}); err == nil {
		t.Fatal("missing URL should fail")
	}
	status := http.StatusInternalServerError
	body := `{`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	gate := NewDoctorSLOGate(srv.URL, "", "", srv.Client())
	req := rollout.GateRequest{Execution: &rollout.Execution{Partition: "p"}, Policy: rollout.SLOGatePolicy{SLOID: "x"}}
	if _, err := gate.Evaluate(context.Background(), req); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("http error = %v", err)
	}
	status = http.StatusOK
	if _, err := gate.Evaluate(context.Background(), req); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("decode error = %v", err)
	}
	// List endpoint failures propagate.
	req.Policy.SLOID = ""
	if _, err := gate.Evaluate(context.Background(), req); err == nil {
		t.Fatal("list decode error = nil")
	}
}

func TestGuardianFlagClient(t *testing.T) {
	var nilClient *Client
	if nilClient.Refresh(context.Background()) != nil {
		t.Fatal("nil refresh should be nil")
	}
	res := nilClient.Evaluate("f", provider.EvalContext{}, "fallback")
	if res.Value != "fallback" || res.Reason != provider.ReasonDefault {
		t.Fatalf("nil evaluate = %+v", res)
	}
	if nilClient.Provider().Name() != "noop" {
		t.Fatalf("nil provider = %s", nilClient.Provider().Name())
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/flags" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"version":1,"flags":[{"key":"f","variants":{"off":false,"on":true},"defaultVariant":"on"}]}`))
	}))
	defer srv.Close()
	client := NewClient(srv.URL, "", "default", "p")
	client.sdk.HTTPClient = srv.Client()
	if err := client.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	res = client.Evaluate("f", provider.EvalContext{}, false)
	if res.Value != true {
		t.Fatalf("evaluate = %+v", res)
	}
	p := client.Provider()
	if p.Name() != "strata-flags" {
		t.Fatalf("provider name = %s", p.Name())
	}
	flags, err := p.Flags(context.Background())
	if err != nil || len(flags) != 1 {
		t.Fatalf("flags = %v, %v", flags, err)
	}
	if res, err := p.Evaluate(context.Background(), "f", provider.EvalContext{}, false); err != nil || res.Value != true {
		t.Fatalf("provider evaluate = %+v, %v", res, err)
	}
	if err := NewClient("", "", "", "").Refresh(context.Background()); err == nil {
		t.Fatal("empty URL refresh should fail")
	}
}
