package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/radryc/guardian/internal/cli/command"
	"github.com/radryc/guardian/internal/cli/output"
)

// supplychainAdmissionCommand renders the Kyverno ClusterPolicy that performs
// the defense-in-depth image verification for the K8s driver. Guardian CHECK
// already verifies before APPLY; the admission policy also covers workloads
// created out-of-band.
func supplychainAdmissionCommand(printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("supplychain admission-policy", flag.ContinueOnError)
	out := flags.String("out", "", "write the policy to a file (default stdout)")
	namespace := flags.String("namespace", "strata", "namespace to exempt from the policy")
	kms := flags.String("kms", os.Getenv("GUARDIAN_SUPPLYCHAIN_KMS"), "comma-separated KMS key URIs trusted by the policy")
	identities := flags.String("identity", os.Getenv("GUARDIAN_SUPPLYCHAIN_ALLOWED_IDENTITIES"), "comma-separated keyless identities (subject/issuer)")
	imageRefs := flags.String("image", "*", "comma-separated image references the policy applies to")

	return &command.Command{
		Description: "Render the Kyverno verifyImages admission policy (defense in depth)",
		Flags:       flags,
		Run: func(_ context.Context, _ []string) error {
			policy := renderAdmissionPolicy(*namespace, splitComma(*kms), splitComma(*identities), splitComma(*imageRefs))
			if strings.TrimSpace(*out) == "" {
				printer.PrintText("%s", policy)
				return nil
			}
			if err := os.WriteFile(*out, []byte(policy), 0o600); err != nil {
				return err
			}
			printer.PrintText("wrote %s\n", *out)
			return nil
		},
	}
}

func splitComma(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if value := strings.TrimSpace(part); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func renderAdmissionPolicy(namespace string, kms, identities, imageRefs []string) string {
	var entries []string
	for _, key := range kms {
		entries = append(entries, fmt.Sprintf("                - keys:\n                    kms: %q", key))
	}
	for _, identity := range identities {
		// Accept either `subject` or `issuer/subject` shorthand.
		subject, issuer := identity, ""
		if before, after, ok := strings.Cut(identity, "/"); ok {
			issuer, subject = before, after
		}
		entry := fmt.Sprintf("                - keyless:\n                    subject: %q", subject)
		if issuer != "" {
			entry += fmt.Sprintf("\n                    issuer: %q", issuer)
		}
		entries = append(entries, entry)
	}
	if len(entries) == 0 {
		entries = append(entries, "                - keyless:\n                    subject: \"*\"")
	}
	if len(imageRefs) == 0 {
		imageRefs = []string{"*"}
	}
	refs := make([]string, 0, len(imageRefs))
	for _, ref := range imageRefs {
		refs = append(refs, fmt.Sprintf("            - %q", ref))
	}
	return fmt.Sprintf(`apiVersion: kyverno.io/v1
kind: ClusterPolicy
metadata:
  name: strata-verify-images
  annotations:
    policies.kyverno.io/title: Strata supply-chain image verification
    policies.kyverno.io/description: >-
      Defense-in-depth verification for the K8s driver. Guardian CHECK already
      verifies ImageBuild/Compute attestations before APPLY; this policy covers
      pods created outside Guardian.
spec:
  validationFailureAction: Enforce
  background: false
  rules:
    - name: verify-strata-images
      match:
        any:
          - resources:
              kinds: [Pod]
              namespaces: ["!%s", "!kube-system", "!kube-public", "!kube-node-lease"]
      verifyImages:
        - imageReferences:
%s
          attestors:
            - entries:
%s
          mutateDigest: true
          verifyDigest: true
          required: true
`, namespace, strings.Join(refs, "\n"), strings.Join(entries, "\n"))
}
