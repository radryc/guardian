package supplychain

import (
	"os"
	"strings"

	sc "github.com/radryc/monofs/pkg/supplychain"
)

// FromEnv builds a checker from the process environment. It returns nil when
// the feature is not enabled, which keeps CHECK free of extra store reads on
// deployments that have not opted in.
func FromEnv() *Checker {
	enabled := envBool("GUARDIAN_SUPPLYCHAIN_ENABLED") ||
		envBool("MONOFS_SUPPLYCHAIN_ENABLED") ||
		strings.TrimSpace(os.Getenv("GUARDIAN_SUPPLYCHAIN_MODE")) != "" ||
		strings.TrimSpace(os.Getenv("MONOFS_SUPPLYCHAIN_MODE")) != ""
	if !enabled {
		return nil
	}
	mode := sc.Mode(strings.ToLower(strings.TrimSpace(firstEnv("GUARDIAN_SUPPLYCHAIN_MODE", "MONOFS_SUPPLYCHAIN_MODE"))))
	if mode == "policy" || mode == "document" {
		// Use the mode declared by the applicable policy document.
		mode = ""
	} else if !mode.Valid() {
		mode = sc.ModeReport
	}
	root := strings.TrimSpace(firstEnv("GUARDIAN_SUPPLYCHAIN_ROOT", "MONOFS_SUPPLYCHAIN_ROOT"))
	if root == "" {
		root = defaultRoot
	}
	identities := splitList(os.Getenv("GUARDIAN_SUPPLYCHAIN_ALLOWED_IDENTITIES"))
	requireSignature := envBool("GUARDIAN_SUPPLYCHAIN_REQUIRE_SIGNATURE")
	// Air-gapped signing: the KMS key URI is both the signing key (used by
	// cosign in the pipeline) and the attestation identity. Configuring it
	// implicitly pins the trust root to that identity and requires a
	// signature, so keyless identities cannot satisfy the policy.
	if kms := splitList(os.Getenv("GUARDIAN_SUPPLYCHAIN_KMS")); len(kms) > 0 {
		identities = append(identities, kms...)
		requireSignature = true
	}
	return &Checker{
		Mode:   mode,
		Root:   root,
		Tenant: strings.TrimSpace(os.Getenv("GUARDIAN_SUPPLYCHAIN_TENANT")),
		Trust: sc.TrustRoot{
			AllowedIdentities: identities,
			RequireSignature:  requireSignature,
			RequireSBOMDigest: envBoolDefault("GUARDIAN_SUPPLYCHAIN_REQUIRE_SBOM_DIGEST", true),
		},
	}
}

func firstEnv(names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value
		}
	}
	return ""
}

func envBool(name string) bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv(name)), "true")
}

func envBoolDefault(name string, fallback bool) bool {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	return strings.EqualFold(raw, "true")
}

func splitList(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if value := strings.TrimSpace(part); value != "" {
			out = append(out, value)
		}
	}
	return out
}
