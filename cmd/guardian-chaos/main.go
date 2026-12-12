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
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/radryc/guardian/internal/chaos"
	"gopkg.in/yaml.v3"
)

type runReport struct {
	Version    int             `json:"version"`
	Experiment chaos.Experiment `json:"experiment"`
	StartedAt  time.Time       `json:"startedAt"`
	EndedAt    time.Time       `json:"endedAt,omitempty"`
	Status     string          `json:"status"`
	AbortedBy  string          `json:"abortedBy,omitempty"`
	Error      string          `json:"error,omitempty"`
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
