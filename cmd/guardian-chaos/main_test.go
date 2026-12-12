package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/radryc/guardian/internal/chaos"
)

const experimentYAML = `
version: 1
id: exp-1
name: Pod kill
tenant: default
partition: payments
target:
  kind: selector
  labels:
    app: api
    namespace: payments
  maxAffected: 1
fault:
  type: pod-kill
  duration: 1ms
guards:
  environment: staging
`

func writeExperiment(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "exp.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestValidateAndPlan(t *testing.T) {
	path := writeExperiment(t, experimentYAML)
	var out, errOut bytes.Buffer
	if code := realMain([]string{"validate", "--file", path}, &out, &errOut); code != 0 {
		t.Fatalf("validate code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "valid experiment exp-1") {
		t.Fatalf("out=%s", out.String())
	}
	out.Reset()
	errOut.Reset()
	if code := realMain([]string{"plan", "--file", path}, &out, &errOut); code != 0 {
		t.Fatalf("plan code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "kind: PodChaos") || !strings.Contains(out.String(), "pod-kill") {
		t.Fatalf("plan=%s", out.String())
	}
	out.Reset()
	if code := realMain([]string{"run", "--file", path, "--dry-run"}, &out, &errOut); code != 0 {
		t.Fatalf("dry-run code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "PodChaos") {
		t.Fatalf("dry-run=%s", out.String())
	}
}

func TestValidateRejectsProtectedTarget(t *testing.T) {
	path := writeExperiment(t, strings.Replace(experimentYAML, "app: api", "app: monofs", 1))
	var out, errOut bytes.Buffer
	if code := realMain([]string{"validate", "--file", path}, &out, &errOut); code != 1 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(errOut.String(), "protected") {
		t.Fatalf("stderr=%s", errOut.String())
	}
}

func TestReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.json")
	report := runReport{
		Version: 1, Status: "succeeded",
		Experiment: chaos.Experiment{ID: "exp-1", Fault: chaos.Fault{Type: chaos.FaultPodKill, Duration: "5m"}},
	}
	data, _ := json.Marshal(report)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := realMain([]string{"report", "--file", path}, &out, &errOut); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "status=succeeded") {
		t.Fatalf("out=%s", out.String())
	}
}

func TestWorkerOnce(t *testing.T) {
	dir := t.TempDir()
	reports := filepath.Join(dir, "runs")
	probe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer probe.Close()
	experiment := strings.Replace(experimentYAML, "duration: 1ms", "duration: 1ms", 1) +
		"\nsteadyState:\n  - kind: probe\n    probe: " + probe.URL + "\n"
	if err := os.WriteFile(filepath.Join(dir, "exp.yaml"), []byte(experiment), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeKubectl := filepath.Join(dir, "kubectl")
	if err := os.WriteFile(fakeKubectl, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := realMain([]string{
		"worker", "--dir", dir, "--report-dir", reports, "--kubectl", fakeKubectl, "--once",
	}, &out, &errOut)
	if code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "status=succeeded") {
		t.Fatalf("out=%s", out.String())
	}
	entries, err := os.ReadDir(reports)
	if err != nil || len(entries) != 1 {
		t.Fatalf("reports=%v err=%v", entries, err)
	}
}
