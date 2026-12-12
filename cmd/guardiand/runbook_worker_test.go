package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	runbookpkg "github.com/radryc/guardian/internal/runbook"
)

func TestInProcessExecutorNotifyInterpolates(t *testing.T) {
	var out bytes.Buffer
	exec := &inProcessRunbookExecutor{out: &out}
	run := &runbookpkg.Run{Parameters: map[string]string{"env": "staging"}}
	result, err := exec.ExecuteStep(context.Background(), run, runbookpkg.Step{
		Action: "notify", With: map[string]string{"message": "env=${env}"},
	})
	if err != nil || result != "notified" {
		t.Fatalf("result=%q err=%v", result, err)
	}
	if !strings.Contains(out.String(), "env=staging") {
		t.Fatalf("out=%s", out.String())
	}
}

func TestInProcessExecutorWait(t *testing.T) {
	exec := &inProcessRunbookExecutor{}
	result, err := exec.ExecuteStep(context.Background(), nil, runbookpkg.Step{
		Action: "wait", With: map[string]string{"duration": "1ms"},
	})
	if err != nil || result != "waited 1ms" {
		t.Fatalf("result=%q err=%v", result, err)
	}
	if _, err := exec.ExecuteStep(context.Background(), nil, runbookpkg.Step{
		Action: "wait", With: map[string]string{"duration": "bogus"},
	}); err == nil {
		t.Fatal("invalid duration should fail")
	}
}

func TestInProcessExecutorWaitCancels(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	exec := &inProcessRunbookExecutor{}
	if _, err := exec.ExecuteStep(ctx, nil, runbookpkg.Step{
		Action: "wait", With: map[string]string{"duration": "1h"},
	}); err == nil {
		t.Fatal("cancelled wait should fail")
	}
}

func TestInProcessExecutorDoctorQuery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	exec := &inProcessRunbookExecutor{token: "tok"}
	result, err := exec.ExecuteStep(context.Background(), nil, runbookpkg.Step{
		Action: "doctor.query", With: map[string]string{"url": server.URL},
	})
	if err != nil || !strings.Contains(result, "status=200") {
		t.Fatalf("result=%q err=%v", result, err)
	}
	exec.token = ""
	if _, err := exec.ExecuteStep(context.Background(), nil, runbookpkg.Step{
		Action: "doctor.query", With: map[string]string{"url": server.URL},
	}); err == nil {
		t.Fatal("unauthorized doctor.query should fail")
	}
	if _, err := exec.ExecuteStep(context.Background(), nil, runbookpkg.Step{Action: "doctor.query"}); err == nil {
		t.Fatal("missing url should fail")
	}
}

func TestInProcessExecutorRejectsGuardianWrites(t *testing.T) {
	exec := &inProcessRunbookExecutor{}
	if _, err := exec.ExecuteStep(context.Background(), nil, runbookpkg.Step{
		Action: "guardian.reconcile", With: map[string]string{"partition": "doctor"},
	}); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("err=%v", err)
	}
}
