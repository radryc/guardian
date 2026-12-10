package rollout

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

var (
	deploymentsGVR = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
	servicesGVR    = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "services"}
)

const (
	trackLabel    = "guardian.rollout.track"
	revisionLabel = "guardian.rollout.revision"
)

// KubernetesWorkloads provisions sibling Deployments/Services for rollout
// tracks and drives provider-native rolling updates on the baseline Deployment.
type KubernetesWorkloads struct {
	client dynamic.Interface
}

// NewKubernetesWorkloads creates a Kubernetes workload controller.
func NewKubernetesWorkloads(client dynamic.Interface) (*KubernetesWorkloads, error) {
	if client == nil {
		return nil, fmt.Errorf("rollout: dynamic client is required")
	}
	return &KubernetesWorkloads{client: client}, nil
}

// CurrentRevision implements WorkloadController.
func (k *KubernetesWorkloads) CurrentRevision(ctx context.Context, workload Workload) (string, error) {
	deployment, err := k.getDeployment(ctx, workload.Namespace, workload.Deployment)
	if err != nil {
		return "", err
	}
	return containerImage(deployment, workload.Container), nil
}

// ProvisionTrack implements WorkloadController.
func (k *KubernetesWorkloads) ProvisionTrack(ctx context.Context, req TrackRequest) (Track, error) {
	if req.Workload.Namespace == "" || req.Workload.Deployment == "" {
		return Track{}, fmt.Errorf("rollout: workload namespace and deployment are required")
	}
	baseline, err := k.getDeployment(ctx, req.Workload.Namespace, req.Workload.Deployment)
	if err != nil {
		return Track{}, err
	}
	name := trackResourceName(req.Workload.Deployment, req.Track)
	labels := cloneStringMap(nestedStringMap(baseline.Object, "spec", "template", "metadata", "labels"))
	labels[trackLabel] = req.Track
	// Keep the conventional `track` label aligned with the control label so
	// Doctor queries and human operators see the right revision track. The
	// baseline Deployment carries track=baseline (or track=blue).
	labels["track"] = req.Track
	labels[revisionLabel] = labelValue(req.Revision)
	selector := cloneStringMap(nestedStringMap(baseline.Object, "spec", "selector", "matchLabels"))
	selector[trackLabel] = req.Track
	selector["track"] = req.Track

	track := runtime.DeepCopyJSON(baseline.Object)
	track["metadata"] = map[string]any{
		"name":      name,
		"namespace": req.Workload.Namespace,
		"labels":    toAnyMap(labels),
	}
	if err := unstructured.SetNestedMap(track, toAnyMap(labels), "spec", "template", "metadata", "labels"); err != nil {
		return Track{}, err
	}
	if err := unstructured.SetNestedMap(track, toAnyMap(selector), "spec", "selector", "matchLabels"); err != nil {
		return Track{}, err
	}
	replicas := int64(req.Replicas)
	if replicas <= 0 {
		replicas = 1
	}
	unstructured.SetNestedField(track, replicas, "spec", "replicas")
	trackObject := &unstructured.Unstructured{Object: track}
	if err := setContainerImage(trackObject, req.Workload.Container, req.Revision); err != nil {
		return Track{}, err
	}
	if err := setTrackResourceAttribute(trackObject, req.Workload.Container, req.Track); err != nil {
		return Track{}, err
	}
	// A track Deployment must not adopt the baseline's rollout history/status.
	delete(track, "status")

	resource := k.client.Resource(deploymentsGVR).Namespace(req.Workload.Namespace)
	existing, err := resource.Get(ctx, name, metav1.GetOptions{})
	if err == nil {
		track["metadata"].(map[string]any)["resourceVersion"] = existing.GetResourceVersion()
		_, err = resource.Update(ctx, &unstructured.Unstructured{Object: track}, metav1.UpdateOptions{})
	} else if apierrors.IsNotFound(err) {
		_, err = resource.Create(ctx, &unstructured.Unstructured{Object: track}, metav1.CreateOptions{})
	}
	if err != nil {
		return Track{}, fmt.Errorf("rollout: apply track deployment %s: %w", name, err)
	}

	serviceName := serviceAlias(req)
	targetPort := req.Workload.Port
	if targetPort == 0 {
		targetPort = firstContainerPort(baseline, req.Workload.Container)
	}
	if targetPort == 0 {
		targetPort = 8080
	}
	servicePort := req.Workload.ServicePort
	if servicePort == 0 {
		servicePort = 80
	}
	service := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "Service",
		"metadata": map[string]any{
			"name":      serviceName,
			"namespace": req.Workload.Namespace,
			"labels":    toAnyMap(labels),
		},
		"spec": map[string]any{
			"selector": toAnyMap(selector),
			"ports": []any{map[string]any{
				"name":       "http",
				"port":       int64(servicePort),
				"targetPort": int64(targetPort),
				"protocol":   "TCP",
			}},
		},
	}}
	svcResource := k.client.Resource(servicesGVR).Namespace(req.Workload.Namespace)
	svcExisting, svcErr := svcResource.Get(ctx, serviceName, metav1.GetOptions{})
	if svcErr == nil {
		service.SetResourceVersion(svcExisting.GetResourceVersion())
		_, svcErr = svcResource.Update(ctx, service, metav1.UpdateOptions{})
	} else if apierrors.IsNotFound(svcErr) {
		_, svcErr = svcResource.Create(ctx, service, metav1.CreateOptions{})
	}
	if svcErr != nil {
		return Track{}, fmt.Errorf("rollout: apply track service %s: %w", serviceName, svcErr)
	}

	return k.trackStatus(ctx, req, name, serviceName, req.Revision)
}

// GetTrack implements WorkloadController.
func (k *KubernetesWorkloads) GetTrack(ctx context.Context, req TrackRequest) (Track, error) {
	name := trackResourceName(req.Workload.Deployment, req.Track)
	return k.trackStatus(ctx, req, name, serviceAlias(req), req.Revision)
}

func (k *KubernetesWorkloads) trackStatus(ctx context.Context, req TrackRequest, deploymentName, serviceName, revision string) (Track, error) {
	deployment, err := k.getDeployment(ctx, req.Workload.Namespace, deploymentName)
	if err != nil {
		return Track{}, err
	}
	replicas := int(nestedInt(deployment.Object, "spec", "replicas"))
	ready := int(nestedInt(deployment.Object, "status", "availableReplicas"))
	return Track{
		Name:          req.Track,
		Revision:      revision,
		Deployment:    deploymentName,
		Service:       serviceName,
		Replicas:      replicas,
		ReadyReplicas: ready,
		Ready:         replicas > 0 && ready >= replicas,
	}, nil
}

// Promote implements WorkloadController.
func (k *KubernetesWorkloads) Promote(ctx context.Context, req PromoteRequest) error {
	deployment, err := k.getDeployment(ctx, req.Workload.Namespace, req.Workload.Deployment)
	if err != nil {
		return err
	}
	if err := setContainerImage(deployment, req.Workload.Container, req.From.Revision); err != nil {
		return err
	}
	labels := nestedStringMap(deployment.Object, "spec", "template", "metadata", "labels")
	delete(labels, trackLabel)
	delete(labels, revisionLabel)
	if err := unstructured.SetNestedMap(deployment.Object, toAnyMap(labels), "spec", "template", "metadata", "labels"); err != nil {
		return err
	}
	_, err = k.client.Resource(deploymentsGVR).Namespace(req.Workload.Namespace).Update(ctx, deployment, metav1.UpdateOptions{})
	return err
}

// DestroyTrack implements WorkloadController.
func (k *KubernetesWorkloads) DestroyTrack(ctx context.Context, req TrackRequest) error {
	name := trackResourceName(req.Workload.Deployment, req.Track)
	if err := k.client.Resource(deploymentsGVR).Namespace(req.Workload.Namespace).Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	// Keep the stable Service alias. It is referenced by the Gateway route
	// even at weight 0, so deleting it would leave the route in
	// ResolvedRefs=False. The Service has no endpoints until a new track is
	// provisioned.
	return nil
}

// StartRolling implements WorkloadController by updating the baseline image;
// Kubernetes performs the rolling update.
func (k *KubernetesWorkloads) StartRolling(ctx context.Context, req RollingRequest) error {
	deployment, err := k.getDeployment(ctx, req.Workload.Namespace, req.Workload.Deployment)
	if err != nil {
		return err
	}
	if err := setContainerImage(deployment, req.Workload.Container, req.Revision); err != nil {
		return err
	}
	if req.MaxSurge != "" || req.MaxUnavailable != "" {
		rolling := map[string]any{}
		if req.MaxSurge != "" {
			rolling["maxSurge"] = surgeValue(req.MaxSurge)
		}
		if req.MaxUnavailable != "" {
			rolling["maxUnavailable"] = surgeValue(req.MaxUnavailable)
		}
		_ = unstructured.SetNestedMap(deployment.Object, rolling, "spec", "strategy", "rollingUpdate")
		_ = unstructured.SetNestedField(deployment.Object, "RollingUpdate", "spec", "strategy", "type")
	}
	if strings.EqualFold(strings.TrimSpace(req.Mode), "guarded") {
		_ = unstructured.SetNestedField(deployment.Object, true, "spec", "paused")
	}
	_, err = k.client.Resource(deploymentsGVR).Namespace(req.Workload.Namespace).Update(ctx, deployment, metav1.UpdateOptions{})
	return err
}

// PauseRolling pauses the Deployment so the guarded controller can gate the
// next wave.
func (k *KubernetesWorkloads) PauseRolling(ctx context.Context, req RollingRequest) error {
	return k.setRollingPaused(ctx, req, true)
}

// ResumeRolling releases one guarded wave.
func (k *KubernetesWorkloads) ResumeRolling(ctx context.Context, req RollingRequest) error {
	return k.setRollingPaused(ctx, req, false)
}

func (k *KubernetesWorkloads) setRollingPaused(ctx context.Context, req RollingRequest, paused bool) error {
	deployment, err := k.getDeployment(ctx, req.Workload.Namespace, req.Workload.Deployment)
	if err != nil {
		return err
	}
	if err := unstructured.SetNestedField(deployment.Object, paused, "spec", "paused"); err != nil {
		return err
	}
	_, err = k.client.Resource(deploymentsGVR).Namespace(req.Workload.Namespace).Update(ctx, deployment, metav1.UpdateOptions{})
	return err
}

// GetRolling implements WorkloadController.
func (k *KubernetesWorkloads) GetRolling(ctx context.Context, req RollingRequest) (RollingStatus, error) {
	deployment, err := k.getDeployment(ctx, req.Workload.Namespace, req.Workload.Deployment)
	if err != nil {
		return RollingStatus{}, err
	}
	replicas := int(nestedInt(deployment.Object, "spec", "replicas"))
	updated := int(nestedInt(deployment.Object, "status", "updatedReplicas"))
	available := int(nestedInt(deployment.Object, "status", "availableReplicas"))
	unavailable := int(nestedInt(deployment.Object, "status", "unavailableReplicas"))
	image := containerImage(deployment, req.Workload.Container)
	healthy := image == req.Revision && replicas > 0 && updated >= replicas && available >= replicas && unavailable == 0
	remaining := 0
	if !healthy {
		batch := req.BatchSize
		if batch <= 0 {
			batch = 1
		}
		remaining = (replicas - updated + batch - 1) / batch
		if remaining < 1 {
			remaining = 1
		}
	}
	return RollingStatus{
		Ready:            available,
		Updated:          updated,
		Total:            replicas,
		BatchesRemaining: remaining,
		Healthy:          healthy,
		Message:          fmt.Sprintf("image=%s available=%d/%d unavailable=%d", image, available, replicas, unavailable),
	}, nil
}

// RollbackRolling implements WorkloadController.
func (k *KubernetesWorkloads) RollbackRolling(ctx context.Context, req RollingRequest) error {
	deployment, err := k.getDeployment(ctx, req.Workload.Namespace, req.Workload.Deployment)
	if err != nil {
		return err
	}
	if err := setContainerImage(deployment, req.Workload.Container, req.FromRevision); err != nil {
		return err
	}
	// A guarded rollback must release the paused Deployment.
	_ = unstructured.SetNestedField(deployment.Object, false, "spec", "paused")
	_, err = k.client.Resource(deploymentsGVR).Namespace(req.Workload.Namespace).Update(ctx, deployment, metav1.UpdateOptions{})
	return err
}

func (k *KubernetesWorkloads) getDeployment(ctx context.Context, namespace, name string) (*unstructured.Unstructured, error) {
	deployment, err := k.client.Resource(deploymentsGVR).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, fmt.Errorf("%w: deployment %s/%s", ErrWorkloadNotFound, namespace, name)
		}
		return nil, err
	}
	return deployment, nil
}

func containerImage(deployment *unstructured.Unstructured, containerName string) string {
	containers, found, _ := unstructured.NestedSlice(deployment.Object, "spec", "template", "spec", "containers")
	if !found {
		return ""
	}
	for _, item := range containers {
		container, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := container["name"].(string)
		if containerName != "" && name != containerName {
			continue
		}
		image, _ := container["image"].(string)
		return image
	}
	return ""
}

func setContainerImage(deployment *unstructured.Unstructured, containerName, image string) error {
	containers, found, _ := unstructured.NestedSlice(deployment.Object, "spec", "template", "spec", "containers")
	if !found || len(containers) == 0 {
		return fmt.Errorf("rollout: deployment has no containers")
	}
	foundContainer := false
	for i, item := range containers {
		container, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := container["name"].(string)
		if containerName != "" && name != containerName {
			continue
		}
		container["image"] = image
		containers[i] = container
		foundContainer = true
		if containerName != "" {
			break
		}
	}
	if !foundContainer {
		return fmt.Errorf("rollout: container %q not found", containerName)
	}
	return unstructured.SetNestedSlice(deployment.Object, containers, "spec", "template", "spec", "containers")
}

// setTrackResourceAttribute adds track=<name> to the pod's
// OTEL_RESOURCE_ATTRIBUTES so metrics from baseline and candidate pods carry
// distinct track labels. This is what the Doctor analyzer queries select on.
func setTrackResourceAttribute(deployment *unstructured.Unstructured, containerName, track string) error {
	containers, found, _ := unstructured.NestedSlice(deployment.Object, "spec", "template", "spec", "containers")
	if !found || len(containers) == 0 {
		return nil
	}
	for i, item := range containers {
		container, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := container["name"].(string)
		if containerName != "" && name != containerName {
			continue
		}
		envs, _, _ := unstructured.NestedSlice(container, "env")
		foundEnv := false
		for j, raw := range envs {
			env, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if envName, _ := env["name"].(string); envName != "OTEL_RESOURCE_ATTRIBUTES" {
				continue
			}
			value, _ := env["value"].(string)
			env["value"] = upsertTrackAttribute(value, track)
			envs[j] = env
			foundEnv = true
			break
		}
		if !foundEnv {
			envs = append(envs, map[string]any{"name": "OTEL_RESOURCE_ATTRIBUTES", "value": "track=" + track})
		}
		if err := unstructured.SetNestedSlice(container, envs, "env"); err != nil {
			return err
		}
		containers[i] = container
	}
	return unstructured.SetNestedSlice(deployment.Object, containers, "spec", "template", "spec", "containers")
}

func upsertTrackAttribute(raw, track string) string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts)+1)
	replaced := false
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, _, _ := strings.Cut(part, "=")
		if strings.TrimSpace(key) == "track" {
			out = append(out, "track="+track)
			replaced = true
			continue
		}
		out = append(out, part)
	}
	if !replaced {
		out = append(out, "track="+track)
	}
	return strings.Join(out, ",")
}

func firstContainerPort(deployment *unstructured.Unstructured, containerName string) int32 {
	containers, _, _ := unstructured.NestedSlice(deployment.Object, "spec", "template", "spec", "containers")
	for _, item := range containers {
		container, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := container["name"].(string)
		if containerName != "" && name != containerName {
			continue
		}
		ports, _, _ := unstructured.NestedSlice(container, "ports")
		for _, rawPort := range ports {
			port, ok := rawPort.(map[string]any)
			if !ok {
				continue
			}
			if value, ok := port["containerPort"].(int64); ok {
				return int32(value)
			}
		}
	}
	return 0
}

func serviceAlias(req TrackRequest) string {
	if req.Asset != "" {
		return req.Asset + "-" + req.Track
	}
	return trackResourceName(req.Workload.Deployment, req.Track)
}

func trackResourceName(baseline, track string) string {
	name := baseline + "-" + track
	if len(name) <= 63 {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	suffix := fmt.Sprintf("-%x", sum[:4])
	keep := 63 - len(suffix)
	if keep < 1 {
		keep = 1
	}
	return strings.TrimRight(name[:keep], "-") + suffix
}

func labelValue(value string) string {
	replacer := strings.NewReplacer(":", "-", "/", "-", "@", "-", " ", "-")
	value = replacer.Replace(value)
	if len(value) > 63 {
		value = value[:63]
	}
	return strings.Trim(value, "-")
}

func surgeValue(raw string) any {
	raw = strings.TrimSpace(raw)
	if strings.HasSuffix(raw, "%") {
		return raw
	}
	var value int64
	if _, err := fmt.Sscanf(raw, "%d", &value); err == nil {
		return value
	}
	return raw
}

func nestedInt(obj map[string]any, fields ...string) int64 {
	value, found, _ := unstructured.NestedInt64(obj, fields...)
	if found {
		return value
	}
	return 0
}

func nestedStringMap(obj map[string]any, fields ...string) map[string]string {
	value, found, _ := unstructured.NestedStringMap(obj, fields...)
	if !found {
		return map[string]string{}
	}
	return value
}

func toAnyMap(values map[string]string) map[string]any {
	out := make(map[string]any, len(values))
	for k, v := range values {
		out[k] = v
	}
	return out
}

func cloneStringMap(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for k, v := range values {
		out[k] = v
	}
	return out
}
