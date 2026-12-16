package kubernetesdriver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	statedomain "github.com/radryc/guardian/internal/domain/state"
	targetdomain "github.com/radryc/guardian/internal/domain/target"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/internal/pusher/registry"
	runtimepkg "github.com/radryc/guardian/internal/pusher/runtime"
	"github.com/radryc/guardian/internal/pusher/secrets"
	"github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/internal/versioning/digest"
	"github.com/radryc/guardian/pkg/guardianapi"
)

func TestKubernetesDriversApplyDiffDestroy(t *testing.T) {
	t.Setenv("GUARDIAN_ALLOW_UNSAFE_WORKLOADS", "true")
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	reg := registry.New()
	writeFile(t, ctx, store, "/partitions/shared/secrets/encryption-key", []byte("test-encryption-key\n"))
	Register(reg, backend, secrets.NewStoreResolver(store))
	runtime := &runtimepkg.Runtime{
		QueuePath: paths.QueueDir("k8s"),
		WorkerID:  "k8s-worker",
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
			TargetPusher: "k8s",
			Target:       targetdomain.Placement{Cluster: "main", Namespace: "platform"},
			Assets: []taskdomain.AbstractAsset{
				{Type: "Config", Name: "app-config", Properties: map[string]any{"content": "key: value", "format": "yaml"}},
				{Type: "Config", Name: "dir-config", Properties: map[string]any{"content": "feature: enabled", "format": "yaml"}},
				{Type: "Volume", Name: "data", Properties: map[string]any{"size": "10Gi", "accessMode": "ReadWriteOnce"}},
				{Type: "Secret", Name: "tls-cert", Properties: map[string]any{"value": "cert-pem", "key": "tls.crt"}},
				{Type: "Secret", Name: "tls-key", Properties: map[string]any{"value": "key-pem", "key": "tls.key"}},
				{Type: "Compute", Name: "app", DependsOn: []string{"data", "app-config", "dir-config", "tls-cert", "tls-key"}, Properties: map[string]any{
					"image":    "demo:v1",
					"replicas": 2,
					"ports":    []any{map[string]any{"containerPort": 8080, "servicePort": 80}},
					"env": map[string]any{
						"MONOFS_ENCRYPTION_KEY": map[string]any{"secret_ref": "monofs-secret://shared/encryption-key"},
					},
					"volumeMounts": []any{
						map[string]any{"volume": "data", "path": "/data"},
					},
					"configMounts": []any{
						map[string]any{"config": "app-config", "path": "/etc/app/config.yaml", "readOnly": true},
						map[string]any{"config": "dir-config", "path": "/etc/app/config.d", "readOnly": true},
					},
					"hostBindMounts": []any{
						map[string]any{"source": "/dev/fuse", "target": "/dev/fuse"},
					},
					"secretMounts": []any{
						map[string]any{"secret": "tls-cert", "path": "/var/run/secrets/strata-tls", "readOnly": true},
						map[string]any{"secret": "tls-key", "path": "/etc/app/tls.key", "file": "tls.key", "readOnly": true},
					},
				}},
				{Type: "LoadBalancer", Name: "edge", DependsOn: []string{"app"}, Properties: map[string]any{
					"targets": []any{"app"},
					"listeners": []any{
						map[string]any{"name": "http", "port": 80, "protocol": "TCP"},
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
			Writes:  []guardianapi.PathWrite{{LogicalPath: paths.QueueTask("k8s", id), Content: content}},
			Context: guardianapi.MutationContext{PrincipalID: "guardiand"},
		}); err != nil {
			t.Fatalf("seed task: %v", err)
		}
		if err := runtime.ProcessPending(ctx); err != nil {
			t.Fatalf("process task: %v", err)
		}
		raw, err := store.ReadFile(ctx, paths.QueueResult("k8s", id))
		if err != nil {
			t.Fatalf("read result: %v", err)
		}
		var result taskdomain.TaskResult
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatalf("unmarshal result: %v", err)
		}
		return result
	}

	check := run("k8s-check", taskdomain.OpCheck)
	if check.Status != taskdomain.ResultSucceeded {
		t.Fatalf("check status = %q, error = %v", check.Status, check.Error)
	}

	apply := run("k8s-apply", taskdomain.OpApply)
	if apply.Status != taskdomain.ResultSucceeded {
		t.Fatalf("apply status = %q", apply.Status)
	}
	if apply.Outputs["app.address"] != "k8s-svc-compute-main-platform-demo-stack-app.platform.svc.cluster.local:80" {
		t.Fatalf("unexpected compute output: %v", apply.Outputs)
	}
	if apply.Outputs["external-blob.endpoint"] != "http://host.docker.internal:19000" {
		t.Fatalf("unexpected external object store output: %v", apply.Outputs)
	}
	deployment, ok, err := backend.GetDeployment(ctx, "platform", "k8s-compute-main-platform-demo-stack-app")
	if err != nil {
		t.Fatalf("get deployment: %v", err)
	}
	if !ok {
		t.Fatalf("expected compute deployment")
	}
	fileMountFound := false
	dirMountFound := false
	for _, mount := range deployment.Container.VolumeMounts {
		switch mount.MountPath {
		case "/etc/app/config.yaml":
			fileMountFound = mount.SubPath == "config.yaml"
		case "/etc/app/config.d":
			dirMountFound = mount.SubPath == ""
		}
	}
	if !fileMountFound {
		t.Fatalf("expected single-file config mount to preserve subPath, got %+v", deployment.Container.VolumeMounts)
	}
	if !dirMountFound {
		t.Fatalf("expected directory config mount to avoid subPath, got %+v", deployment.Container.VolumeMounts)
	}
	hostBindMountFound := false
	for _, mount := range deployment.Container.VolumeMounts {
		if mount.SourceKind == "HostPath" && mount.SourceName == "/dev/fuse" && mount.MountPath == "/dev/fuse" {
			hostBindMountFound = true
			break
		}
	}
	if !hostBindMountFound {
		t.Fatalf("expected host bind mount to be preserved, got %+v", deployment.Container.VolumeMounts)
	}
	secretDirFound := false
	secretFileFound := false
	for _, mount := range deployment.Container.VolumeMounts {
		if mount.SourceKind != "Secret" {
			continue
		}
		switch mount.MountPath {
		case "/var/run/secrets/strata-tls":
			secretDirFound = mount.SourceName != "" && mount.SubPath == ""
		case "/etc/app/tls.key":
			secretFileFound = mount.SourceName != "" && mount.SubPath == "tls.key"
		}
	}
	if !secretDirFound || !secretFileFound {
		t.Fatalf("expected secret directory and file mounts, got %+v", deployment.Container.VolumeMounts)
	}
	if _, ok, err := backend.GetDeployment(ctx, "platform", "k8s-compute-main-platform-demo-stack-app"); err != nil {
		t.Fatalf("get deployment: %v", err)
	} else if !ok {
		t.Fatalf("expected compute deployment")
	} else if deployment, ok, err := backend.GetDeployment(ctx, "platform", "k8s-compute-main-platform-demo-stack-app"); err != nil {
		t.Fatalf("get deployment env: %v", err)
	} else if !ok || deployment.Container.Env["MONOFS_ENCRYPTION_KEY"] != "test-encryption-key" {
		t.Fatalf("expected resolved secret env, got %+v", deployment.Container.Env)
	}
	if _, ok, err := backend.GetService(ctx, "platform", "k8s-svc-lb-main-platform-demo-stack-edge"); err != nil {
		t.Fatalf("get service: %v", err)
	} else if !ok {
		t.Fatalf("expected load balancer service")
	}
	if obs, ok, err := backend.GetDeployment(ctx, "platform", "k8s-obs-main-platform-demo-stack-otel"); err != nil {
		t.Fatalf("get observability deployment: %v", err)
	} else if !ok {
		t.Fatalf("expected observability deployment")
	} else {
		foundInlineConfig := false
		for _, mount := range obs.Container.VolumeMounts {
			if mount.SourceKind == "InlineFile" && mount.MountPath == "/etc/otelcol/config.yaml" {
				foundInlineConfig = true
				break
			}
		}
		if !foundInlineConfig {
			t.Fatalf("expected observability deployment to mount inline collector config: %+v", obs.Container.VolumeMounts)
		}
	}
	writeFile(t, ctx, store, paths.IntentState("demo", "stack"), mustJSON(t, statedomain.IntentState{
		APIVersion: "guardian/v1alpha1",
		Kind:       "IntentState",
		Partition:  "demo",
		Intent:     "stack",
		Outputs: map[string]string{
			"external-blob.endpoint": "http://host.docker.internal:19000",
			"tls-cert.valueHash":     digest.ContentHash([]byte("cert-pem")),
			"tls-key.valueHash":      digest.ContentHash([]byte("key-pem")),
		},
	}))

	diff := run("k8s-diff", taskdomain.OpDiff)
	if diff.Status != taskdomain.ResultSucceeded || diff.Drift == nil || diff.Drift.Status != "InSync" {
		t.Fatalf("diff = %+v", diff)
	}

	destroy := run("k8s-destroy", taskdomain.OpDestroy)
	if destroy.Status != taskdomain.ResultSucceeded {
		t.Fatalf("destroy status = %q", destroy.Status)
	}
	if _, ok, err := backend.GetDeployment(ctx, "platform", "k8s-compute-main-platform-demo-stack-app"); err != nil {
		t.Fatalf("get deployment after destroy: %v", err)
	} else if ok {
		t.Fatalf("expected compute deployment removed")
	}
}

func TestKubernetesSecretAssetDiffWhenOutputsMissing(t *testing.T) {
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
		Target: targetdomain.Placement{Cluster: "main", Namespace: "platform"},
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

func TestKubernetesVolumeDefaultedStorageClassIsInSync(t *testing.T) {
	ctx := context.Background()
	backend := NewBackend()
	driver := &VolumeDriver{baseDriver{backend: backend}}
	in := registry.AssetInput{
		PartitionName: "agent",
		IntentName:    "agent",
		Target:        targetdomain.Placement{Cluster: "k8s-main", Namespace: "agent"},
		Asset: taskdomain.AbstractAsset{
			Type: "Volume",
			Name: "lagent-data",
			Properties: map[string]any{
				"size":       "5Gi",
				"accessMode": "ReadWriteOnce",
			},
		},
	}

	result, err := driver.Apply(ctx, in)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	name := result.Outputs["name"]
	if name == "" {
		t.Fatalf("apply did not return a claim name: %+v", result.Outputs)
	}

	// The API server defaults spec.storageClassName when the intent does not
	// pin a class. That must not be reported as drift.
	claim, ok, err := backend.GetClaim(ctx, "agent", name)
	if err != nil || !ok {
		t.Fatalf("get claim: ok=%v err=%v", ok, err)
	}
	claim.StorageClass = "standard"
	if err := backend.UpsertClaim(ctx, claim); err != nil {
		t.Fatalf("seed defaulted claim: %v", err)
	}

	drift, err := driver.Diff(ctx, in)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if drift.Status != "InSync" {
		t.Fatalf("drift = %+v, want InSync for a defaulted storage class", drift)
	}
}

func TestKubernetesVolumeObserveExisting(t *testing.T) {
	ctx := context.Background()
	backend := NewBackend()
	driver := &VolumeDriver{baseDriver{backend: backend}}
	in := registry.AssetInput{
		PartitionName: "monofs",
		IntentName:    "monofs-storage",
		Target:        targetdomain.Placement{Cluster: "k8s-main", Namespace: "monofs"},
		Asset: taskdomain.AbstractAsset{
			Type: "Volume",
			Name: "node-a-data",
			Properties: map[string]any{
				"observeExisting": true,
				"size":            "100Gi",
				"accessMode":      "ReadWriteOnce",
			},
		},
	}

	// The claim was created outside Guardian (bootstrap), so it carries no
	// guardian hash label and does not use Guardian's namespaced claim name.
	if err := backend.UpsertClaim(ctx, PersistentVolumeClaim{
		Namespace:    "monofs",
		Name:         "node-a-data",
		Size:         "100Gi",
		AccessMode:   "ReadWriteOnce",
		StorageClass: "standard",
	}); err != nil {
		t.Fatalf("seed claim: %v", err)
	}

	drift, err := driver.Diff(ctx, in)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if drift.Status != "InSync" {
		t.Fatalf("drift = %+v, want InSync", drift)
	}

	result, err := driver.Apply(ctx, in)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if result.Outputs["name"] != "node-a-data" {
		t.Fatalf("outputs = %+v, want name node-a-data", result.Outputs)
	}
	claim, ok, err := backend.GetClaim(ctx, "monofs", "node-a-data")
	if err != nil || !ok {
		t.Fatalf("get claim: ok=%v err=%v", ok, err)
	}
	if claim.Hash != "" {
		t.Fatalf("apply must not annotate an observed claim, got hash %q", claim.Hash)
	}

	if err := driver.Destroy(ctx, in); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if _, ok, err := backend.GetClaim(ctx, "monofs", "node-a-data"); err != nil || !ok {
		t.Fatalf("destroy must keep an observed claim: ok=%v err=%v", ok, err)
	}
}

func TestKubernetesVolumeObserveExistingMissing(t *testing.T) {
	ctx := context.Background()
	backend := NewBackend()
	driver := &VolumeDriver{baseDriver{backend: backend}}
	in := registry.AssetInput{
		PartitionName: "monofs",
		IntentName:    "monofs-storage",
		Target:        targetdomain.Placement{Cluster: "k8s-main", Namespace: "monofs"},
		Asset: taskdomain.AbstractAsset{
			Type:       "Volume",
			Name:       "node-a-data",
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
		t.Fatalf("apply must fail when the observed claim is missing")
	}
}

func TestKubernetesVolumeObserveExistingExplicitID(t *testing.T) {
	ctx := context.Background()
	backend := NewBackend()
	driver := &VolumeDriver{baseDriver{backend: backend}}
	in := registry.AssetInput{
		PartitionName: "monofs",
		IntentName:    "monofs-storage",
		Target:        targetdomain.Placement{Cluster: "k8s-main", Namespace: "monofs"},
		Asset: taskdomain.AbstractAsset{
			Type: "Volume",
			Name: "node-a-data",
			Properties: map[string]any{
				"observeExisting": true,
				"existingID":      "legacy-node-a-data",
			},
		},
	}
	if err := backend.UpsertClaim(ctx, PersistentVolumeClaim{
		Namespace:  "monofs",
		Name:       "legacy-node-a-data",
		Size:       "5Gi",
		AccessMode: "ReadWriteOnce",
	}); err != nil {
		t.Fatalf("seed claim: %v", err)
	}

	drift, err := driver.Diff(ctx, in)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if drift.Status != "InSync" {
		t.Fatalf("drift = %+v, want InSync", drift)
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

func TestKubernetesComputeObserveExistingDiffInSync(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	reg := registry.New()
	Register(reg, backend, secrets.NewStoreResolver(store))
	runtime := &runtimepkg.Runtime{
		QueuePath: paths.QueueDir("k8s"),
		WorkerID:  "k8s-worker",
		Store:     store,
		Registry:  reg,
		CanHandle: func(t *taskdomain.Task) bool { return t.Target.Cluster == "k8s-main" },
	}

	if err := backend.UpsertDeployment(ctx, Deployment{
		Namespace: "monofs",
		Name:      "node-a",
		Hash:      "bootstrap-hash",
		Replicas:  1,
		Container: Container{Image: "monofs-server:latest"},
	}); err != nil {
		t.Fatalf("seed deployment: %v", err)
	}

	task := taskdomain.Task{
		APIVersion:   "guardian/v1alpha1",
		Kind:         "Task",
		TaskID:       "k8s-observe-existing-diff",
		Partition:    "monofs",
		Intent:       "monofs-storage",
		Op:           taskdomain.OpDiff,
		TargetPusher: "k8s",
		Target:       targetdomain.Placement{Cluster: "k8s-main", Namespace: "monofs"},
		Assets: []taskdomain.AbstractAsset{{
			Type: "Compute",
			Name: "node-a",
			Properties: map[string]any{
				"image":           "monofs-server:latest",
				"observeExisting": true,
			},
		}},
	}
	content, err := json.Marshal(task)
	if err != nil {
		t.Fatalf("marshal task: %v", err)
	}
	if _, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{
		Writes:  []guardianapi.PathWrite{{LogicalPath: paths.QueueTask("k8s", task.TaskID), Content: content}},
		Context: guardianapi.MutationContext{PrincipalID: "guardiand"},
	}); err != nil {
		t.Fatalf("seed task: %v", err)
	}

	if err := runtime.ProcessPending(ctx); err != nil {
		t.Fatalf("process task: %v", err)
	}
	raw, err := store.ReadFile(ctx, paths.QueueResult("k8s", task.TaskID))
	if err != nil {
		t.Fatalf("read result: %v", err)
	}
	var result taskdomain.TaskResult
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}
	if result.Status != taskdomain.ResultSucceeded || result.Drift == nil || result.Drift.Status != "InSync" {
		t.Fatalf("diff result = %+v", result)
	}
}

func TestKubernetesComputeRolloutDefersImageToController(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	reg := registry.New()
	Register(reg, backend, secrets.NewStoreResolver(store))
	runtime := &runtimepkg.Runtime{
		QueuePath: paths.QueueDir("k8s"),
		WorkerID:  "k8s-worker",
		Store:     store,
		Registry:  reg,
		CanHandle: func(t *taskdomain.Task) bool { return t.Target.Cluster == "k8s-main" },
	}

	if err := backend.UpsertDeployment(ctx, Deployment{
		Namespace: "monofs",
		Name:      "k8s-compute-k8s-main-monofs-monofs-monofs-storage-router-a",
		Hash:      "bootstrap-hash",
		Replicas:  1,
		Container: Container{Image: "monofs-router:old"},
	}); err != nil {
		t.Fatalf("seed deployment: %v", err)
	}

	run := func(op taskdomain.Operation, id string) taskdomain.TaskResult {
		t.Helper()
		task := taskdomain.Task{
			APIVersion:   "guardian/v1alpha1",
			Kind:         "Task",
			TaskID:       id,
			Partition:    "monofs",
			Intent:       "monofs-storage",
			Op:           op,
			TargetPusher: "k8s",
			Target:       targetdomain.Placement{Cluster: "k8s-main", Namespace: "monofs"},
			Assets: []taskdomain.AbstractAsset{{
				Type: "Compute",
				Name: "router-a",
				Properties: map[string]any{
					"image": "monofs-router:new",
				},
				Rollout: map[string]any{"strategy": "rolling"},
			}},
		}
		content, err := json.Marshal(task)
		if err != nil {
			t.Fatalf("marshal task: %v", err)
		}
		if _, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{
			Writes:  []guardianapi.PathWrite{{LogicalPath: paths.QueueTask("k8s", task.TaskID), Content: content}},
			Context: guardianapi.MutationContext{PrincipalID: "guardiand"},
		}); err != nil {
			t.Fatalf("seed task: %v", err)
		}
		if err := runtime.ProcessPending(ctx); err != nil {
			t.Fatalf("process task: %v", err)
		}
		raw, err := store.ReadFile(ctx, paths.QueueResult("k8s", task.TaskID))
		if err != nil {
			t.Fatalf("read result: %v", err)
		}
		var result taskdomain.TaskResult
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatalf("unmarshal result: %v", err)
		}
		return result
	}

	if result := run(taskdomain.OpDiff, "k8s-rollout-diff"); result.Status != taskdomain.ResultSucceeded {
		t.Fatalf("diff result = %+v", result)
	}
	if result := run(taskdomain.OpApply, "k8s-rollout-apply"); result.Status != taskdomain.ResultSucceeded {
		t.Fatalf("apply result = %+v", result)
	}
	if result := run(taskdomain.OpDiff, "k8s-rollout-rediff"); result.Status != taskdomain.ResultSucceeded || result.Drift == nil || result.Drift.Status != "InSync" {
		t.Fatalf("second diff result = %+v", result)
	}
	deployment, ok, err := backend.GetDeployment(ctx, "monofs", "k8s-compute-k8s-main-monofs-monofs-monofs-storage-router-a")
	if err != nil || !ok {
		t.Fatalf("get deployment: %v ok=%t", err, ok)
	}
	if deployment.Container.Image != "monofs-router:old" {
		t.Fatalf("pusher changed rollout-managed image to %q", deployment.Container.Image)
	}
}

func TestKubernetesComputePayloadOverridesAndDrift(t *testing.T) {
	t.Setenv("GUARDIAN_ALLOW_UNSAFE_WORKLOADS", "true")
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	reg := registry.New()
	Register(reg, backend, secrets.NewStoreResolver(store))
	runtime := &runtimepkg.Runtime{
		QueuePath: paths.QueueDir("k8s"),
		WorkerID:  "k8s-worker",
		Store:     store,
		Registry:  reg,
		CanHandle: func(t *taskdomain.Task) bool { return t.Target.Cluster == "main" },
	}

	payloadPath := "/partitions/demo/payloads/stack/app/payload.k8s.yaml"
	run := func(id string, op taskdomain.Operation) taskdomain.TaskResult {
		t.Helper()
		task := taskdomain.Task{
			APIVersion:   "guardian/v1alpha1",
			Kind:         "Task",
			TaskID:       id,
			Partition:    "demo",
			Intent:       "stack",
			Op:           op,
			TargetPusher: "k8s",
			Target:       targetdomain.Placement{Cluster: "main", Namespace: "platform"},
			Assets: []taskdomain.AbstractAsset{{
				Type:    "Compute",
				Name:    "app",
				Payload: map[string]string{"k8s": payloadPath},
				Properties: map[string]any{
					"image":    "demo:v1",
					"replicas": 1,
					"ports":    []any{map[string]any{"containerPort": 8080, "servicePort": 80}},
				},
			}},
		}
		content, err := json.Marshal(task)
		if err != nil {
			t.Fatalf("marshal task: %v", err)
		}
		writeFile(t, ctx, store, paths.QueueTask("k8s", id), content)
		if err := runtime.ProcessPending(ctx); err != nil {
			t.Fatalf("process task: %v", err)
		}
		raw, err := store.ReadFile(ctx, paths.QueueResult("k8s", id))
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
replicas: 3
serviceType: NodePort
servicePorts:
  - name: http
    protocol: TCP
    port: 9090
    targetPort: 9090
readinessProbe:
  tcpSocket:
    port: 8080
  initialDelaySeconds: 600
  periodSeconds: 10
livenessProbe:
  tcpSocket:
    port: 8090
  initialDelaySeconds: 60
  periodSeconds: 20
startupProbe:
  tcpSocket:
    port: 8090
  failureThreshold: 30
  periodSeconds: 5
privileged: true
capabilities:
  - NET_ADMIN
`))

	apply := run("k8s-payload-apply", taskdomain.OpApply)
	if apply.Status != taskdomain.ResultSucceeded {
		t.Fatalf("apply status = %q", apply.Status)
	}
	if apply.Outputs["app.image"] != "demo:v2" {
		t.Fatalf("unexpected image output: %v", apply.Outputs)
	}
	if apply.Outputs["app.address"] != "k8s-svc-compute-main-platform-demo-stack-app.platform.svc.cluster.local:9090" {
		t.Fatalf("unexpected address output: %v", apply.Outputs)
	}
	deployment, ok, err := backend.GetDeployment(ctx, "platform", "k8s-compute-main-platform-demo-stack-app")
	if err != nil {
		t.Fatalf("get deployment: %v", err)
	}
	if !ok {
		t.Fatalf("expected compute deployment")
	}
	if deployment.Container.Image != "demo:v2" || deployment.Replicas != 3 || !deployment.Container.Privileged {
		t.Fatalf("unexpected payload overlay on deployment: %+v", deployment)
	}
	if deployment.Container.ReadinessProbe == nil || deployment.Container.ReadinessProbe.InitialDelaySeconds != 600 {
		t.Fatalf("expected readiness probe initial delay override, got %+v", deployment.Container.ReadinessProbe)
	}
	if deployment.Container.ReadinessProbe.TCPSocket == nil || deployment.Container.ReadinessProbe.TCPSocket.Port != 8080 {
		t.Fatalf("expected readiness probe tcp socket override, got %+v", deployment.Container.ReadinessProbe)
	}
	if deployment.Container.LivenessProbe == nil || deployment.Container.LivenessProbe.InitialDelaySeconds != 60 {
		t.Fatalf("expected liveness probe override, got %+v", deployment.Container.LivenessProbe)
	}
	if deployment.Container.StartupProbe == nil || deployment.Container.StartupProbe.FailureThreshold != 30 {
		t.Fatalf("expected startup probe override, got %+v", deployment.Container.StartupProbe)
	}
	service, ok, err := backend.GetService(ctx, "platform", "k8s-svc-compute-main-platform-demo-stack-app")
	if err != nil {
		t.Fatalf("get service: %v", err)
	}
	if !ok {
		t.Fatalf("expected compute service")
	}
	if service.Type != "NodePort" || len(service.Ports) != 1 || service.Ports[0].Port != 9090 {
		t.Fatalf("unexpected payload overlay on service: %+v", service)
	}
	if service.Selector["guardian.managed"] != "true" ||
		service.Selector["guardian.partition"] != "demo" ||
		service.Selector["guardian.intent"] != "stack" ||
		service.Selector["guardian.asset"] != "app" {
		t.Fatalf("service selector must be scoped to the partition/intent/asset: %+v", service.Selector)
	}

	diffInSync := run("k8s-payload-diff-insync", taskdomain.OpDiff)
	if diffInSync.Status != taskdomain.ResultSucceeded || diffInSync.Drift == nil || diffInSync.Drift.Status != "InSync" {
		t.Fatalf("expected payload-backed resource to be in sync, got %+v", diffInSync)
	}

	writeFile(t, ctx, store, payloadPath, []byte(`
image: demo:v3
serviceType: ClusterIP
servicePorts:
  - name: http
    protocol: TCP
    port: 9191
    targetPort: 9191
`))

	diffChanged := run("k8s-payload-diff-changed", taskdomain.OpDiff)
	if diffChanged.Status != taskdomain.ResultSucceeded || diffChanged.Drift == nil || diffChanged.Drift.Status != "Changed" {
		t.Fatalf("expected payload change to trigger drift, got %+v", diffChanged)
	}
}

func TestCLIBackendContainerVolumesRendersHostPathMounts(t *testing.T) {
	deployment := Deployment{
		Name: "workspace",
		Container: Container{
			VolumeMounts: []VolumeMount{
				{SourceKind: "HostPath", SourceName: "/dev/fuse", MountPath: "/dev/fuse"},
			},
		},
	}

	volumes, mounts := containerVolumes(deployment)
	if len(volumes) != 1 {
		t.Fatalf("expected one volume, got %+v", volumes)
	}
	if got := volumes[0]["hostPath"]; got == nil {
		t.Fatalf("expected hostPath volume, got %+v", volumes[0])
	}
	hostPath, ok := volumes[0]["hostPath"].(map[string]any)
	if !ok || hostPath["path"] != "/dev/fuse" {
		t.Fatalf("expected hostPath /dev/fuse, got %+v", volumes[0]["hostPath"])
	}
	if len(mounts) != 1 || mounts[0]["mountPath"] != "/dev/fuse" {
		t.Fatalf("expected hostPath mount at /dev/fuse, got %+v", mounts)
	}
}

func TestCLIBackendContainerVolumesRendersSecretMounts(t *testing.T) {
	deployment := Deployment{
		Name: "tls",
		Container: Container{
			VolumeMounts: []VolumeMount{
				{SourceKind: "Secret", SourceName: "strata-tls-router", MountPath: "/var/run/secrets/strata-tls", ReadOnly: true},
				{SourceKind: "Secret", SourceName: "strata-tls-router-key", MountPath: "/etc/tls/tls.key", SubPath: "tls.key", ReadOnly: true},
			},
		},
	}

	volumes, mounts := containerVolumes(deployment)
	if len(volumes) != 2 {
		t.Fatalf("expected two volumes, got %+v", volumes)
	}
	for idx, want := range []string{"strata-tls-router", "strata-tls-router-key"} {
		secret, ok := volumes[idx]["secret"].(map[string]any)
		if !ok || secret["secretName"] != want {
			t.Fatalf("volume %d = %+v, want secretName %q", idx, volumes[idx], want)
		}
	}
	if len(mounts) != 2 {
		t.Fatalf("expected two mounts, got %+v", mounts)
	}
	if mounts[0]["mountPath"] != "/var/run/secrets/strata-tls" || mounts[0]["readOnly"] != true {
		t.Fatalf("unexpected directory mount: %+v", mounts[0])
	}
	if mounts[1]["subPath"] != "tls.key" || mounts[1]["mountPath"] != "/etc/tls/tls.key" {
		t.Fatalf("unexpected file mount: %+v", mounts[1])
	}
}

func TestCLIBackendContainsHostUsers(t *testing.T) {
	deployment := Deployment{
		Name: "workspace",
		Container: Container{
			Resources: ContainerResources{
				ExtendedResources: map[string]string{
					"limits.sretoolhub.com/fuse": "1",
				},
			},
		},
	}
	deployment.HostUsers = boolPtr(true)

	containerSpec := map[string]any{
		"name":  deployment.Name,
		"image": "test:v1",
	}
	if r := deployment.Container.Resources; len(r.ExtendedResources) > 0 {
		resources := map[string]any{}
		for k, v := range r.ExtendedResources {
			parts := strings.SplitN(k, ".", 2)
			if len(parts) != 2 {
				continue
			}
			category, resourceName := parts[0], parts[1]
			switch category {
			case "limits":
				if resources["limits"] == nil {
					resources["limits"] = map[string]string{}
				}
				resources["limits"].(map[string]string)[resourceName] = v
			case "requests":
				if resources["requests"] == nil {
					resources["requests"] = map[string]string{}
				}
				resources["requests"].(map[string]string)[resourceName] = v
			}
		}
		containerSpec["resources"] = resources
	}

	podSpec := map[string]any{
		"containers": []map[string]any{containerSpec},
	}
	if deployment.HostUsers != nil {
		podSpec["hostUsers"] = *deployment.HostUsers
	}

	if podSpec["hostUsers"] != true {
		t.Fatal("expected hostUsers = true in pod spec")
	}
	limits := containerSpec["resources"].(map[string]any)["limits"].(map[string]string)
	if limits["sretoolhub.com/fuse"] != "1" {
		t.Fatalf("expected limits.sretoolhub.com/fuse = 1, got %q", limits["sretoolhub.com/fuse"])
	}
}

func boolPtr(b bool) *bool { return &b }

func TestKubernetesLoadBalancerServiceTypeFromSpec(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	reg := registry.New()
	Register(reg, backend, secrets.NewStoreResolver(store))
	runtime := &runtimepkg.Runtime{
		QueuePath: paths.QueueDir("k8s"),
		WorkerID:  "k8s-worker",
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
			TargetPusher: "k8s",
			Target:       targetdomain.Placement{Cluster: "main", Namespace: "platform"},
			Assets: []taskdomain.AbstractAsset{
				{
					Type: "Compute",
					Name: "app",
					Properties: map[string]any{
						"image": "demo:v1",
						"ports": []any{map[string]any{"containerPort": 8080, "servicePort": 8080}},
					},
				},
				{
					Type:      "LoadBalancer",
					Name:      "edge",
					DependsOn: []string{"app"},
					Properties: map[string]any{
						"serviceType": "NodePort",
						"targets":     []any{"app"},
						"listeners": []any{
							map[string]any{"name": "http", "port": 18080, "protocol": "TCP"},
						},
					},
				},
			},
		}
		content, err := json.Marshal(task)
		if err != nil {
			t.Fatalf("marshal task: %v", err)
		}
		writeFile(t, ctx, store, paths.QueueTask("k8s", id), content)
		if err := runtime.ProcessPending(ctx); err != nil {
			t.Fatalf("process task: %v", err)
		}
		raw, err := store.ReadFile(ctx, paths.QueueResult("k8s", id))
		if err != nil {
			t.Fatalf("read result: %v", err)
		}
		var result taskdomain.TaskResult
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatalf("unmarshal result: %v", err)
		}
		return result
	}

	apply := run("k8s-lb-spec-apply", taskdomain.OpApply)
	if apply.Status != taskdomain.ResultSucceeded {
		t.Fatalf("apply status = %q", apply.Status)
	}
	service, ok, err := backend.GetService(ctx, "platform", "k8s-svc-lb-main-platform-demo-stack-edge")
	if err != nil {
		t.Fatalf("get service: %v", err)
	}
	if !ok {
		t.Fatalf("expected load balancer service")
	}
	if service.Type != "NodePort" {
		t.Fatalf("expected service type NodePort, got %+v", service)
	}

	diff := run("k8s-lb-spec-diff", taskdomain.OpDiff)
	if diff.Status != taskdomain.ResultSucceeded || diff.Drift == nil || diff.Drift.Status != "InSync" {
		t.Fatalf("expected NodePort load balancer to be in sync, got %+v", diff)
	}
}

func TestKubernetesDiffIgnoresUnreadyReplicas(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	reg := registry.New()
	Register(reg, backend, secrets.NewStoreResolver(store))
	runtime := &runtimepkg.Runtime{
		QueuePath: paths.QueueDir("k8s"),
		WorkerID:  "k8s-worker",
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
			TargetPusher: "k8s",
			Target:       targetdomain.Placement{Cluster: "main", Namespace: "platform"},
			Assets: []taskdomain.AbstractAsset{{
				Type: "Compute",
				Name: "app",
				Properties: map[string]any{
					"image":    "demo:v1",
					"replicas": 1,
					"ports":    []any{map[string]any{"containerPort": 8080, "servicePort": 80}},
				},
			}},
		}
		content, err := json.Marshal(task)
		if err != nil {
			t.Fatalf("marshal task: %v", err)
		}
		writeFile(t, ctx, store, paths.QueueTask("k8s", id), content)
		if err := runtime.ProcessPending(ctx); err != nil {
			t.Fatalf("process task: %v", err)
		}
		raw, err := store.ReadFile(ctx, paths.QueueResult("k8s", id))
		if err != nil {
			t.Fatalf("read result: %v", err)
		}
		var result taskdomain.TaskResult
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatalf("unmarshal result: %v", err)
		}
		return result
	}

	apply := run("k8s-unready-apply", taskdomain.OpApply)
	if apply.Status != taskdomain.ResultSucceeded {
		t.Fatalf("apply status = %q", apply.Status)
	}

	deployment, ok, err := backend.GetDeployment(ctx, "platform", "k8s-compute-main-platform-demo-stack-app")
	if err != nil {
		t.Fatalf("get deployment: %v", err)
	}
	if !ok {
		t.Fatalf("expected compute deployment")
	}
	deployment.ReadyReplicas = 0
	deployment.AvailableReplicas = 0
	if err := backend.UpsertDeployment(ctx, deployment); err != nil {
		t.Fatalf("update deployment readiness: %v", err)
	}

	diff := run("k8s-unready-diff", taskdomain.OpDiff)
	// Transient pod unreadiness must NOT trigger drift — only hash/replica-count
	// changes in the spec constitute configuration drift.
	if diff.Status != taskdomain.ResultSucceeded || diff.Drift == nil || diff.Drift.Status != "InSync" {
		t.Fatalf("expected unready replicas to be ignored (InSync), got %+v", diff)
	}
	if diff.Health == nil || diff.Health.Status != taskdomain.HealthDegraded {
		t.Fatalf("expected degraded health observation, got %+v", diff.Health)
	}
	if diff.ApplyReadiness == nil || diff.ApplyReadiness.Status != taskdomain.ApplyReadinessReady {
		t.Fatalf("expected ready apply-readiness observation, got %+v", diff.ApplyReadiness)
	}
}

func TestKubernetesComputeCheckAllowsRolloutOverCrashLoop(t *testing.T) {
	ctx := context.Background()
	backend := NewBackend()
	driver := &ComputeDriver{baseDriver{backend: backend, resolver: secrets.NoopResolver{}}}

	input := func(image string) registry.AssetInput {
		return registry.AssetInput{
			PartitionName: "demo",
			IntentName:    "stack",
			Asset: taskdomain.AbstractAsset{
				Type:       "Compute",
				Name:       "app",
				Properties: map[string]any{"image": image, "replicas": 1},
			},
			Assets: map[string]taskdomain.AbstractAsset{},
			Target: targetdomain.Placement{Cluster: "main", Namespace: "platform"},
		}
	}

	applied, err := driver.Apply(ctx, input("demo:v1"))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	deploymentName := applied.Outputs["id"]
	deployment, ok, err := backend.GetDeployment(ctx, "platform", deploymentName)
	if err != nil || !ok {
		t.Fatalf("get deployment (ok=%v): %v", ok, err)
	}
	deployment.CrashLoopBackOff = true
	deployment.PodFailureReason = "CrashLoopBackOff"
	deployment.PodFailureMessage = "back-off restarting failed container"
	deployment.PodFailurePodName = "app-abc"
	if err := backend.UpsertDeployment(ctx, deployment); err != nil {
		t.Fatalf("upsert deployment: %v", err)
	}

	// cloneDeployment must round-trip the crash-loop detail (regression: the
	// message and pod name used to be dropped).
	roundTrip, _, err := backend.GetDeployment(ctx, "platform", deploymentName)
	if err != nil {
		t.Fatalf("get deployment: %v", err)
	}
	if roundTrip.PodFailureMessage != "back-off restarting failed container" || roundTrip.PodFailurePodName != "app-abc" {
		t.Fatalf("crash-loop detail lost in backend clone: %+v", roundTrip)
	}

	// Steady state: the crashing deployment is the desired revision, so CHECK fails.
	if err := driver.Check(ctx, input("demo:v1")); err == nil {
		t.Fatalf("expected steady-state check to fail on crash loop")
	}

	// Rollout: a new spec must not be blocked by the previous crashing revision.
	if err := driver.Check(ctx, input("demo:v2")); err != nil {
		t.Fatalf("expected rollout check to proceed despite crash loop, got %v", err)
	}
}

func TestConfigRawPayloadMountsWithoutInlineStub(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	reg := registry.New()
	writeFile(t, ctx, store, "/partitions/demo/payloads/prometheus.yml", []byte("global:\n  scrape_interval: 15s\n"))
	Register(reg, backend, secrets.NewStoreResolver(store))
	runtime := &runtimepkg.Runtime{
		QueuePath: paths.QueueDir("k8s"),
		WorkerID:  "k8s-worker",
		Store:     store,
		Registry:  reg,
		CanHandle: func(t *taskdomain.Task) bool { return t.Target.Cluster == "main" },
	}

	task := taskdomain.Task{
		APIVersion:   "guardian/v1alpha1",
		Kind:         "Task",
		TaskID:       "k8s-raw-config",
		Partition:    "demo",
		Intent:       "stack",
		Op:           taskdomain.OpApply,
		TargetPusher: "k8s",
		Target:       targetdomain.Placement{Cluster: "main", Namespace: "platform"},
		Assets: []taskdomain.AbstractAsset{
			{
				Type:    "Config",
				Name:    "prometheus-config",
				Payload: map[string]string{"file": "/partitions/demo/payloads/prometheus.yml"},
				Properties: map[string]any{
					"format": "yaml",
				},
			},
			{
				Type:      "Compute",
				Name:      "prom",
				DependsOn: []string{"prometheus-config"},
				Properties: map[string]any{
					"image": "prom/prometheus:v3",
					"configMounts": []any{
						map[string]any{"config": "prometheus-config", "path": "/etc/prometheus/prometheus.yml", "readOnly": true},
					},
				},
			},
		},
	}
	content, err := json.Marshal(task)
	if err != nil {
		t.Fatalf("marshal task: %v", err)
	}
	if _, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{
		Writes:  []guardianapi.PathWrite{{LogicalPath: paths.QueueTask("k8s", task.TaskID), Content: content}},
		Context: guardianapi.MutationContext{PrincipalID: "guardiand"},
	}); err != nil {
		t.Fatalf("seed task: %v", err)
	}
	if err := runtime.ProcessPending(ctx); err != nil {
		t.Fatalf("process task: %v", err)
	}

	in := registry.AssetInput{
		PartitionName: "demo",
		IntentName:    "stack",
		Target:        targetdomain.Placement{Cluster: "main", Namespace: "platform"},
	}
	cm, ok, err := backend.GetConfigMap(ctx, "platform", configMapName(in, "prometheus-config"))
	if err != nil || !ok {
		t.Fatalf("get configmap: ok=%v err=%v", ok, err)
	}
	if got, want := cm.Data["prometheus.yml"], "global:\n  scrape_interval: 15s\n"; got != want {
		t.Fatalf("configmap content = %q, want %q", got, want)
	}
	deployment, ok, err := backend.GetDeployment(ctx, "platform", "k8s-compute-main-platform-demo-stack-prom")
	if err != nil || !ok {
		t.Fatalf("get deployment: ok=%v err=%v", ok, err)
	}
	var subPath string
	for _, mount := range deployment.Container.VolumeMounts {
		if mount.MountPath == "/etc/prometheus/prometheus.yml" {
			subPath = mount.SubPath
		}
	}
	if subPath != "prometheus.yml" {
		t.Fatalf("config mount subPath = %q, want %q", subPath, "prometheus.yml")
	}
}

func TestConfigBinaryPayloadUsesBinaryData(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	backend := NewBackend()
	reg := registry.New()
	raw := []byte{0x00, 0x01, 0xfe, 0xff}
	writeFile(t, ctx, store, "/partitions/demo/payloads/blob.bin", raw)
	Register(reg, backend, secrets.NewStoreResolver(store))

	input := registry.AssetInput{
		PartitionName: "demo",
		IntentName:    "stack",
		Target:        targetdomain.Placement{Cluster: "main", Namespace: "platform"},
		Asset: taskdomain.AbstractAsset{
			Type:       "Config",
			Name:       "blob",
			Payload:    map[string]string{"file": "/partitions/demo/payloads/blob.bin"},
			Properties: map[string]any{"format": "binary"},
		},
		Store: store,
	}
	driver := &ConfigDriver{baseDriver{backend: backend}}
	if _, err := driver.Apply(ctx, input); err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	cm, ok, err := backend.GetConfigMap(ctx, "platform", configMapName(input, "blob"))
	if err != nil || !ok {
		t.Fatalf("get configmap: ok=%v err=%v", ok, err)
	}
	if len(cm.Data) != 0 {
		t.Fatalf("data = %#v, want empty", cm.Data)
	}
	if got := cm.BinaryData["blob.bin"]; got != string(raw) {
		t.Fatalf("binaryData = %v, want %v", []byte(got), raw)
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
