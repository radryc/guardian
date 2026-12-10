package rollout

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic/fake"
)

func baselineDeployment() *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata": map[string]any{
			"name":      "checkout",
			"namespace": "default",
		},
		"spec": map[string]any{
			"replicas": int64(2),
			"selector": map[string]any{
				"matchLabels": map[string]any{"app": "checkout"},
			},
			"template": map[string]any{
				"metadata": map[string]any{
					"labels": map[string]any{"app": "checkout"},
				},
				"spec": map[string]any{
					"containers": []any{map[string]any{
						"name":  "app",
						"image": "example/app:old",
						"ports": []any{map[string]any{"containerPort": int64(8080)}},
					}},
				},
			},
		},
		"status": map[string]any{
			"availableReplicas": int64(2),
			"updatedReplicas":   int64(2),
		},
	}}
}

func newKubernetesWorkloads(t *testing.T) (*KubernetesWorkloads, testKubeCtx) {
	t.Helper()
	client := fake.NewSimpleDynamicClient(runtime.NewScheme(), baselineDeployment())
	controller, err := NewKubernetesWorkloads(client)
	if err != nil {
		t.Fatal(err)
	}
	return controller, testKubeCtx{Client: client, Namespace: "default"}
}

type testKubeCtx struct {
	Client    *fake.FakeDynamicClient
	Namespace string
}

func TestKubernetesRollingDoesNotCompleteWhileUnavailable(t *testing.T) {
	controller, ctx := newKubernetesWorkloads(t)
	workload := Workload{Namespace: ctx.Namespace, Deployment: "checkout", Container: "app", Port: 8080}
	ctxBg := context.Background()
	if err := controller.StartRolling(ctxBg, RollingRequest{
		Workload: workload, Revision: "example/app:new", FromRevision: "example/app:old",
		MaxSurge: "1", MaxUnavailable: "0",
	}); err != nil {
		t.Fatal(err)
	}
	deployment := mustDeployment(t, ctx.Client, "checkout")
	_ = unstructured.SetNestedField(deployment.Object, int64(2), "status", "updatedReplicas")
	_ = unstructured.SetNestedField(deployment.Object, int64(2), "status", "availableReplicas")
	_ = unstructured.SetNestedField(deployment.Object, int64(1), "status", "unavailableReplicas")
	if _, err := ctx.Client.Resource(deploymentsGVR).Namespace("default").UpdateStatus(ctxBg, deployment, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	status, err := controller.GetRolling(ctxBg, RollingRequest{
		Workload: workload, Revision: "example/app:new", FromRevision: "example/app:old",
	})
	if err != nil {
		t.Fatal(err)
	}
	if status.Healthy {
		t.Fatalf("rolling reported healthy with unavailable replicas: %+v", status)
	}
}

func TestKubernetesTrackGetsOTELTrackAttribute(t *testing.T) {
	controller, ctx := newKubernetesWorkloads(t)
	ctxBg := context.Background()
	deployment := mustDeployment(t, ctx.Client, "checkout")
	containers, _, _ := unstructured.NestedSlice(deployment.Object, "spec", "template", "spec", "containers")
	container := containers[0].(map[string]any)
	container["env"] = []any{map[string]any{
		"name":  "OTEL_RESOURCE_ATTRIBUTES",
		"value": "service.name=checkout,track=baseline",
	}}
	containers[0] = container
	if err := unstructured.SetNestedSlice(deployment.Object, containers, "spec", "template", "spec", "containers"); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.Client.Resource(deploymentsGVR).Namespace("default").Update(ctxBg, deployment, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	workload := Workload{Namespace: ctx.Namespace, Deployment: "checkout", Container: "app", Port: 8080}
	if _, err := controller.ProvisionTrack(ctxBg, TrackRequest{
		Asset: "checkout-api", Track: "canary", Revision: "example/app:new", Replicas: 1, Workload: workload,
	}); err != nil {
		t.Fatal(err)
	}
	track := mustDeployment(t, ctx.Client, "checkout-canary")
	trackContainers, _, _ := unstructured.NestedSlice(track.Object, "spec", "template", "spec", "containers")
	envs, _, _ := unstructured.NestedSlice(trackContainers[0].(map[string]any), "env")
	var value string
	for _, raw := range envs {
		env := raw.(map[string]any)
		if env["name"] == "OTEL_RESOURCE_ATTRIBUTES" {
			value, _ = env["value"].(string)
		}
	}
	if value != "service.name=checkout,track=canary" {
		t.Fatalf("tracked OTEL_RESOURCE_ATTRIBUTES = %q", value)
	}
}

func TestKubernetesGuardedRollingPausesAndResumes(t *testing.T) {
	controller, ctx := newKubernetesWorkloads(t)
	workload := Workload{Namespace: ctx.Namespace, Deployment: "checkout", Container: "app", Port: 8080}
	req := RollingRequest{
		Workload: workload, Revision: "example/app:new", FromRevision: "example/app:old",
		MaxSurge: "1", MaxUnavailable: "0", Mode: "guarded",
	}
	ctxBg := context.Background()
	if err := controller.StartRolling(ctxBg, req); err != nil {
		t.Fatal(err)
	}
	paused, found, _ := unstructured.NestedBool(mustDeployment(t, ctx.Client, "checkout").Object, "spec", "paused")
	if !found || !paused {
		t.Fatalf("guarded start did not pause the Deployment (found=%t paused=%t)", found, paused)
	}
	if err := controller.ResumeRolling(ctxBg, req); err != nil {
		t.Fatal(err)
	}
	paused, _, _ = unstructured.NestedBool(mustDeployment(t, ctx.Client, "checkout").Object, "spec", "paused")
	if paused {
		t.Fatal("ResumeRolling did not clear spec.paused")
	}
	if err := controller.PauseRolling(ctxBg, req); err != nil {
		t.Fatal(err)
	}
	paused, _, _ = unstructured.NestedBool(mustDeployment(t, ctx.Client, "checkout").Object, "spec", "paused")
	if !paused {
		t.Fatal("PauseRolling did not set spec.paused")
	}
}

func mustDeployment(t *testing.T, client *fake.FakeDynamicClient, name string) *unstructured.Unstructured {
	t.Helper()
	deployment, err := client.Resource(deploymentsGVR).Namespace("default").Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return deployment
}

func TestKubernetesWorkloadProvisionPromoteAndRollback(t *testing.T) {
	controller, ctx := newKubernetesWorkloads(t)
	workload := Workload{Namespace: ctx.Namespace, Deployment: "checkout", Container: "app", Port: 8080}
	ctxBg := context.Background()

	image, err := controller.CurrentRevision(ctxBg, workload)
	if err != nil || image != "example/app:old" {
		t.Fatalf("current image = %q, %v", image, err)
	}

	track, err := controller.ProvisionTrack(ctxBg, TrackRequest{
		Track: "canary", Revision: "example/app:new", Replicas: 1, Workload: workload,
	})
	if err != nil {
		t.Fatal(err)
	}
	if track.Deployment != "checkout-canary" || track.Service != "checkout-canary" {
		t.Fatalf("track = %+v", track)
	}
	trackDeployment, err := ctx.Client.Resource(deploymentsGVR).Namespace("default").Get(ctxBg, "checkout-canary", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("track deployment missing: %v", err)
	}
	podLabels, _, _ := unstructured.NestedStringMap(trackDeployment.Object, "spec", "template", "metadata", "labels")
	if podLabels["track"] != "canary" || podLabels[trackLabel] != "canary" {
		t.Fatalf("track pod labels = %+v", podLabels)
	}
	selectorLabels, _, _ := unstructured.NestedStringMap(trackDeployment.Object, "spec", "selector", "matchLabels")
	if selectorLabels["track"] != "canary" || selectorLabels[trackLabel] != "canary" {
		t.Fatalf("track selector = %+v", selectorLabels)
	}
	svc, err := ctx.Client.Resource(servicesGVR).Namespace("default").Get(ctxBg, "checkout-canary", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("track service missing: %v", err)
	}
	ports, _, _ := unstructured.NestedSlice(svc.Object, "spec", "ports")
	if len(ports) != 1 {
		t.Fatalf("track service ports = %+v", ports)
	}
	port, _ := ports[0].(map[string]any)
	if port["port"] != int64(80) || port["targetPort"] != int64(8080) {
		t.Fatalf("track service port = %+v", port)
	}

	if err := controller.Promote(ctxBg, PromoteRequest{Workload: workload, From: track}); err != nil {
		t.Fatal(err)
	}
	image, _ = controller.CurrentRevision(ctxBg, workload)
	if image != "example/app:new" {
		t.Fatalf("promoted image = %q", image)
	}

	if err := controller.StartRolling(ctxBg, RollingRequest{
		Workload: workload, Revision: "example/app:roll", FromRevision: "example/app:new",
		MaxSurge: "25%", MaxUnavailable: "0",
	}); err != nil {
		t.Fatal(err)
	}
	status, err := controller.GetRolling(ctxBg, RollingRequest{
		Workload: workload, Revision: "example/app:roll", FromRevision: "example/app:new",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !status.Healthy || status.Total != 2 {
		t.Fatalf("rolling status = %+v", status)
	}
	if err := controller.RollbackRolling(ctxBg, RollingRequest{
		Workload: workload, Revision: "example/app:roll", FromRevision: "example/app:new",
	}); err != nil {
		t.Fatal(err)
	}
	image, _ = controller.CurrentRevision(ctxBg, workload)
	if image != "example/app:new" {
		t.Fatalf("rollback image = %q", image)
	}

	if err := controller.DestroyTrack(ctxBg, TrackRequest{Track: "canary", Workload: workload}); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.Client.Resource(deploymentsGVR).Namespace("default").Get(ctxBg, "checkout-canary", metav1.GetOptions{}); err == nil {
		t.Fatal("track deployment still exists")
	}
}
