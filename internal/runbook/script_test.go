package runbook

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestBuildScriptJob(t *testing.T) {
	doc, err := BuildScriptJob(ScriptOptions{Image: "busybox:1.36", Script: "echo hi", Namespace: "ops"})
	if err != nil {
		t.Fatal(err)
	}
	var job map[string]any
	if err := yaml.Unmarshal(doc, &job); err != nil {
		t.Fatal(err)
	}
	if job["kind"] != "Job" {
		t.Fatalf("kind = %v", job["kind"])
	}
	spec := job["spec"].(map[string]any)
	if spec["backoffLimit"] != 0 {
		t.Fatalf("backoffLimit = %v", spec["backoffLimit"])
	}
	pod := spec["template"].(map[string]any)["spec"].(map[string]any)
	if pod["automountServiceAccountToken"] != false || pod["restartPolicy"] != "Never" {
		t.Fatalf("pod = %#v", pod)
	}
	container := pod["containers"].([]any)[0].(map[string]any)
	security := container["securityContext"].(map[string]any)
	if security["allowPrivilegeEscalation"] != false || security["readOnlyRootFilesystem"] != true {
		t.Fatalf("security = %#v", security)
	}
	caps := security["capabilities"].(map[string]any)
	if drops := caps["drop"].([]any); len(drops) != 1 || drops[0] != "ALL" {
		t.Fatalf("capabilities = %#v", caps)
	}
	if _, ok := pod["volumes"]; !ok {
		t.Fatal("missing tmp volume")
	}
	if _, err := BuildScriptJob(ScriptOptions{}); err == nil {
		t.Fatal("empty options should fail")
	}
	withNet, err := BuildScriptJob(ScriptOptions{Image: "busybox", Script: "x", AllowNetwork: []string{"10.0.0.0/8"}})
	if err != nil || !strings.Contains(string(withNet), "NetworkPolicy") {
		t.Fatalf("network policy = %s err=%v", withNet, err)
	}
}

func TestRedactOutput(t *testing.T) {
	input := "token=abcdef\npassword: hunter2\nAuthorization: Bearer abc.def.ghi\nnormal line"
	out := RedactOutput(input)
	if strings.Contains(out, "abcdef") || strings.Contains(out, "hunter2") || strings.Contains(out, "abc.def.ghi") {
		t.Fatalf("not redacted: %s", out)
	}
	if !strings.Contains(out, "normal line") {
		t.Fatalf("lost output: %s", out)
	}
}

func TestScriptSandboxRun(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "kubectl")
	script := "#!/bin/sh\ncase \"$*\" in\n  *\" logs \"*) echo 'hello password=abc';;\nesac\nexit 0\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	sandbox := &ScriptSandbox{Kubectl: fake, ImageAllowlist: []string{"busybox:1.36"}}
	out, err := sandbox.Run(context.Background(), ScriptOptions{Image: "busybox:1.36", Script: "echo hi", Namespace: "ops"})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(out, "hello password=[redacted]") {
		t.Fatalf("out = %q", out)
	}
	if _, err := sandbox.Run(context.Background(), ScriptOptions{Image: "evil:latest", Script: "x"}); err == nil {
		t.Fatal("non-allowlisted image should fail")
	}
	if _, err := (&ScriptSandbox{Kubectl: fake}).Run(context.Background(), ScriptOptions{Image: "busybox", Script: "x"}); err == nil {
		t.Fatal("empty allowlist should fail")
	}
}

func TestScriptSignature(t *testing.T) {
	key := []byte("test-key")
	script := "echo hi\n"
	signature := SignScript(key, script)
	if !VerifyScript(key, script, signature) {
		t.Fatal("signature did not verify")
	}
	if VerifyScript(key, script, "deadbeef") {
		t.Fatal("bad signature verified")
	}
	if VerifyScript([]byte("other"), script, signature) {
		t.Fatal("signature verified with the wrong key")
	}

	sandbox := &ScriptSandbox{SigningKey: key}
	if err := sandbox.verifySignature(ScriptOptions{Script: script}); err == nil {
		t.Fatal("unsigned script accepted")
	}
	if err := sandbox.verifySignature(ScriptOptions{Script: script, Signature: signature}); err != nil {
		t.Fatalf("signed script rejected: %v", err)
	}

	required := &ScriptSandbox{RequireSignature: true}
	if err := required.verifySignature(ScriptOptions{Script: script}); err == nil {
		t.Fatal("unsigned script accepted without a key")
	}
}
