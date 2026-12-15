package main

import (
	"context"
	"flag"
	"fmt"
	"strings"

	"github.com/radryc/guardian/internal/cli/command"
	"github.com/radryc/guardian/internal/cli/format"
	"github.com/radryc/guardian/internal/cli/output"
	assetdefs "github.com/radryc/guardian/internal/domain/assets"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	kubernetesdriver "github.com/radryc/guardian/internal/pusher/drivers/kubernetes"
	"github.com/radryc/guardian/internal/pusher/registry"
	"github.com/radryc/guardian/pkg/guardianapi"
)

// helmAdoptPreviewCommand renders a HelmRelease without mutating the cluster
// and reports adopt eligibility and per-object drift. It is read-only and
// intended to run before switching adopt=true.
func helmAdoptPreviewCommand(store guardianapi.Store, printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("helm adopt-preview", flag.ContinueOnError)
	flags.SetOutput(ioDiscard{})
	partitionName := flags.String("partition", "", "partition name")
	intentName := flags.String("intent", "", "intent name")
	assetName := flags.String("asset", "", "HelmRelease asset name")
	kubeconfig := flags.String("kubeconfig", "", "kubeconfig path (default in-cluster or ~/.kube/config)")
	contextName := flags.String("context", "", "kubeconfig context")
	return &command.Command{Description: "Preview a HelmRelease adoption without mutating the cluster", Flags: flags, Run: func(ctx context.Context, args []string) error {
		if strings.TrimSpace(*partitionName) == "" || strings.TrimSpace(*intentName) == "" || strings.TrimSpace(*assetName) == "" {
			return fmt.Errorf("--partition, --intent, and --asset are required")
		}
		parsed, err := loadIntentManifest(ctx, store, *partitionName, *intentName)
		if err != nil {
			return err
		}
		asset, ok := findIntentAsset(*parsed, *assetName)
		if !ok {
			return fmt.Errorf("asset %q not found in intent %q", *assetName, *intentName)
		}
		if asset.Type != "HelmRelease" {
			return fmt.Errorf("asset %q has type %q, not HelmRelease", *assetName, asset.Type)
		}
		if _, _, err := assetdefs.Decode(asset); err != nil {
			return fmt.Errorf("decode HelmRelease %q: %w", *assetName, err)
		}
		backend, err := kubernetesdriver.NewClientBackend(*kubeconfig, *contextName)
		if err != nil {
			return fmt.Errorf("kubernetes client: %w", err)
		}
		engine, err := backend.HelmEngine()
		if err != nil {
			return err
		}
		driver := kubernetesdriver.NewHelmReleaseDriver(engine, true)
		input := registry.AssetInput{
			PartitionName: *partitionName,
			IntentName:    *intentName,
			Target:        parsed.Spec.Target,
			Store:         store,
			Asset: taskdomain.AbstractAsset{
				Type:       asset.Type,
				Name:       asset.Name,
				DependsOn:  append([]string(nil), asset.DependsOn...),
				Payload:    asset.Payload,
				Properties: asset.Properties,
			},
		}
		preview, err := driver.AdoptPreview(ctx, input)
		if err != nil {
			return err
		}
		if printer.Format == format.FormatJSON {
			printer.PrintJSON(preview)
			return nil
		}
		printer.PrintText("release %s/%s\n", preview.Namespace, preview.ReleaseName)
		if preview.Exists {
			printer.PrintText("  existing: revision %d status=%s chart=%s@%s\n", preview.ExistingRevision, preview.ExistingStatus, preview.ExistingChart, preview.ExistingChartVersion)
		} else {
			printer.PrintText("  existing: none\n")
		}
		printer.PrintText("  desired:  chart=%s@%s\n", preview.DesiredChart, preview.DesiredChartVersion)
		printer.PrintText("  eligible: %t (chartMatches=%t inSync=%t)\n", preview.Eligible, preview.ChartMatches, preview.InSync)
		if preview.Message != "" {
			printer.PrintText("  note: %s\n", preview.Message)
		}
		for _, change := range preview.Changes {
			printer.PrintText("  - %s\n", change)
		}
		return nil
	}}
}
