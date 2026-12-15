package runbook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// ScriptSandbox runs a runbook script as a locked-down Kubernetes Job.
type ScriptSandbox struct {
	Kubectl          string
	Namespace        string
	ImageAllowlist   []string
	Timeout          time.Duration
	NetworkAllowlist []string
	// SigningKey verifies the HMAC-SHA256 signature carried in
	// ScriptOptions.Signature. When a key is configured, every script must be
	// signed. RequireSignature forces the check even without a key (which
	// then only accepts an empty key, i.e. refuses every script) so an
	// operator cannot silently run unsigned text.
	SigningKey       []byte
	RequireSignature bool
}

// ScriptOptions is one script invocation.
type ScriptOptions struct {
	Image        string
	Script       string
	Namespace    string
	Timeout      time.Duration
	AllowNetwork []string
	// Signature is the hex HMAC-SHA256 of Script over ScriptSandbox.SigningKey.
	Signature string
}

// SignScript returns the hex HMAC-SHA256 of script using key.
func SignScript(key []byte, script string) string {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(script))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyScript checks a hex HMAC-SHA256 signature in constant time.
func VerifyScript(key []byte, script, signature string) bool {
	got, err := hex.DecodeString(strings.TrimSpace(signature))
	if err != nil || len(got) == 0 {
		return false
	}
	want := hmac.New(sha256.New, key)
	_, _ = want.Write([]byte(script))
	return subtle.ConstantTimeCompare(got, want.Sum(nil)) == 1
}

const scriptJobPrefix = "runbook-script-"

// BuildScriptJob renders the Job and (when an allowlist is set) a deny-all
// egress NetworkPolicy. The script runs as non-root with a read-only rootfs,
// no service-account token, dropped capabilities, and bounded resources.
func BuildScriptJob(opts ScriptOptions) ([]byte, error) {
	if strings.TrimSpace(opts.Image) == "" {
		return nil, fmt.Errorf("runbook: script image is required")
	}
	if strings.TrimSpace(opts.Script) == "" {
		return nil, fmt.Errorf("runbook: script text is required")
	}
	namespace := strings.TrimSpace(opts.Namespace)
	if namespace == "" {
		namespace = "default"
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	name := scriptJobName(opts.Script)
	runAsUser := int64(65532)
	readOnly := true
	allowPrivilege := false
	automount := false
	backoff := int32(0)
	deadline := int64(timeout.Seconds())
	cpuLimit := "500m"
	memLimit := "256Mi"
	tmpSize := "64Mi"

	job := map[string]any{
		"apiVersion": "batch/v1",
		"kind":       "Job",
		"metadata": map[string]any{
			"name": name, "namespace": namespace,
			"labels": map[string]string{"guardian.strata/runbook-script": "true"},
		},
		"spec": map[string]any{
			"backoffLimit":            backoff,
			"activeDeadlineSeconds":   deadline,
			"ttlSecondsAfterFinished": int64(600),
			"template": map[string]any{
				"metadata": map[string]any{"labels": map[string]string{"guardian.strata/runbook-script": "true"}},
				"spec": map[string]any{
					"automountServiceAccountToken": automount,
					"restartPolicy":                "Never",
					"securityContext":              map[string]any{"runAsNonRoot": true, "runAsUser": runAsUser, "fsGroup": runAsUser},
					"containers": []any{map[string]any{
						"name":    "script",
						"image":   opts.Image,
						"command": []string{"/bin/sh", "-c", opts.Script},
						"securityContext": map[string]any{
							"allowPrivilegeEscalation": allowPrivilege,
							"readOnlyRootFilesystem":   readOnly,
							"capabilities":             map[string]any{"drop": []string{"ALL"}},
						},
						"resources": map[string]any{
							"limits":   map[string]string{"cpu": cpuLimit, "memory": memLimit},
							"requests": map[string]string{"cpu": "100m", "memory": "64Mi"},
						},
						"volumeMounts": []any{map[string]any{"name": "tmp", "mountPath": "/tmp"}},
					}},
					"volumes": []any{map[string]any{"name": "tmp", "emptyDir": map[string]any{"sizeLimit": tmpSize}}},
				},
			},
		},
	}
	jobDoc, err := yaml.Marshal(job)
	if err != nil {
		return nil, err
	}
	if len(opts.AllowNetwork) == 0 {
		return jobDoc, nil
	}
	policy := map[string]any{
		"apiVersion": "networking.k8s.io/v1",
		"kind":       "NetworkPolicy",
		"metadata": map[string]any{
			"name": name, "namespace": namespace,
			"labels": map[string]string{"guardian.strata/runbook-script": "true"},
		},
		"spec": map[string]any{
			"podSelector": map[string]any{"matchLabels": map[string]string{"guardian.strata/runbook-script": "true"}},
			"policyTypes": []string{"Egress"},
			"egress":      []any{},
		},
	}
	for _, target := range opts.AllowNetwork {
		target = strings.TrimSpace(target)
		if target == "" {
			continue
		}
		policy["spec"].(map[string]any)["egress"] = append(policy["spec"].(map[string]any)["egress"].([]any), map[string]any{
			"to": []any{map[string]any{"ipBlock": map[string]any{"cidr": target}}},
		})
	}
	policyDoc, err := yaml.Marshal(policy)
	if err != nil {
		return nil, err
	}
	return append(append(jobDoc, []byte("---\n")...), policyDoc...), nil
}

func scriptJobName(script string) string {
	sum := sha256.Sum256([]byte(script))
	return scriptJobPrefix + hex.EncodeToString(sum[:6])
}

// Run applies the Job, waits for completion, captures logs, and always reaps
// both the Job and the NetworkPolicy.
func (s *ScriptSandbox) Run(ctx context.Context, opts ScriptOptions) (string, error) {
	if err := s.verifySignature(opts); err != nil {
		return "", err
	}
	if strings.TrimSpace(opts.Namespace) == "" {
		opts.Namespace = s.Namespace
	}
	if opts.Timeout <= 0 {
		opts.Timeout = s.Timeout
	}
	if err := s.validateImage(opts.Image); err != nil {
		return "", err
	}
	if len(s.NetworkAllowlist) > 0 && len(opts.AllowNetwork) == 0 {
		opts.AllowNetwork = s.NetworkAllowlist
	}
	manifest, err := BuildScriptJob(opts)
	if err != nil {
		return "", err
	}
	kubectl := strings.TrimSpace(s.Kubectl)
	if kubectl == "" {
		kubectl = "kubectl"
	}
	name := scriptJobName(opts.Script)
	namespace := opts.Namespace
	if namespace == "" {
		namespace = "default"
	}
	apply := exec.CommandContext(ctx, kubectl, "apply", "-n", namespace, "-f", "-")
	apply.Stdin = bytes.NewReader(manifest)
	if out, err := apply.CombinedOutput(); err != nil {
		return "", fmt.Errorf("script apply: %w: %s", err, strings.TrimSpace(string(out)))
	}
	defer func() {
		del := exec.CommandContext(context.Background(), kubectl, "delete", "-n", namespace, "-f", "-", "--ignore-not-found", "--wait=false")
		del.Stdin = bytes.NewReader(manifest)
		_ = del.Run()
	}()
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	wait := exec.CommandContext(ctx, kubectl, "-n", namespace, "wait", "--for=condition=complete", "job/"+name, "--timeout="+timeout.Round(time.Second).String())
	if out, err := wait.CombinedOutput(); err != nil {
		// Capture logs from a failed/timed-out Job before returning.
		logs, _ := exec.CommandContext(context.Background(), kubectl, "-n", namespace, "logs", "job/"+name, "--tail=200").CombinedOutput()
		return RedactOutput(string(logs)), fmt.Errorf("script wait: %w: %s", err, strings.TrimSpace(string(out)))
	}
	logs, err := exec.CommandContext(ctx, kubectl, "-n", namespace, "logs", "job/"+name, "--tail=500").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("script logs: %w", err)
	}
	return RedactOutput(string(logs)), nil
}

func (s *ScriptSandbox) verifySignature(opts ScriptOptions) error {
	if !s.RequireSignature && len(s.SigningKey) == 0 {
		return nil
	}
	if len(s.SigningKey) == 0 {
		return fmt.Errorf("runbook: signed script text is required but no signing key is configured")
	}
	if !VerifyScript(s.SigningKey, opts.Script, opts.Signature) {
		return fmt.Errorf("runbook: script signature is missing or invalid")
	}
	return nil
}

func (s *ScriptSandbox) validateImage(image string) error {
	image = strings.TrimSpace(image)
	if image == "" {
		return fmt.Errorf("runbook: script image is required")
	}
	if len(s.ImageAllowlist) == 0 {
		return fmt.Errorf("runbook: script sandbox has no image allowlist")
	}
	for _, allowed := range s.ImageAllowlist {
		if strings.TrimSpace(allowed) == image {
			return nil
		}
	}
	return fmt.Errorf("runbook: script image %q is not allowlisted", image)
}

var (
	secretAssignment = regexp.MustCompile(`(?i)\b(token|password|passwd|secret|api[_-]?key|authorization)\s*[:=]\s*\S+`)
	bearerValue      = regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/-]+=*`)
)

// RedactOutput removes obvious credentials from captured script output.
func RedactOutput(output string) string {
	out := bearerValue.ReplaceAllString(output, "Bearer [redacted]")
	out = secretAssignment.ReplaceAllString(out, "$1=[redacted]")
	return out
}
