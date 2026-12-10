package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/radryc/guardian/internal/cli/command"
	"github.com/radryc/guardian/internal/cli/output"
	"github.com/radryc/guardian/internal/rollout"
)

func rolloutListCommand(printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("rollout list", flag.ContinueOnError)
	flags.SetOutput(ioDiscard{})
	stateDir := flags.String("state-dir", ".strata/rollouts", "local rollout state directory")
	partition := flags.String("partition", "", "partition filter")
	intent := flags.String("intent", "", "intent filter")
	all := flags.Bool("all", false, "include completed and rolled-back executions")
	guardianURL := flags.String("guardian-url", defaultGuardianURL(), "Guardian UI base URL; reads KVS-backed state when set")
	guardianToken := flags.String("guardian-token", "", "Guardian bearer token (default: cached CLI token or GUARDIAN_TOKEN)")
	return &command.Command{Description: "List rollouts", Flags: flags, Run: func(ctx context.Context, _ []string) error {
		if api, err := newRolloutAPI(*guardianURL, *guardianToken); err != nil {
			return err
		} else if api != nil {
			execs, err := api.list(ctx, *all, *partition, *intent)
			if err != nil {
				return err
			}
			printExecutions(printer, execs)
			return nil
		}
		store, err := rollout.NewFileStore(*stateDir)
		if err != nil {
			return err
		}
		var execs []*rollout.Execution
		if *all {
			execs, err = store.ListAll(ctx, *partition, *intent)
		} else {
			execs, err = store.ListActive(ctx, *partition, *intent)
		}
		if err != nil {
			return err
		}
		printExecutions(printer, execs)
		return nil
	}}
}

func rolloutStatusCommand(printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("rollout status", flag.ContinueOnError)
	flags.SetOutput(ioDiscard{})
	stateDir := flags.String("state-dir", ".strata/rollouts", "local rollout state directory")
	id := flags.String("id", "", "rollout id")
	guardianURL := flags.String("guardian-url", defaultGuardianURL(), "Guardian UI base URL; reads KVS-backed state when set")
	guardianToken := flags.String("guardian-token", "", "Guardian bearer token (default: cached CLI token or GUARDIAN_TOKEN)")
	return &command.Command{Description: "Show one rollout", Flags: flags, Run: func(ctx context.Context, _ []string) error {
		if strings.TrimSpace(*id) == "" {
			return fmt.Errorf("--id is required")
		}
		if api, err := newRolloutAPI(*guardianURL, *guardianToken); err != nil {
			return err
		} else if api != nil {
			exec, err := api.get(ctx, *id)
			if err != nil {
				return err
			}
			printExecution(printer, exec)
			return nil
		}
		store, err := rollout.NewFileStore(*stateDir)
		if err != nil {
			return err
		}
		exec, err := store.Get(ctx, *id)
		if err != nil {
			return err
		}
		printExecution(printer, exec)
		return nil
	}}
}

func rolloutActionCommand(action string) func(*output.Printer) *command.Command {
	return func(printer *output.Printer) *command.Command {
		flags := flag.NewFlagSet("rollout "+action, flag.ContinueOnError)
		flags.SetOutput(ioDiscard{})
		stateDir := flags.String("state-dir", ".strata/rollouts", "local rollout state directory")
		id := flags.String("id", "", "rollout id")
		actor := flags.String("actor", os.Getenv("USER"), "operator identity (remote mode uses the authenticated identity)")
		reason := flags.String("reason", "", "reason")
		guardianURL := flags.String("guardian-url", defaultGuardianURL(), "Guardian UI base URL; acts on KVS-backed state when set")
		guardianToken := flags.String("guardian-token", "", "Guardian bearer token (default: cached CLI token or GUARDIAN_TOKEN)")
		return &command.Command{Description: action + " a rollout", Flags: flags, Run: func(ctx context.Context, _ []string) error {
			if strings.TrimSpace(*id) == "" {
				return fmt.Errorf("--id is required")
			}
			if api, err := newRolloutAPI(*guardianURL, *guardianToken); err != nil {
				return err
			} else if api != nil {
				exec, err := api.action(ctx, *id, action, *actor, *reason)
				if err != nil {
					return err
				}
				printExecution(printer, exec)
				return nil
			}
			store, err := rollout.NewFileStore(*stateDir)
			if err != nil {
				return err
			}
			engine := &rollout.Engine{Store: store}
			var exec *rollout.Execution
			switch action {
			case "approve":
				exec, err = engine.Approve(ctx, *id, *actor)
			case "abort":
				exec, err = engine.Abort(ctx, *id, *actor, *reason)
			case "pause":
				exec, err = engine.Pause(ctx, *id, *actor, *reason)
			case "resume":
				exec, err = engine.Resume(ctx, *id, *actor)
			default:
				return fmt.Errorf("unknown rollout action %q", action)
			}
			if err != nil {
				return err
			}
			printExecution(printer, exec)
			return nil
		}}
	}
}

func rolloutDeleteCommand(printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("rollout delete", flag.ContinueOnError)
	flags.SetOutput(ioDiscard{})
	stateDir := flags.String("state-dir", ".strata/rollouts", "local rollout state directory")
	id := flags.String("id", "", "rollout id")
	guardianURL := flags.String("guardian-url", defaultGuardianURL(), "Guardian UI base URL; deletes KVS-backed state when set")
	guardianToken := flags.String("guardian-token", "", "Guardian bearer token (default: cached CLI token or GUARDIAN_TOKEN)")
	return &command.Command{Description: "Delete a terminal rollout record", Flags: flags, Run: func(ctx context.Context, _ []string) error {
		if strings.TrimSpace(*id) == "" {
			return fmt.Errorf("--id is required")
		}
		if api, err := newRolloutAPI(*guardianURL, *guardianToken); err != nil {
			return err
		} else if api != nil {
			if err := api.delete(ctx, *id); err != nil {
				return err
			}
			printer.PrintText("deleted %s\n", *id)
			return nil
		}
		store, err := rollout.NewFileStore(*stateDir)
		if err != nil {
			return err
		}
		exec, err := store.Get(ctx, *id)
		if err != nil {
			return err
		}
		if !exec.Phase.Terminal() {
			return fmt.Errorf("rollout %s is active; abort it before deleting", *id)
		}
		if err := store.Delete(ctx, *id); err != nil {
			return err
		}
		printer.PrintText("deleted %s\n", *id)
		return nil
	}}
}

func printExecutions(printer *output.Printer, execs []*rollout.Execution) {
	if len(execs) == 0 {
		printer.PrintText("no rollouts\n")
		return
	}
	for _, exec := range execs {
		printExecution(printer, exec)
	}
}

func printExecution(printer *output.Printer, exec *rollout.Execution) {
	printer.PrintText("%s %s/%s/%s strategy=%s phase=%s step=%d reason=%s\n",
		exec.ID, exec.Partition, exec.Intent, exec.Asset, exec.Strategy, exec.Phase, exec.Step, exec.Reason)
}
