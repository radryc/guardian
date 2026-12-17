package dockerdriver

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	assetdefs "github.com/radryc/guardian/internal/domain/assets"
	statedomain "github.com/radryc/guardian/internal/domain/state"
	targetdomain "github.com/radryc/guardian/internal/domain/target"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/internal/pusher/registry"
	runtimepkg "github.com/radryc/guardian/internal/pusher/runtime"
	"github.com/radryc/guardian/internal/pusher/secrets"
	"github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/pkg/guardianapi"
)

func TestGenerateHAProxyConfigUsesDockerResolvers(t *testing.T) {
	in := registry.AssetInput{
		PartitionName: "demo",
		IntentName:    "stack",
		Asset: taskdomain.AbstractAsset{
			Type: "LoadBalancer",
			Name: "edge",
		},
		Target: targetdomain.Placement{Cluster: "main"},
		Assets: map[string]taskdomain.AbstractAsset{
			"app": {
				Type: "Compute",
				Name: "app",
				Properties: map[string]any{
					"ports": []any{map[string]any{"containerPort": 4318}},
				},
			},
		},
	}
	spec := &assetdefs.LoadBalancerSpec{
		Targets: []string{"app"},
		Listeners: []assetdefs.ListenerSpec{{
			Name:     "http",
			Port:     intPtr(4318),
			Protocol: "TCP",
		}},
	}

	config, err := generateHAProxyConfig(in, spec)
	if err != nil {
		t.Fatalf("generateHAProxyConfig() error = %v", err)
	}
	if !strings.Contains(config, "resolvers docker\n  nameserver dns 127.0.0.11:53") {
		t.Fatalf("expected Docker DNS resolver config, got:\n%s", config)
	}
	if !strings.Contains(config, "default-server init-addr last,libc,none resolvers docker resolve-prefer ipv4") {
		t.Fatalf("expected backend default-server resolver config, got:\n%s", config)
	}
	if !strings.Contains(config, "server docker-ct-main-demo-stack-app-0 docker-ct-main-demo-stack-app-0:4318 check") {
		t.Fatalf("expected backend server entry, got:\n%s", config)
	}
}

func TestLoadBalancerContainerHashIncludesConfig(t *testing.T) {
	in := registry.AssetInput{
		PartitionName: "demo",
		IntentName:    "stack",
		Asset: taskdomain.AbstractAsset{
			Type: "LoadBalancer",
			Name: "edge",
		},
		Target: targetdomain.Placement{Cluster: "main"},
		Assets: map[string]taskdomain.AbstractAsset{
			"app": {
				Type: "Compute",
				Name: "app",
			},
		},
	}
	spec := &assetdefs.LoadBalancerSpec{Targets: []string{"app"}}
	payload := containerPayload{}

	hashA := loadBalancerContainerHash(in, spec, "frontend a\n", payload)
	hashB := loadBalancerContainerHash(in, spec, "frontend b\n", payload)
	if hashA == hashB {
		t.Fatal("expected different HAProxy config content to change the load balancer hash")
	}
}

func TestDockerDriversApplyDiffDestroy(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	reg := registry.New()
	writeFile(t, ctx, store, "/partitions/shared/secrets/encryption-key", []byte("test-encryption-key\n"))
	Register(reg, backend, secrets.NewStoreResolver(store), WithDefaultExtraHosts(map[string]string{"host.docker.internal": "host-gateway"}))
	runtime := &runtimepkg.Runtime{
		QueuePath: paths.QueueDir("docker"),
		WorkerID:  "docker-worker",
		Store:     store,
		Registry:  reg,
		CanHandle: func(t *taskdomain.Task) bool { return t.Target.Cluster == "main" },
	}

	run := func(id string, op taskdomain.Operation) taskdomain.TaskResult {
		t.Helper()
		task := taskdomain.Task{
			APIVersion:   "guardian/v1alpha1",
			Kind:         "Task",
			TaskID:       id,
			Partition:    "demo",
			Intent:       "stack",
			Op:           op,
			TargetPusher: "docker",
			Target:       targetdomain.Placement{Cluster: "main"},
			Assets: []taskdomain.AbstractAsset{
				{Type: "Config", Name: "fetcher-config", Properties: map[string]any{"data": map[string]any{"fetcher.json": `{"port":9200}`}}},
				{Type: "Volume", Name: "data", Properties: map[string]any{"size": "20Gi", "accessMode": "ReadWriteOnce"}},
				{Type: "Compute", Name: "app", DependsOn: []string{"data", "fetcher-config"}, Properties: map[string]any{
					"image":    "demo:v1",
					"replicas": 2,
					"ports":    []any{map[string]any{"containerPort": 8080}},
					"env": map[string]any{
						"MONOFS_ENCRYPTION_KEY": map[string]any{"secret_ref": "monofs-secret://shared/encryption-key"},
					},
					"volumeMounts": []any{
						map[string]any{"volume": "data", "path": "/data"},
					},
					"configMounts": []any{
						map[string]any{"config": "fetcher-config", "path": "/etc/demo/fetcher.json", "readOnly": true},
					},
				}},
				{Type: "LoadBalancer", Name: "edge", DependsOn: []string{"app"}, Properties: map[string]any{
					"targets": []any{"app"},
					"listeners": []any{
						map[string]any{"name": "http", "port": 8080, "protocol": "TCP"},
					},
				}},
				{Type: "ObjectStore", Name: "blob", DependsOn: []string{"data"}, Properties: map[string]any{
					"engine": "minio",
					"volume": "data",
				}},
				{Type: "ObjectStore", Name: "external-blob", Properties: map[string]any{
					"engine":   "minio",
					"endpoint": "http://host.docker.internal:19000",
				}},
				{Type: "SQLDatabase", Name: "db", DependsOn: []string{"data"}, Properties: map[string]any{
					"engine": "postgres",
					"volume": "data",
				}},
				{Type: "Observability", Name: "otel", Properties: map[string]any{
					"endpoint":  "0.0.0.0:4317",
					"exporters": []any{"logging"},
				}},
			},
		}
		content, err := json.Marshal(task)
		if err != nil {
			t.Fatalf("marshal task: %v", err)
		}
		if _, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{
			Writes:  []guardianapi.PathWrite{{LogicalPath: paths.QueueTask("docker", id), Content: content}},
			Context: guardianapi.MutationContext{PrincipalID: "guardiand"},
		}); err != nil {
			t.Fatalf("seed task: %v", err)
		}
		if err := runtime.ProcessPending(ctx); err != nil {
			t.Fatalf("process task: %v", err)
		}
		raw, err := store.ReadFile(ctx, paths.QueueResult("docker", id))
		if err != nil {
			t.Fatalf("read result: %v", err)
		}
		var result taskdomain.TaskResult
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatalf("unmarshal result: %v", err)
		}
		return result
	}

	check := run("docker-check", taskdomain.OpCheck)
	if check.Status != taskdomain.ResultSucceeded {
		t.Fatalf("check status = %q, error = %v", check.Status, check.Error)
	}

	apply := run("docker-apply", taskdomain.OpApply)
	if apply.Status != taskdomain.ResultSucceeded {
		t.Fatalf("apply status = %q", apply.Status)
	}
	if apply.Outputs["app.address"] != "app:8080" {
		t.Fatalf("unexpected compute output: %v", apply.Outputs)
	}
	if apply.Outputs["external-blob.endpoint"] != "http://host.docker.internal:19000" {
		t.Fatalf("unexpected external object store output: %v", apply.Outputs)
	}
	if _, ok, err := backend.GetVolume(ctx, "docker-vol-main-demo-stack-data"); err != nil {
		t.Fatalf("get volume: %v", err)
	} else if !ok {
		t.Fatalf("expected docker volume to be materialized")
	}
	if containers, err := backend.ListContainersByAsset(ctx, "demo", "stack", "app"); err != nil {
		t.Fatalf("list containers: %v", err)
	} else if len(containers) != 2 {
		t.Fatalf("expected 2 app containers, got %d", len(containers))
	} else if containers[0].Env["MONOFS_ENCRYPTION_KEY"] != "test-encryption-key" {
		t.Fatalf("expected resolved secret env, got %+v", containers[0].Env)
	} else if containers[0].ExtraHosts["host.docker.internal"] != "host-gateway" {
		t.Fatalf("expected default extra host, got %+v", containers[0].ExtraHosts)
	}
	if containers, err := backend.ListContainersByAsset(ctx, "demo", "stack", "external-blob"); err != nil {
		t.Fatalf("list external object store containers: %v", err)
	} else if len(containers) != 0 {
		t.Fatalf("expected external object store to avoid container provisioning, got %d containers", len(containers))
	}
	writeFile(t, ctx, store, paths.IntentState("demo", "stack"), mustJSON(t, statedomain.IntentState{
		APIVersion: "guardian/v1alpha1",
		Kind:       "IntentState",
		Partition:  "demo",
		Intent:     "stack",
		Outputs: map[string]string{
			"external-blob.endpoint": "http://host.docker.internal:19000",
		},
	}))

	diff := run("docker-diff", taskdomain.OpDiff)
	if diff.Status != taskdomain.ResultSucceeded || diff.Drift == nil || diff.Drift.Status != "InSync" {
		t.Fatalf("diff = %+v", diff)
	}
	if diff.AssetObservations == nil || diff.AssetObservations["app"] == nil {
		t.Fatalf("expected app asset observation, got %+v", diff.AssetObservations)
	}
	if got := diff.AssetObservations["app"].Health; got == nil || got.Status != taskdomain.HealthHealthy {
		t.Fatalf("app health = %+v, want healthy", got)
	}

	destroy := run("docker-destroy", taskdomain.OpDestroy)
	if destroy.Status != taskdomain.ResultSucceeded {
		t.Fatalf("destroy status = %q", destroy.Status)
	}
	if containers, err := backend.ListContainersByAsset(ctx, "demo", "stack", "app"); err != nil {
		t.Fatalf("list containers after destroy: %v", err)
	} else if len(containers) != 0 {
		t.Fatalf("expected app containers to be removed")
	}
}

func TestDockerSecretAssetOutputs(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	reg := registry.New()
	writeFile(t, ctx, store, "/partitions/shared/secrets/team-token", []byte("super-secret-token\n"))
	Register(reg, backend, secrets.NewStoreResolver(store))
	runtime := &runtimepkg.Runtime{
		QueuePath: paths.QueueDir("docker"),
		WorkerID:  "docker-worker",
		Store:     store,
		Registry:  reg,
		CanHandle: func(t *taskdomain.Task) bool { return t.Target.Cluster == "main" },
	}

	run := func(id string, assets []taskdomain.AbstractAsset) taskdomain.TaskResult {
		t.Helper()
		task := taskdomain.Task{
			APIVersion:   "guardian/v1alpha1",
			Kind:         "Task",
			TaskID:       id,
			Partition:    "demo",
			Intent:       "secrets",
			Op:           taskdomain.OpApply,
			TargetPusher: "docker",
			Target:       targetdomain.Placement{Cluster: "main"},
			Assets:       assets,
		}
		content, err := json.Marshal(task)
		if err != nil {
			t.Fatalf("marshal task: %v", err)
		}
		writeFile(t, ctx, store, paths.QueueTask("docker", id), content)
		if err := runtime.ProcessPending(ctx); err != nil {
			t.Fatalf("process task: %v", err)
		}
		raw, err := store.ReadFile(ctx, paths.QueueResult("docker", id))
		if err != nil {
			t.Fatalf("read result: %v", err)
		}
		var result taskdomain.TaskResult
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatalf("unmarshal result: %v", err)
		}
		return result
	}

	refApply := run("docker-secret-ref", []taskdomain.AbstractAsset{{
		Type: "Secret",
		Name: "team-token",
		Properties: map[string]any{
			"secretRef": "monofs-secret://shared/team-token",
		},
	}})
	if refApply.Status != taskdomain.ResultSucceeded {
		t.Fatalf("ref apply status = %q, error = %v", refApply.Status, refApply.Error)
	}
	if got := refApply.Outputs["team-token.value"]; got != taskdomain.RedactedValue {
		t.Fatalf("team-token.value = %q, want redacted", got)
	}
	if got := refApply.Outputs["team-token.valueHash"]; got == "" {
		t.Fatal("team-token.valueHash is empty")
	}
	if got := refApply.Outputs["team-token.secretRef"]; got != "monofs-secret://shared/team-token" {
		t.Fatalf("team-token.secretRef = %q", got)
	}

	inlineApply := run("docker-secret-inline", []taskdomain.AbstractAsset{{
		Type: "Secret",
		Name: "inline-token",
		Properties: map[string]any{
			"value": "inline-secret",
		},
	}})
	if inlineApply.Status != taskdomain.ResultSucceeded {
		t.Fatalf("inline apply status = %q, error = %v", inlineApply.Status, inlineApply.Error)
	}
	if got := inlineApply.Outputs["inline-token.value"]; got != taskdomain.RedactedValue {
		t.Fatalf("inline-token.value = %q, want redacted", got)
	}
	if got := inlineApply.Outputs["inline-token.valueHash"]; got == "" {
		t.Fatal("inline-token.valueHash is empty")
	}
}

func TestDockerSecretAssetDiffWhenOutputsMissing(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	reg := registry.New()
	writeFile(t, ctx, store, "/partitions/shared/secrets/team-token", []byte("super-secret-token\n"))
	Register(reg, backend, secrets.NewStoreResolver(store))

	driver, ok := reg.Get("Secret")
	if !ok {
		t.Fatal("secret driver not registered")
	}

	in := registry.AssetInput{
		PartitionName: "demo",
		IntentName:    "secrets",
		Asset: taskdomain.AbstractAsset{
			Type: "Secret",
			Name: "team-token",
			Properties: map[string]any{
				"secretRef": "monofs-secret://shared/team-token",
			},
		},
		Target: targetdomain.Placement{Cluster: "main"},
		Store:  store,
	}

	drift, err := driver.Diff(ctx, in)
	if err != nil {
		t.Fatalf("diff error: %v", err)
	}
	if drift.Status != "Changed" {
		t.Fatalf("drift status = %q, want Changed", drift.Status)
	}
}

func TestDockerNotFoundCaseInsensitive(t *testing.T) {
	if !dockerNotFound("[]\nError response from daemon: get demo: no such volume") {
		t.Fatal("expected lowercase docker not-found message to be recognized")
	}
}

func TestDockerNetworkAlreadyConnectedCaseInsensitive(t *testing.T) {
	if !dockerNetworkAlreadyConnected(errors.New("Error response from daemon: endpoint with name demo already exists in network test-net")) {
		t.Fatal("expected already-connected docker network error to be recognized")
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	content, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal json: %v", err)
	}
	return content
}

func TestDockerComputePayloadOverridesAndDrift(t *testing.T) {
	t.Setenv("GUARDIAN_ALLOW_UNSAFE_WORKLOADS", "true")
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	reg := registry.New()
	Register(reg, backend, secrets.NewStoreResolver(store))
	runtime := &runtimepkg.Runtime{
		QueuePath: paths.QueueDir("docker"),
		WorkerID:  "docker-worker",
		Store:     store,
		Registry:  reg,
		CanHandle: func(t *taskdomain.Task) bool { return t.Target.Cluster == "main" },
	}

	payloadPath := "/partitions/demo/payloads/stack/app/payload.docker.yaml"
	run := func(id string, op taskdomain.Operation) taskdomain.TaskResult {
		t.Helper()
		task := taskdomain.Task{
			APIVersion:   "guardian/v1alpha1",
			Kind:         "Task",
			TaskID:       id,
			Partition:    "demo",
			Intent:       "stack",
			Op:           op,
			TargetPusher: "docker",
			Target:       targetdomain.Placement{Cluster: "main"},
			Assets: []taskdomain.AbstractAsset{{
				Type:    "Compute",
				Name:    "app",
				Payload: map[string]string{"docker": payloadPath},
				Properties: map[string]any{
					"image": "demo:v1",
					"ports": []any{map[string]any{"containerPort": 8080}},
				},
			}},
		}
		content, err := json.Marshal(task)
		if err != nil {
			t.Fatalf("marshal task: %v", err)
		}
		writeFile(t, ctx, store, paths.QueueTask("docker", id), content)
		if err := runtime.ProcessPending(ctx); err != nil {
			t.Fatalf("process task: %v", err)
		}
		raw, err := store.ReadFile(ctx, paths.QueueResult("docker", id))
		if err != nil {
			t.Fatalf("read result: %v", err)
		}
		var result taskdomain.TaskResult
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatalf("unmarshal result: %v", err)
		}
		return result
	}

	writeFile(t, ctx, store, payloadPath, []byte(`
image: demo:v2
ports:
  - name: http
    protocol: TCP
    containerPort: 9090
privileged: true
capabilities:
  - NET_ADMIN
inlineFiles:
  payload.txt: docker
`))

	apply := run("docker-payload-apply", taskdomain.OpApply)
	if apply.Status != taskdomain.ResultSucceeded {
		t.Fatalf("apply status = %q", apply.Status)
	}
	if apply.Outputs["app.image"] != "demo:v2" {
		t.Fatalf("unexpected image output: %v", apply.Outputs)
	}
	if apply.Outputs["app.address"] != "app:9090" {
		t.Fatalf("unexpected address output: %v", apply.Outputs)
	}
	containers, err := backend.ListContainersByAsset(ctx, "demo", "stack", "app")
	if err != nil {
		t.Fatalf("list containers: %v", err)
	}
	if len(containers) != 1 {
		t.Fatalf("expected 1 app container, got %d", len(containers))
	}
	if containers[0].Image != "demo:v2" || !containers[0].Privileged {
		t.Fatalf("unexpected payload overlay on container: %+v", containers[0])
	}
	if len(containers[0].Ports) != 1 || containers[0].Ports[0].ContainerPort != 9090 {
		t.Fatalf("unexpected port overlay on container: %+v", containers[0].Ports)
	}
	if containers[0].InlineFiles["payload.txt"] != "docker" {
		t.Fatalf("expected inline file from payload, got %+v", containers[0].InlineFiles)
	}

	diffInSync := run("docker-payload-diff-insync", taskdomain.OpDiff)
	if diffInSync.Status != taskdomain.ResultSucceeded || diffInSync.Drift == nil || diffInSync.Drift.Status != "InSync" {
		t.Fatalf("expected payload-backed resource to be in sync, got %+v", diffInSync)
	}

	writeFile(t, ctx, store, payloadPath, []byte(`
image: demo:v3
ports:
  - name: http
    protocol: TCP
    containerPort: 9191
`))

	diffChanged := run("docker-payload-diff-changed", taskdomain.OpDiff)
	if diffChanged.Status != taskdomain.ResultSucceeded || diffChanged.Drift == nil || diffChanged.Drift.Status != "Changed" {
		t.Fatalf("expected payload change to trigger drift, got %+v", diffChanged)
	}
}

func TestDockerSingleContainerApplyRevivesStoppedContainer(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	reg := registry.New()
	Register(reg, backend, secrets.NewStoreResolver(store))

	driver, ok := reg.Get("ObjectStore")
	if !ok {
		t.Fatal("object store driver not registered")
	}
	in := registry.AssetInput{
		PartitionName: "demo",
		IntentName:    "stack",
		Asset: taskdomain.AbstractAsset{
			Type:       "ObjectStore",
			Name:       "blob",
			Properties: map[string]any{"engine": "minio"},
		},
		Assets: map[string]taskdomain.AbstractAsset{},
		Target: targetdomain.Placement{Cluster: "main"},
		Store:  store,
	}

	if _, err := driver.Apply(ctx, in); err != nil {
		t.Fatalf("apply: %v", err)
	}

	name := objectStoreName(in)
	container, ok, err := backend.GetContainer(ctx, name)
	if err != nil {
		t.Fatalf("get container: %v", err)
	}
	if !ok {
		t.Fatal("expected container")
	}
	container.Running = false
	if err := backend.UpsertContainer(ctx, container); err != nil {
		t.Fatalf("stop container: %v", err)
	}

	drift, err := driver.Diff(ctx, in)
	if err != nil {
		t.Fatalf("diff after stop: %v", err)
	}
	if drift.Status != "Changed" {
		t.Fatalf("expected drift after stop, got %+v", drift)
	}

	if _, err := driver.Apply(ctx, in); err != nil {
		t.Fatalf("revive apply: %v", err)
	}
	container, ok, err = backend.GetContainer(ctx, name)
	if err != nil {
		t.Fatalf("get container after revive: %v", err)
	}
	if !ok {
		t.Fatal("expected container after revive")
	}
	if !container.Running {
		t.Fatalf("expected container to be running after revive")
	}

	drift, err = driver.Diff(ctx, in)
	if err != nil {
		t.Fatalf("diff after revive: %v", err)
	}
	if drift.Status != "InSync" {
		t.Fatalf("expected in sync after revive, got %+v", drift)
	}
}

func TestDockerSingleContainerDiffDetectsStoppedContainer(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	reg := registry.New()
	Register(reg, backend, secrets.NewStoreResolver(store))

	cases := []struct {
		name       string
		assetType  string
		assetName  string
		properties map[string]any
	}{
		{
			name:      "ObjectStore",
			assetType: "ObjectStore",
			assetName: "blob",
			properties: map[string]any{
				"engine": "minio",
			},
		},
		{
			name:      "SQLDatabase",
			assetType: "SQLDatabase",
			assetName: "db",
			properties: map[string]any{
				"engine": "postgres",
			},
		},
		{
			name:      "Observability",
			assetType: "Observability",
			assetName: "otel",
			properties: map[string]any{
				"endpoint":  "0.0.0.0:4317",
				"exporters": []any{"logging"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			driver, ok := reg.Get(tc.assetType)
			if !ok {
				t.Fatalf("driver not registered for %s", tc.assetType)
			}
			in := registry.AssetInput{
				PartitionName: "demo",
				IntentName:    "stack",
				Asset: taskdomain.AbstractAsset{
					Type:       tc.assetType,
					Name:       tc.assetName,
					Properties: tc.properties,
				},
				Assets: map[string]taskdomain.AbstractAsset{},
				Target: targetdomain.Placement{Cluster: "main"},
				Store:  store,
			}

			if _, err := driver.Apply(ctx, in); err != nil {
				t.Fatalf("apply: %v", err)
			}

			drift, err := driver.Diff(ctx, in)
			if err != nil {
				t.Fatalf("diff: %v", err)
			}
			if drift.Status != "InSync" {
				t.Fatalf("expected in sync while running, got %+v", drift)
			}

			var containerName string
			switch tc.assetType {
			case "ObjectStore":
				containerName = objectStoreName(in)
			case "SQLDatabase":
				containerName = sqlDatabaseName(in)
			case "Observability":
				containerName = observabilityName(in)
			}
			container, ok, err := backend.GetContainer(ctx, containerName)
			if err != nil {
				t.Fatalf("get container: %v", err)
			}
			if !ok {
				t.Fatalf("expected %s container to exist", tc.assetType)
			}
			container.Running = false
			if err := backend.UpsertContainer(ctx, container); err != nil {
				t.Fatalf("stop container: %v", err)
			}

			drift, err = driver.Diff(ctx, in)
			if err != nil {
				t.Fatalf("diff after stop: %v", err)
			}
			if drift.Status != "Changed" {
				t.Fatalf("expected drift after container stopped, got %+v", drift)
			}
		})
	}
}

func TestDockerLoadBalancerDiffDetectsStoppedContainer(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	reg := registry.New()
	Register(reg, backend, secrets.NewStoreResolver(store))

	driver, ok := reg.Get("LoadBalancer")
	if !ok {
		t.Fatal("load balancer driver not registered")
	}
	in := registry.AssetInput{
		PartitionName: "demo",
		IntentName:    "stack",
		Asset: taskdomain.AbstractAsset{
			Type: "LoadBalancer",
			Name: "edge",
			Properties: map[string]any{
				"targets":   []any{"app"},
				"listeners": []any{map[string]any{"name": "http", "port": 8080, "protocol": "TCP"}},
			},
		},
		Assets: map[string]taskdomain.AbstractAsset{
			"app": {
				Type:       "Compute",
				Name:       "app",
				Properties: map[string]any{"ports": []any{map[string]any{"containerPort": 8080}}},
			},
		},
		Target: targetdomain.Placement{Cluster: "main"},
		Store:  store,
	}

	if _, err := driver.Apply(ctx, in); err != nil {
		t.Fatalf("apply: %v", err)
	}

	drift, err := driver.Diff(ctx, in)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if drift.Status != "InSync" {
		t.Fatalf("expected in sync while running, got %+v", drift)
	}

	container, ok, err := backend.GetContainer(ctx, loadBalancerName(in))
	if err != nil {
		t.Fatalf("get container: %v", err)
	}
	if !ok {
		t.Fatal("expected load balancer container to exist")
	}
	container.Running = false
	if err := backend.UpsertContainer(ctx, container); err != nil {
		t.Fatalf("stop container: %v", err)
	}

	drift, err = driver.Diff(ctx, in)
	if err != nil {
		t.Fatalf("diff after stop: %v", err)
	}
	if drift.Status != "Changed" {
		t.Fatalf("expected drift after container stopped, got %+v", drift)
	}
}

func TestConfigRawPayloadAppliesToDockerConfig(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	writeFile(t, ctx, store, "/partitions/demo/payloads/app.yaml", []byte("port: 8080\n"))

	input := registry.AssetInput{
		PartitionName: "demo",
		IntentName:    "stack",
		Target:        targetdomain.Placement{Cluster: "main"},
		Asset: taskdomain.AbstractAsset{
			Type:       "Config",
			Name:       "app-config",
			Payload:    map[string]string{"file": "/partitions/demo/payloads/app.yaml"},
			Properties: map[string]any{"format": "yaml"},
		},
		Store: store,
	}
	driver := &ConfigDriver{baseDriver{backend: backend, resolver: secrets.NewStoreResolver(store)}}
	if _, err := driver.Apply(ctx, input); err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	config, ok, err := backend.GetConfig(ctx, configName(input, "app-config"))
	if err != nil || !ok {
		t.Fatalf("get config: ok=%v err=%v", ok, err)
	}
	if got, want := config.Files["app.yaml"], "port: 8080\n"; got != want {
		t.Fatalf("content = %q, want %q", got, want)
	}
}

func writeFile(t *testing.T, ctx context.Context, store *memory.Store, path string, content []byte) {
	t.Helper()
	if _, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{
		Writes:  []guardianapi.PathWrite{{LogicalPath: path, Content: content}},
		Context: guardianapi.MutationContext{PrincipalID: "guardiand"},
	}); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestDockerVolumeObserveExisting(t *testing.T) {
	ctx := context.Background()
	backend := NewBackend()
	driver := &VolumeDriver{baseDriver{backend: backend}}
	in := registry.AssetInput{
		PartitionName: "demo",
		IntentName:    "stack",
		Target:        targetdomain.Placement{Cluster: "main"},
		Asset: taskdomain.AbstractAsset{
			Type: "Volume",
			Name: "upstream-data",
			Properties: map[string]any{
				"observeExisting": true,
				"size":            "20Gi",
				"accessMode":      "ReadWriteOnce",
			},
		},
	}

	// The volume was created outside Guardian, so it does not carry Guardian
	// labels and does not use Guardian's namespaced volume name.
	if err := backend.UpsertVolume(ctx, Volume{Name: "upstream-data", Size: "5Gi"}); err != nil {
		t.Fatalf("seed volume: %v", err)
	}

	drift, err := driver.Diff(ctx, in)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if drift.Status != "InSync" {
		t.Fatalf("drift = %+v, want InSync", drift)
	}
	health, _, err := driver.ObserveState(ctx, in)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if health == nil || health.Status != taskdomain.HealthHealthy {
		t.Fatalf("health = %+v, want healthy", health)
	}

	result, err := driver.Apply(ctx, in)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if result.Outputs["name"] != "upstream-data" {
		t.Fatalf("outputs = %+v, want name upstream-data", result.Outputs)
	}
	volume, ok, err := backend.GetVolume(ctx, "upstream-data")
	if err != nil || !ok {
		t.Fatalf("get volume: ok=%v err=%v", ok, err)
	}
	if volume.Hash != "" || len(volume.Labels) != 0 || volume.Size != "5Gi" {
		t.Fatalf("apply must not modify an observed volume, got %+v", volume)
	}

	if err := driver.Destroy(ctx, in); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if _, ok, err := backend.GetVolume(ctx, "upstream-data"); err != nil || !ok {
		t.Fatalf("destroy must keep an observed volume: ok=%v err=%v", ok, err)
	}
}

func TestDockerVolumeObserveExistingMissing(t *testing.T) {
	ctx := context.Background()
	backend := NewBackend()
	driver := &VolumeDriver{baseDriver{backend: backend}}
	in := registry.AssetInput{
		PartitionName: "demo",
		IntentName:    "stack",
		Target:        targetdomain.Placement{Cluster: "main"},
		Asset: taskdomain.AbstractAsset{
			Type:       "Volume",
			Name:       "upstream-data",
			Properties: map[string]any{"observeExisting": true},
		},
	}

	drift, err := driver.Diff(ctx, in)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if drift.Status != "Changed" {
		t.Fatalf("drift = %+v, want Changed", drift)
	}
	if _, err := driver.Apply(ctx, in); err == nil {
		t.Fatalf("apply must fail when the observed volume is missing")
	}
}

func TestDockerVolumeObserveExistingExplicitID(t *testing.T) {
	ctx := context.Background()
	backend := NewBackend()
	driver := &VolumeDriver{baseDriver{backend: backend}}
	in := registry.AssetInput{
		PartitionName: "demo",
		IntentName:    "stack",
		Target:        targetdomain.Placement{Cluster: "main"},
		Asset: taskdomain.AbstractAsset{
			Type: "Volume",
			Name: "upstream-data",
			Properties: map[string]any{
				"observeExisting": true,
				"existingID":      "legacy-data",
			},
		},
	}
	if err := backend.UpsertVolume(ctx, Volume{Name: "legacy-data"}); err != nil {
		t.Fatalf("seed volume: %v", err)
	}

	drift, err := driver.Diff(ctx, in)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if drift.Status != "InSync" {
		t.Fatalf("drift = %+v, want InSync", drift)
	}
}
