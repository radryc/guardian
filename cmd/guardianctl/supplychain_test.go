package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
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
