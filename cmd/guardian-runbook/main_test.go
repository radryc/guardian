package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeRunbook(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "runbook.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write runbook: %v", err)
	}
	return path
}

const validRunbook = `
version: 1
id: rb-test
name: Test runbook
parameters:
  - name: env
    type: string
    required: true
steps:
  - id: wait
    action: wait
    with: { duration: 1ms }
  - id: notify
    action: notify
    with: { message: hello }
  - id: approve
    action: approval
  - id: after
    action: notify
    with: { message: done }
`

func TestValidateCommand(t *testing.T) {
	path := writeRunbook(t, validRunbook)
	var out, errOut bytes.Buffer
	if code := realMain([]string{"validate", "--file", path}, &out, &errOut); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "valid runbook rb-test") {
		t.Fatalf("out=%s", out.String())
	}
}

func TestValidateRejectsBadRunbook(t *testing.T) {
	path := writeRunbook(t, "version: 1\nid: x\nname: X\nsteps: []\n")
	var out, errOut bytes.Buffer
	if code := realMain([]string{"validate", "--file", path}, &out, &errOut); code != 1 {
		t.Fatalf("code=%d", code)
	}
}

func TestRunDryRunStopsAtApproval(t *testing.T) {
	path := writeRunbook(t, validRunbook)
	var out, errOut bytes.Buffer
	code := realMain([]string{"run", "--file", path, "--dry-run", "--param", "env=prod"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "state=awaiting_approval") || !strings.Contains(out.String(), "approval required") {
		t.Fatalf("out=%s", out.String())
	}
	if !strings.Contains(out.String(), "dry-run wait") {
		t.Fatalf("dry-run not shown: %s", out.String())
	}
}

func TestRunApproveContinues(t *testing.T) {
	path := writeRunbook(t, validRunbook)
	var out, errOut bytes.Buffer
	code := realMain([]string{"run", "--file", path, "--dry-run", "--param", "env=prod", "--approve", "alice"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "state=succeeded") || !strings.Contains(out.String(), "notify: done") {
		t.Fatalf("out=%s", out.String())
	}
}

func TestRunJSON(t *testing.T) {
	path := writeRunbook(t, `
version: 1
id: rb-json
name: JSON
steps:
  - { id: n, action: notify, with: { message: hi } }
`)
	var out, errOut bytes.Buffer
	if code := realMain([]string{"run", "--file", path, "--format", "json"}, &out, &errOut); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"state":"succeeded"`) || !strings.Contains(out.String(), `"runbookId":"rb-json"`) {
		t.Fatalf("out=%s", out.String())
	}
}

func TestRunFailsUnsupportedAction(t *testing.T) {
	path := writeRunbook(t, `
version: 1
id: rb-bad
name: Bad
steps:
  - { id: x, action: bogus.action }
`)
	var out, errOut bytes.Buffer
	if code := realMain([]string{"run", "--file", path}, &out, &errOut); code != 1 {
		t.Fatalf("code=%d out=%s", code, out.String())
	}
	if !strings.Contains(out.String(), "unsupported action") {
		t.Fatalf("out=%s", out.String())
	}
}

func TestRunMissingParameter(t *testing.T) {
	path := writeRunbook(t, validRunbook)
	var out, errOut bytes.Buffer
	if code := realMain([]string{"run", "--file", path, "--dry-run"}, &out, &errOut); code != 1 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(errOut.String(), "parameter \"env\" is required") {
		t.Fatalf("stderr=%s", errOut.String())
	}
}

func TestRunInterpolatesParameters(t *testing.T) {
	path := writeRunbook(t, `
version: 1
id: rb-param
name: Param
parameters:
  - { name: env, type: string, required: true }
steps:
  - { id: n, action: notify, with: { message: "env=${env}" } }
`)
	var out, errOut bytes.Buffer
	if code := realMain([]string{"run", "--file", path, "--param", "env=staging"}, &out, &errOut); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "notify: env=staging") {
		t.Fatalf("out=%s", out.String())
	}
}

func fakeGuardianctl(t *testing.T, dir string) (string, string) {
	t.Helper()
	logPath := filepath.Join(dir, "args.log")
	script := filepath.Join(dir, "guardianctl")
	body := "#!/bin/sh\nprintf 'args=%s\\n' \"$*\" > " + logPath + "\nprintf 'router=%s token=%s\\n' \"$GUARDIAN_MONOFS_ROUTER\" \"$GUARDIAN_MONOFS_TOKEN\" >> " + logPath + "\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("write fake guardianctl: %v", err)
	}
	return script, logPath
}

const reconcileRunbook = `
version: 1
id: rb-reconcile
name: Reconcile
steps:
  - id: reconcile
    action: guardian.reconcile
    with: { partition: doctor, wait: "true" }
`

func TestRunGuardianReconcile(t *testing.T) {
	dir := t.TempDir()
	script, logPath := fakeGuardianctl(t, dir)
	path := writeRunbook(t, reconcileRunbook)
	var out, errOut bytes.Buffer
	code := realMain([]string{
		"run", "--file", path, "--allow-writes",
		"--guardianctl", script, "--monofs-router", "127.0.0.1:9090", "--monofs-token", "tok",
	}, &out, &errOut)
	if code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	logged, _ := os.ReadFile(logPath)
	if !strings.Contains(string(logged), "partition reconcile --partition doctor --wait") {
		t.Fatalf("args log = %s", logged)
	}
	if !strings.Contains(string(logged), "router=127.0.0.1:9090 token=tok") {
		t.Fatalf("env log = %s", logged)
	}
}

func TestRunGuardianReconcileRequiresAllowWrites(t *testing.T) {
	dir := t.TempDir()
	script, _ := fakeGuardianctl(t, dir)
	path := writeRunbook(t, reconcileRunbook)
	var out, errOut bytes.Buffer
	if code := realMain([]string{"run", "--file", path, "--guardianctl", script}, &out, &errOut); code != 1 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(out.String(), "pass --allow-writes") {
		t.Fatalf("out=%s", out.String())
	}
}

func TestRunGuardianReconcileDryRun(t *testing.T) {
	dir := t.TempDir()
	script, logPath := fakeGuardianctl(t, dir)
	path := writeRunbook(t, reconcileRunbook)
	var out, errOut bytes.Buffer
	if code := realMain([]string{"run", "--file", path, "--dry-run", "--guardianctl", script}, &out, &errOut); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "dry-run guardian.reconcile doctor") {
		t.Fatalf("out=%s", out.String())
	}
	if _, err := os.Stat(logPath); err == nil {
		t.Fatal("dry-run executed guardianctl")
	}
}

func TestRunGuardianRollback(t *testing.T) {
	dir := t.TempDir()
	script, logPath := fakeGuardianctl(t, dir)
	path := writeRunbook(t, `
version: 1
id: rb-rollback
name: Rollback
steps:
  - id: rollback
    action: guardian.rollback
    with: { partition: doctor, tag: "20261211-1200" }
`)
	var out, errOut bytes.Buffer
	if code := realMain([]string{"run", "--file", path, "--allow-writes", "--guardianctl", script}, &out, &errOut); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	logged, _ := os.ReadFile(logPath)
	if !strings.Contains(string(logged), "partition rollback --partition doctor --tag 20261211-1200") {
		t.Fatalf("args log = %s", logged)
	}
}

func TestWorkerOnce(t *testing.T) {
	dir := t.TempDir()
	runbookDir := filepath.Join(dir, ".runbooks")
	queueDir := filepath.Join(dir, ".queues", "runbook")
	if err := os.MkdirAll(runbookDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(queueDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runbookDir, "rb-worker.yaml"), []byte(`
version: 1
id: rb-worker
name: Worker
steps:
  - { id: n, action: notify, with: { message: hi } }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	request := `{"runId":"run1","runbookId":"rb-worker","tenant":"default"}`
	if err := os.WriteFile(filepath.Join(queueDir, "run1.json"), []byte(request), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := realMain([]string{"worker", "--store-dir", dir, "--once"}, &out, &errOut); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	state, err := os.ReadFile(filepath.Join(dir, ".runs", "runbook", "run1.json"))
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if !strings.Contains(string(state), `"state":"succeeded"`) {
		t.Fatalf("state=%s", state)
	}
	if _, err := os.Stat(filepath.Join(queueDir, "run1.json")); err == nil {
		t.Fatal("queue request still present")
	}
}

func TestWorkerOnceIdle(t *testing.T) {
	dir := t.TempDir()
	var out, errOut bytes.Buffer
	if code := realMain([]string{"worker", "--store-dir", dir, "--once"}, &out, &errOut); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "idle") {
		t.Fatalf("out=%s", out.String())
	}
}

const approvalRunbook = `
version: 1
id: rb-approve
name: Approval
steps:
  - { id: n1, action: notify, with: { message: before } }
  - { id: gate, action: approval }
  - { id: n2, action: notify, with: { message: after } }
`

func setupStore(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".runbooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".runbooks", "rb-approve.yaml"), []byte(approvalRunbook), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSubmitWorkerApproveFlow(t *testing.T) {
	dir := setupStore(t)
	var out, errOut bytes.Buffer
	if code := realMain([]string{"submit", "--store-dir", dir, "--runbook", "rb-approve", "--format", "json"}, &out, &errOut); code != 0 {
		t.Fatalf("submit code=%d stderr=%s", code, errOut.String())
	}
	var request struct {
		RunID string `json:"runId"`
	}
	if err := json.Unmarshal(out.Bytes(), &request); err != nil {
		t.Fatalf("decode submit: %v (%s)", err, out.String())
	}
	out.Reset()
	errOut.Reset()
	if code := realMain([]string{"worker", "--store-dir", dir, "--once"}, &out, &errOut); code != 0 {
		t.Fatalf("worker code=%d stderr=%s", code, errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := realMain([]string{"runs", "--store-dir", dir}, &out, &errOut); code != 0 {
		t.Fatalf("runs code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "awaiting_approval") {
		t.Fatalf("runs out=%s", out.String())
	}
	out.Reset()
	errOut.Reset()
	if code := realMain([]string{"approve", "--store-dir", dir, "--run", request.RunID, "--approver", "alice", "--format", "json"}, &out, &errOut); code != 0 {
		t.Fatalf("approve code=%d stderr=%s", code, errOut.String())
	}
	var run struct {
		State      string `json:"state"`
		ApprovedBy string `json:"approvedBy"`
	}
	if err := json.Unmarshal(out.Bytes(), &run); err != nil {
		t.Fatalf("decode approve: %v (%s)", err, out.String())
	}
	if run.State != "succeeded" || run.ApprovedBy != "alice" {
		t.Fatalf("run=%+v", run)
	}
	out.Reset()
	errOut.Reset()
	if code := realMain([]string{"approve", "--store-dir", dir, "--run", request.RunID, "--approver", "bob"}, &out, &errOut); code != 1 {
		t.Fatalf("second approve code=%d", code)
	}
}

func TestRunbooksCommand(t *testing.T) {
	dir := setupStore(t)
	var out, errOut bytes.Buffer
	if code := realMain([]string{"runbooks", "--store-dir", dir}, &out, &errOut); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "rb-approve") || !strings.Contains(out.String(), "Approval") {
		t.Fatalf("out=%s", out.String())
	}
	out.Reset()
	if code := realMain([]string{"runbooks", "--store-dir", dir, "--format", "json"}, &out, &errOut); code != 0 {
		t.Fatalf("json code=%d", code)
	}
	if !strings.Contains(out.String(), `"id":"rb-approve"`) {
		t.Fatalf("json out=%s", out.String())
	}
}

func TestRunsEmpty(t *testing.T) {
	dir := t.TempDir()
	var out, errOut bytes.Buffer
	if code := realMain([]string{"runs", "--store-dir", dir}, &out, &errOut); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "no runs") {
		t.Fatalf("out=%s", out.String())
	}
}

func TestSubmitParamValidation(t *testing.T) {
	dir := setupStore(t)
	var out, errOut bytes.Buffer
	if code := realMain([]string{"submit", "--store-dir", dir, "--runbook", "rb-approve", "--param", "oops"}, &out, &errOut); code != 2 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(errOut.String(), "invalid --param") {
		t.Fatalf("stderr=%s", errOut.String())
	}
}

func TestDenyAndCancelCommands(t *testing.T) {
	dir := setupStore(t)
	queue := func() string {
		var out, errOut bytes.Buffer
		if code := realMain([]string{"submit", "--store-dir", dir, "--runbook", "rb-approve", "--format", "json"}, &out, &errOut); code != 0 {
			t.Fatalf("submit code=%d stderr=%s", code, errOut.String())
		}
		var request struct {
			RunID string `json:"runId"`
		}
		_ = json.Unmarshal(out.Bytes(), &request)
		out.Reset()
		if code := realMain([]string{"worker", "--store-dir", dir, "--once"}, &out, &errOut); code != 0 {
			t.Fatalf("worker code=%d stderr=%s", code, errOut.String())
		}
		return request.RunID
	}

	first := queue()
	var out, errOut bytes.Buffer
	if code := realMain([]string{"deny", "--store-dir", dir, "--run", first, "--actor", "alice", "--format", "json"}, &out, &errOut); code != 0 {
		t.Fatalf("deny code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"state":"denied"`) || !strings.Contains(out.String(), `"deniedBy":"alice"`) {
		t.Fatalf("deny out=%s", out.String())
	}

	second := queue()
	out.Reset()
	errOut.Reset()
	if code := realMain([]string{"cancel", "--store-dir", dir, "--run", second, "--actor", "bob", "--format", "json"}, &out, &errOut); code != 0 {
		t.Fatalf("cancel code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"state":"cancelled"`) || !strings.Contains(out.String(), `"cancelledBy":"bob"`) {
		t.Fatalf("cancel out=%s", out.String())
	}
	if code := realMain([]string{"cancel", "--store-dir", dir, "--run", second, "--actor", "bob"}, &out, &errOut); code != 1 {
		t.Fatalf("second cancel code=%d", code)
	}
}

func TestRunScriptSandboxGating(t *testing.T) {
	body := `
version: 1
id: rb-script
name: Script
steps:
  - id: s
    action: script
    with: { image: "busybox:1.36", script: "echo hi" }
`
	path := writeRunbook(t, body)
	var out, errOut bytes.Buffer
	if code := realMain([]string{"run", "--file", path, "--dry-run"}, &out, &errOut); code != 1 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String()+errOut.String(), "requires --allow-script") {
		t.Fatalf("stdout=%s stderr=%s", out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := realMain([]string{"run", "--file", path, "--dry-run", "--allow-script", "--script-image", "busybox:1.36"}, &out, &errOut); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "dry-run script image=busybox:1.36") {
		t.Fatalf("out=%s", out.String())
	}
}
