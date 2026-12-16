package kubernetesdriver

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	assetdefs "github.com/radryc/guardian/internal/domain/assets"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/pusher/driverutil"
	"github.com/radryc/guardian/internal/pusher/registry"
	"gopkg.in/yaml.v3"
)

const defaultHelmTimeout = 5 * time.Minute

// HelmHook describes a chart hook for policy and audit reporting.
type HelmHook struct {
	Name  string `json:"name,omitempty"`
	Event string `json:"event,omitempty"`
	Kind  string `json:"kind,omitempty"`
}

// HelmRenderResult is the result of resolving, validating, and rendering a
// chart without mutating the cluster.
type HelmRenderResult struct {
	Manifest     string
	ManifestHash string
	ChartName    string
	ChartVersion string
	Hooks        []HelmHook
	CRDs         []string
	ObjectCount  int
}

// HelmRenderRequest contains everything needed to render one release.
type HelmRenderRequest struct {
	Chart        assetdefs.HelmChartSpec
	ChartData    []byte
	ReleaseName  string
	Namespace    string
	Values       map[string]any
	Hooks        bool
	CRDs         string
	AtlasManaged bool
	AtlasLabels  map[string]string
}

// HelmApplyRequest describes an install/upgrade operation.
type HelmApplyRequest struct {
	HelmRenderRequest
	Atomic          bool
	Wait            bool
	Timeout         time.Duration
	MaxHistory      int
	Adopt           bool
	ManagedRelease  string
	ManagedRevision string
}

// HelmReleaseResult is the observed/applied release metadata.
type HelmReleaseResult struct {
	ReleaseName  string
	Namespace    string
	Revision     int
	Status       string
	ManifestHash string
	ChartName    string
	ChartVersion string
	Hooks        []HelmHook
}

// HelmDiffResult compares the desired rendered release against the current
// cluster/release state.
type HelmDiffResult struct {
	Exists       bool
	Revision     int
	Status       string
	ManifestHash string
	ChartName    string
	ChartVersion string
	InSync       bool
	Changes      []string
}

// HelmRollbackRequest rolls a release back to a recorded revision.
type HelmRollbackRequest struct {
	Namespace   string
	ReleaseName string
	Revision    int
	Timeout     time.Duration
	Wait        bool
	Hooks       bool
	MaxHistory  int
}

// HelmUninstallRequest destroys a release while keeping history/PVC policies.
type HelmUninstallRequest struct {
	Namespace   string
	ReleaseName string
	KeepHistory bool
	Hooks       bool
	Wait        bool
	Timeout     time.Duration
}

// HelmEngine is the low-level Helm SDK surface used by HelmReleaseDriver. It is
// an interface so the driver can be unit tested with deterministic fakes while
// production uses the Helm Go SDK implementation.
type HelmEngine interface {
	Check(ctx context.Context, req HelmRenderRequest) (HelmRenderResult, error)
	Diff(ctx context.Context, req HelmRenderRequest, existing HelmReleaseResult, exists bool) (HelmDiffResult, error)
	Apply(ctx context.Context, req HelmApplyRequest) (HelmReleaseResult, error)
	Get(ctx context.Context, namespace, releaseName string) (HelmReleaseResult, bool, error)
	Rollback(ctx context.Context, req HelmRollbackRequest) error
	Uninstall(ctx context.Context, req HelmUninstallRequest) error
	ValuesFromSecret(ctx context.Context, namespace, name, key string) (map[string]any, error)
	ValuesFromConfigMap(ctx context.Context, namespace, name, key string) (map[string]any, error)
}

// HelmAdoptionPreview reports whether an existing release can be adopted and
// what would change without mutating the cluster.
type HelmAdoptionPreview struct {
	ReleaseName          string   `json:"releaseName"`
	Namespace            string   `json:"namespace"`
	Exists               bool     `json:"exists"`
	Eligible             bool     `json:"eligible"`
	ExistingRevision     int      `json:"existingRevision,omitempty"`
	ExistingStatus       string   `json:"existingStatus,omitempty"`
	ExistingChart        string   `json:"existingChart,omitempty"`
	ExistingChartVersion string   `json:"existingChartVersion,omitempty"`
	DesiredChart         string   `json:"desiredChart,omitempty"`
	DesiredChartVersion  string   `json:"desiredChartVersion,omitempty"`
	ChartMatches         bool     `json:"chartMatches"`
	InSync               bool     `json:"inSync"`
	Changes              []string `json:"changes,omitempty"`
	Message              string   `json:"message,omitempty"`
}

// AdmissionChecker performs a read-only server-side dry-run of rendered
// manifests so policy webhooks (for example Kyverno/Gatekeeper) reject invalid
// objects during CHECK/APPLY preparation before anything is created.
type AdmissionChecker interface {
	CheckAdmission(ctx context.Context, namespace string, manifest []byte) error
}

// HelmReleaseDriver implements the HelmRelease asset lifecycle.
type HelmReleaseDriver struct {
	engine    HelmEngine
	enabled   bool
	admission AdmissionChecker
}

// NewHelmReleaseDriver constructs a Helm release driver over a Helm engine.
func NewHelmReleaseDriver(engine HelmEngine, enabled bool) *HelmReleaseDriver {
	return &HelmReleaseDriver{engine: engine, enabled: enabled}
}

// WithAdmissionChecker attaches a CHECK-time admission dry-run checker.
func (d *HelmReleaseDriver) WithAdmissionChecker(checker AdmissionChecker) *HelmReleaseDriver {
	if d != nil {
		d.admission = checker
	}
	return d
}

func (d *HelmReleaseDriver) Type() string { return "HelmRelease" }

func (d *HelmReleaseDriver) Validate(map[string]any) error { return nil }

func (d *HelmReleaseDriver) requireEngine() error {
	if d == nil || !d.enabled {
		return fmt.Errorf("helm driver is disabled (set HELM_DRIVER=on)")
	}
	if d.engine == nil {
		return fmt.Errorf("helm driver is enabled but no Helm engine is configured")
	}
	return nil
}

func decodeHelmRelease(in registry.AssetInput) (*assetdefs.HelmReleaseSpec, error) {
	typed, err := driverutil.DecodeAsset(in)
	if err != nil {
		return nil, err
	}
	spec, ok := typed.(*assetdefs.HelmReleaseSpec)
	if !ok {
		return nil, fmt.Errorf("expected HelmReleaseSpec, got %T", typed)
	}
	return spec, nil
}

func helmReleaseNamespace(in registry.AssetInput, spec *assetdefs.HelmReleaseSpec) string {
	if spec != nil && strings.TrimSpace(spec.Namespace) != "" {
		return strings.TrimSpace(spec.Namespace)
	}
	if ns := strings.TrimSpace(in.Target.Namespace); ns != "" {
		return ns
	}
	return "default"
}

func helmReleaseTimeout(spec *assetdefs.HelmReleaseSpec) (time.Duration, error) {
	raw := strings.TrimSpace(spec.Timeout)
	if raw == "" {
		return defaultHelmTimeout, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid timeout %q: must be a positive Go duration", raw)
	}
	return d, nil
}

func helmCRDPolicy(spec *assetdefs.HelmReleaseSpec) string {
	switch strings.ToLower(strings.TrimSpace(spec.CRDs)) {
	case "", "skip":
		return "skip"
	case "create":
		return "create"
	case "createreplace":
		return "createReplace"
	default:
		return strings.TrimSpace(spec.CRDs)
	}
}

var sensitiveHelmKeyPattern = regexp.MustCompile(`(?i)(password|passwd|secret|token|api[_-]?key|private[_-]?key)`)

// helmRedactor replaces secret values in errors and logs. Helm rendered
// manifests are never included in task results or logs.
type helmRedactor struct {
	values map[string]struct{}
}

func newHelmRedactor() *helmRedactor {
	return &helmRedactor{values: map[string]struct{}{}}
}

func (r *helmRedactor) add(value any) {
	if r == nil || value == nil {
		return
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			r.values[typed] = struct{}{}
		}
	case map[string]any:
		for _, child := range typed {
			r.add(child)
		}
	case []any:
		for _, child := range typed {
			r.add(child)
		}
	default:
		text := fmt.Sprint(typed)
		if strings.TrimSpace(text) != "" {
			r.values[text] = struct{}{}
		}
	}
}

func (r *helmRedactor) addSensitiveMap(values map[string]any) {
	if r == nil {
		return
	}
	for key, value := range values {
		if sensitiveHelmKeyPattern.MatchString(key) {
			r.add(value)
			continue
		}
		if nested, ok := value.(map[string]any); ok {
			r.addSensitiveMap(nested)
		}
	}
}

func (r *helmRedactor) redact(message string) string {
	if r == nil || message == "" || len(r.values) == 0 {
		return message
	}
	secrets := make([]string, 0, len(r.values))
	for value := range r.values {
		secrets = append(secrets, value)
	}
	sort.Slice(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		message = strings.ReplaceAll(message, secret, "[REDACTED]")
	}
	return message
}

func parseHelmValuesMap(data []byte, source string) (map[string]any, error) {
	if strings.TrimSpace(string(data)) == "" {
		return map[string]any{}, nil
	}
	var out map[string]any
	if err := yaml.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("decode %s: %w", source, err)
	}
	if out == nil {
		return nil, fmt.Errorf("%s must contain a YAML/JSON object", source)
	}
	return out, nil
}

func cloneHelmValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, child := range typed {
			out[key] = cloneHelmValue(child)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for idx, child := range typed {
			out[idx] = cloneHelmValue(child)
		}
		return out
	default:
		return typed
	}
}

func mergeHelmValues(dst, src map[string]any) map[string]any {
	if dst == nil {
		dst = map[string]any{}
	}
	for key, value := range src {
		if srcMap, ok := value.(map[string]any); ok {
			if dstMap, ok := dst[key].(map[string]any); ok {
				dst[key] = mergeHelmValues(dstMap, srcMap)
				continue
			}
			dst[key] = cloneHelmValue(srcMap)
			continue
		}
		dst[key] = cloneHelmValue(value)
	}
	return dst
}

func (d *HelmReleaseDriver) buildRequest(ctx context.Context, in registry.AssetInput, spec *assetdefs.HelmReleaseSpec) (HelmRenderRequest, *helmRedactor, error) {
	redactor := newHelmRedactor()
	namespace := helmReleaseNamespace(in, spec)
	req := HelmRenderRequest{
		Chart:        spec.Chart,
		ReleaseName:  spec.ReleaseName,
		Namespace:    namespace,
		Hooks:        spec.Hooks,
		CRDs:         helmCRDPolicy(spec),
		AtlasManaged: atlasManaged(in),
	}
	if req.AtlasManaged {
		req.AtlasLabels = map[string]string{}
		for k, v := range in.Labels {
			req.AtlasLabels[k] = v
		}
	}
	if path := strings.TrimSpace(spec.Chart.Path); path != "" {
		if in.Store == nil {
			return req, redactor, fmt.Errorf("store is required to read chart payload %s", path)
		}
		data, err := in.Store.ReadFile(ctx, path)
		if err != nil {
			return req, redactor, fmt.Errorf("read chart payload %s: %w", path, err)
		}
		req.ChartData = data
	}
	values := map[string]any{}
	for idx, ref := range spec.ValuesFrom {
		resolved, err := d.resolveValueRef(ctx, in, namespace, ref, redactor)
		if err != nil {
			return req, redactor, fmt.Errorf("valuesFrom[%d]: %w", idx, err)
		}
		values = mergeHelmValues(values, resolved)
	}
	if len(spec.Values) > 0 {
		redactor.addSensitiveMap(spec.Values)
		values = mergeHelmValues(values, spec.Values)
	}
	req.Values = values
	return req, redactor, nil
}

func (d *HelmReleaseDriver) resolveValueRef(ctx context.Context, in registry.AssetInput, releaseNamespace string, ref assetdefs.HelmValueRef, redactor *helmRedactor) (map[string]any, error) {
	switch strings.ToLower(strings.TrimSpace(ref.Kind)) {
	case "monofspath":
		if in.Store == nil {
			return nil, fmt.Errorf("store is required to read values path %s", ref.Path)
		}
		data, err := in.Store.ReadFile(ctx, strings.TrimSpace(ref.Path))
		if err != nil {
			return nil, fmt.Errorf("read monofsPath %s: %w", ref.Path, err)
		}
		return parseHelmValuesMap(data, "monofsPath "+ref.Path)
	case "secretref":
		namespace := releaseNamespace
		if strings.TrimSpace(ref.Namespace) != "" {
			namespace = strings.TrimSpace(ref.Namespace)
		}
		values, err := d.engine.ValuesFromSecret(ctx, namespace, ref.Name, ref.Key)
		if err != nil {
			return nil, fmt.Errorf("secretRef %s/%s: %w", namespace, ref.Name, err)
		}
		redactor.add(values)
		return values, nil
	case "configmapref":
		namespace := releaseNamespace
		if strings.TrimSpace(ref.Namespace) != "" {
			namespace = strings.TrimSpace(ref.Namespace)
		}
		values, err := d.engine.ValuesFromConfigMap(ctx, namespace, ref.Name, ref.Key)
		if err != nil {
			return nil, fmt.Errorf("configMapRef %s/%s: %w", namespace, ref.Name, err)
		}
		return values, nil
	default:
		return nil, fmt.Errorf("unsupported valuesFrom kind %q", ref.Kind)
	}
}

func (d *HelmReleaseDriver) Check(ctx context.Context, in registry.AssetInput) error {
	if err := d.requireEngine(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	spec, err := decodeHelmRelease(in)
	if err != nil {
		return err
	}
	req, redactor, err := d.buildRequest(ctx, in, spec)
	if err != nil {
		return fmt.Errorf("helm check: %s", redactor.redact(err.Error()))
	}
	rendered, err := d.engine.Check(ctx, req)
	if err != nil {
		return fmt.Errorf("helm check: %s", redactor.redact(err.Error()))
	}
	if err := validateManifestHardening([]byte(rendered.Manifest)); err != nil {
		return fmt.Errorf("helm check: %s", redactor.redact(err.Error()))
	}
	if d.admission != nil && strings.TrimSpace(rendered.Manifest) != "" {
		if err := d.admission.CheckAdmission(ctx, req.Namespace, []byte(rendered.Manifest)); err != nil {
			return fmt.Errorf("helm check: admission denied: %s", redactor.redact(err.Error()))
		}
	}
	return nil
}

func (d *HelmReleaseDriver) Diff(ctx context.Context, in registry.AssetInput) (taskdomain.DriftReport, error) {
	if err := d.requireEngine(); err != nil {
		return taskdomain.DriftReport{}, err
	}
	if err := ctx.Err(); err != nil {
		return taskdomain.DriftReport{}, err
	}
	spec, err := decodeHelmRelease(in)
	if err != nil {
		return taskdomain.DriftReport{}, err
	}
	req, redactor, err := d.buildRequest(ctx, in, spec)
	if err != nil {
		return taskdomain.DriftReport{}, fmt.Errorf("helm diff: %s", redactor.redact(err.Error()))
	}
	existing, exists, err := d.engine.Get(ctx, req.Namespace, req.ReleaseName)
	if err != nil {
		return taskdomain.DriftReport{}, fmt.Errorf("helm diff: %s", redactor.redact(err.Error()))
	}
	diff, err := d.engine.Diff(ctx, req, existing, exists)
	if err != nil {
		return taskdomain.DriftReport{}, fmt.Errorf("helm diff: %s", redactor.redact(err.Error()))
	}
	changes := append([]string(nil), diff.Changes...)
	addChange := func(message string) {
		for _, existingChange := range changes {
			if existingChange == message {
				return
			}
		}
		changes = append(changes, message)
	}
	prefix := in.Asset.Name + "."
	if strings.TrimSpace(in.Outputs[prefix+"release"]) != req.ReleaseName {
		addChange("recorded release output is missing or differs")
	}
	if strings.TrimSpace(in.Outputs[prefix+"manifestHash"]) != strings.TrimSpace(diff.ManifestHash) {
		addChange("desired manifest hash differs from recorded output")
	}
	if diff.Revision > 0 && strings.TrimSpace(in.Outputs[prefix+"revision"]) != strconv.Itoa(diff.Revision) {
		addChange("recorded release revision differs from live/release history")
	}
	if len(changes) == 0 && !diff.InSync {
		addChange("helm release differs from desired state")
	}
	if len(changes) > 0 {
		summary := strings.Join(changes, "; ")
		if len(summary) > 600 {
			summary = summary[:600] + "…"
		}
		return changedDrift(in.Asset.Name, "helm release differs: "+summary), nil
	}
	return inSyncDrift(in.Asset.Name, "helm release is in sync"), nil
}

func (d *HelmReleaseDriver) Apply(ctx context.Context, in registry.AssetInput) (registry.AssetResult, error) {
	if err := d.requireEngine(); err != nil {
		return registry.AssetResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return registry.AssetResult{}, err
	}
	spec, err := decodeHelmRelease(in)
	if err != nil {
		return registry.AssetResult{}, err
	}
	req, redactor, err := d.buildRequest(ctx, in, spec)
	if err != nil {
		return registry.AssetResult{}, fmt.Errorf("helm apply: %s", redactor.redact(err.Error()))
	}
	timeout, err := helmReleaseTimeout(spec)
	if err != nil {
		return registry.AssetResult{}, err
	}
	prefix := in.Asset.Name + "."
	rendered, checkErr := d.engine.Check(ctx, req)
	if checkErr != nil {
		return registry.AssetResult{}, fmt.Errorf("helm apply: %s", redactor.redact(checkErr.Error()))
	}
	if err := validateManifestHardening([]byte(rendered.Manifest)); err != nil {
		return registry.AssetResult{}, fmt.Errorf("helm apply: %s", redactor.redact(err.Error()))
	}
	if d.admission != nil && strings.TrimSpace(rendered.Manifest) != "" {
		if admissionErr := d.admission.CheckAdmission(ctx, req.Namespace, []byte(rendered.Manifest)); admissionErr != nil {
			return registry.AssetResult{}, fmt.Errorf("helm apply: admission denied: %s", redactor.redact(admissionErr.Error()))
		}
	}
	applyReq := HelmApplyRequest{
		HelmRenderRequest: req,
		Atomic:            spec.Atomic,
		Wait:              spec.Wait,
		Timeout:           timeout,
		MaxHistory:        spec.MaxHistory,
		Adopt:             spec.Adopt,
		ManagedRelease:    strings.TrimSpace(in.Outputs[prefix+"release"]),
		ManagedRevision:   strings.TrimSpace(in.Outputs[prefix+"revision"]),
	}
	result, err := d.engine.Apply(ctx, applyReq)
	if err != nil {
		return registry.AssetResult{}, fmt.Errorf("helm apply: %s", redactor.redact(err.Error()))
	}
	outputs := map[string]string{
		"release":      firstNonEmpty(result.ReleaseName, spec.ReleaseName),
		"revision":     strconv.Itoa(result.Revision),
		"status":       result.Status,
		"manifestHash": result.ManifestHash,
	}
	if result.ChartName != "" {
		outputs["chart"] = result.ChartName
	}
	if result.ChartVersion != "" {
		outputs["chartVersion"] = result.ChartVersion
	}
	var logs []taskdomain.LogEntry
	if len(result.Hooks) > 0 {
		names := make([]string, 0, len(result.Hooks))
		for _, hook := range result.Hooks {
			names = append(names, hook.Name)
		}
		logs = append(logs, taskdomain.LogEntry{
			Timestamp: time.Now().UTC(),
			Level:     "info",
			Asset:     in.Asset.Name,
			Message:   fmt.Sprintf("helm hooks audited: %s", redactor.redact(strings.Join(names, ", "))),
		})
	}
	return registry.AssetResult{Outputs: outputs, Logs: logs}, nil
}

func (d *HelmReleaseDriver) Destroy(ctx context.Context, in registry.AssetInput) error {
	if err := d.requireEngine(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	spec, err := decodeHelmRelease(in)
	if err != nil {
		return err
	}
	timeout, err := helmReleaseTimeout(spec)
	if err != nil {
		return err
	}
	return d.engine.Uninstall(ctx, HelmUninstallRequest{
		Namespace:   helmReleaseNamespace(in, spec),
		ReleaseName: spec.ReleaseName,
		KeepHistory: true,
		Hooks:       spec.Hooks,
		Wait:        spec.Wait,
		Timeout:     timeout,
	})
}

// Rollback performs an explicit rollback to a recorded revision.
func (d *HelmReleaseDriver) Rollback(ctx context.Context, in registry.AssetInput, revision int) error {
	if err := d.requireEngine(); err != nil {
		return err
	}
	if revision <= 0 {
		return fmt.Errorf("helm rollback: revision must be positive")
	}
	spec, err := decodeHelmRelease(in)
	if err != nil {
		return err
	}
	timeout, err := helmReleaseTimeout(spec)
	if err != nil {
		return err
	}
	return d.engine.Rollback(ctx, HelmRollbackRequest{
		Namespace:   helmReleaseNamespace(in, spec),
		ReleaseName: spec.ReleaseName,
		Revision:    revision,
		Timeout:     timeout,
		Wait:        spec.Wait,
		Hooks:       spec.Hooks,
		MaxHistory:  spec.MaxHistory,
	})
}

// AdoptPreview validates a HelmRelease and reports adopt eligibility and the
// rendered-vs-live diff without mutating the cluster.
func (d *HelmReleaseDriver) AdoptPreview(ctx context.Context, in registry.AssetInput) (HelmAdoptionPreview, error) {
	if err := d.requireEngine(); err != nil {
		return HelmAdoptionPreview{}, err
	}
	if err := ctx.Err(); err != nil {
		return HelmAdoptionPreview{}, err
	}
	spec, err := decodeHelmRelease(in)
	if err != nil {
		return HelmAdoptionPreview{}, err
	}
	req, redactor, err := d.buildRequest(ctx, in, spec)
	if err != nil {
		return HelmAdoptionPreview{}, fmt.Errorf("helm adopt preview: %s", redactor.redact(err.Error()))
	}
	rendered, err := d.engine.Check(ctx, req)
	if err != nil {
		return HelmAdoptionPreview{}, fmt.Errorf("helm adopt preview: %s", redactor.redact(err.Error()))
	}
	existing, exists, err := d.engine.Get(ctx, req.Namespace, req.ReleaseName)
	if err != nil {
		return HelmAdoptionPreview{}, fmt.Errorf("helm adopt preview: %s", redactor.redact(err.Error()))
	}
	diff, err := d.engine.Diff(ctx, req, existing, exists)
	if err != nil {
		return HelmAdoptionPreview{}, fmt.Errorf("helm adopt preview: %s", redactor.redact(err.Error()))
	}
	preview := HelmAdoptionPreview{
		ReleaseName:         req.ReleaseName,
		Namespace:           req.Namespace,
		Exists:              exists,
		InSync:              diff.InSync,
		DesiredChart:        rendered.ChartName,
		DesiredChartVersion: rendered.ChartVersion,
		Changes:             append([]string(nil), diff.Changes...),
	}
	if exists {
		preview.ExistingRevision = existing.Revision
		preview.ExistingStatus = existing.Status
		preview.ExistingChart = existing.ChartName
		preview.ExistingChartVersion = existing.ChartVersion
		preview.ChartMatches = existing.ChartName == rendered.ChartName && existing.ChartVersion == rendered.ChartVersion
		if !preview.ChartMatches {
			preview.Changes = append([]string{
				fmt.Sprintf("adoption refused: existing chart %s@%s does not match requested %s@%s",
					existing.ChartName, existing.ChartVersion, rendered.ChartName, rendered.ChartVersion),
			}, preview.Changes...)
		}
		preview.Eligible = preview.ChartMatches
		if preview.Eligible && !spec.Adopt {
			preview.Message = "release matches but adopt=true is required in the HelmRelease asset before applying ownership"
		}
	} else {
		preview.Message = "no existing release found; a normal apply would install it"
	}
	preview.Changes = uniqueStrings(preview.Changes)
	return preview, nil
}

func uniqueStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func (d *HelmReleaseDriver) ObserveState(ctx context.Context, in registry.AssetInput) (*taskdomain.HealthObservation, *taskdomain.ApplyReadiness, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := d.requireEngine(); err != nil {
		return &taskdomain.HealthObservation{Status: taskdomain.HealthUnknown, Summary: err.Error()},
			&taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessUnknown, Summary: err.Error()}, nil
	}
	spec, err := decodeHelmRelease(in)
	if err != nil {
		return nil, nil, err
	}
	namespace := helmReleaseNamespace(in, spec)
	release, exists, err := d.engine.Get(ctx, namespace, spec.ReleaseName)
	if err != nil {
		return nil, nil, err
	}
	if !exists {
		return &taskdomain.HealthObservation{Status: taskdomain.HealthUnhealthy, Summary: "helm release not found"},
			&taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessBlocked, Summary: "helm release not found"}, nil
	}
	status := strings.ToLower(strings.TrimSpace(release.Status))
	switch status {
	case "deployed":
		return &taskdomain.HealthObservation{Status: taskdomain.HealthHealthy, Summary: fmt.Sprintf("helm release %s revision %d deployed", release.ReleaseName, release.Revision)},
			&taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessReady, Summary: "helm release is deployed"}, nil
	case "failed", "uninstalling", "pending-rollback":
		return &taskdomain.HealthObservation{Status: taskdomain.HealthUnhealthy, Summary: fmt.Sprintf("helm release %s is %s", release.ReleaseName, release.Status)},
			&taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessBlocked, Summary: "helm release is not ready"}, nil
	default:
		return &taskdomain.HealthObservation{Status: taskdomain.HealthDegraded, Summary: fmt.Sprintf("helm release %s is %s", release.ReleaseName, release.Status)},
			&taskdomain.ApplyReadiness{Status: taskdomain.ApplyReadinessBlocked, Summary: "helm release is not deployed"}, nil
	}
}
