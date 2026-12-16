package kubernetesdriver

import (
	"strings"
	"testing"
)

func TestNormalizeAtlasManagedHelmManifestStripsReplicasAndInjectsLabels(t *testing.T) {
	manifest := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: checkout
  namespace: commerce
spec:
  replicas: 5
  template:
    metadata:
      labels:
        app: checkout
    spec:
      containers:
        - name: checkout
          image: checkout:v2
---
apiVersion: batch/v1
kind: CronJob
metadata:
  name: nightly
spec:
  jobTemplate:
    spec:
      template:
        metadata:
          labels:
            job: nightly
        spec:
          containers:
            - name: job
              image: busybox
`
	labels := map[string]string{
		"atlas.strata.io/managed":         "true",
		"atlas.strata.io/pool":            "aws-eu",
		"atlas.strata.io/pool-set":        "prod-eu",
		"guardian.strata.io/release-hash": "sha256:rel",
	}
	out, err := normalizeAtlasManagedHelmManifest(manifest, labels)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if strings.Contains(out, "replicas:") {
		t.Fatalf("spec.replicas not stripped:\n%s", out)
	}
	for _, want := range []string{
		"atlas.strata.io/managed: \"true\"",
		"atlas.strata.io/pool: aws-eu",
		"app: checkout",
		"job: nightly",
		"guardian.strata.io/release-hash: sha256:rel",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("normalized manifest missing %q:\n%s", want, out)
		}
	}
	// Ensure pod template labels were merged, not replaced.
	if strings.Count(out, "atlas.strata.io/managed") < 3 {
		t.Fatalf("expected labels on metadata and pod templates:\n%s", out)
	}
}
