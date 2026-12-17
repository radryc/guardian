package kubernetesdriver

import (
	"strings"
	"testing"

	"github.com/radryc/guardian/internal/pusher/registry"
)

func TestK8sResourceAtlasManagedNormalizesManifest(t *testing.T) {
	manifest := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: doctor-query
  namespace: strata
spec:
  replicas: 1
  template:
    metadata:
      labels:
        app: doctor-query
    spec:
      containers:
        - name: query
          image: doctor:v1
---
apiVersion: v1
kind: Service
metadata:
  name: doctor-query
  namespace: strata
spec:
  ports:
    - port: 18080
`
	canonical, err := canonicalK8sResourceManifest(registry.AssetInput{
		Labels: map[string]string{"atlas.strata.io/managed": "true", "atlas.strata.io/pool": "aws-eu"},
	}, []byte(manifest))
	if err != nil {
		t.Fatalf("canonical: %v", err)
	}
	if strings.Contains(string(canonical), "replicas:") {
		t.Fatalf("canonical manifest should omit replicas:\n%s", canonical)
	}
	if !strings.Contains(string(canonical), "atlas.strata.io/pool: aws-eu") {
		t.Fatalf("canonical manifest missing atlas labels:\n%s", canonical)
	}

	bootstrapped, err := normalizeAtlasManagedK8sManifest(manifest,
		map[string]string{"atlas.strata.io/managed": "true", "atlas.strata.io/bootstrap-replicas": "0"},
		func(_ string, _ string, _ string, _ any, _ bool) (any, bool) { return int64(0), true })
	if err != nil {
		t.Fatalf("bootstrap normalize: %v", err)
	}
	if !strings.Contains(bootstrapped, "replicas: 0") || !strings.Contains(bootstrapped, "atlas.strata.io/managed: \"true\"") {
		t.Fatalf("bootstrap manifest wrong:\n%s", bootstrapped)
	}
}
