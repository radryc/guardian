package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cliformat "github.com/radryc/guardian/internal/cli/format"
	"github.com/radryc/guardian/internal/cli/output"
	"github.com/radryc/guardian/internal/store/memory"
)

func TestSupplyChainVerifyCommandPasses(t *testing.T) {
	dir := t.TempDir()
	attPath := filepath.Join(dir, "att.json")
	polPath := filepath.Join(dir, "policy.yaml")
	if err := os.WriteFile(attPath, []byte(`{"digest":"sha256:abc","signature":"id","sbom":{"digest":"sha256:abc"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(polPath, []byte("version: 1\nmode: enforce\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := supplychainVerifyCommand(nil)
	if err := cmd.Flags.Parse([]string{"--attestation", attPath, "--policy", polPath}); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Run(context.Background(), nil); err != nil {
		t.Fatalf("run: %v", err)
	}
}

func TestSupplyChainVerifyCommandBlocks(t *testing.T) {
	dir := t.TempDir()
	attPath := filepath.Join(dir, "att.json")
	polPath := filepath.Join(dir, "policy.yaml")
	// No signature, but the command requires one.
	if err := os.WriteFile(attPath, []byte(`{"digest":"sha256:abc","sbom":{"digest":"sha256:abc"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(polPath, []byte("version: 1\nmode: enforce\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := supplychainVerifyCommand(nil)
	if err := cmd.Flags.Parse([]string{"--attestation", attPath, "--policy", polPath, "--require-signature"}); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Run(context.Background(), nil); err == nil {
		t.Fatal("expected the policy to block a missing signature")
	}
}

func TestSupplyChainVerifyCommandRequiresAttestation(t *testing.T) {
	cmd := supplychainVerifyCommand(nil)
	if err := cmd.Flags.Parse(nil); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Run(context.Background(), nil); err == nil {
		t.Fatal("expected --attestation to be required")
	}
}

func TestSupplychainPolicyAndWaiverCommands(t *testing.T) {
	store := memory.New()
	var out bytes.Buffer
	printer := &output.Printer{Format: cliformat.FormatJSON, Writer: &out}
	ctx := context.Background()

	policyPath := filepath.Join(t.TempDir(), "policy.yaml")
	if err := os.WriteFile(policyPath, []byte("version: 1\nmode: warn\nrequire:\n  sbom: true\nvulnerabilities:\n  maxSeverity: high\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	set := supplychainPolicySetCommand(store, printer)
	if err := set.Flags.Parse([]string{"--file", policyPath}); err != nil {
		t.Fatal(err)
	}
	if err := set.Run(ctx, nil); err != nil {
		t.Fatalf("policy set: %v", err)
	}
	show := supplychainPolicyShowCommand(store, printer)
	_ = show.Flags.Parse(nil)
	out.Reset()
	if err := show.Run(ctx, nil); err != nil {
		t.Fatalf("policy show: %v", err)
	}
	if !strings.Contains(out.String(), `"mode": "warn"`) || !strings.Contains(out.String(), `"sbom": true`) {
		t.Fatalf("policy show = %s", out.String())
	}

	add := supplychainWaiverAddCommand(store, printer)
	if err := add.Flags.Parse([]string{"--cve", "CVE-2026-1", "--reason", "accepted", "--expires", "2026-12-31", "--approved-by", "alice"}); err != nil {
		t.Fatal(err)
	}
	if err := add.Run(ctx, nil); err != nil {
		t.Fatalf("waiver add: %v", err)
	}
	list := supplychainWaiverListCommand(store, printer)
	_ = list.Flags.Parse(nil)
	out.Reset()
	if err := list.Run(ctx, nil); err != nil {
		t.Fatalf("waiver list: %v", err)
	}
	if !strings.Contains(out.String(), "CVE-2026-1") {
		t.Fatalf("waiver list = %s", out.String())
	}
	remove := supplychainWaiverRemoveCommand(store, printer)
	if err := remove.Flags.Parse([]string{"--cve", "CVE-2026-1"}); err != nil {
		t.Fatal(err)
	}
	if err := remove.Run(ctx, nil); err != nil {
		t.Fatalf("waiver remove: %v", err)
	}
	out.Reset()
	if err := list.Run(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "CVE-2026-1") {
		t.Fatalf("waiver not removed: %s", out.String())
	}
}

func TestSupplychainAttestationCommands(t *testing.T) {
	store := memory.New()
	var out bytes.Buffer
	printer := &output.Printer{Format: cliformat.FormatJSON, Writer: &out}
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "att.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"tenant":"demo","repo":"acme/app","digest":"sha256:abc","sbom":{"digest":"sha256:abc"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	put := supplychainAttestationPutCommand(store, printer)
	if err := put.Flags.Parse([]string{"--file", path}); err != nil {
		t.Fatal(err)
	}
	if err := put.Run(ctx, nil); err != nil {
		t.Fatalf("attestation put: %v", err)
	}
	show := supplychainAttestationShowCommand(store, printer)
	if err := show.Flags.Parse([]string{"--tenant", "demo", "--repo", "acme/app", "--digest", "sha256:abc"}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := show.Run(ctx, nil); err != nil {
		t.Fatalf("attestation show: %v", err)
	}
	if !strings.Contains(out.String(), `"digest":"sha256:abc"`) {
		t.Fatalf("attestation show = %s", out.String())
	}
}
