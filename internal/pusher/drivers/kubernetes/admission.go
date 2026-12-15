package kubernetesdriver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// CheckAdmission performs server-side apply dry-runs for every rendered object.
// The API server still runs validating admission webhooks (Kyverno/Gatekeeper),
// so policy denials fail CHECK/APPLY before Guardian mutates the cluster.
func (c *ClientBackend) CheckAdmission(ctx context.Context, namespace string, manifest []byte) error {
	if c == nil || c.client == nil {
		return fmt.Errorf("admission dry-run client is unavailable")
	}
	objects, err := parseManifestObjects(string(manifest))
	if err != nil {
		return err
	}
	defaultNamespace := strings.TrimSpace(namespace)
	if defaultNamespace == "" {
		defaultNamespace = "default"
	}
	missingNamespaces := map[string]bool{}
	namespaceExists := func(ns string) bool {
		if ns == "" {
			return true
		}
		if _, checked := missingNamespaces[ns]; checked {
			return false
		}
		if _, err := c.client.Resource(namespacesGVR).Get(ctx, ns, metav1.GetOptions{}); err != nil {
			if apierrors.IsNotFound(err) {
				missingNamespaces[ns] = true
				return false
			}
		}
		return true
	}
	for _, object := range objects {
		gvk := object.GroupVersionKind()
		mapping, err := c.mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
		if err != nil {
			// A resource whose CRD is installed by this same release (or a CRD
			// itself not yet discoverable) is validated by APPLY after CRD
			// creation. Built-in resources must resolve.
			if meta.IsNoMatchError(err) || strings.EqualFold(gvk.Kind, "CustomResourceDefinition") {
				continue
			}
			return fmt.Errorf("resolve %s for admission dry-run: %w", gvk.String(), err)
		}
		objectNamespace := strings.TrimSpace(object.GetNamespace())
		if objectNamespace == "" && mapping.Scope.Name() == meta.RESTScopeNameNamespace {
			objectNamespace = defaultNamespace
		}
		if mapping.Scope.Name() == meta.RESTScopeNameNamespace && !namespaceExists(objectNamespace) {
			// The namespace may be created by this release (Helm CreateNamespace)
			// or by an earlier asset. Its admission is validated when APPLY
			// creates it; there is no namespace context for server dry-run yet.
			continue
		}
		resource := c.client.Resource(mapping.Resource)
		patchData, err := json.Marshal(object.Object)
		if err != nil {
			return fmt.Errorf("encode %s %s for admission dry-run: %w", gvk.Kind, object.GetName(), err)
		}
		force := true
		options := metav1.PatchOptions{
			FieldManager: "guardian-check",
			Force:        &force,
			DryRun:       []string{metav1.DryRunAll},
		}
		var patchErr error
		if mapping.Scope.Name() == meta.RESTScopeNameNamespace {
			_, patchErr = resource.Namespace(objectNamespace).Patch(ctx, object.GetName(), types.ApplyPatchType, patchData, options)
		} else {
			_, patchErr = resource.Patch(ctx, object.GetName(), types.ApplyPatchType, patchData, options)
		}
		if patchErr != nil {
			label := objectLabel(gvk, objectNamespace, object.GetName())
			return fmt.Errorf("%s admission denied: %w", label, patchErr)
		}
	}
	return nil
}

// CheckAdmission performs kubectl server-side dry-run for the CLI backend.
func (b *CLIBackend) CheckAdmission(ctx context.Context, namespace string, manifest []byte) error {
	if b == nil {
		return fmt.Errorf("admission dry-run backend is unavailable")
	}
	namespace = strings.TrimSpace(namespace)
	if namespace != "" {
		if _, err := b.run(ctx, append(b.baseArgs(), "get", "namespace", namespace)...); err != nil {
			// Namespace may be created by this release; dry-run cannot run
			// namespaced admission without a namespace context.
			return nil
		}
	}
	args := append(b.baseArgs(), "apply", "--dry-run=server", "-f", "-")
	if namespace != "" {
		args = append(args, "-n", namespace)
	}
	if _, err := b.runWithInput(ctx, manifest, args...); err != nil {
		return fmt.Errorf("admission dry-run: %w", err)
	}
	return nil
}
