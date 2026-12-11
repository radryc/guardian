package main

import (
	"bytes"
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
