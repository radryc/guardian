package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sort"
	"strings"

	"github.com/radryc/guardian/internal/cli/command"
	cliformat "github.com/radryc/guardian/internal/cli/format"
	"github.com/radryc/guardian/internal/cli/output"
	"github.com/radryc/guardian/internal/runbook"
	"github.com/radryc/guardian/pkg/guardianapi"
	"gopkg.in/yaml.v3"
)

func runbookWorker(store guardianapi.Store) *runbook.Worker {
	return &runbook.Worker{
		Store:       runbook.NewManagedStore(store, store, "guardianctl", "guardianctl runbook"),
		Engine:      &runbook.Engine{},
		RunbookRoot: "/.runbooks",
		QueueRoot:   "/.queues/runbook",
		StateRoot:   "/.runs/runbook",
		WorkerID:    "guardianctl",
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func runbookListCommand(store guardianapi.Store, printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("runbook list", flag.ContinueOnError)
	return &command.Command{
		Description: "List stored runbooks",
		Flags:       flags,
		Run: func(ctx context.Context, _ []string) error {
			books, err := runbookWorker(store).ListRunbooks(ctx)
			if err != nil {
				return err
			}
			if printer.Format == cliformat.FormatJSON {
				printer.PrintJSON(books)
				return nil
			}
			rows := make([][]string, 0, len(books))
			for _, book := range books {
				rows = append(rows, []string{book.ID, book.Name, book.Partition, book.Guards.Environment, fmt.Sprintf("%d", len(book.Steps))})
			}
			printer.PrintTable([]string{"ID", "NAME", "PARTITION", "ENVIRONMENT", "STEPS"}, rows)
			return nil
		},
	}
}

func runbookShowCommand(store guardianapi.Store, printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("runbook show", flag.ContinueOnError)
	return &command.Command{
		Description: "Show one stored runbook",
		Flags:       flags,
		Run: func(ctx context.Context, args []string) error {
			if len(args) == 0 {
				return fmt.Errorf("runbook id is required")
			}
			book, err := runbookWorker(store).LoadRunbook(ctx, args[0])
			if err != nil {
				return err
			}
			if printer.Format == cliformat.FormatJSON {
				printer.PrintJSON(book)
				return nil
			}
			data, err := yaml.Marshal(book)
			if err != nil {
				return err
			}
			printer.PrintText("%s", string(data))
			return nil
		},
	}
}

func runbookValidateCommand(printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("runbook validate", flag.ContinueOnError)
	file := flags.String("file", "", "runbook YAML file (required)")
	return &command.Command{
		Description: "Validate a runbook file",
		Flags:       flags,
		Run: func(_ context.Context, _ []string) error {
			if strings.TrimSpace(*file) == "" {
				return fmt.Errorf("--file is required")
			}
			data, err := os.ReadFile(*file)
			if err != nil {
				return err
			}
			var book runbook.Runbook
			if err := yaml.Unmarshal(data, &book); err != nil {
				return err
			}
			if err := book.Validate(); err != nil {
				return err
			}
			if printer.Format == cliformat.FormatJSON {
				printer.PrintJSON(map[string]any{"valid": true, "id": book.ID})
				return nil
			}
			printer.PrintText("valid runbook %s (%d steps)\n", book.ID, len(book.Steps))
			return nil
		},
	}
}

func runbookRunCommand(store guardianapi.Store, printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("runbook run", flag.ContinueOnError)
	requestedBy := flags.String("requested-by", "", "requester identity")
	dryRun := flags.Bool("dry-run", false, "print the resolved request and do not enqueue")
	var params stringList
	flags.Var(&params, "param", "key=value (repeatable)")
	return &command.Command{
		Description: "Queue a runbook run",
		Flags:       flags,
		Run: func(ctx context.Context, args []string) error {
			if len(args) == 0 {
				return fmt.Errorf("runbook id is required")
			}
			values := map[string]string{}
			for _, raw := range params {
				key, value, ok := strings.Cut(raw, "=")
				if !ok || strings.TrimSpace(key) == "" {
					return fmt.Errorf("invalid --param %q (want key=value)", raw)
				}
				values[strings.TrimSpace(key)] = value
			}
			request, err := runbookWorker(store).Submit(ctx, runbook.RunRequest{
				RunbookID: args[0], Parameters: values, RequestedBy: *requestedBy,
			})
			if err != nil {
				return err
			}
			if *dryRun {
				printer.PrintJSON(request)
				return nil
			}
			printer.PrintText("queued run %s for %s\n", request.RunID, request.RunbookID)
			return nil
		},
	}
}

func runbookApproveCommand(store guardianapi.Store, printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("runbook approve", flag.ContinueOnError)
	by := flags.String("by", "", "approver identity (required)")
	return &command.Command{
		Description: "Approve a run waiting at an approval gate",
		Flags:       flags,
		Run: func(ctx context.Context, args []string) error {
			if len(args) == 0 {
				return fmt.Errorf("run id is required")
			}
			if strings.TrimSpace(*by) == "" {
				return fmt.Errorf("--by is required")
			}
			run, err := runbookWorker(store).Approve(ctx, args[0], *by)
			if err != nil {
				return err
			}
			printer.PrintText("run %s state=%s\n", run.ID, run.State)
			return nil
		},
	}
}

func runbookCancelCommand(store guardianapi.Store, printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("runbook cancel", flag.ContinueOnError)
	by := flags.String("by", "", "actor identity (required)")
	return &command.Command{
		Description: "Cancel a run",
		Flags:       flags,
		Run: func(ctx context.Context, args []string) error {
			if len(args) == 0 {
				return fmt.Errorf("run id is required")
			}
			if strings.TrimSpace(*by) == "" {
				return fmt.Errorf("--by is required")
			}
			run, err := runbookWorker(store).Cancel(ctx, args[0], *by)
			if err != nil {
				return err
			}
			printer.PrintText("run %s state=%s\n", run.ID, run.State)
			return nil
		},
	}
}

func runbookRunsCommand(store guardianapi.Store, printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("runbook runs", flag.ContinueOnError)
	limit := flags.Int("limit", 20, "maximum runs to list")
	return &command.Command{
		Description: "List recent runbook runs",
		Flags:       flags,
		Run: func(ctx context.Context, _ []string) error {
			runs, err := runbookWorker(store).ListRecentRuns(ctx, *limit)
			if err != nil {
				return err
			}
			sort.Slice(runs, func(i, j int) bool { return runs[i].CreatedAt.After(runs[j].CreatedAt) })
			if printer.Format == cliformat.FormatJSON {
				printer.PrintJSON(runs)
				return nil
			}
			rows := make([][]string, 0, len(runs))
			for _, run := range runs {
				rows = append(rows, []string{run.ID, run.RunbookID, string(run.State), run.RequestedBy, run.CreatedAt.Format("2006-01-02T15:04:05Z")})
			}
			printer.PrintTable([]string{"RUN", "RUNBOOK", "STATE", "REQUESTED BY", "CREATED"}, rows)
			return nil
		},
	}
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(value string) error {
	*s = append(*s, value)
	return nil
}
