package bootstrap

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// RenderTemplate renders a single template file with envsubst.
// extra is merged into the base env for this render (e.g., SUFFIX, NODE_NAME).
func RenderTemplate(templatePath string, baseEnv Env, extra Env) (string, error) {
	tmpl, err := os.ReadFile(templatePath)
	if err != nil {
		return "", fmt.Errorf("reading template %s: %w", templatePath, err)
	}

	// Build the environment for envsubst
	cmdEnv := os.Environ()
	for k, v := range baseEnv {
		cmdEnv = append(cmdEnv, fmt.Sprintf("%s=%s", k, v))
	}
	for k, v := range extra {
		cmdEnv = append(cmdEnv, fmt.Sprintf("%s=%s", k, v))
	}

	cmd := exec.Command("envsubst")
	cmd.Env = cmdEnv
	cmd.Stdin = bytes.NewReader(tmpl)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("envsubst %s: %w\n%s", templatePath, err, stderr.String())
	}

	return stdout.String(), nil
}

// ApplyTemplate renders and applies a template via kubectl apply.
// Set dryRun to true for --dry-run=client mode.
func ApplyTemplate(ctx context.Context, templatePath string, baseEnv Env, extra Env, dryRun bool) error {
	rendered, err := RenderTemplate(templatePath, baseEnv, extra)
	if err != nil {
		return err
	}

	fmt.Fprintf(os.Stderr, "+ kubectl apply -f - (<<< %d bytes from %s)\n", len(rendered), filepath.Base(templatePath))
	if dryRun {
		// Print first 200 chars for preview
		preview := rendered
		if len(preview) > 200 {
			preview = preview[:200] + "..."
		}
		fmt.Println(preview)
		return nil
	}

	cmd := exec.CommandContext(ctx, "kubectl", "apply", "-f", "-")
	cmd.Stdin = strings.NewReader(rendered)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// ApplyTemplatesForEach applies a template once for each suffix value.
// E.g., deploy-node.yaml rendered for node-a, node-b, node-c, node-d, node-e.
func ApplyTemplatesForEach(ctx context.Context, templatePath string, baseEnv Env, extraFn func(suffix string) Env, suffixes []string, dryRun bool) error {
	return ApplyTemplatesForEachWait(ctx, templatePath, baseEnv, extraFn, suffixes, dryRun, nil)
}

// ApplyTemplatesForEachWait applies a template once per suffix, invoking
// afterApply after each render+apply and before moving to the next suffix.
// It is used for replicated stateful workloads (MonoFS nodes, fetchers) where
// recreating every replica back-to-back would drop quorum or lose all
// redundancy. A nil afterApply behaves like ApplyTemplatesForEach.
func ApplyTemplatesForEachWait(ctx context.Context, templatePath string, baseEnv Env, extraFn func(suffix string) Env, suffixes []string, dryRun bool, afterApply func(ctx context.Context, suffix string) error) error {
	for _, suffix := range suffixes {
		extra := extraFn(suffix)
		if err := ApplyTemplate(ctx, templatePath, baseEnv, extra, dryRun); err != nil {
			return fmt.Errorf("rendering %s for %s: %w", templatePath, suffix, err)
		}
		if afterApply != nil {
			if err := afterApply(ctx, suffix); err != nil {
				return fmt.Errorf("waiting for %s after applying %s: %w", suffix, templatePath, err)
			}
		}
	}
	return nil
}

// BuildMonoFSImages builds all MonoFS Docker images from the monofs sibling repo.
func BuildMonoFSImages(ctx context.Context, cfg *Config, dryRun bool) error {
	img := cfg.Storage.Images
	targets := []struct {
		target string
		tag    string
	}{
		{"server", img.Server},
		{"router", img.Router},
		{"fetcher", img.Fetcher},
		{"search", img.Search},
		{"registry", img.Registry},
	}

	monofsDir := os.Getenv("MONOFS_REPO_DIR")
	if monofsDir == "" {
		monofsDir = filepath.Join(findRoot(), "..", "monofs")
	}
	sqlagDir := os.Getenv("SQLAGREGATOR_REPO_DIR")
	if sqlagDir == "" {
		sqlagDir = filepath.Join(findRoot(), "..", "sqlagregator")
	}

	for _, t := range targets {
		fmt.Fprintf(os.Stderr, "=== building %s (%s) ===\n", t.target, t.tag)
		if err := Run(ctx, dryRun, "docker", "build", "-t", t.tag, "--target", t.target,
			"--build-context", "sqlagregator="+sqlagDir, monofsDir); err != nil {
			return fmt.Errorf("building monofs %s: %w", t.target, err)
		}
	}

	// Build the DuckDB query sidecar. It is intentionally a separate image:
	// DuckDB requires CGO/glibc while the storage server image is Alpine.
	fmt.Fprintf(os.Stderr, "=== building logquery (%s) ===\n", img.LogQuery)
	logqueryDockerfile := filepath.Join(monofsDir, "Dockerfile.logquery")
	if err := Run(ctx, dryRun, "docker", "build", "-t", img.LogQuery, "-f", logqueryDockerfile,
		"--build-context", "sqlagregator="+sqlagDir, monofsDir); err != nil {
		return fmt.Errorf("building monofs logquery: %w", err)
	}

	// Build LB image. The LB module replaces kvs and monofs with sibling
	// checkouts, so both must be passed as named BuildKit contexts.
	lbDir := os.Getenv("LB_REPO_DIR")
	if lbDir == "" {
		lbDir = filepath.Join(findRoot(), "..", "lb")
	}
	kvsDir := os.Getenv("KVS_REPO_DIR")
	if kvsDir == "" {
		kvsDir = filepath.Join(findRoot(), "..", "kvs")
	}
	fmt.Fprintf(os.Stderr, "=== building lb (%s) ===\n", img.LB)
	dockerfile := filepath.Join(lbDir, "Dockerfile")
	if err := Run(ctx, dryRun, "docker", "build",
		"-t", img.LB,
		"-f", dockerfile,
		"--build-context", "kvs="+kvsDir,
		"--build-context", "monofs="+monofsDir,
		lbDir,
	); err != nil {
		return fmt.Errorf("building lb: %w", err)
	}

	return nil
}

// BuildGuardianImages builds guardian Docker images.
func BuildGuardianImages(ctx context.Context, cfg *Config, dryRun bool) error {
	guardianDir := os.Getenv("GUARDIAN_REPO_DIR")
	if guardianDir == "" {
		guardianDir = filepath.Join(findRoot(), "..", "guardian")
	}
	monofsDir := os.Getenv("MONOFS_REPO_DIR")
	if monofsDir == "" {
		monofsDir = filepath.Join(findRoot(), "..", "monofs")
	}
	kvsDir := os.Getenv("KVS_REPO_DIR")
	if kvsDir == "" {
		kvsDir = filepath.Join(findRoot(), "..", "kvs")
	}
	img := cfg.Guardian.Images

	// Build guardiand
	fmt.Fprintf(os.Stderr, "=== building guardiand (%s) ===\n", img.Guardiand)
	if err := Run(ctx, dryRun, "docker", "build",
		"-t", img.Guardiand,
		"--build-context", "monofs="+monofsDir,
		"--build-context", "kvs="+kvsDir,
		guardianDir,
	); err != nil {
		return fmt.Errorf("building guardiand: %w", err)
	}

	// Build K8s pusher
	fmt.Fprintf(os.Stderr, "=== building guardian-pusher-k8s (%s) ===\n", img.PusherK8s)
	k8sDockerfile := filepath.Join(guardianDir, "Dockerfile.pusher-k8s")
	if err := Run(ctx, dryRun, "docker", "build",
		"-t", img.PusherK8s,
		"-f", k8sDockerfile,
		"--build-context", "monofs="+monofsDir,
		"--build-context", "kvs="+kvsDir,
		guardianDir,
	); err != nil {
		return fmt.Errorf("building k8s pusher: %w", err)
	}

	// Build AWS pusher (if enabled)
	if cfg.Guardian.Pushers.AWS.Enabled {
		fmt.Fprintf(os.Stderr, "=== building guardian-pusher-aws (%s) ===\n", img.PusherAws)
		awsDockerfile := filepath.Join(guardianDir, "Dockerfile.pusher-aws")
		if err := Run(ctx, dryRun, "docker", "build",
			"-t", img.PusherAws,
			"-f", awsDockerfile,
			"--build-context", "monofs="+monofsDir,
			"--build-context", "kvs="+kvsDir,
			guardianDir,
		); err != nil {
			return fmt.Errorf("building aws pusher: %w", err)
		}
	}

	// Build Docker pusher
	fmt.Fprintf(os.Stderr, "=== building guardian-pusher-docker (%s) ===\n", img.PusherDocker)
	dockerPusherDockerfile := filepath.Join(guardianDir, "Dockerfile.pusher-docker")
	if err := Run(ctx, dryRun, "docker", "build",
		"-t", img.PusherDocker,
		"-f", dockerPusherDockerfile,
		"--build-context", "monofs="+monofsDir,
		"--build-context", "kvs="+kvsDir,
		guardianDir,
	); err != nil {
		return fmt.Errorf("building docker pusher: %w", err)
	}

	return nil
}

// LoadImagesIntoKind loads images into a kind cluster.
func LoadImagesIntoKind(ctx context.Context, images []string, dryRun bool) error {
	if dryRun {
		for _, img := range images {
			fmt.Fprintf(os.Stderr, "+ kind load docker-image %s\n", img)
		}
		return nil
	}

	// Check if kind cluster exists
	ctxName := kubectlQuery("config", "current-context")
	if !strings.HasPrefix(ctxName, "kind-") {
		return fmt.Errorf("not a kind cluster context: %s", ctxName)
	}

	// Get cluster name from context
	clusterName := strings.TrimPrefix(ctxName, "kind-")

	for _, img := range images {
		fmt.Fprintf(os.Stderr, "+ kind load docker-image %s --name %s\n", img, clusterName)
		cmd := exec.CommandContext(ctx, "kind", "load", "docker-image", img, "--name", clusterName)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("loading image %s into kind: %w", img, err)
		}
	}
	return nil
}

// WaitForDeployment waits for a deployment rollout to complete.
func WaitForDeployment(ctx context.Context, namespace, name string, dryRun bool) error {
	return WaitForDeploymentTimeout(ctx, namespace, name, 120*time.Second, dryRun)
}

// WaitForDeploymentTimeout waits for a deployment rollout to complete.
// A non-positive timeout leaves kubectl's default in place.
func WaitForDeploymentTimeout(ctx context.Context, namespace, name string, timeout time.Duration, dryRun bool) error {
	args := []string{"-n", namespace, "rollout", "status", "deployment/" + name}
	if timeout > 0 {
		args = append(args, fmt.Sprintf("--timeout=%s", timeout))
	}
	if dryRun {
		fmt.Fprintf(os.Stderr, "+ kubectl %s\n", strings.Join(args, " "))
		return nil
	}
	return Run(ctx, false, "kubectl", args...)
}

// ScaleDeployments scales all deployments in a namespace to the given replicas.
func ScaleDeployments(ctx context.Context, namespace string, replicas int, dryRun bool) error {
	return Run(ctx, dryRun, "kubectl", "-n", namespace, "scale", "deployment", "--all", fmt.Sprintf("--replicas=%d", replicas))
}

// DeleteNamespace deletes a namespace (non-blocking).
func DeleteNamespace(ctx context.Context, namespace string, dryRun bool) error {
	return Run(ctx, dryRun, "kubectl", "delete", "namespace", namespace, "--ignore-not-found", "--wait=false")
}

// DeleteClusterRoleBinding deletes a cluster role binding.
func DeleteClusterRoleBinding(ctx context.Context, name string, dryRun bool) error {
	return Run(ctx, dryRun, "kubectl", "delete", "clusterrolebinding", name, "--ignore-not-found")
}

// ConfigureKindRegistryForContainerd configures containerd on each kind node
// to pull from the monofs-registry service. Writes hosts.toml for both
// registry.strata.local:5000 (direct strata images) and docker.io (proxied via
// monofs-registry's pull-through to Docker Hub).
func ConfigureKindRegistryForContainerd(ctx context.Context, kindClusterName, registryNamespace, registryServiceName string, dryRun bool) error {
	ctxName := kubectlQuery("config", "current-context")
	if !strings.HasPrefix(ctxName, "kind-") {
		return fmt.Errorf("not a kind cluster context: %s", ctxName)
	}

	if kindClusterName == "" {
		kindClusterName = strings.TrimPrefix(ctxName, "kind-")
	}

	clusterIP := KubectlGetServiceIP(registryNamespace, registryServiceName)
	if clusterIP == "" {
		return fmt.Errorf("service %s/%s not found or has no ClusterIP", registryNamespace, registryServiceName)
	}

	nodes, err := RunCapture(ctx, "kind", "get", "nodes", "--name", kindClusterName)
	if err != nil {
		return fmt.Errorf("listing kind nodes: %w", err)
	}

	hostsToml := fmt.Sprintf(`server = "http://%s:5000"

[host."http://%s:5000"]
  capabilities = ["pull"]
  skip_verify = true
`, clusterIP, clusterIP)

	registries := []string{"registry.strata.local:5000", "docker.io"}

	for _, node := range strings.Split(nodes, "\n") {
		node = strings.TrimSpace(node)
		if node == "" {
			continue
		}

		for _, reg := range registries {
			regDir := "/etc/containerd/certs.d/" + reg

			fmt.Fprintf(os.Stderr, "  configuring containerd on kind node %s for %s -> %s:5000\n", node, reg, clusterIP)

			if dryRun {
				continue
			}

			if err := Run(ctx, false, "docker", "exec", node, "mkdir", "-p", regDir); err != nil {
				return fmt.Errorf("creating certs.d dir on node %s: %w", node, err)
			}

			cmd := exec.CommandContext(ctx, "docker", "exec", "-i", node, "tee", regDir+"/hosts.toml")
			cmd.Stdin = strings.NewReader(hostsToml)
			cmd.Stdout = os.Stderr
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				return fmt.Errorf("writing hosts.toml on node %s: %w", node, err)
			}
		}
	}

	return nil
}

// PatchServiceFinalizer clears finalizers on all services in a namespace.
func PatchServiceFinalizers(ctx context.Context, namespace string, dryRun bool) error {
	if dryRun {
		fmt.Fprintf(os.Stderr, "+ kubectl -n %s patch services --type=merge -p '{\"metadata\":{\"finalizers\":[]}}'\n", namespace)
		return nil
	}

	// Get service names
	out, err := RunCapture(ctx, "kubectl", "-n", namespace, "get", "service", "-o", "name")
	if err != nil {
		return nil // No services, nothing to patch
	}

	for _, svc := range strings.Split(out, "\n") {
		svc = strings.TrimSpace(svc)
		if svc == "" {
			continue
		}
		_ = Run(ctx, false, "kubectl", "-n", namespace, "patch", svc, "--type=merge", "-p", `{"metadata":{"finalizers":[]}}`)
	}
	return nil
}

// PatchCoreDNSForRegistry adds a rewrite rule to CoreDNS so that
// registry.strata.local resolves cluster-wide to monofs-registry.
func PatchCoreDNSForRegistry(ctx context.Context, dryRun bool) error {
	rule := "rewrite stop name exact registry.strata.local monofs-registry.monofs.svc.cluster.local"
	fmt.Fprintf(os.Stderr, "=== patching CoreDNS for registry.strata.local ===\n")

	corefile, err := RunCapture(ctx, "kubectl", "-n", "kube-system", "get", "cm", "coredns",
		"-o", "jsonpath={.data.Corefile}")
	if err != nil {
		return fmt.Errorf("get CoreDNS config: %w", err)
	}
	if strings.Contains(corefile, "registry.strata.local") {
		fmt.Fprintf(os.Stderr, "  CoreDNS rewrite for registry.strata.local already present\n")
		return nil
	}
	if dryRun {
		fmt.Fprintf(os.Stderr, "+ patch CoreDNS with: %s\n", rule)
		return nil
	}

	// Insert rewrite rule after the "ready" line, before the "kubernetes" block.
	// Use regex to handle variable indentation.
	re := regexp.MustCompile(`(?m)^(\s*ready\s*\n)(\s*kubernetes\b)`)
	if !re.MatchString(corefile) {
		return fmt.Errorf("failed to insert rewrite rule into Corefile: could not find 'ready' + 'kubernetes' block")
	}
	indent := "    "
	if m := regexp.MustCompile(`(?m)^(\s+)kubernetes\b`).FindStringSubmatch(corefile); len(m) > 1 {
		indent = m[1]
	}
	corefile = re.ReplaceAllString(corefile, "${1}"+indent+rule+"\n${2}")

	patch := fmt.Sprintf(`{"data":{"Corefile":%s}}`, toJSONString(corefile))
	if err := Run(ctx, false, "kubectl", "-n", "kube-system", "patch", "cm", "coredns",
		"--type=merge", "-p", patch); err != nil {
		return fmt.Errorf("patch CoreDNS ConfigMap: %w", err)
	}
	fmt.Fprintf(os.Stderr, "  CoreDNS rewrite added: registry.strata.local -> monofs-registry.monofs.svc.cluster.local\n")
	return nil
}

func toJSONString(s string) string {
	escaped := strings.ReplaceAll(s, "\\", "\\\\")
	escaped = strings.ReplaceAll(escaped, "\"", "\\\"")
	escaped = strings.ReplaceAll(escaped, "\n", "\\n")
	return "\"" + escaped + "\""
}

func EnsureKindImage(ctx context.Context, image, kindClusterName string) error {
	if kindClusterName == "" {
		ctxName := kubectlQuery("config", "current-context")
		if !strings.HasPrefix(ctxName, "kind-") {
			return fmt.Errorf("not a kind cluster context: %s", ctxName)
		}
		kindClusterName = strings.TrimPrefix(ctxName, "kind-")
	}

	if _, err := RunCapture(ctx, "docker", "image", "inspect", image); err != nil {
		fmt.Fprintf(os.Stderr, "  pulling %s ...\n", image)
		if err := Run(ctx, false, "docker", "pull", "--platform", "linux/amd64", image); err != nil {
			return fmt.Errorf("pulling %s: %w", image, err)
		}
	}

	tmpFile := filepath.Join(os.TempDir(), "kind-load-"+strings.ReplaceAll(strings.ReplaceAll(image, "/", "-"), ":", "-")+".tar")
	if err := Run(ctx, false, "docker", "save", image, "-o", tmpFile); err != nil {
		return fmt.Errorf("saving %s: %w", image, err)
	}
	defer os.Remove(tmpFile)

	nodeList, err := RunCapture(ctx, "kind", "get", "nodes", "--name", kindClusterName)
	if err != nil {
		return fmt.Errorf("listing kind nodes: %w", err)
	}
	nodes := strings.Fields(strings.TrimSpace(nodeList))
	if len(nodes) == 0 {
		return fmt.Errorf("no kind nodes found for cluster %s", kindClusterName)
	}

	for _, node := range nodes {
		fmt.Fprintf(os.Stderr, "  loading %s on node %s\n", image, node)
		f, err := os.Open(tmpFile)
		if err != nil {
			return fmt.Errorf("opening tar for node %s: %w", node, err)
		}
		cmd := exec.CommandContext(ctx, "docker", "exec", "-i", node, "ctr", "--namespace=k8s.io", "images", "import", "--snapshotter=overlayfs", "-")
		cmd.Stdin = f
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if rerr := cmd.Run(); rerr != nil {
			f.Close()
			return fmt.Errorf("importing image on node %s: %w", node, rerr)
		}
		f.Close()
	}

	return nil
}
