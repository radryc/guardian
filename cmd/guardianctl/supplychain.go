package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/radryc/guardian/internal/cli/command"
	cliformat "github.com/radryc/guardian/internal/cli/format"
	"github.com/radryc/guardian/internal/cli/output"
	"github.com/radryc/monofs/pkg/supplychain"
)

// supplychainVerifyCommand verifies an image attestation against a policy
// offline. It is the CLI counterpart of the Guardian CHECK verification.
func supplychainVerifyCommand(printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("supplychain verify", flag.ContinueOnError)
	attestationPath := flags.String("attestation", "", "path to the attestation JSON file (required)")
	policyPath := flags.String("policy", "", "path to the policy YAML/JSON file (optional; defaults to a report policy)")
	requireSignature := flags.Bool("require-signature", false, "require a valid signature")
	requireSBOMDigest := flags.Bool("require-sbom-digest", false, "require the SBOM digest to match the image digest")
	identities := flags.String("identity", "", "comma-separated allowed signer identities")

	return &command.Command{
		Description: "Verify an image attestation against a supply-chain policy",
		Flags:       flags,
		Run: func(_ context.Context, _ []string) error {
			if strings.TrimSpace(*attestationPath) == "" {
				return fmt.Errorf("--attestation is required")
			}
			att, err := loadSupplyChainAttestation(*attestationPath)
			if err != nil {
				return err
			}
			policy, err := loadSupplyChainPolicy(*policyPath)
			if err != nil {
				return err
			}
			trust := supplychain.TrustRoot{
				RequireSignature:  *requireSignature,
				RequireSBOMDigest: *requireSBOMDigest,
			}
			for _, id := range strings.Split(*identities, ",") {
				if id = strings.TrimSpace(id); id != "" {
					trust.AllowedIdentities = append(trust.AllowedIdentities, id)
				}
			}
			result := supplychain.Verify(att, policy, trust, time.Now().UTC())
			if printer != nil && printer.Format == cliformat.FormatJSON {
				printer.PrintJSON(result)
			} else if printer != nil {
				printer.PrintText("result=%s found=%t signature=%t sbom=%t\n",
					result.Decision.Result, result.Found, result.SignatureOK, result.SBOMMatch)
				for _, reason := range result.Decision.Reasons {
					printer.PrintText("- %s\n", reason)
				}
			}
			if result.Decision.BlockedPublish() {
				return fmt.Errorf("supply-chain policy blocked: %s", strings.Join(result.Decision.Reasons, "; "))
			}
			return nil
		},
	}
}

func loadSupplyChainAttestation(path string) (*supplychain.Attestation, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("read attestation: %w", err)
	}
	var att supplychain.Attestation
	if err := json.Unmarshal(data, &att); err != nil {
		return nil, fmt.Errorf("decode attestation: %w", err)
	}
	return &att, nil
}

func loadSupplyChainPolicy(path string) (supplychain.Policy, error) {
	if strings.TrimSpace(path) == "" {
		return supplychain.DefaultPolicy(), nil
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return supplychain.Policy{}, fmt.Errorf("read policy: %w", err)
	}
	return supplychain.ParsePolicy(data)
}
