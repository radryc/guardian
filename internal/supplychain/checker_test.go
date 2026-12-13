package supplychain

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/pkg/guardianapi"
	sc "github.com/radryc/monofs/pkg/supplychain"
)

const testDigest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func seededStore(t *testing.T, policyYAML string, att *sc.Attestation) *memory.Store {
	t.Helper()
	store := memory.New()
	ctx := context.Background()
	writes := []guardianapi.PathWrite{}
	if policyYAML != "" {
		writes = append(writes, guardianapi.PathWrite{LogicalPath: "/.supplychain/policy.yaml", Content: []byte(policyYAML)})
	}
	if att != nil {
		data, err := json.Marshal(att)
		if err != nil {
			t.Fatal(err)
		}
		writes = append(writes, guardianapi.PathWrite{
			LogicalPath: AttestationPath("/.supplychain", "demo", "acme/app", att.Digest),
			Content:     data,
		})
	}
	if len(writes) > 0 {
		if _, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{Writes: writes, Context: guardianapi.MutationContext{PrincipalID: "test"}}); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func goodAttestation() *sc.Attestation {
	return &sc.Attestation{
		Version: 1, Tenant: "demo", Repo: "acme/app", Digest: testDigest,
		SBOM:      &sc.SBOM{Digest: testDigest, Format: "spdx-json"},
		Signature: "issuer.example.com/ci-bot",
		Scan:      &sc.ScanReport{ImageDigest: testDigest},
	}
}

func testInput() Input {
	return Input{Partition: "demo", Repository: "acme/app", ImageRef: "registry.local/acme/app:v1", Digest: testDigest}
}

func TestCheckMissingAttestationByMode(t *testing.T) {
	for _, tc := range []struct {
		mode sc.Mode
		want sc.Result
	}{
		{sc.ModeReport, sc.ResultPass},
		{sc.ModeWarn, sc.ResultWarn},
		{sc.ModeEnforce, sc.ResultBlock},
	} {
		checker := &Checker{Mode: tc.mode, Root: "/.supplychain", Tenant: "demo"}
		result, err := checker.Check(context.Background(), seededStore(t, "", nil), testInput())
		if err != nil {
			t.Fatalf("%s: %v", tc.mode, err)
		}
		if result.Decision.Result != tc.want {
			t.Fatalf("%s: result=%s want=%s reasons=%v", tc.mode, result.Decision.Result, tc.want, result.Decision.Reasons)
		}
		if result.Found {
			t.Fatalf("%s: Found=true", tc.mode)
		}
		if !strings.Contains(result.Message, "no attestation") {
			t.Fatalf("%s: message=%q", tc.mode, result.Message)
		}
	}
}

func TestCheckGoodAttestation(t *testing.T) {
	policy := `
version: 1
mode: enforce
require:
  sbom: true
  signature: true
vulnerabilities:
  maxSeverity: high
`
	checker := &Checker{
		Mode: sc.ModeEnforce, Root: "/.supplychain", Tenant: "demo",
		Trust: sc.TrustRoot{AllowedIdentities: []string{"issuer.example.com/ci-bot"}, RequireSignature: true, RequireSBOMDigest: true},
	}
	result, err := checker.Check(context.Background(), seededStore(t, policy, goodAttestation()), testInput())
	if err != nil {
		t.Fatal(err)
	}
	if !result.Found || result.Decision.Result != sc.ResultPass || !result.SignatureOK || !result.SBOMMatch {
		t.Fatalf("result=%+v", result)
	}
}

func TestCheckCriticalCVEAndWaiver(t *testing.T) {
	att := goodAttestation()
	att.Scan.Vulnerabilities = []sc.Vulnerability{{ID: "CVE-2026-1", Severity: sc.SeverityCritical, Package: "openssl"}}
	policy := `
version: 1
mode: enforce
vulnerabilities:
  maxSeverity: high
`
	checker := &Checker{Mode: sc.ModeEnforce, Root: "/.supplychain", Tenant: "demo"}
	result, err := checker.Check(context.Background(), seededStore(t, policy, att), testInput())
	if err != nil {
		t.Fatal(err)
	}
	if result.Decision.Result != sc.ResultBlock {
		t.Fatalf("result=%+v", result)
	}
	if !strings.Contains(result.Message, "CVE-2026-1") {
		t.Fatalf("message=%q", result.Message)
	}

	waived := `
version: 1
mode: enforce
vulnerabilities:
  maxSeverity: high
  allow:
    - cve: CVE-2026-1
      reason: accepted risk
      expires: "2099-01-01"
      approvedBy: alice
`
	checker = &Checker{Mode: sc.ModeEnforce, Root: "/.supplychain", Tenant: "demo"}
	result, err = checker.Check(context.Background(), seededStore(t, waived, att), testInput())
	if err != nil {
		t.Fatal(err)
	}
	if result.Decision.Result != sc.ResultPass {
		t.Fatalf("waived result=%+v", result)
	}
}

func TestCheckWarnModeCriticalCVE(t *testing.T) {
	att := goodAttestation()
	att.Scan.Vulnerabilities = []sc.Vulnerability{{ID: "CVE-2026-2", Severity: sc.SeverityCritical, Package: "zlib"}}
	checker := &Checker{Mode: sc.ModeWarn, Root: "/.supplychain", Tenant: "demo"}
	result, err := checker.Check(context.Background(), seededStore(t, "", att), testInput())
	if err != nil {
		t.Fatal(err)
	}
	if result.Decision.Result != sc.ResultWarn {
		t.Fatalf("result=%+v", result)
	}
}

func TestCheckImageRefFallback(t *testing.T) {
	att := goodAttestation()
	att.Digest = "registry.local/acme/app:v1"
	store := memory.New()
	ctx := context.Background()
	data, _ := json.Marshal(att)
	if _, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{Writes: []guardianapi.PathWrite{{
		LogicalPath: AttestationPath("/.supplychain", "demo", "acme/app", "registry.local/acme/app:v1"),
		Content:     data,
	}}, Context: guardianapi.MutationContext{PrincipalID: "test"}}); err != nil {
		t.Fatal(err)
	}
	checker := &Checker{Mode: sc.ModeWarn, Root: "/.supplychain", Tenant: "demo"}
	result, err := checker.Check(ctx, store, Input{Repository: "acme/app", ImageRef: "registry.local/acme/app:v1"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Found || result.Decision.Result != sc.ResultPass {
		t.Fatalf("result=%+v", result)
	}
}

func TestCheckPolicyReadErrorFailsClosedInEnforce(t *testing.T) {
	store := seededStore(t, "not: [valid", nil)
	checker := &Checker{Mode: sc.ModeEnforce, Root: "/.supplychain", Tenant: "demo"}
	result, err := checker.Check(context.Background(), store, testInput())
	if err != nil {
		t.Fatal(err)
	}
	if result.Decision.Result != sc.ResultBlock {
		t.Fatalf("result=%+v", result)
	}
}

func TestAttestationPathIsSafe(t *testing.T) {
	path := AttestationPath("/.supplychain/", "demo", "../../etc", "../secret")
	if strings.Contains(path, "..") {
		t.Fatalf("path traversal survived: %s", path)
	}
	if !strings.HasPrefix(path, "/.supplychain/demo/") {
		t.Fatalf("path=%s", path)
	}
	digestPath := AttestationPath("/.supplychain", "demo", "acme/app", testDigest)
	if !strings.Contains(digestPath, testDigest) {
		t.Fatalf("digest path=%s", digestPath)
	}
	refPath := AttestationPath("/.supplychain", "demo", "acme/app", "registry.local/acme/app:v1")
	if strings.Contains(refPath, "registry.local/acme") || !strings.Contains(refPath, "sha256-") {
		t.Fatalf("ref path=%s", refPath)
	}
}

func TestFromEnv(t *testing.T) {
	for _, name := range []string{
		"GUARDIAN_SUPPLYCHAIN_ENABLED", "MONOFS_SUPPLYCHAIN_ENABLED",
		"GUARDIAN_SUPPLYCHAIN_MODE", "MONOFS_SUPPLYCHAIN_MODE",
		"GUARDIAN_SUPPLYCHAIN_ROOT", "GUARDIAN_SUPPLYCHAIN_TENANT",
		"GUARDIAN_SUPPLYCHAIN_REQUIRE_SIGNATURE", "GUARDIAN_SUPPLYCHAIN_REQUIRE_SBOM_DIGEST",
		"GUARDIAN_SUPPLYCHAIN_ALLOWED_IDENTITIES", "GUARDIAN_SUPPLYCHAIN_KMS",
	} {
		t.Setenv(name, "")
	}
	if FromEnv() != nil {
		t.Fatal("expected disabled when no env is set")
	}
	t.Setenv("GUARDIAN_SUPPLYCHAIN_MODE", "enforce")
	t.Setenv("GUARDIAN_SUPPLYCHAIN_ALLOWED_IDENTITIES", "a, b")
	t.Setenv("GUARDIAN_SUPPLYCHAIN_REQUIRE_SIGNATURE", "true")
	checker := FromEnv()
	if checker == nil || checker.Mode != sc.ModeEnforce || checker.Root != defaultRoot {
		t.Fatalf("checker=%+v", checker)
	}
	if len(checker.Trust.AllowedIdentities) != 2 || !checker.Trust.RequireSignature || !checker.Trust.RequireSBOMDigest {
		t.Fatalf("trust=%+v", checker.Trust)
	}
	t.Setenv("GUARDIAN_SUPPLYCHAIN_REQUIRE_SBOM_DIGEST", "false")
	if FromEnv().Trust.RequireSBOMDigest {
		t.Fatal("expected sbom digest requirement to be disabled")
	}
}

func TestPolicyCache(t *testing.T) {
	store := seededStore(t, "version: 1\nmode: warn\nvulnerabilities:\n  maxSeverity: critical\n", nil)
	checker := &Checker{Mode: sc.ModeWarn, Root: "/.supplychain", Tenant: "demo", PolicyTTL: time.Hour}
	first, err := checker.Policy(context.Background(), store)
	if err != nil || first.Vulnerabilities.MaxSeverity != sc.SeverityCritical {
		t.Fatalf("policy=%+v err=%v", first, err)
	}
	// Mutate the document; the cache should serve the old policy until TTL.
	if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{Writes: []guardianapi.PathWrite{{
		LogicalPath: "/.supplychain/policy.yaml", Content: []byte("version: 1\nmode: warn\nvulnerabilities:\n  maxSeverity: low\n"),
	}}, Context: guardianapi.MutationContext{PrincipalID: "test"}}); err != nil {
		t.Fatal(err)
	}
	second, _ := checker.Policy(context.Background(), store)
	if second.Vulnerabilities.MaxSeverity != sc.SeverityCritical {
		t.Fatalf("cache was not used: %+v", second)
	}
}

func BenchmarkCheckFound(b *testing.B) {
	store := memory.New()
	data, _ := json.Marshal(goodAttestation())
	_, _ = store.UpsertFiles(context.Background(), guardianapi.MutationBatch{Writes: []guardianapi.PathWrite{{
		LogicalPath: AttestationPath("/.supplychain", "demo", "acme/app", testDigest), Content: data,
	}}, Context: guardianapi.MutationContext{PrincipalID: "test"}})
	checker := &Checker{Mode: sc.ModeWarn, Root: "/.supplychain", Tenant: "demo", PolicyTTL: time.Hour}
	ctx := context.Background()
	in := testInput()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := checker.Check(ctx, store, in); err != nil {
			b.Fatal(err)
		}
	}
}

func TestCheckPerPartitionPolicy(t *testing.T) {
	att := goodAttestation()
	att.Scan.Vulnerabilities = []sc.Vulnerability{{ID: "CVE-2026-P", Severity: sc.SeverityCritical, Package: "openssl"}}
	store := seededStore(t, "version: 1\nmode: report\nvulnerabilities:\n  maxSeverity: high\n", att)
	if _, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{
		Writes: []guardianapi.PathWrite{{
			LogicalPath: "/.supplychain/platform/policy.yaml",
			Content:     []byte("version: 1\nmode: enforce\nvulnerabilities:\n  maxSeverity: high\n"),
		}},
		Context: guardianapi.MutationContext{PrincipalID: "test"},
	}); err != nil {
		t.Fatal(err)
	}
	checker := &Checker{Root: "/.supplychain", Tenant: "demo"}
	blocked, err := checker.Check(context.Background(), store, Input{Partition: "platform", Repository: "acme/app", Digest: testDigest})
	if err != nil {
		t.Fatal(err)
	}
	if blocked.Decision.Result != sc.ResultBlock {
		t.Fatalf("platform result = %+v", blocked.Decision)
	}
	reported, err := checker.Check(context.Background(), store, Input{Partition: "other", Repository: "acme/app", Digest: testDigest})
	if err != nil {
		t.Fatal(err)
	}
	if reported.Decision.Result != sc.ResultPass {
		t.Fatalf("other result = %+v", reported.Decision)
	}
}

func TestFromEnvPolicyMode(t *testing.T) {
	t.Setenv("GUARDIAN_SUPPLYCHAIN_MODE", "policy")
	t.Setenv("GUARDIAN_SUPPLYCHAIN_REQUIRE_SBOM_DIGEST", "true")
	checker := FromEnv()
	if checker == nil {
		t.Fatal("checker should be enabled")
	}
	if checker.Mode != "" {
		t.Fatalf("mode = %q, want document mode", checker.Mode)
	}
}

func TestFromEnvKMS(t *testing.T) {
	t.Setenv("GUARDIAN_SUPPLYCHAIN_MODE", "enforce")
	t.Setenv("GUARDIAN_SUPPLYCHAIN_KMS", "awskms:///alias/strata-signing")
	checker := FromEnv()
	if checker == nil || !checker.Trust.RequireSignature {
		t.Fatalf("checker=%+v", checker)
	}
	if len(checker.Trust.AllowedIdentities) != 1 || checker.Trust.AllowedIdentities[0] != "awskms:///alias/strata-signing" {
		t.Fatalf("identities=%v", checker.Trust.AllowedIdentities)
	}
}
