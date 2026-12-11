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
  - { id: x, action: guardian.reconcile }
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
