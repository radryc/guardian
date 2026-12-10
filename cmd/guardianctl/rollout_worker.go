package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/radryc/guardian/internal/bundle"
	"github.com/radryc/guardian/internal/cli/command"
	"github.com/radryc/guardian/internal/cli/output"
	kubernetesdriver "github.com/radryc/guardian/internal/pusher/drivers/kubernetes"
	"github.com/radryc/guardian/internal/rollout"
	"github.com/radryc/guardian/internal/rollout/traffic"
)

func rolloutWorkerCommand(printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("rollout worker", flag.ContinueOnError)
	flags.SetOutput(ioDiscard{})
	partitionDir := flags.String("partition-dir", "", "local partition directory to watch")
	stateDir := flags.String("state-dir", ".strata/rollouts", "rollout state directory")
	interval := flags.Duration("interval", 15*time.Second, "reconcile interval")
	once := flags.Bool("once", false, "run one reconcile pass and exit")
	kubeconfig := flags.String("kubeconfig", "", "kubeconfig path")
	contextName := flags.String("context", "", "kubeconfig context")
	doctorURL := flags.String("doctor-url", envOrDefault("DOCTOR_QUERY_URL", "http://doctor-query.doctor.svc.cluster.local:18080"), "Doctor query base URL")
	doctorToken := flags.String("doctor-token", strings.TrimSpace(os.Getenv("DOCTOR_QUERY_TOKEN")), "Doctor bearer token")
	return &command.Command{Description: "Run the automatic progressive-delivery worker", Flags: flags, Run: func(ctx context.Context, _ []string) error {
		if strings.TrimSpace(*partitionDir) == "" {
			return fmt.Errorf("--partition-dir is required")
		}
		client, err := kubernetesdriver.NewDynamicClient(*kubeconfig, *contextName)
		if err != nil {
			return err
		}
		workloads, err := rollout.NewKubernetesWorkloads(client)
		if err != nil {
			return err
		}
		trafficController, err := traffic.NewEnvoyGatewayController(client)
		if err != nil {
			return err
		}
		store, err := rollout.NewFileStore(*stateDir)
		if err != nil {
			return err
		}
		var analyzer rollout.Analyzer
		if strings.TrimSpace(*doctorURL) != "" {
			analyzer = rollout.NewDoctorAnalyzer(*doctorURL, *doctorToken)
		}
		engine := rollout.New(store, trafficController, workloads, analyzer)
		worker := &rollout.Worker{
			Engine:   engine,
			Store:    store,
			Source:   localRolloutSource{dir: *partitionDir},
			Interval: *interval,
			OnError: func(err error) {
				printer.PrintText("rollout pass error: %v\n", err)
			},
		}
		if *once {
			execs, err := worker.Once(ctx)
			if err != nil {
				return err
			}
			if len(execs) == 0 {
				printer.PrintText("no active rollouts\n")
				return nil
			}
			for _, exec := range execs {
				printer.PrintText("%s %s/%s/%s phase=%s step=%d reason=%s\n", exec.ID, exec.Partition, exec.Intent, exec.Asset, exec.Phase, exec.Step, exec.Reason)
			}
			return nil
		}
		printer.PrintText("rollout worker watching %s every %s (state %s)\n", *partitionDir, *interval, *stateDir)
		return worker.Run(ctx)
	}}
}

type localRolloutSource struct {
	dir string
}

func (s localRolloutSource) Assets(context.Context) ([]rollout.AssetRollout, error) {
	loaded, err := bundle.Load(s.dir, bundle.Options{})
	if err != nil {
		return nil, err
	}
	return rollout.AssetsFromBundle(loaded, nil)
}

func envOrDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
