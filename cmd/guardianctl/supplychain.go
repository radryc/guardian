package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/radryc/guardian/internal/cli/command"
	cliformat "github.com/radryc/guardian/internal/cli/format"
	"github.com/radryc/guardian/internal/cli/output"
	guardiansc "github.com/radryc/guardian/internal/supplychain"
	"github.com/radryc/guardian/pkg/guardianapi"
	"github.com/radryc/monofs/pkg/supplychain"
	"gopkg.in/yaml.v3"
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

const supplyChainPolicyPath = "/.supplychain/policy.yaml"

func readSupplyChainPolicyDoc(ctx context.Context, store guardianapi.ReadStore) (supplychain.Policy, []byte, string, error) {
	data, version, found, err := store.ReadFileVersioned(ctx, supplyChainPolicyPath)
	if err != nil {
		return supplychain.Policy{}, nil, "", err
	}
	if !found {
		return supplychain.DefaultPolicy(), nil, "absent", nil
	}
	policy, err := supplychain.ParsePolicy(data)
	if err != nil {
		return supplychain.Policy{}, nil, "", err
	}
	return policy, data, version.VersionID, nil
}

func writeSupplyChainPolicyDoc(ctx context.Context, store guardianapi.Store, policy supplychain.Policy) error {
	data, err := yaml.Marshal(policy)
	if err != nil {
		return err
	}
	for attempt := 0; attempt < 3; attempt++ {
		_, _, version, err := readSupplyChainPolicyDoc(ctx, store)
		if err != nil {
			return err
		}
		_, err = store.UpsertFiles(ctx, guardianapi.MutationBatch{
			Writes: []guardianapi.PathWrite{{
				LogicalPath:       supplyChainPolicyPath,
				Content:           data,
				ExpectedVersionID: version,
			}},
			Context: guardianapi.MutationContext{PrincipalID: "guardianctl", Reason: "supply-chain policy"},
		})
		if err == nil {
			return nil
		}
		if !errors.Is(err, guardianapi.ErrConflict) {
			return err
		}
	}
	return fmt.Errorf("supply-chain policy changed concurrently")
}

func supplychainPolicyShowCommand(store guardianapi.Store, printer *output.Printer) *command.Command {
	return &command.Command{
		Description: "Show the supply-chain policy",
		Flags:       flag.NewFlagSet("supplychain policy-show", flag.ContinueOnError),
		Run: func(ctx context.Context, _ []string) error {
			policy, _, _, err := readSupplyChainPolicyDoc(ctx, store)
			if err != nil {
				return err
			}
			if printer.Format == cliformat.FormatJSON {
				printer.PrintJSON(policy)
				return nil
			}
			data, err := yaml.Marshal(policy)
			if err != nil {
				return err
			}
			_, err = os.Stdout.Write(data)
			return err
		},
	}
}

func supplychainPolicySetCommand(store guardianapi.Store, printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("supplychain policy-set", flag.ContinueOnError)
	file := flags.String("file", "", "policy YAML file (required)")
	return &command.Command{
		Description: "Replace the supply-chain policy",
		Flags:       flags,
		Run: func(ctx context.Context, _ []string) error {
			if strings.TrimSpace(*file) == "" {
				return fmt.Errorf("--file is required")
			}
			data, err := os.ReadFile(filepath.Clean(*file))
			if err != nil {
				return err
			}
			policy, err := supplychain.ParsePolicy(data)
			if err != nil {
				return err
			}
			if err := writeSupplyChainPolicyDoc(ctx, store, policy); err != nil {
				return err
			}
			if printer != nil {
				printer.PrintText("policy updated (mode=%s)\n", policy.Mode)
			}
			return nil
		},
	}
}

func supplychainWaiverListCommand(store guardianapi.Store, printer *output.Printer) *command.Command {
	return &command.Command{
		Description: "List supply-chain waivers",
		Flags:       flag.NewFlagSet("supplychain waiver-list", flag.ContinueOnError),
		Run: func(ctx context.Context, _ []string) error {
			policy, _, _, err := readSupplyChainPolicyDoc(ctx, store)
			if err != nil {
				return err
			}
			if printer.Format == cliformat.FormatJSON {
				printer.PrintJSON(policy.Vulnerabilities.Allow)
				return nil
			}
			rows := make([][]string, 0, len(policy.Vulnerabilities.Allow))
			for _, waiver := range policy.Vulnerabilities.Allow {
				rows = append(rows, []string{waiver.CVE, waiver.Expires, waiver.ApprovedBy, waiver.Reason})
			}
			printer.PrintTable([]string{"CVE", "EXPIRES", "APPROVED BY", "REASON"}, rows)
			return nil
		},
	}
}

func supplychainWaiverAddCommand(store guardianapi.Store, printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("supplychain waiver-add", flag.ContinueOnError)
	cve := flags.String("cve", "", "CVE id (required)")
	reason := flags.String("reason", "", "waiver reason (required)")
	expires := flags.String("expires", "", "expiry date (YYYY-MM-DD or RFC3339; empty = no expiry)")
	approvedBy := flags.String("approved-by", "", "approver identity (required)")
	return &command.Command{
		Description: "Add or replace a supply-chain waiver",
		Flags:       flags,
		Run: func(ctx context.Context, _ []string) error {
			if strings.TrimSpace(*cve) == "" || strings.TrimSpace(*reason) == "" || strings.TrimSpace(*approvedBy) == "" {
				return fmt.Errorf("--cve, --reason, and --approved-by are required")
			}
			policy, _, _, err := readSupplyChainPolicyDoc(ctx, store)
			if err != nil {
				return err
			}
			waiver := supplychain.Waiver{
				CVE: strings.TrimSpace(*cve), Reason: strings.TrimSpace(*reason),
				Expires: strings.TrimSpace(*expires), ApprovedBy: strings.TrimSpace(*approvedBy),
			}
			replaced := false
			for i := range policy.Vulnerabilities.Allow {
				if strings.EqualFold(policy.Vulnerabilities.Allow[i].CVE, waiver.CVE) {
					policy.Vulnerabilities.Allow[i] = waiver
					replaced = true
					break
				}
			}
			if !replaced {
				policy.Vulnerabilities.Allow = append(policy.Vulnerabilities.Allow, waiver)
			}
			if err := policy.Validate(); err != nil {
				return err
			}
			if err := writeSupplyChainPolicyDoc(ctx, store, policy); err != nil {
				return err
			}
			if printer != nil {
				printer.PrintText("waiver %s saved\n", waiver.CVE)
			}
			return nil
		},
	}
}

func supplychainWaiverRemoveCommand(store guardianapi.Store, printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("supplychain waiver-remove", flag.ContinueOnError)
	cve := flags.String("cve", "", "CVE id (required)")
	return &command.Command{
		Description: "Remove a supply-chain waiver",
		Flags:       flags,
		Run: func(ctx context.Context, _ []string) error {
			if strings.TrimSpace(*cve) == "" {
				return fmt.Errorf("--cve is required")
			}
			policy, _, _, err := readSupplyChainPolicyDoc(ctx, store)
			if err != nil {
				return err
			}
			kept := policy.Vulnerabilities.Allow[:0]
			for _, waiver := range policy.Vulnerabilities.Allow {
				if !strings.EqualFold(waiver.CVE, strings.TrimSpace(*cve)) {
					kept = append(kept, waiver)
				}
			}
			policy.Vulnerabilities.Allow = kept
			if err := writeSupplyChainPolicyDoc(ctx, store, policy); err != nil {
				return err
			}
			if printer != nil {
				printer.PrintText("waiver %s removed\n", *cve)
			}
			return nil
		},
	}
}

func supplychainAttestationPutCommand(store guardianapi.Store, printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("supplychain attestation-put", flag.ContinueOnError)
	file := flags.String("file", "", "attestation JSON file (required)")
	tenant := flags.String("tenant", "", "tenant override")
	repo := flags.String("repo", "", "repository override")
	digest := flags.String("digest", "", "digest override")
	return &command.Command{
		Description: "Write an image attestation to the Guardian store",
		Flags:       flags,
		Run: func(ctx context.Context, _ []string) error {
			if strings.TrimSpace(*file) == "" {
				return fmt.Errorf("--file is required")
			}
			att, err := loadSupplyChainAttestation(*file)
			if err != nil || att == nil {
				return err
			}
			if *tenant != "" {
				att.Tenant = *tenant
			}
			if *repo != "" {
				att.Repo = *repo
			}
			if *digest != "" {
				att.Digest = *digest
			}
			if att.Tenant == "" || att.Repo == "" || att.Digest == "" {
				return fmt.Errorf("attestation tenant, repo, and digest are required")
			}
			data, err := json.Marshal(att)
			if err != nil {
				return err
			}
			path := guardiansc.AttestationPath("/.supplychain", att.Tenant, att.Repo, att.Digest)
			_, err = store.UpsertFiles(ctx, guardianapi.MutationBatch{
				Writes:  []guardianapi.PathWrite{{LogicalPath: path, Content: data}},
				Context: guardianapi.MutationContext{PrincipalID: "guardianctl", Reason: "supply-chain attestation"},
			})
			if err != nil {
				return err
			}
			if printer != nil {
				printer.PrintText("attestation written: %s\n", path)
			}
			return nil
		},
	}
}

func supplychainAttestationShowCommand(store guardianapi.Store, printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("supplychain attestation-show", flag.ContinueOnError)
	tenant := flags.String("tenant", "", "tenant")
	repo := flags.String("repo", "", "repository")
	digest := flags.String("digest", "", "digest or image reference")
	return &command.Command{
		Description: "Show an image attestation from the Guardian store",
		Flags:       flags,
		Run: func(ctx context.Context, _ []string) error {
			if *tenant == "" || *repo == "" || *digest == "" {
				return fmt.Errorf("--tenant, --repo, and --digest are required")
			}
			path := guardiansc.AttestationPath("/.supplychain", *tenant, *repo, *digest)
			data, err := store.ReadFile(ctx, path)
			if err != nil {
				return err
			}
			printer.PrintText("%s\n", data)
			return nil
		},
	}
}
