package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	runbookpkg "github.com/radryc/guardian/internal/runbook"
	"github.com/radryc/guardian/pkg/guardianapi"
)

// runbookPollInterval is how often the in-process runbook worker checks the
// shared queue. Queue claims make multiple guardiand replicas safe.
const runbookPollInterval = 10 * time.Second

// newRunbookWorker builds the guardiand-side worker. Execution stays inside the
// daemon so the UI can enqueue work without shelling out to guardianctl.
func newRunbookWorker(store guardianapi.Store, principal string) *runbookpkg.Worker {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	return &runbookpkg.Worker{
		Store:              runbookpkg.NewManagedStore(store, store, principal, "guardian runbook worker"),
		Engine:             &runbookpkg.Engine{Executor: &inProcessRunbookExecutor{out: os.Stderr}},
		RunbookRoot:        "/.runbooks",
		QueueRoot:          "/.queues/runbook",
		StateRoot:          "/.runs/runbook",
		WorkerID:           "guardiand",
		Logger:             logger,
		AutoApproveNonProd: strings.EqualFold(strings.TrimSpace(os.Getenv("GUARDIAN_RUNBOOK_AUTO_APPROVE_NONPROD")), "true"),
	}
}

// inProcessRunbookExecutor implements the read-only action set available inside
// guardiand. Guardian mutations must go through a dedicated worker with a
// guardianctl binary, so they fail closed here.
type inProcessRunbookExecutor struct {
	out    io.Writer
	client *http.Client
	token  string
}

func (e *inProcessRunbookExecutor) ExecuteStep(ctx context.Context, run *runbookpkg.Run, step runbookpkg.Step) (string, error) {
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
	case "wait":
		duration := time.Second
		if raw := strings.TrimSpace(with("duration")); raw != "" {
			parsed, err := time.ParseDuration(raw)
			if err != nil {
				return "", fmt.Errorf("wait duration: %w", err)
			}
			duration = parsed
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
		if e.out != nil {
			fmt.Fprintf(e.out, "runbook notify: %s\n", message)
		}
		return "notified", nil
	case "doctor.query":
		url := strings.TrimSpace(with("url"))
		if url == "" {
			return "", fmt.Errorf("doctor.query requires with.url")
		}
		client := e.client
		if client == nil {
			client = &http.Client{Timeout: 15 * time.Second}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return "", err
		}
		if token := strings.TrimSpace(e.token); token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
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
		return "", fmt.Errorf("action %q is not available in the guardiand worker (use a dedicated runbook worker with guardianctl)", step.Action)
	}
}
