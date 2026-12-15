package flagsdk

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/radryc/guardian/flags/native"
	"github.com/radryc/guardian/flags/provider"
	"github.com/radryc/guardian/flags/service"
)

func TestSDKFlagUpdateKillSwitchAndRestartIntegration(t *testing.T) {
	dir := t.TempDir()
	store, err := native.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(store, "")
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()
	client := NewClient(srv.URL, "", "default", "payments")
	client.HTTPClient = srv.Client()
	client.PollInterval = 50 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client.StartPolling(ctx)

	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/v1/flags/checkout.new?tenant=default&partition=payments",
		strings.NewReader(`{"variants":{"off":false,"on":true},"defaultVariant":"off"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := srv.Client().Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("put = %v %v", resp, err)
	}
	_ = resp.Body.Close()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if client.Evaluate("checkout.new", provider.EvalContext{}, false).Value == false {
			// The flag exists and its default variant is off; verify via a direct
			// snapshot refresh that it is visible before testing the kill switch.
			if len(client.Flags()) == 1 && client.Flags()[0].Key == "checkout.new" {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(client.Flags()) != 1 {
		t.Fatalf("flag update did not reach SDK: %+v", client.Flags())
	}
	if got := client.Evaluate("checkout.new", provider.EvalContext{}, false); got.Reason != provider.ReasonDefault {
		t.Fatalf("initial eval = %+v", got)
	}

	// Enable the kill switch (flag default on) and ensure the SDK sees it fast.
	enableReq, _ := http.NewRequest(http.MethodPut, srv.URL+"/v1/flags/checkout.new?tenant=default&partition=payments",
		strings.NewReader(`{"variants":{"off":false,"on":true},"defaultVariant":"on"}`))
	enableReq.Header.Set("Content-Type", "application/json")
	if resp, err := srv.Client().Do(enableReq); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("enable = %v %v", resp, err)
	} else {
		_ = resp.Body.Close()
	}
	killReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/flags/checkout.new/kill?tenant=default&partition=payments", nil)
	if resp, err := srv.Client().Do(killReq); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("kill = %v %v", resp, err)
	} else {
		_ = resp.Body.Close()
	}
	start := time.Now()
	for time.Since(start) < 2*time.Second {
		res := client.Evaluate("checkout.new", provider.EvalContext{}, false)
		if res.Reason == provider.ReasonKillSwitch && res.Value == false {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if res := client.Evaluate("checkout.new", provider.EvalContext{}, false); res.Reason != provider.ReasonKillSwitch || res.Value != false {
		t.Fatalf("kill switch did not reach SDK within 2s: %+v", res)
	}

	// Restart strata-flags over the same store: kill switch survives.
	srv.Close()
	store2, err := native.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc2 := service.New(store2, "")
	srv2 := httptest.NewServer(svc2.Handler())
	defer srv2.Close()
	client2 := NewClient(srv2.URL, "", "default", "payments")
	client2.HTTPClient = srv2.Client()
	if err := client2.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh after restart: %v", err)
	}
	if res := client2.Evaluate("checkout.new", provider.EvalContext{}, true); res.Reason != provider.ReasonKillSwitch || res.Value != false {
		t.Fatalf("kill switch lost across restart: %+v", res)
	}
	events, err := store2.Audit(context.Background())
	if err != nil || len(events) < 3 {
		t.Fatalf("audit after restart = %v, %v", events, err)
	}
	if err := native.VerifyAudit(events); err != nil {
		t.Fatalf("audit chain invalid: %v", err)
	}
}
