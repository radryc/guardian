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
	case "approve":
		return approveCommand(args[1:], stdout, stderr)
	case "deny":
		return stopRunCommand("deny", args[1:], stdout, stderr)
	case "cancel":
		return stopRunCommand("cancel", args[1:], stdout, stderr)
	case "runs":
		return runsCommand(args[1:], stdout, stderr)
	case "runbooks":
		return runbooksCommand(args[1:], stdout, stderr)
	case "submit":
		return submitCommand(args[1:], stdout, stderr)
	case "sign-script":
		return signScriptCommand(args[1:], stdout, stderr)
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
      [--runbook-dir /.runbooks] [--queue-dir /.queues/runbook]
      [--state-dir /.runs/runbook] [--lease 5m] [--allow-writes]
      [--auto-approve-non-prod]
  guardian-runbook submit --store-dir DIR --runbook ID [--param key=value]...
  guardian-runbook approve --store-dir DIR --run ID --approver NAME
  guardian-runbook deny|cancel --store-dir DIR --run ID --actor NAME
  guardian-runbook runs --store-dir DIR [--format text|json]
  guardian-runbook runbooks --store-dir DIR [--format text|json]
  guardian-runbook sign-script --file script.sh [--key KEY]
      (prints the hex HMAC-SHA256 to put in step.with.signature)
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

func signScriptCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("sign-script", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "script file to sign")
	script := flags.String("script", "", "inline script text (alternative to --file)")
	key := flags.String("key", os.Getenv("GUARDIAN_RUNBOOK_SCRIPT_SIGNING_KEY"), "HMAC key (or GUARDIAN_RUNBOOK_SCRIPT_SIGNING_KEY)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*key) == "" {
		fmt.Fprintln(stderr, "--key or GUARDIAN_RUNBOOK_SCRIPT_SIGNING_KEY is required")
		return 2
	}
	text := *script
	if *file != "" {
		data, err := os.ReadFile(*file)
		if err != nil {
			fmt.Fprintf(stderr, "read script: %v\n", err)
			return 1
		}
		text = string(data)
	}
	if strings.TrimSpace(text) == "" {
		fmt.Fprintln(stderr, "--file or --script is required")
		return 2
	}
	fmt.Fprintln(stdout, runbook.SignScript([]byte(*key), text))
	return 0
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
	allowScript := flags.Bool("allow-script", false, "allow the Kubernetes Job script sandbox")
	scriptNS := flags.String("script-namespace", "default", "namespace for script jobs")
	scriptTimeout := flags.Duration("script-timeout", 5*time.Minute, "script job timeout")
	kubectlPath := flags.String("kubectl", "kubectl", "kubectl binary for the script sandbox")
	scriptSigningKey := flags.String("script-signing-key", os.Getenv("GUARDIAN_RUNBOOK_SCRIPT_SIGNING_KEY"), "HMAC key for signed script text (or GUARDIAN_RUNBOOK_SCRIPT_SIGNING_KEY)")
	requireSignedScripts := flags.Bool("require-signed-scripts", false, "refuse unsigned script actions")
	var scriptImages stringList
	flags.Var(&scriptImages, "script-image", "allowlisted script image (repeatable)")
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
		dryRun:        *dryRun,
		out:           stdout,
		doctorToken:   *doctorToken,
		guardianctl:   *guardianctlPath,
		monofsRouter:  *monofsRouter,
		monofsToken:   *monofsToken,
		allowWrites:   *allowWrites,
		allowScript:   *allowScript,
		scriptImages:  scriptImages,
		scriptNS:      *scriptNS,
		scriptTimeout: *scriptTimeout,
		kubectl:       *kubectlPath,
		scriptKey:     []byte(*scriptSigningKey),
		requireSigned: *requireSignedScripts,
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

type cliWorkerConfig struct {
	storeDir      string
	runbookDir    string
	queueDir      string
	stateDir      string
	workerID      string
	lease         time.Duration
	dryRun        bool
	doctorToken   string
	guardianctl   string
	monofsRouter  string
	monofsToken   string
	allowWrites   bool
	executorOut   io.Writer
	autoApprove   bool
	allowScript   bool
	scriptImages  stringList
	scriptNS      string
	scriptTimeout time.Duration
	kubectl       string
	scriptKey     string
	requireSigned bool
	incidentURL   string
	incidentToken string
}

func newCLIWorker(cfg cliWorkerConfig, stdout, stderr io.Writer) *runbook.Worker {
	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	executorOut := cfg.executorOut
	if executorOut == nil {
		executorOut = stdout
	}
	executor := &localExecutor{
		dryRun: cfg.dryRun, out: executorOut, doctorToken: cfg.doctorToken,
		guardianctl: cfg.guardianctl, monofsRouter: cfg.monofsRouter,
		monofsToken: cfg.monofsToken, allowWrites: cfg.allowWrites,
		allowScript: cfg.allowScript, scriptImages: cfg.scriptImages,
		scriptNS: cfg.scriptNS, scriptTimeout: cfg.scriptTimeout, kubectl: cfg.kubectl,
		scriptKey: []byte(cfg.scriptKey), requireSigned: cfg.requireSigned,
	}
	return &runbook.Worker{
		Store:              &runbook.FSStore{Dir: cfg.storeDir},
		Engine:             &runbook.Engine{Executor: executor},
		QueueRoot:          cfg.queueDir,
		RunbookRoot:        cfg.runbookDir,
		StateRoot:          cfg.stateDir,
		WorkerID:           cfg.workerID,
		Lease:              cfg.lease,
		Logger:             logger,
		AutoApproveNonProd: cfg.autoApprove,
		IncidentHook:       runbook.NewIncidentNoteHook(firstNonEmptyString(cfg.incidentURL, os.Getenv("GUARDIAN_INCIDENT_URL")), firstNonEmptyString(cfg.incidentToken, os.Getenv("GUARDIAN_INCIDENT_TOKEN")), nil),
	}
}

func workerCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("worker", flag.ContinueOnError)
	flags.SetOutput(stderr)
	storeDir := flags.String("store-dir", "", "filesystem store root (contains .queues/, .runs/, .pipelines/)")
	runbookDir := flags.String("runbook-dir", "/.runbooks", "logical runbook directory")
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
	allowScript := flags.Bool("allow-script", false, "allow the Kubernetes Job script sandbox")
	scriptNS := flags.String("script-namespace", "default", "namespace for script jobs")
	scriptTimeout := flags.Duration("script-timeout", 5*time.Minute, "script job timeout")
	kubectlPath := flags.String("kubectl", "kubectl", "kubectl binary for the script sandbox")
	scriptSigningKey := flags.String("script-signing-key", os.Getenv("GUARDIAN_RUNBOOK_SCRIPT_SIGNING_KEY"), "HMAC key for signed script text (or GUARDIAN_RUNBOOK_SCRIPT_SIGNING_KEY)")
	requireSignedScripts := flags.Bool("require-signed-scripts", false, "refuse unsigned script actions")
	var scriptImages stringList
	flags.Var(&scriptImages, "script-image", "allowlisted script image (repeatable)")
	autoApprove := flags.Bool("auto-approve-non-prod", false, "release approval gates for non-production runbooks")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *storeDir == "" {
		fmt.Fprintln(stderr, "--store-dir is required")
		return 2
	}
	worker := newCLIWorker(cliWorkerConfig{
		storeDir: *storeDir, runbookDir: *runbookDir, queueDir: *queueDir,
		stateDir: *stateDir, workerID: *workerID, lease: *lease,
		dryRun: *dryRun, doctorToken: *doctorToken, guardianctl: *guardianctlPath,
		monofsRouter: *monofsRouter, monofsToken: *monofsToken, allowWrites: *allowWrites,
		autoApprove: *autoApprove, allowScript: *allowScript, scriptImages: scriptImages,
		scriptNS: *scriptNS, scriptTimeout: *scriptTimeout, kubectl: *kubectlPath,
		scriptKey: *scriptSigningKey, requireSigned: *requireSignedScripts,
	}, stdout, stderr)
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

func approveCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("approve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	storeDir := flags.String("store-dir", "", "filesystem store root")
	runID := flags.String("run", "", "run id to approve")
	approver := flags.String("approver", "", "approver identity")
	runbookDir := flags.String("runbook-dir", "/.runbooks", "logical runbook directory")
	stateDir := flags.String("state-dir", "/.runs/runbook", "logical run state directory")
	format := flags.String("format", "text", "text|json")
	dryRun := flags.Bool("dry-run", false, "execute resumed steps without side effects")
	doctorToken := flags.String("doctor-token", os.Getenv("DOCTOR_QUERY_TOKEN"), "bearer token for doctor.query")
	guardianctlPath := flags.String("guardianctl", "guardianctl", "guardianctl binary for guardian actions")
	monofsRouter := flags.String("monofs-router", os.Getenv("GUARDIAN_MONOFS_ROUTER"), "MonoFS router for guardianctl")
	monofsToken := flags.String("monofs-token", os.Getenv("GUARDIAN_MONOFS_TOKEN"), "MonoFS token for guardianctl (passed by env)")
	allowWrites := flags.Bool("allow-writes", false, "allow guardian.reconcile/rollback actions")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *storeDir == "" || *runID == "" || *approver == "" {
		fmt.Fprintln(stderr, "--store-dir, --run, and --approver are required")
		return 2
	}
	executorOut := stdout
	if strings.EqualFold(*format, "json") {
		// Keep stdout machine-readable: side-effect notices (notify) go to
		// stderr when the run itself is emitted as JSON.
		executorOut = stderr
	}
	worker := newCLIWorker(cliWorkerConfig{
		storeDir: *storeDir, runbookDir: *runbookDir, stateDir: *stateDir,
		dryRun: *dryRun, doctorToken: *doctorToken, guardianctl: *guardianctlPath,
		monofsRouter: *monofsRouter, monofsToken: *monofsToken, allowWrites: *allowWrites,
		executorOut: executorOut,
	}, stdout, stderr)
	run, err := worker.Approve(context.Background(), *runID, *approver)
	if err != nil {
		fmt.Fprintf(stderr, "approve: %v\n", err)
		if run != nil {
			printRun(stdout, run, *format)
		}
		return 1
	}
	printRun(stdout, run, *format)
	return 0
}

func stopRunCommand(action string, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet(action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	storeDir := flags.String("store-dir", "", "filesystem store root")
	runID := flags.String("run", "", "run id")
	actor := flags.String("actor", "", "actor identity")
	runbookDir := flags.String("runbook-dir", "/.runbooks", "logical runbook directory")
	stateDir := flags.String("state-dir", "/.runs/runbook", "logical run state directory")
	format := flags.String("format", "text", "text|json")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *storeDir == "" || *runID == "" || *actor == "" {
		fmt.Fprintln(stderr, "--store-dir, --run, and --actor are required")
		return 2
	}
	worker := newCLIWorker(cliWorkerConfig{storeDir: *storeDir, runbookDir: *runbookDir, stateDir: *stateDir}, stdout, stderr)
	var (
		run *runbook.Run
		err error
	)
	if action == "deny" {
		run, err = worker.Deny(context.Background(), *runID, *actor)
	} else {
		run, err = worker.Cancel(context.Background(), *runID, *actor)
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", action, err)
		if run != nil {
			printRun(stdout, run, *format)
		}
		return 1
	}
	printRun(stdout, run, *format)
	return 0
}

func runsCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("runs", flag.ContinueOnError)
	flags.SetOutput(stderr)
	storeDir := flags.String("store-dir", "", "filesystem store root")
	stateDir := flags.String("state-dir", "/.runs/runbook", "logical run state directory")
	format := flags.String("format", "text", "text|json")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *storeDir == "" {
		fmt.Fprintln(stderr, "--store-dir is required")
		return 2
	}
	worker := newCLIWorker(cliWorkerConfig{storeDir: *storeDir, stateDir: *stateDir}, stdout, stderr)
	runs, err := worker.ListRuns(context.Background())
	if err != nil {
		fmt.Fprintf(stderr, "runs: %v\n", err)
		return 1
	}
	if strings.EqualFold(*format, "json") {
		_ = json.NewEncoder(stdout).Encode(runs)
		return 0
	}
	if len(runs) == 0 {
		fmt.Fprintln(stdout, "no runs")
		return 0
	}
	fmt.Fprintf(stdout, "%-28s %-18s %-18s %-12s %s\n", "RUN", "RUNBOOK", "STATE", "APPROVED BY", "CREATED")
	for _, run := range runs {
		fmt.Fprintf(stdout, "%-28s %-18s %-18s %-12s %s\n",
			run.ID, run.RunbookID, run.State, run.ApprovedBy, run.CreatedAt.Format(time.RFC3339))
	}
	return 0
}

func runbooksCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("runbooks", flag.ContinueOnError)
	flags.SetOutput(stderr)
	storeDir := flags.String("store-dir", "", "filesystem store root")
	runbookDir := flags.String("runbook-dir", "/.runbooks", "logical runbook directory")
	format := flags.String("format", "text", "text|json")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *storeDir == "" {
		fmt.Fprintln(stderr, "--store-dir is required")
		return 2
	}
	worker := newCLIWorker(cliWorkerConfig{storeDir: *storeDir, runbookDir: *runbookDir}, stdout, stderr)
	runbooks, err := worker.ListRunbooks(context.Background())
	if err != nil {
		fmt.Fprintf(stderr, "runbooks: %v\n", err)
		return 1
	}
	if strings.EqualFold(*format, "json") {
		_ = json.NewEncoder(stdout).Encode(runbooks)
		return 0
	}
	if len(runbooks) == 0 {
		fmt.Fprintln(stdout, "no runbooks")
		return 0
	}
	fmt.Fprintf(stdout, "%-24s %-30s %-18s %s\n", "ID", "NAME", "PARTITION", "STEPS")
	for _, rb := range runbooks {
		fmt.Fprintf(stdout, "%-24s %-30s %-18s %d\n", rb.ID, rb.Name, rb.Partition, len(rb.Steps))
	}
	return 0
}

func submitCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("submit", flag.ContinueOnError)
	flags.SetOutput(stderr)
	storeDir := flags.String("store-dir", "", "filesystem store root")
	runbookID := flags.String("runbook", "", "runbook id to run")
	tenant := flags.String("tenant", "default", "tenant")
	partition := flags.String("partition", "", "partition override")
	requestedBy := flags.String("requested-by", "", "requesting identity")
	format := flags.String("format", "text", "text|json")
	var params stringList
	flags.Var(&params, "param", "parameter key=value (repeatable)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *storeDir == "" || *runbookID == "" {
		fmt.Fprintln(stderr, "--store-dir and --runbook are required")
		return 2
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
	worker := newCLIWorker(cliWorkerConfig{storeDir: *storeDir}, stdout, stderr)
	request, err := worker.Submit(context.Background(), runbook.RunRequest{
		RunbookID: *runbookID, Tenant: *tenant, Partition: *partition,
		Parameters: values, RequestedBy: *requestedBy,
	})
	if err != nil {
		fmt.Fprintf(stderr, "submit: %v\n", err)
		return 1
	}
	if strings.EqualFold(*format, "json") {
		_ = json.NewEncoder(stdout).Encode(request)
		return 0
	}
	fmt.Fprintf(stdout, "queued run %s runbook=%s tenant=%s\n", request.RunID, request.RunbookID, request.Tenant)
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
	dryRun        bool
	out           io.Writer
	doctorToken   string
	guardianctl   string
	monofsRouter  string
	monofsToken   string
	allowWrites   bool
	allowScript   bool
	scriptImages  []string
	scriptNS      string
	scriptTimeout time.Duration
	kubectl       string
	scriptKey     []byte
	requireSigned bool
	client        *http.Client
}

func (e *localExecutor) ExecuteStep(ctx context.Context, run *runbook.Run, step runbook.Step) (string, error) {
	values := make(map[string]string, len(step.With))
	for key, value := range step.With {
		if run != nil {
			for name, replacement := range run.Parameters {
				value = strings.ReplaceAll(value, "${"+name+"}", replacement)
			}
		}
		values[key] = value
	}
	with := func(key string) string { return values[key] }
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
	case "probe.run":
		if e.dryRun {
			return "dry-run probe.run " + strings.TrimSpace(with("url")), nil
		}
		return runbook.ProbeRun(ctx, e.client, values)
	case "script":
		if !e.allowScript {
			return "", errors.New("script action requires --allow-script")
		}
		timeout, _ := time.ParseDuration(strings.TrimSpace(with("timeout")))
		if timeout <= 0 {
			timeout = e.scriptTimeout
		}
		opts := runbook.ScriptOptions{
			Image: strings.TrimSpace(with("image")), Script: with("script"),
			Namespace: firstNonEmptyString(with("namespace"), e.scriptNS),
			Timeout:   timeout, AllowNetwork: splitCSV(with("allowNetwork")),
			Signature: with("signature"),
		}
		if e.dryRun {
			return "dry-run script image=" + opts.Image, nil
		}
		sandbox := &runbook.ScriptSandbox{
			Kubectl: firstNonEmptyString(e.kubectl, "kubectl"), Namespace: e.scriptNS,
			ImageAllowlist: e.scriptImages, Timeout: e.scriptTimeout,
			SigningKey: e.scriptKey, RequireSignature: e.requireSigned,
		}
		return sandbox.Run(ctx, opts)
	case "kestrel.issue":
		if run != nil {
			values["runId"] = run.ID
		}
		if e.dryRun {
			return "dry-run kestrel.issue " + strings.TrimSpace(with("title")), nil
		}
		return runbook.KestrelIssue(ctx, e.client, values, os.Getenv("GUARDIAN_KESTREL_TOKEN"))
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
		return "", fmt.Errorf("unsupported action %q (supported: wait, notify, probe.run, kestrel.issue, doctor.query, guardian.reconcile, guardian.rollback, approval)", step.Action)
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

func splitCSV(raw string) []string {
	var out []string
	for _, value := range strings.Split(raw, ",") {
		if value = strings.TrimSpace(value); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
