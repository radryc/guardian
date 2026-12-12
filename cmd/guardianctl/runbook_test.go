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
	"github.com/radryc/guardian/pkg/guardianapi"
)

const runbookFixture = `
version: 1
id: rb-cli
name: CLI runbook
partition: staging
guards: { environment: staging }
parameters:
  - { name: reason, type: string, required: true }
steps:
  - { id: gate, action: approval }
  - { id: notify, action: notify }
`

func TestRunbookCLICommands(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	if _, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{
		Writes: []guardianapi.PathWrite{{LogicalPath: "/.runbooks/rb-cli.yaml", Content: []byte(runbookFixture)}},
	}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	printer := &output.Printer{Format: cliformat.FormatJSON, Writer: &buf}
	reg := registerCommands(store, printer)

	if err := reg.Run(ctx, []string{"runbook", "list"}); err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(buf.String(), "rb-cli") {
		t.Fatalf("list output = %s", buf.String())
	}
	buf.Reset()
	if err := reg.Run(ctx, []string{"runbook", "show", "rb-cli"}); err != nil {
		t.Fatalf("show: %v", err)
	}
	if !strings.Contains(buf.String(), "CLI runbook") {
		t.Fatalf("show output = %s", buf.String())
	}

	file := filepath.Join(t.TempDir(), "rb.yaml")
	if err := os.WriteFile(file, []byte(runbookFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := reg.Run(ctx, []string{"runbook", "validate", "--file", file}); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if !strings.Contains(buf.String(), `"valid": true`) {
		t.Fatalf("validate output = %s", buf.String())
	}

	buf.Reset()
	if err := reg.Run(ctx, []string{"runbook", "run", "rb-cli", "--param", "reason=test", "--requested-by", "alice"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(buf.String(), "queued run") {
		t.Fatalf("run output = %s", buf.String())
	}
}

func TestRunbookCLIRejectsUnknown(t *testing.T) {
	store := memory.New()
	var buf bytes.Buffer
	reg := registerCommands(store, &output.Printer{Format: cliformat.FormatJSON, Writer: &buf})
	if err := reg.Run(context.Background(), []string{"runbook", "show", "missing"}); err == nil {
		t.Fatal("missing runbook should fail")
	}
	if err := reg.Run(context.Background(), []string{"runbook", "approve", "run-1"}); err == nil {
		t.Fatal("approve without --by should fail")
	}
}
