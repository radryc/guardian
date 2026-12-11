// Command guardian-runbook validates and executes Guardian runbooks.
//
// Phase 0 is read-only: wait, notify (log-only), doctor.query, and approval
// gates. Use --dry-run to inspect the plan without executing side effects.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/radryc/guardian/internal/runbook"
	"gopkg.in/yaml.v3"
)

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
	case "run":
		return runCommand(args[1:], stdout, stderr)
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
  guardian-runbook validate --file runbook.yaml
  guardian-runbook run --file runbook.yaml [--param key=value]...
      [--dry-run] [--approve NAME] [--doctor-token TOKEN] [--format text|json]
  guardian-runbook worker --store-dir DIR [--once] [--interval 5s]
      [--runbook-dir /.pipelines/runbooks] [--queue-dir /.queues/runbook]
      [--state-dir /.runs/runbook] [--lease 5m] [--allow-writes]
`)
}

func loadRunbook(path string) (*runbook.Runbook, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rb runbook.Runbook
	if err := yaml.Unmarshal(data, &rb); err != nil {
		return nil, fmt.Errorf("parse runbook: %w", err)
	}
	if err := rb.Validate(); err != nil {
		return nil, err
	}
	return &rb, nil
}

func validateCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("validate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "runbook YAML file")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *file == "" {
		fmt.Fprintln(stderr, "--file is required")
		return 2
	}
	rb, err := loadRunbook(*file)
	if err != nil {
		fmt.Fprintf(stderr, "invalid: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "valid runbook %s (%d steps)\n", rb.ID, len(rb.Steps))
	return 0
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func runCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "runbook YAML file")
	dryRun := flags.Bool("dry-run", false, "print the plan and skip side effects")
	approve := flags.String("approve", "", "approver name; releases an approval gate")
	doctorToken := flags.String("doctor-token", os.Getenv("DOCTOR_QUERY_TOKEN"), "bearer token for doctor.query")
	guardianctlPath := flags.String("guardianctl", "guardianctl", "guardianctl binary for guardian actions")
	monofsRouter := flags.String("monofs-router", os.Getenv("GUARDIAN_MONOFS_ROUTER"), "MonoFS router for guardianctl")
	monofsToken := flags.String("monofs-token", os.Getenv("GUARDIAN_MONOFS_TOKEN"), "MonoFS token for guardianctl (passed by env)")
	allowWrites := flags.Bool("allow-writes", false, "allow guardian.reconcile/rollback actions")
	format := flags.String("format", "text", "text|json")
	var params stringList
	flags.Var(&params, "param", "parameter key=value (repeatable)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *file == "" {
		fmt.Fprintln(stderr, "--file is required")
		return 2
	}
	rb, err := loadRunbook(*file)
	if err != nil {
		fmt.Fprintf(stderr, "invalid: %v\n", err)
		return 1
	}
	values := make(map[string]string, len(params))
	for _, pair := range params {
		key, value, ok := strings.Cut(pair, "=")
		if !ok || strings.TrimSpace(key) == "" {
			fmt.Fprintf(stderr, "invalid --param %q (want key=value)\n", pair)
			return 2
		}
		values[strings.TrimSpace(key)] = value
	}

	engine := &runbook.Engine{Executor: &localExecutor{
		dryRun:       *dryRun,
		out:          stdout,
		doctorToken:  *doctorToken,
		guardianctl:  *guardianctlPath,
		monofsRouter: *monofsRouter,
		monofsToken:  *monofsToken,
		allowWrites:  *allowWrites,
	}}
	run, err := engine.Start(context.Background(), *rb, values)
	if err != nil {
		fmt.Fprintf(stderr, "run failed: %v\n", err)
		return 1
	}
	if run.State == runbook.RunAwaitingApproval && *approve != "" {
		if err := engine.Approve(context.Background(), *rb, run, *approve); err != nil {
			fmt.Fprintf(stderr, "approve failed: %v\n", err)
			return 1
		}
	}
	printRun(stdout, run, *format)
	if run.State == runbook.RunFailed {
		return 1
	}
	return 0
}

func workerCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("worker", flag.ContinueOnError)
	flags.SetOutput(stderr)
	storeDir := flags.String("store-dir", "", "filesystem store root (contains .queues/, .runs/, .pipelines/)")
	runbookDir := flags.String("runbook-dir", "/.pipelines/runbooks", "logical runbook directory")
	queueDir := flags.String("queue-dir", "/.queues/runbook", "logical queue directory")
	stateDir := flags.String("state-dir", "/.runs/runbook", "logical run state directory")
	once := flags.Bool("once", false, "process at most one request and exit")
	interval := flags.Duration("interval", 5*time.Second, "idle poll interval")
	lease := flags.Duration("lease", 5*time.Minute, "claim lease")
	workerID := flags.String("worker-id", "", "worker identity")
	dryRun := flags.Bool("dry-run", false, "execute steps without side effects")
	doctorToken := flags.String("doctor-token", os.Getenv("DOCTOR_QUERY_TOKEN"), "bearer token for doctor.query")
	guardianctlPath := flags.String("guardianctl", "guardianctl", "guardianctl binary for guardian actions")
	monofsRouter := flags.String("monofs-router", os.Getenv("GUARDIAN_MONOFS_ROUTER"), "MonoFS router for guardianctl")
	monofsToken := flags.String("monofs-token", os.Getenv("GUARDIAN_MONOFS_TOKEN"), "MonoFS token for guardianctl (passed by env)")
	allowWrites := flags.Bool("allow-writes", false, "allow guardian.reconcile/rollback actions")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *storeDir == "" {
		fmt.Fprintln(stderr, "--store-dir is required")
		return 2
	}
	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	executor := &localExecutor{
		dryRun: *dryRun, out: stdout, doctorToken: *doctorToken,
		guardianctl: *guardianctlPath, monofsRouter: *monofsRouter,
		monofsToken: *monofsToken, allowWrites: *allowWrites,
	}
	worker := &runbook.Worker{
		Store:       &runbook.FSStore{Dir: *storeDir},
		Engine:      &runbook.Engine{Executor: executor},
		QueueRoot:   *queueDir,
		RunbookRoot: *runbookDir,
		StateRoot:   *stateDir,
		WorkerID:    *workerID,
		Lease:       *lease,
		Logger:      logger,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *once {
		processed, err := worker.RunOnce(ctx)
		if err != nil {
			fmt.Fprintf(stderr, "worker: %v\n", err)
			return 1
		}
		if !processed {
			fmt.Fprintln(stdout, "idle")
		}
		return 0
	}
	if err := worker.Run(ctx, *interval); err != nil {
		fmt.Fprintf(stderr, "worker: %v\n", err)
		return 1
	}
	return 0
}

func printRun(w io.Writer, run *runbook.Run, format string) {
	if strings.EqualFold(strings.TrimSpace(format), "json") {
		_ = json.NewEncoder(w).Encode(run)
		return
	}
	fmt.Fprintf(w, "run %s runbook=%s state=%s\n", run.ID, run.RunbookID, run.State)
	for _, result := range run.Results {
		fmt.Fprintf(w, "  %-20s %-9s %s\n", result.StepID, result.State, strings.TrimSpace(result.Output))
		if result.Error != "" {
			fmt.Fprintf(w, "  %-20s error: %s\n", result.StepID, result.Error)
		}
	}
	if run.State == runbook.RunAwaitingApproval {
		fmt.Fprintln(w, "approval required: re-run with --approve NAME")
	}
}

// localExecutor implements the phase-0 read-only actions.
type localExecutor struct {
	dryRun       bool
	out          io.Writer
	doctorToken  string
	guardianctl  string
	monofsRouter string
	monofsToken  string
	allowWrites  bool
	client       *http.Client
}

func (e *localExecutor) ExecuteStep(ctx context.Context, run *runbook.Run, step runbook.Step) (string, error) {
	with := func(key string) string {
		value := step.With[key]
		if run != nil {
			for name, replacement := range run.Parameters {
				value = strings.ReplaceAll(value, "${"+name+"}", replacement)
			}
		}
		return value
	}
	switch strings.TrimSpace(step.Action) {
	case "approval":
		return "approval", nil
	case "wait":
		duration := time.Second
		if raw := strings.TrimSpace(with("duration")); raw != "" {
			parsed, err := time.ParseDuration(raw)
			if err != nil {
				return "", fmt.Errorf("wait duration: %w", err)
			}
			duration = parsed
		}
		if e.dryRun {
			return "dry-run wait " + duration.String(), nil
		}
		select {
		case <-time.After(duration):
			return "waited " + duration.String(), nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	case "notify":
		message := strings.TrimSpace(with("message"))
		if message == "" {
			message = "(empty notification)"
		}
		fmt.Fprintf(e.out, "notify: %s\n", message)
		return "notified", nil
	case "guardian.reconcile":
		partition := strings.TrimSpace(with("partition"))
		if partition == "" {
			return "", errors.New("guardian.reconcile requires with.partition")
		}
		if e.dryRun {
			return "dry-run guardian.reconcile " + partition, nil
		}
		if !e.allowWrites {
			return "", errors.New("guardian.reconcile is a write action; pass --allow-writes")
		}
		args := []string{"partition", "reconcile", "--partition", partition}
		if strings.EqualFold(strings.TrimSpace(with("wait")), "true") {
			args = append(args, "--wait")
		}
		return e.runGuardianctl(ctx, args...)
	case "guardian.rollback":
		partition := strings.TrimSpace(with("partition"))
		if partition == "" {
			return "", errors.New("guardian.rollback requires with.partition")
		}
		if e.dryRun {
			return "dry-run guardian.rollback " + partition, nil
		}
		if !e.allowWrites {
			return "", errors.New("guardian.rollback is a write action; pass --allow-writes")
		}
		args := []string{"partition", "rollback", "--partition", partition}
		if tag := strings.TrimSpace(with("tag")); tag != "" {
			args = append(args, "--tag", tag)
		} else if strings.EqualFold(strings.TrimSpace(with("previous")), "true") {
			args = append(args, "--previous")
		}
		return e.runGuardianctl(ctx, args...)
	case "doctor.query":
		url := strings.TrimSpace(with("url"))
		if url == "" {
			return "", errors.New("doctor.query requires with.url")
		}
		if e.dryRun {
			return "dry-run doctor.query " + url, nil
		}
		client := e.client
		if client == nil {
			client = &http.Client{Timeout: 15 * time.Second}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return "", err
		}
		if e.doctorToken != "" {
			req.Header.Set("Authorization", "Bearer "+e.doctorToken)
		}
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", fmt.Errorf("doctor.query: status %d", resp.StatusCode)
		}
		return fmt.Sprintf("doctor.query status=%d", resp.StatusCode), nil
	default:
		return "", fmt.Errorf("unsupported action %q (supported: wait, notify, doctor.query, guardian.reconcile, guardian.rollback, approval)", step.Action)
	}
}

// runGuardianctl invokes guardianctl with the MonoFS endpoint and token in the
// environment so the token never appears in the process arguments.
func (e *localExecutor) runGuardianctl(ctx context.Context, args ...string) (string, error) {
	binary := strings.TrimSpace(e.guardianctl)
	if binary == "" {
		return "", errors.New("guardianctl binary is not configured")
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	env := os.Environ()
	if strings.TrimSpace(e.monofsRouter) != "" {
		env = append(env, "GUARDIAN_MONOFS_ROUTER="+e.monofsRouter)
	}
	if strings.TrimSpace(e.monofsToken) != "" {
		env = append(env, "GUARDIAN_MONOFS_TOKEN="+e.monofsToken)
	}
	cmd.Env = env
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Run(); err != nil {
		return strings.TrimSpace(output.String()), fmt.Errorf("guardianctl %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(output.String()))
	}
	return strings.TrimSpace(output.String()), nil
}
