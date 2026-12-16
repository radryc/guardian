package workloadguard

import (
	"strings"
	"testing"
)

func TestValidateManifestRejectsUnsafeWorkloadFeatures(t *testing.T) {
	cases := map[string]string{
		"privileged": `
apiVersion: apps/v1
kind: Deployment
metadata:
  name: bad
spec:
  template:
    spec:
      containers:
        - name: app
          image: nginx
          securityContext:
            privileged: true
`,
		"capabilities": `
apiVersion: v1
kind: Pod
metadata:
  name: bad
spec:
  containers:
    - name: app
      image: nginx
      securityContext:
        capabilities:
          add: ["NET_ADMIN"]
`,
		"hostNetwork": `
apiVersion: v1
kind: Pod
metadata:
  name: bad
spec:
  hostNetwork: true
  containers:
    - name: app
      image: nginx
`,
		"hostPID": `
apiVersion: v1
kind: Pod
metadata:
  name: bad
spec:
  hostPID: true
  containers:
    - name: app
      image: nginx
`,
		"hostIPC": `
apiVersion: v1
kind: Pod
metadata:
  name: bad
spec:
  hostIPC: true
  containers:
    - name: app
      image: nginx
`,
		"hostUsers": `
apiVersion: v1
kind: Pod
metadata:
  name: bad
spec:
  hostUsers: true
  containers:
    - name: app
      image: nginx
`,
		"hostPath": `
apiVersion: apps/v1
kind: Deployment
metadata:
  name: bad
spec:
  template:
    spec:
      containers:
        - name: app
          image: nginx
      volumes:
        - name: host
          hostPath:
            path: /etc
`,
		"secretVolume": `
apiVersion: v1
kind: Pod
metadata:
  name: bad
spec:
  containers:
    - name: app
      image: nginx
  volumes:
    - name: secret
      secret:
        secretName: tls
`,
		"projectedSecret": `
apiVersion: v1
kind: Pod
metadata:
  name: bad
spec:
  containers:
    - name: app
      image: nginx
  volumes:
    - name: secret
      projected:
        sources:
          - secret:
              name: tls
`,
		"cronJobHostNetwork": `
apiVersion: batch/v1
kind: CronJob
metadata:
  name: bad
spec:
  jobTemplate:
    spec:
      template:
        spec:
          hostNetwork: true
          containers:
            - name: app
              image: nginx
`,
		"listPrivileged": `
apiVersion: v1
kind: List
items:
  - apiVersion: v1
    kind: Pod
    metadata:
      name: bad
    spec:
      containers:
        - name: app
          image: nginx
          securityContext:
            privileged: true
`,
	}
	for name, manifest := range cases {
		t.Run(name, func(t *testing.T) {
			if err := ValidateManifest([]byte(manifest)); err == nil {
				t.Fatalf("ValidateManifest() accepted unsafe manifest %s", name)
			}
		})
	}
}

func TestValidateManifestAllowsSafeWorkloads(t *testing.T) {
	manifest := `
apiVersion: apps/v1
kind: Deployment
metadata:
  name: good
spec:
  template:
    spec:
      containers:
        - name: app
          image: nginx
          securityContext:
            capabilities:
              drop: ["ALL"]
  volumes:
    - name: data
      emptyDir: {}
`
	if err := ValidateManifest([]byte(manifest)); err != nil {
		t.Fatalf("ValidateManifest() error = %v", err)
	}
}

func TestValidateManifestOptInAllowsUnsafeWorkloads(t *testing.T) {
	t.Setenv(EnvAllowUnsafeWorkloads, "true")
	manifest := `
apiVersion: v1
kind: Pod
metadata:
  name: privileged
spec:
  hostNetwork: true
  containers:
    - name: app
      image: nginx
      securityContext:
        privileged: true
        capabilities:
          add: ["SYS_ADMIN"]
  volumes:
    - name: host
      hostPath:
        path: /etc
`
	if err := ValidateManifest([]byte(manifest)); err != nil {
		t.Fatalf("ValidateManifest() with opt-in error = %v", err)
	}
}

func TestUnsafeWorkloadsAllowedParsing(t *testing.T) {
	for _, value := range []string{"1", "true", "TRUE", "yes", "on", "enabled"} {
		t.Setenv(EnvAllowUnsafeWorkloads, value)
		if !UnsafeWorkloadsAllowed() {
			t.Errorf("UnsafeWorkloadsAllowed() = false for %q", value)
		}
	}
	for _, value := range []string{"", "0", "false", "no"} {
		t.Setenv(EnvAllowUnsafeWorkloads, value)
		if UnsafeWorkloadsAllowed() {
			t.Errorf("UnsafeWorkloadsAllowed() = true for %q", value)
		}
	}
}

func TestValidateManifestInvalidYAML(t *testing.T) {
	if err := ValidateManifest([]byte("kind: [unterminated")); err == nil || !strings.Contains(err.Error(), "parse kubernetes manifest") {
		t.Fatalf("ValidateManifest() error = %v", err)
	}
}
