// Command guardian-chaos validates, plans, runs, and aborts Chaos Mesh
// experiments. The same model and manifest are used by the Guardian worker.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/radryc/guardian/internal/chaos"
	"gopkg.in/yaml.v3"
)

type runReport struct {
	Version    int              `json:"version"`
	Experiment chaos.Experiment `json:"experiment"`
	StartedAt  time.Time        `json:"startedAt"`
	EndedAt    time.Time        `json:"endedAt,omitempty"`
	Status     string           `json:"status"`
	AbortedBy  string           `json:"abortedBy,omitempty"`
	Error      string           `json:"error,omitempty"`
}

func main() {
	os.Exit(realMain(os.Args[1:], os.Stdout, os.Stderr))
}

func realMain(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	switch args[0] {
	case "validate":
		return validateCommand(args[1:], stdout, stderr)
	case "plan":
		return planCommand(args[1:], stdout, stderr)
	case "run":
		return runCommand(args[1:], stdout, stderr)
	case "abort":
		return abortCommand(args[1:], stdout, stderr)
	case "report":
		return reportCommand(args[1:], stdout, stderr)
	case "worker":
		return workerCommand(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		usage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `usage:
  guardian-chaos validate --file experiment.yaml
  guardian-chaos plan --file experiment.yaml
  guardian-chaos run --file experiment.yaml [--kubectl kubectl] [--dry-run] [--report run.json]
  guardian-chaos abort --id NAME --namespace NS [--kubectl kubectl]
  guardian-chaos report --file run.json
  guardian-chaos worker --dir experiments/ --report-dir runs/ [--kubectl kubectl]
      [--interval 5m] [--once] [--allow-production]
`)
}

func loadExperiment(path string) (*chaos.Experiment, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("--file is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var exp chaos.Experiment
	if err := yaml.Unmarshal(data, &exp); err != nil {
		return nil, fmt.Errorf("parse experiment: %w", err)
	}
	if err := exp.Validate(); err != nil {
		return nil, err
	}
	return &exp, nil
}

func validateCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("validate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "experiment YAML")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	exp, err := loadExperiment(*file)
	if err != nil {
		fmt.Fprintf(stderr, "invalid: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "valid experiment %s (%s, %s)\n", exp.ID, exp.Fault.Type, exp.Fault.Duration)
	return 0
}

func planCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("plan", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "experiment YAML")
	provider := flags.String("provider", "chaos-mesh", "chaos-mesh|aws-fis|gcp")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	exp, err := loadExperiment(*file)
	if err != nil {
		fmt.Fprintf(stderr, "invalid: %v\n", err)
		return 1
	}
	var manifest []byte
	switch strings.ToLower(strings.TrimSpace(*provider)) {
	case "", "chaos-mesh", "chaos":
		manifest, err = chaos.ChaosMeshManifest(*exp)
	case "aws-fis", "fis":
		manifest, err = chaos.AWSFISExperimentTemplate(*exp)
	case "gcp", "gke":
		// GKE runs Chaos Mesh in-cluster; the same manifest is the GCP plan.
		manifest, err = chaos.ChaosMeshManifest(*exp)
	default:
		fmt.Fprintf(stderr, "unknown --provider %q (chaos-mesh|aws-fis|gcp)\n", *provider)
		return 2
	}
	if err != nil {
		fmt.Fprintf(stderr, "plan: %v\n", err)
		return 1
	}
	_, _ = stdout.Write(manifest)
	return 0
}

func runCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "experiment YAML")
	kubectl := flags.String("kubectl", "kubectl", "kubectl binary")
	dryRun := flags.Bool("dry-run", false, "print the manifest and do not apply it")
	reportPath := flags.String("report", "", "write the run report to this path")
	approvalPath := flags.String("approval", "", "signed approval JSON for production/approval-required experiments")
	approvalSecret := flags.String("approval-secret", "", "HMAC approval secret (or GUARDIAN_CHAOS_APPROVAL_SECRET)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	exp, err := loadExperiment(*file)
	if err != nil {
		fmt.Fprintf(stderr, "invalid: %v\n", err)
		return 1
	}
	manifest, err := chaos.ChaosMeshManifest(*exp)
	if err != nil {
		fmt.Fprintf(stderr, "plan: %v\n", err)
		return 1
	}
	if *dryRun {
		_, _ = stdout.Write(manifest)
		return 0
	}
	secret := *approvalSecret
	if secret == "" {
		secret = os.Getenv("GUARDIAN_CHAOS_APPROVAL_SECRET")
	}
	if chaos.RequiresApproval(*exp) {
		if *approvalPath == "" {
			fmt.Fprintln(stderr, "approval: --approval is required for this experiment")
			return 1
		}
		loaded, err := loadApproval(*approvalPath)
		if err != nil {
			fmt.Fprintf(stderr, "approval: %v\n", err)
			return 1
		}
		if err := chaos.VerifyApproval(secret, *exp, loaded, time.Now().UTC()); err != nil {
			fmt.Fprintf(stderr, "approval: %v\n", err)
			return 1
		}
	}
	report := runReport{Version: 1, Experiment: *exp, StartedAt: time.Now().UTC(), Status: "running"}
	apply := func() error {
		cmd := exec.Command(*kubectl, "apply", "-f", "-")
		cmd.Stdin = strings.NewReader(string(manifest))
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		return cmd.Run()
	}
	remove := func() error {
		cmd := exec.Command(*kubectl, "delete", "-f", "-", "--ignore-not-found")
		cmd.Stdin = strings.NewReader(string(manifest))
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		return cmd.Run()
	}
	if err := apply(); err != nil {
		report.Status = "failed"
		report.Error = err.Error()
		report.EndedAt = time.Now().UTC()
		writeReport(*reportPath, report, stderr)
		return 1
	}
	duration, _ := time.ParseDuration(exp.Fault.Duration)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case <-time.After(duration):
		report.Status = "succeeded"
	case <-ctx.Done():
		report.Status = "aborted"
		report.AbortedBy = "operator"
	}
	if err := remove(); err != nil && report.Error == "" {
		report.Status = "failed"
		report.Error = err.Error()
	}
	report.EndedAt = time.Now().UTC()
	writeReport(*reportPath, report, stderr)
	if report.Status == "failed" {
		return 1
	}
	return 0
}

func abortCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("abort", flag.ContinueOnError)
	flags.SetOutput(stderr)
	id := flags.String("id", "", "experiment id")
	namespace := flags.String("namespace", "", "namespace")
	kubectl := flags.String("kubectl", "kubectl", "kubectl binary")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *id == "" || *namespace == "" {
		fmt.Fprintln(stderr, "--id and --namespace are required")
		return 2
	}
	var lastErr error
	for _, kind := range []string{"podchaos", "networkchaos", "stresschaos", "httpchaos", "chaos"} {
		cmd := exec.Command(*kubectl, "-n", *namespace, "delete", kind, *id, "--ignore-not-found")
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		if err := cmd.Run(); err != nil {
			lastErr = err
		}
	}
	if lastErr != nil {
		fmt.Fprintf(stderr, "abort: %v\n", lastErr)
		return 1
	}
	return 0
}

func reportCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("report", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "run report JSON")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *file == "" {
		fmt.Fprintln(stderr, "--file is required")
		return 2
	}
	data, err := os.ReadFile(*file)
	if err != nil {
		fmt.Fprintf(stderr, "read report: %v\n", err)
		return 1
	}
	var report runReport
	if err := json.Unmarshal(data, &report); err != nil {
		fmt.Fprintf(stderr, "decode report: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "experiment %s status=%s duration=%s\n", report.Experiment.ID, report.Status, report.Experiment.Fault.Duration)
	if report.Error != "" {
		fmt.Fprintf(stdout, "error: %s\n", report.Error)
	}
	return 0
}

func workerCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("worker", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("dir", "", "directory of experiment YAML files (required)")
	reportDir := flags.String("report-dir", "", "directory for run records")
	kubectl := flags.String("kubectl", "kubectl", "kubectl binary")
	interval := flags.Duration("interval", 5*time.Minute, "scan interval")
	poll := flags.Duration("poll", 10*time.Second, "steady-state poll interval")
	once := flags.Bool("once", false, "run each experiment once and exit")
	allowProduction := flags.Bool("allow-production", false, "allow production experiments")
	approvalPath := flags.String("approval", "", "signed approval JSON for approval-required experiments")
	approvalSecret := flags.String("approval-secret", "", "HMAC approval secret (or GUARDIAN_CHAOS_APPROVAL_SECRET)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *dir == "" {
		fmt.Fprintln(stderr, "--dir is required")
		return 2
	}
	client := &http.Client{Timeout: 10 * time.Second}
	runner := &chaos.Runner{
		Apply: func(ctx context.Context, manifest []byte) error {
			cmd := exec.CommandContext(ctx, *kubectl, "apply", "-f", "-")
			cmd.Stdin = strings.NewReader(string(manifest))
			cmd.Stdout = stdout
			cmd.Stderr = stderr
			return cmd.Run()
		},
		Remove: func(ctx context.Context, manifest []byte) error {
			cmd := exec.CommandContext(ctx, *kubectl, "delete", "-f", "-", "--ignore-not-found")
			cmd.Stdin = strings.NewReader(string(manifest))
			cmd.Stdout = stdout
			cmd.Stderr = stderr
			return cmd.Run()
		},
		Probe: func(ctx context.Context, check chaos.SteadyState) chaos.CheckResult {
			result := chaos.CheckResult{Kind: check.Kind, Target: check.Probe}
			if check.Kind != "probe" {
				// SLO/query checks need the Doctor API; skip rather than
				// silently pass a guard.
				result.Detail = "unsupported steady-state kind in the standalone worker"
				return result
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, check.Probe, nil)
			if err != nil {
				result.Detail = err.Error()
				return result
			}
			resp, err := client.Do(req)
			if err != nil {
				result.Detail = err.Error()
				return result
			}
			resp.Body.Close()
			result.OK = resp.StatusCode >= 200 && resp.StatusCode < 300
			result.Detail = fmt.Sprintf("status %d", resp.StatusCode)
			return result
		},
		ReportDir:    *reportDir,
		PollInterval: *poll,
	}
	secret := *approvalSecret
	if secret == "" {
		secret = os.Getenv("GUARDIAN_CHAOS_APPROVAL_SECRET")
	}
	var approval *chaos.Approval
	if *approvalPath != "" {
		loaded, err := loadApproval(*approvalPath)
		if err != nil {
			fmt.Fprintf(stderr, "approval: %v\n", err)
			return 1
		}
		approval = loaded
	}
	runner.Approval = approval
	runner.ApprovalSecret = secret
	runAll := func() int {
		files, err := filepath.Glob(filepath.Join(*dir, "*.yaml"))
		if err != nil {
			fmt.Fprintf(stderr, "scan: %v\n", err)
			return 1
		}
		code := 0
		for _, file := range files {
			exp, err := loadExperiment(file)
			if err != nil {
				fmt.Fprintf(stderr, "%s: %v\n", file, err)
				code = 1
				continue
			}
			if exp.Guards.Environment == "production" && !*allowProduction {
				fmt.Fprintf(stdout, "skip %s (production requires --allow-production)\n", exp.ID)
				continue
			}
			record, err := runner.Run(context.Background(), *exp)
			fmt.Fprintf(stdout, "%s status=%s abortedBy=%s\n", record.ExperimentID, record.Status, record.AbortedBy)
			if err != nil {
				fmt.Fprintf(stderr, "%s: %v\n", exp.ID, err)
				code = 1
			}
		}
		return code
	}
	if *once {
		return runAll()
	}
	for {
		code := runAll()
		if code != 0 {
			fmt.Fprintf(stderr, "chaos scan finished with errors\n")
		}
		time.Sleep(*interval)
	}
}

func loadApproval(path string) (*chaos.Approval, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var approval chaos.Approval
	if err := json.Unmarshal(data, &approval); err != nil {
		return nil, err
	}
	return &approval, nil
}

func writeReport(path string, report runReport, stderr io.Writer) {
	if strings.TrimSpace(path) == "" {
		return
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "encode report: %v\n", err)
		return
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		fmt.Fprintf(stderr, "write report: %v\n", err)
	}
}
