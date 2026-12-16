package kubernetesdriver

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"helm.sh/helm/v3/pkg/action"
	"helm.sh/helm/v3/pkg/chart"
	"helm.sh/helm/v3/pkg/chart/loader"
	"helm.sh/helm/v3/pkg/chartutil"
	"helm.sh/helm/v3/pkg/cli"
	"helm.sh/helm/v3/pkg/downloader"
	"helm.sh/helm/v3/pkg/engine"
	"helm.sh/helm/v3/pkg/getter"
	"helm.sh/helm/v3/pkg/registry"
	"helm.sh/helm/v3/pkg/release"
	"helm.sh/helm/v3/pkg/releaseutil"
	"helm.sh/helm/v3/pkg/repo"
	helmstorage "helm.sh/helm/v3/pkg/storage/driver"
	apiextv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apiextclient "k8s.io/apiextensions-apiserver/pkg/client/clientset/clientset"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/discovery"
	cachedmemory "k8s.io/client-go/discovery/cached/memory"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/restmapper"
	"k8s.io/client-go/tools/clientcmd"
	syaml "sigs.k8s.io/yaml"
)

// helmRESTClientGetter adapts a resolved rest.Config to the Helm CLI
// RESTClientGetter interface without shelling out or reading a second config.
type helmRESTClientGetter struct {
	cfg *rest.Config
	raw clientcmd.ClientConfig
}

func newHelmRESTClientGetter(cfg *rest.Config) *helmRESTClientGetter {
	raw := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(),
		&clientcmd.ConfigOverrides{},
	)
	return &helmRESTClientGetter{cfg: rest.CopyConfig(cfg), raw: raw}
}

func (g *helmRESTClientGetter) ToRESTConfig() (*rest.Config, error) {
	if g == nil || g.cfg == nil {
		return nil, fmt.Errorf("helm: rest config is unavailable")
	}
	cfg := rest.CopyConfig(g.cfg)
	if cfg.QPS == 0 {
		cfg.QPS = 50
		cfg.Burst = 100
	}
	return cfg, nil
}

func (g *helmRESTClientGetter) ToDiscoveryClient() (discovery.CachedDiscoveryInterface, error) {
	cfg, err := g.ToRESTConfig()
	if err != nil {
		return nil, err
	}
	dc, err := discovery.NewDiscoveryClientForConfig(cfg)
	if err != nil {
		return nil, err
	}
	return cachedmemory.NewMemCacheClient(dc), nil
}

func (g *helmRESTClientGetter) ToRESTMapper() (meta.RESTMapper, error) {
	dc, err := g.ToDiscoveryClient()
	if err != nil {
		return nil, err
	}
	return restmapper.NewDeferredDiscoveryRESTMapper(dc), nil
}

func (g *helmRESTClientGetter) ToRawKubeConfigLoader() clientcmd.ClientConfig {
	if g != nil && g.raw != nil {
		return g.raw
	}
	return clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(),
		&clientcmd.ConfigOverrides{},
	)
}

type helmClientConfig = clientcmd.ClientConfig

type helmNamespaceClientConfig struct {
	helmClientConfig
	namespace string
}

func (c helmNamespaceClientConfig) Namespace() (string, bool, error) {
	if strings.TrimSpace(c.namespace) == "" {
		return c.helmClientConfig.Namespace()
	}
	return c.namespace, false, nil
}

func (g *helmRESTClientGetter) forNamespace(namespace string) *helmRESTClientGetter {
	if g == nil {
		return nil
	}
	clone := *g
	if strings.TrimSpace(namespace) != "" {
		clone.raw = helmNamespaceClientConfig{helmClientConfig: g.ToRawKubeConfigLoader(), namespace: namespace}
	}
	return &clone
}

// SDKHelmEngine implements HelmEngine with the Helm Go SDK. It never shells
// out to the helm CLI.
type SDKHelmEngine struct {
	restConfig           *rest.Config
	getter               *helmRESTClientGetter
	capabilitiesOverride *chartutil.Capabilities
}

var _ HelmEngine = (*SDKHelmEngine)(nil)

// NewSDKHelmEngine creates a Helm engine bound to a Kubernetes rest.Config.
func NewSDKHelmEngine(cfg *rest.Config) (*SDKHelmEngine, error) {
	if cfg == nil {
		return nil, fmt.Errorf("helm: kubernetes rest config is required")
	}
	copied := rest.CopyConfig(cfg)
	if copied.QPS == 0 {
		copied.QPS = 50
		copied.Burst = 100
	}
	return &SDKHelmEngine{
		restConfig: copied,
		getter:     newHelmRESTClientGetter(copied),
	}, nil
}

func (e *SDKHelmEngine) actionConfig(namespace string) (*action.Configuration, error) {
	cfg := &action.Configuration{}
	noopLog := func(string, ...interface{}) {}
	if err := cfg.Init(e.getter.forNamespace(namespace), namespace, "secret", noopLog); err != nil {
		return nil, fmt.Errorf("init helm action configuration: %w", err)
	}
	if rc, err := registry.NewClient(registry.ClientOptWriter(io.Discard)); err == nil {
		cfg.RegistryClient = rc
	}
	return cfg, nil
}

func (e *SDKHelmEngine) loadChart(ctx context.Context, req HelmRenderRequest) (*chart.Chart, error) {
	if len(req.ChartData) > 0 {
		chrt, err := loader.LoadArchive(bytes.NewReader(req.ChartData))
		if err != nil {
			return nil, fmt.Errorf("load chart payload: %w", err)
		}
		return chrt, nil
	}
	path := strings.TrimSpace(req.Chart.Path)
	ociRef := strings.TrimSpace(req.Chart.OCI)
	repoURL := strings.TrimSpace(req.Chart.Repo)
	name := strings.TrimSpace(req.Chart.Name)
	version := strings.TrimSpace(req.Chart.Version)
	if path == "" && ociRef == "" && repoURL == "" {
		return nil, fmt.Errorf("chart source is required")
	}

	tmp, err := os.MkdirTemp("", "guardian-helm-*")
	if err != nil {
		return nil, fmt.Errorf("create helm temp dir: %w", err)
	}
	defer os.RemoveAll(tmp)
	settings := cli.New()
	settings.RepositoryConfig = filepath.Join(tmp, "repositories.yaml")
	settings.RepositoryCache = filepath.Join(tmp, "repository-cache")
	settings.RegistryConfig = filepath.Join(tmp, "registry.json")
	getters := getter.All(settings)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	downloadOpts := []getter.Option{
		getter.WithTimeout(15 * time.Second),
	}
	dl := downloader.ChartDownloader{
		Out:              io.Discard,
		Getters:          getters,
		Options:          downloadOpts,
		RepositoryConfig: settings.RepositoryConfig,
		RepositoryCache:  settings.RepositoryCache,
	}
	if rc, err := registry.NewClient(
		registry.ClientOptWriter(io.Discard),
		registry.ClientOptCredentialsFile(settings.RegistryConfig),
	); err == nil {
		dl.RegistryClient = rc
		dl.Options = append(dl.Options, getter.WithRegistryClient(rc))
	}

	var chartPath string
	switch {
	case ociRef != "":
		if dl.RegistryClient == nil {
			return nil, fmt.Errorf("helm registry client is unavailable")
		}
		path, _, err := dl.DownloadTo(ociRef, version, settings.RepositoryCache)
		if err != nil {
			return nil, fmt.Errorf("download OCI chart %s: %w", ociRef, err)
		}
		chartPath = path
	case repoURL != "":
		chartURL, err := repo.FindChartInAuthAndTLSAndPassRepoURL(
			repoURL, "", "", name, version, "", "", "", false, false, getters,
		)
		if err != nil {
			return nil, fmt.Errorf("resolve chart %s from %s: %w", name, repoURL, err)
		}
		path, _, err := dl.DownloadTo(chartURL, version, settings.RepositoryCache)
		if err != nil {
			return nil, fmt.Errorf("download chart %s: %w", chartURL, err)
		}
		chartPath = path
	default:
		return nil, fmt.Errorf("chart payload is empty")
	}
	chrt, err := loader.Load(chartPath)
	if err != nil {
		return nil, fmt.Errorf("load chart %s: %w", chartPath, err)
	}
	return chrt, nil
}

func (e *SDKHelmEngine) capabilities(ctx context.Context) (*chartutil.Capabilities, error) {
	if e == nil {
		return nil, fmt.Errorf("helm: capabilities unavailable")
	}
	if e.capabilitiesOverride != nil {
		return e.capabilitiesOverride.Copy(), nil
	}
	if e.getter == nil {
		return nil, fmt.Errorf("helm: capabilities unavailable")
	}
	dc, err := e.getter.ToDiscoveryClient()
	if err != nil {
		return nil, fmt.Errorf("helm discovery client: %w", err)
	}
	dc.Invalidate()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	sv, err := dc.ServerVersion()
	if err != nil {
		return nil, fmt.Errorf("helm cluster version: %w", err)
	}
	caps := &chartutil.Capabilities{
		KubeVersion: chartutil.KubeVersion{
			Version: sv.GitVersion,
			Major:   sv.Major,
			Minor:   sv.Minor,
		},
		HelmVersion: chartutil.DefaultCapabilities.HelmVersion,
	}
	apiVersions, err := action.GetVersionSet(dc)
	if err != nil && !discovery.IsGroupDiscoveryFailedError(err) {
		return nil, fmt.Errorf("helm discovery API versions: %w", err)
	}
	if apiVersions == nil {
		apiVersions = chartutil.DefaultVersionSet
	}
	caps.APIVersions = apiVersions
	return caps, nil
}

func (e *SDKHelmEngine) renderChart(ctx context.Context, req HelmRenderRequest) (HelmRenderResult, *chart.Chart, error) {
	if err := ctx.Err(); err != nil {
		return HelmRenderResult{}, nil, err
	}
	chrt, err := e.loadChart(ctx, req)
	if err != nil {
		return HelmRenderResult{}, nil, err
	}
	caps, err := e.capabilities(ctx)
	if err != nil {
		return HelmRenderResult{}, chrt, err
	}
	if err := chartutil.ProcessDependenciesWithMerge(chrt, req.Values); err != nil {
		return HelmRenderResult{}, chrt, err
	}
	options := chartutil.ReleaseOptions{
		Name:      req.ReleaseName,
		Namespace: req.Namespace,
		Revision:  1,
		IsInstall: true,
		IsUpgrade: false,
	}
	renderValues, err := chartutil.ToRenderValuesWithSchemaValidation(chrt, req.Values, options, caps, false)
	if err != nil {
		return HelmRenderResult{}, chrt, fmt.Errorf("helm values/schema validation: %w", err)
	}
	files, err := engine.Render(chrt, renderValues)
	if err != nil {
		return HelmRenderResult{}, chrt, fmt.Errorf("helm render: %w", err)
	}
	for name := range files {
		if strings.HasSuffix(name, "NOTES.txt") {
			delete(files, name)
		}
	}
	hooks, manifests, err := releaseutil.SortManifests(files, nil, releaseutil.InstallOrder)
	if err != nil {
		return HelmRenderResult{}, chrt, fmt.Errorf("helm sort manifests: %w", err)
	}
	var manifest bytes.Buffer
	for _, item := range manifests {
		fmt.Fprintf(&manifest, "---\n# Source: %s\n%s\n", item.Name, item.Content)
	}
	manifestText := manifest.String()
	if req.AtlasManaged {
		if normalized, stripErr := normalizeAtlasManagedHelmManifest(manifestText, req.AtlasLabels); stripErr == nil {
			manifestText = normalized
		}
	}
	crds, err := chartCRDObjects(chrt)
	if err != nil {
		return HelmRenderResult{}, chrt, err
	}
	crdNames := make([]string, 0, len(crds))
	for _, crd := range crds {
		crdNames = append(crdNames, crd.Name)
	}
	result := HelmRenderResult{
		Manifest:     manifestText,
		ManifestHash: helmManifestHash(manifestText, crdNames),
		ChartName:    chrt.Name(),
		ChartVersion: chartMetadataVersion(chrt),
		Hooks:        helmHookMetadata(hooks),
		CRDs:         crdNames,
		ObjectCount:  len(manifests),
	}
	return result, chrt, nil
}

func chartMetadataVersion(chrt *chart.Chart) string {
	if chrt == nil || chrt.Metadata == nil {
		return ""
	}
	return chrt.Metadata.Version
}

func helmHookMetadata(hooks []*release.Hook) []HelmHook {
	if len(hooks) == 0 {
		return nil
	}
	out := make([]HelmHook, 0, len(hooks))
	for _, hook := range hooks {
		events := make([]string, 0, len(hook.Events))
		for _, event := range hook.Events {
			events = append(events, string(event))
		}
		out = append(out, HelmHook{
			Name:  hook.Name,
			Event: strings.Join(events, ","),
			Kind:  hook.Kind,
		})
	}
	return out
}

// normalizeAtlasManagedHelmManifest removes spec.replicas from workload objects
// so Guardian's Helm diff/hash ignores Atlas-owned live scaling, and merges
// Atlas ownership labels into metadata and pod templates.
func normalizeAtlasManagedHelmManifest(manifest string, labels map[string]string) (string, error) {
	objects, err := parseManifestObjects(manifest)
	if err != nil {
		return "", err
	}
	mergeLabels := func(obj *unstructured.Unstructured, path ...string) {
		if len(labels) == 0 {
			return
		}
		existing, _, _ := unstructured.NestedMap(obj.Object, path...)
		if existing == nil {
			existing = map[string]any{}
		}
		for k, v := range labels {
			existing[k] = v
		}
		_ = unstructured.SetNestedMap(obj.Object, existing, path...)
	}
	var out bytes.Buffer
	for _, obj := range objects {
		mergeLabels(obj, "metadata", "labels")
		switch obj.GetKind() {
		case "Deployment", "StatefulSet", "ReplicaSet", "ReplicationController", "DaemonSet", "Job":
			unstructured.RemoveNestedField(obj.Object, "spec", "replicas")
			mergeLabels(obj, "spec", "template", "metadata", "labels")
		case "CronJob":
			mergeLabels(obj, "spec", "jobTemplate", "spec", "template", "metadata", "labels")
		}
		data, err := syaml.Marshal(obj.Object)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&out, "---\n%s\n", data)
	}
	return out.String(), nil
}

// normalizeAtlasManagedK8sManifest removes workload spec.replicas and merges
// Atlas ownership labels into metadata and pod templates for raw Kubernetes
// manifests. resolveReplicas decides whether a workload keeps a bootstrap
// replica count on creation; returning keep=false omits spec.replicas so
// server-side apply preserves Atlas-owned live scaling.
func normalizeAtlasManagedK8sManifest(manifest string, labels map[string]string, resolveReplicas func(kind, namespace, name string, current any, has bool) (any, bool)) (string, error) {
	objects, err := parseManifestObjects(manifest)
	if err != nil {
		return "", err
	}
	mergeLabels := func(obj *unstructured.Unstructured, path ...string) {
		if len(labels) == 0 {
			return
		}
		existing, _, _ := unstructured.NestedMap(obj.Object, path...)
		if existing == nil {
			existing = map[string]any{}
		}
		for k, v := range labels {
			existing[k] = v
		}
		_ = unstructured.SetNestedMap(obj.Object, existing, path...)
	}
	var out bytes.Buffer
	for _, obj := range objects {
		mergeLabels(obj, "metadata", "labels")
		switch obj.GetKind() {
		case "Deployment", "StatefulSet", "ReplicaSet", "ReplicationController", "DaemonSet", "Job":
			current, has, _ := unstructured.NestedFieldNoCopy(obj.Object, "spec", "replicas")
			unstructured.RemoveNestedField(obj.Object, "spec", "replicas")
			if resolveReplicas != nil {
				if replicas, keep := resolveReplicas(obj.GetKind(), obj.GetNamespace(), obj.GetName(), current, has); keep {
					_ = unstructured.SetNestedField(obj.Object, replicas, "spec", "replicas")
				}
			}
			mergeLabels(obj, "spec", "template", "metadata", "labels")
		case "CronJob":
			mergeLabels(obj, "spec", "jobTemplate", "spec", "template", "metadata", "labels")
		}
		data, err := syaml.Marshal(obj.Object)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&out, "---\n%s\n", data)
	}
	return out.String(), nil
}

func helmManifestHash(manifest string, crdNames []string) string {
	sum := sha256.Sum256([]byte(manifest + "\n# crds: " + strings.Join(crdNames, ",")))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func (e *SDKHelmEngine) validateHookPolicy(rendered HelmRenderResult, req HelmRenderRequest) error {
	if !req.Hooks && len(rendered.Hooks) > 0 {
		names := make([]string, 0, len(rendered.Hooks))
		for _, hook := range rendered.Hooks {
			names = append(names, hook.Name)
		}
		return fmt.Errorf("chart declares Helm hooks (%s) but hooks=false", strings.Join(names, ", "))
	}
	return nil
}

func (e *SDKHelmEngine) Check(ctx context.Context, req HelmRenderRequest) (HelmRenderResult, error) {
	rendered, chrt, err := e.renderChart(ctx, req)
	if err != nil {
		return HelmRenderResult{}, err
	}
	if err := e.validateHookPolicy(rendered, req); err != nil {
		return HelmRenderResult{}, err
	}
	crds, err := chartCRDObjects(chrt)
	if err != nil {
		return HelmRenderResult{}, err
	}
	if helmCRDPolicyName(req.CRDs) == "skip" && len(crds) > 0 {
		client, err := apiextclient.NewForConfig(e.restConfig)
		if err != nil {
			return HelmRenderResult{}, fmt.Errorf("helm CRD client: %w", err)
		}
		crdClient := client.ApiextensionsV1().CustomResourceDefinitions()
		for _, item := range crds {
			if _, err := crdClient.Get(ctx, item.Name, metav1.GetOptions{}); err != nil {
				if apierrors.IsNotFound(err) {
					return HelmRenderResult{}, fmt.Errorf("chart CRD %s is not installed and crds=skip", item.Name)
				}
				return HelmRenderResult{}, fmt.Errorf("get helm CRD %s: %w", item.Name, err)
			}
		}
	}
	return rendered, nil
}

func helmCRDPolicyName(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "skip":
		return "skip"
	case "create":
		return "create"
	case "createreplace":
		return "createReplace"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func (e *SDKHelmEngine) Diff(ctx context.Context, req HelmRenderRequest, existing HelmReleaseResult, exists bool) (HelmDiffResult, error) {
	rendered, _, err := e.renderChart(ctx, req)
	if err != nil {
		return HelmDiffResult{}, err
	}
	if err := e.validateHookPolicy(rendered, req); err != nil {
		return HelmDiffResult{}, err
	}
	result := HelmDiffResult{
		Exists:       exists,
		Revision:     existing.Revision,
		Status:       existing.Status,
		ManifestHash: rendered.ManifestHash,
		ChartName:    rendered.ChartName,
		ChartVersion: rendered.ChartVersion,
	}
	addChange := func(message string) {
		for _, current := range result.Changes {
			if current == message {
				return
			}
		}
		result.Changes = append(result.Changes, message)
	}
	if !exists {
		addChange(fmt.Sprintf("release %s is not installed", req.ReleaseName))
	} else {
		if existing.ChartName != rendered.ChartName || existing.ChartVersion != rendered.ChartVersion {
			addChange(fmt.Sprintf("chart changed from %s@%s to %s@%s", existing.ChartName, existing.ChartVersion, rendered.ChartName, rendered.ChartVersion))
		}
		if existing.ManifestHash != rendered.ManifestHash {
			addChange(fmt.Sprintf("release %s manifest differs", req.ReleaseName))
		}
	}
	liveChanges, err := e.diffLiveObjects(ctx, rendered.Manifest, req.Namespace)
	if err != nil {
		return HelmDiffResult{}, err
	}
	for _, change := range liveChanges {
		addChange(change)
	}
	result.InSync = len(result.Changes) == 0
	return result, nil
}

func (e *SDKHelmEngine) diffLiveObjects(ctx context.Context, manifest, defaultNamespace string) ([]string, error) {
	objects, err := parseManifestObjects(manifest)
	if err != nil {
		return nil, err
	}
	if len(objects) == 0 {
		return nil, nil
	}
	mapper, err := e.getter.ToRESTMapper()
	if err != nil {
		return nil, err
	}
	dyn, err := dynamic.NewForConfig(e.restConfig)
	if err != nil {
		return nil, fmt.Errorf("helm live diff client: %w", err)
	}
	changes := make([]string, 0)
	for _, desired := range objects {
		gvk := desired.GroupVersionKind()
		mapping, err := mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
		if err != nil {
			return nil, fmt.Errorf("resolve live resource %s: %w", gvk.String(), err)
		}
		namespace := desired.GetNamespace()
		if namespace == "" {
			namespace = defaultNamespace
		}
		resource := dyn.Resource(mapping.Resource)
		var namespaced dynamic.ResourceInterface = resource
		if namespace != "" {
			namespaced = resource.Namespace(namespace)
		}
		name := desired.GetName()
		label := objectLabel(gvk, namespace, name)
		live, err := namespaced.Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			changes = append(changes, label+" is missing")
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("get live %s: %w", label, err)
		}
		desiredMap := normalizeJSONMap(desired.Object)
		liveMap := normalizeJSONMap(live.Object)
		if ok, path := desiredSubset(desiredMap, liveMap, ""); !ok {
			path = strings.TrimPrefix(path, ".")
			if path == "" {
				path = "root"
			}
			changes = append(changes, fmt.Sprintf("%s drifted at %s", label, path))
		}
	}
	return changes, nil
}

func objectLabel(gvk schema.GroupVersionKind, namespace, name string) string {
	if namespace != "" {
		return fmt.Sprintf("%s %s/%s", gvk.Kind, namespace, name)
	}
	return fmt.Sprintf("%s %s", gvk.Kind, name)
}

func parseManifestObjects(manifest string) ([]*unstructured.Unstructured, error) {
	decoder := utilyaml.NewYAMLOrJSONDecoder(bytes.NewReader([]byte(manifest)), 4096)
	var out []*unstructured.Unstructured
	for {
		var raw map[string]any
		err := decoder.Decode(&raw)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("decode rendered manifest: %w", err)
		}
		if len(raw) == 0 {
			continue
		}
		obj := &unstructured.Unstructured{Object: raw}
		if obj.GetAPIVersion() == "" || obj.GetKind() == "" {
			continue
		}
		if strings.EqualFold(obj.GetKind(), "List") {
			if items, ok := raw["items"].([]any); ok {
				for _, item := range items {
					if itemMap, ok := item.(map[string]any); ok {
						itemObj := &unstructured.Unstructured{Object: itemMap}
						if itemObj.GetAPIVersion() != "" && itemObj.GetKind() != "" && itemObj.GetName() != "" {
							out = append(out, itemObj)
						}
					}
				}
				continue
			}
		}
		if obj.GetName() == "" {
			continue
		}
		out = append(out, obj)
	}
	return out, nil
}

func normalizeJSONMap(in map[string]any) map[string]any {
	raw, err := json.Marshal(in)
	if err != nil {
		return in
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return in
	}
	return out
}

// desiredSubset reports whether all fields present in desired match live.
// Extra fields added by admission controllers, Helm metadata, or server-side
// defaults are ignored, while changes to desired fields count as drift.
func desiredSubset(desired, live any, path string) (bool, string) {
	switch d := desired.(type) {
	case map[string]any:
		l, ok := live.(map[string]any)
		if !ok {
			return false, path
		}
		keys := make([]string, 0, len(d))
		for key := range d {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			// Server-populated status is not desired state.
			if key == "status" && path == "" {
				continue
			}
			if key == "managedFields" && (path == ".metadata" || path == "metadata") {
				continue
			}
			lv, found := l[key]
			if !found {
				return false, path + "." + key
			}
			if ok, diffPath := desiredSubset(d[key], lv, path+"."+key); !ok {
				return false, diffPath
			}
		}
		return true, ""
	case []any:
		l, ok := live.([]any)
		if !ok {
			return false, path
		}
		if len(l) != len(d) {
			return false, path
		}
		for idx := range d {
			if ok, diffPath := desiredSubset(d[idx], l[idx], fmt.Sprintf("%s[%d]", path, idx)); !ok {
				return false, diffPath
			}
		}
		return true, ""
	default:
		return reflect.DeepEqual(desired, live), path
	}
}

func (e *SDKHelmEngine) Apply(ctx context.Context, req HelmApplyRequest) (HelmReleaseResult, error) {
	rendered, chrt, err := e.renderChart(ctx, req.HelmRenderRequest)
	if err != nil {
		return HelmReleaseResult{}, err
	}
	if err := e.validateHookPolicy(rendered, req.HelmRenderRequest); err != nil {
		return HelmReleaseResult{}, err
	}
	cfg, err := e.actionConfig(req.Namespace)
	if err != nil {
		return HelmReleaseResult{}, err
	}
	if req.MaxHistory > 0 {
		cfg.Releases.MaxHistory = req.MaxHistory
	}
	existing, exists, err := e.Get(ctx, req.Namespace, req.ReleaseName)
	if err != nil {
		return HelmReleaseResult{}, err
	}
	replace := false
	if exists && strings.EqualFold(existing.Status, "uninstalled") {
		exists = false
		replace = true
	}
	if exists {
		if req.Adopt {
			if existing.ChartName != rendered.ChartName || existing.ChartVersion != rendered.ChartVersion {
				return HelmReleaseResult{}, fmt.Errorf(
					"adoption refused for release %s: existing chart %s@%s does not match requested %s@%s",
					req.ReleaseName, existing.ChartName, existing.ChartVersion, rendered.ChartName, rendered.ChartVersion,
				)
			}
		} else if strings.TrimSpace(req.ManagedRelease) != req.ReleaseName {
			return HelmReleaseResult{}, fmt.Errorf(
				"release %s already exists; set adopt=true to take ownership after verifying chart/version",
				req.ReleaseName,
			)
		}
	}
	if err := e.syncChartCRDs(ctx, chrt, req.CRDs, req.Timeout); err != nil {
		return HelmReleaseResult{}, err
	}
	if exists {
		upgrade := action.NewUpgrade(cfg)
		upgrade.Namespace = req.Namespace
		upgrade.Atomic = req.Atomic
		upgrade.Wait = req.Wait
		upgrade.WaitForJobs = req.Wait
		upgrade.Timeout = req.Timeout
		upgrade.DisableHooks = !req.Hooks
		upgrade.MaxHistory = req.MaxHistory
		upgrade.ResetValues = true
		upgrade.SkipCRDs = true
		upgrade.Description = "Guardian helm upgrade"
		rel, err := upgrade.RunWithContext(ctx, req.ReleaseName, chrt, req.Values)
		if err != nil {
			return HelmReleaseResult{}, err
		}
		return helmReleaseResultFromRelease(rel, rendered), nil
	}
	install := action.NewInstall(cfg)
	install.ReleaseName = req.ReleaseName
	install.Namespace = req.Namespace
	install.Atomic = req.Atomic
	install.Wait = req.Wait
	install.WaitForJobs = req.Wait
	install.Timeout = req.Timeout
	install.DisableHooks = !req.Hooks
	install.SkipCRDs = true
	install.CreateNamespace = true
	install.Replace = replace
	install.Description = "Guardian helm install"
	rel, err := install.RunWithContext(ctx, chrt, req.Values)
	if err != nil {
		return HelmReleaseResult{}, err
	}
	return helmReleaseResultFromRelease(rel, rendered), nil
}

func helmReleaseResultFromRelease(rel *release.Release, rendered HelmRenderResult) HelmReleaseResult {
	result := HelmReleaseResult{
		ReleaseName:  rel.Name,
		Namespace:    rel.Namespace,
		Status:       string(rel.Info.Status),
		ManifestHash: rendered.ManifestHash,
		ChartName:    rendered.ChartName,
		ChartVersion: rendered.ChartVersion,
		Hooks:        rendered.Hooks,
	}
	if rel.Chart != nil && rel.Chart.Metadata != nil {
		result.ChartName = rel.Chart.Metadata.Name
		result.ChartVersion = rel.Chart.Metadata.Version
	}
	if rel.Version > 0 {
		result.Revision = rel.Version
	}
	if len(result.Hooks) == 0 {
		result.Hooks = helmHookMetadata(rel.Hooks)
	}
	return result
}

func (e *SDKHelmEngine) Get(ctx context.Context, namespace, releaseName string) (HelmReleaseResult, bool, error) {
	cfg, err := e.actionConfig(namespace)
	if err != nil {
		return HelmReleaseResult{}, false, err
	}
	get := action.NewGet(cfg)
	rel, err := get.Run(releaseName)
	if err != nil {
		if errors.Is(err, helmstorage.ErrReleaseNotFound) {
			return HelmReleaseResult{}, false, nil
		}
		if strings.Contains(strings.ToLower(err.Error()), "release: not found") {
			return HelmReleaseResult{}, false, nil
		}
		return HelmReleaseResult{}, false, err
	}
	result := HelmReleaseResult{
		ReleaseName:  rel.Name,
		Namespace:    rel.Namespace,
		Revision:     rel.Version,
		Status:       string(rel.Info.Status),
		ManifestHash: helmManifestHash(rel.Manifest, nil),
	}
	if rel.Chart != nil && rel.Chart.Metadata != nil {
		result.ChartName = rel.Chart.Metadata.Name
		result.ChartVersion = rel.Chart.Metadata.Version
	}
	return result, true, nil
}

func (e *SDKHelmEngine) Rollback(ctx context.Context, req HelmRollbackRequest) error {
	cfg, err := e.actionConfig(req.Namespace)
	if err != nil {
		return err
	}
	if req.MaxHistory > 0 {
		cfg.Releases.MaxHistory = req.MaxHistory
	}
	rollback := action.NewRollback(cfg)
	rollback.Version = req.Revision
	rollback.Timeout = req.Timeout
	rollback.Wait = req.Wait
	rollback.DisableHooks = !req.Hooks
	rollback.MaxHistory = req.MaxHistory
	return rollback.Run(req.ReleaseName)
}

func (e *SDKHelmEngine) Uninstall(ctx context.Context, req HelmUninstallRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cfg, err := e.actionConfig(req.Namespace)
	if err != nil {
		return err
	}
	uninstall := action.NewUninstall(cfg)
	uninstall.KeepHistory = req.KeepHistory
	uninstall.DisableHooks = !req.Hooks
	uninstall.Wait = req.Wait
	uninstall.Timeout = req.Timeout
	uninstall.IgnoreNotFound = true
	uninstall.Description = "Guardian helm uninstall"
	_, err = uninstall.Run(req.ReleaseName)
	return err
}

type chartCRD struct {
	Name  string
	Value apiextv1.CustomResourceDefinition
}

func chartCRDObjects(chrt *chart.Chart) ([]chartCRD, error) {
	if chrt == nil {
		return nil, nil
	}
	raw := chrt.CRDObjects()
	out := make([]chartCRD, 0, len(raw))
	for _, item := range raw {
		var crd apiextv1.CustomResourceDefinition
		if err := syaml.Unmarshal(item.File.Data, &crd); err != nil {
			return nil, fmt.Errorf("decode chart CRD %s: %w", item.Filename, err)
		}
		name := strings.TrimSpace(crd.Name)
		if name == "" {
			name = strings.TrimSpace(item.Name)
		}
		if name == "" {
			return nil, fmt.Errorf("chart CRD %s is missing metadata.name", item.Filename)
		}
		crd.Name = name
		out = append(out, chartCRD{Name: name, Value: crd})
	}
	return out, nil
}

func (e *SDKHelmEngine) syncChartCRDs(ctx context.Context, chrt *chart.Chart, policy string, timeout time.Duration) error {
	crds, err := chartCRDObjects(chrt)
	if err != nil {
		return err
	}
	if len(crds) == 0 {
		return nil
	}
	client, err := apiextclient.NewForConfig(e.restConfig)
	if err != nil {
		return fmt.Errorf("helm CRD client: %w", err)
	}
	crdClient := client.ApiextensionsV1().CustomResourceDefinitions()
	for _, item := range crds {
		existing, getErr := crdClient.Get(ctx, item.Name, metav1.GetOptions{})
		found := getErr == nil
		if getErr != nil && !apierrors.IsNotFound(getErr) {
			return fmt.Errorf("get helm CRD %s: %w", item.Name, getErr)
		}
		switch policy {
		case "skip":
			if !found {
				return fmt.Errorf("chart CRD %s is not installed and crds=skip", item.Name)
			}
			continue
		case "create":
			if found {
				continue
			}
			if _, err := crdClient.Create(ctx, &item.Value, metav1.CreateOptions{}); err != nil {
				if apierrors.IsAlreadyExists(err) {
					continue
				}
				return fmt.Errorf("create helm CRD %s: %w", item.Name, err)
			}
		case "createReplace":
			crd := item.Value.DeepCopy()
			if found {
				crd.ResourceVersion = existing.ResourceVersion
				if _, err := crdClient.Update(ctx, crd, metav1.UpdateOptions{}); err != nil {
					return fmt.Errorf("replace helm CRD %s: %w", item.Name, err)
				}
			} else if _, err := crdClient.Create(ctx, crd, metav1.CreateOptions{}); err != nil {
				if !apierrors.IsAlreadyExists(err) {
					return fmt.Errorf("create helm CRD %s: %w", item.Name, err)
				}
			}
		default:
			return fmt.Errorf("unsupported crds policy %q", policy)
		}
		if err := e.waitCRDEstablished(ctx, crdClient, item.Name, timeout); err != nil {
			return err
		}
	}
	return nil
}

func (e *SDKHelmEngine) waitCRDEstablished(ctx context.Context, client interface {
	Get(context.Context, string, metav1.GetOptions) (*apiextv1.CustomResourceDefinition, error)
}, name string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = defaultHelmTimeout
	}
	deadline := time.Now().Add(timeout)
	for {
		crd, err := client.Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("wait for CRD %s Established: %w", name, err)
		}
		for _, cond := range crd.Status.Conditions {
			if cond.Type == apiextv1.Established && cond.Status == apiextv1.ConditionTrue {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for CRD %s to become Established", name)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (e *SDKHelmEngine) ValuesFromSecret(ctx context.Context, namespace, name, key string) (map[string]any, error) {
	client, err := kubernetes.NewForConfig(e.restConfig)
	if err != nil {
		return nil, fmt.Errorf("helm kubernetes client: %w", err)
	}
	secret, err := client.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("get secret %s/%s: %w", namespace, name, err)
	}
	source := "secret " + namespace + "/" + name
	content, err := selectHelmValueKey(secret.Data, key, source)
	if err != nil {
		return nil, err
	}
	return parseHelmValuesMap(content, source)
}

func (e *SDKHelmEngine) ValuesFromConfigMap(ctx context.Context, namespace, name, key string) (map[string]any, error) {
	client, err := kubernetes.NewForConfig(e.restConfig)
	if err != nil {
		return nil, fmt.Errorf("helm kubernetes client: %w", err)
	}
	cm, err := client.CoreV1().ConfigMaps(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("get configmap %s/%s: %w", namespace, name, err)
	}
	data := make(map[string][]byte, len(cm.Data))
	for k, v := range cm.Data {
		data[k] = []byte(v)
	}
	source := "configmap " + namespace + "/" + name
	content, err := selectHelmValueKey(data, key, source)
	if err != nil {
		return nil, err
	}
	return parseHelmValuesMap(content, source)
}

func selectHelmValueKey(data map[string][]byte, key, source string) ([]byte, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("%s has no data", source)
	}
	selected := strings.TrimSpace(key)
	if selected == "" {
		for _, candidate := range []string{"values.yaml", "values.yml", "values.json"} {
			if _, ok := data[candidate]; ok {
				selected = candidate
				break
			}
		}
	}
	if selected == "" {
		if len(data) == 1 {
			for k := range data {
				selected = k
			}
		} else {
			return nil, fmt.Errorf("%s has multiple keys; set valuesFrom.key", source)
		}
	}
	content, ok := data[selected]
	if !ok {
		return nil, fmt.Errorf("%s is missing key %q", source, selected)
	}
	return content, nil
}
