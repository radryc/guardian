package assets

import (
	"testing"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
)

func tierAIntPtr(v int) *int { return &v }

func TestDefinitionsRegistry(t *testing.T) {
	defs := NewDefinitions(computeDefinition{})
	if _, ok := defs.DefinitionFor("Compute"); !ok {
		t.Fatal("DefinitionFor(Compute) not found")
	}
	if _, ok := defs.DefinitionFor("Missing"); ok {
		t.Fatal("DefinitionFor(Missing) unexpectedly found")
	}

	var zero Definitions
	zero.Register(configDefinition{})
	if _, ok := zero.DefinitionFor("Config"); !ok {
		t.Fatal("zero Definitions.Register did not initialize the map")
	}

	defer func() {
		if recover() == nil {
			t.Fatal("Register(nil) did not panic")
		}
	}()
	defs.Register(nil)
}

func TestDecodeErrors(t *testing.T) {
	defs := Default()
	if _, _, err := defs.Decode(assetdomain.Spec{Type: "Nope"}); err == nil {
		t.Fatal("Decode(unknown) error = nil")
	}
	if _, _, err := defs.Decode(assetdomain.Spec{
		Type:       "Compute",
		Properties: map[string]any{"image": make(chan int)},
	}); err == nil {
		t.Fatal("Decode(marshal error) error = nil")
	}
	if _, _, err := defs.Decode(assetdomain.Spec{
		Type:       "Compute",
		Properties: map[string]any{"replicas": "not-an-int"},
	}); err == nil {
		t.Fatal("Decode(unmarshal error) error = nil")
	}
	if err := defs.Validate(assetdomain.Spec{Type: "Compute", Properties: map[string]any{"replicas": "not-an-int"}}, ValidationContext{}); err == nil {
		t.Fatal("Validate(decode error) error = nil")
	}
	if err := defs.Validate(assetdomain.Spec{Type: "Compute", Properties: map[string]any{"image": "x"}}, ValidationContext{}); err != nil {
		t.Fatalf("Validate(valid) error = %v", err)
	}
	if Default() == nil {
		t.Fatal("Default() = nil")
	}
	if _, ok := DefinitionFor("Compute"); !ok {
		t.Fatal("package DefinitionFor did not find Compute")
	}
	Register(computeDefinition{})
}

func TestComputeValidationErrors(t *testing.T) {
	ctx := ValidationContext{AssetTypes: map[string]string{
		"vol": "Volume",
		"cfg": "Config",
		"sec": "Secret",
		"web": "Compute",
	}}
	tests := []struct {
		name string
		spec *ComputeSpec
	}{
		{"wrong spec type", nil},
		{"missing image", &ComputeSpec{}},
		{"bad pull policy", &ComputeSpec{Image: "x", ImagePullPolicy: "Sometimes"}},
		{"existing deployment needs observe", &ComputeSpec{Image: "x", ExistingDeploymentName: "web"}},
		{"existing service needs observe", &ComputeSpec{Image: "x", ExistingServiceName: "web"}},
		{"zero replicas", &ComputeSpec{Image: "x", Replicas: tierAIntPtr(0)}},
		{"empty capability", &ComputeSpec{Image: "x", Capabilities: []string{" "}}},
		{"empty label key", &ComputeSpec{Image: "x", Labels: map[string]string{" ": "v"}}},
		{"port without value", &ComputeSpec{Image: "x", Ports: []PortSpec{{Name: "http"}}}},
		{"dynamic hostname with host port", &ComputeSpec{Image: "x", Ports: []PortSpec{{ContainerPort: tierAIntPtr(80), DynamicHostname: "true", HostPort: tierAIntPtr(8080)}}}},
		{"zero port", &ComputeSpec{Image: "x", Ports: []PortSpec{{Port: tierAIntPtr(0)}}}},
		{"zero container port", &ComputeSpec{Image: "x", Ports: []PortSpec{{ContainerPort: tierAIntPtr(0)}}}},
		{"zero host port", &ComputeSpec{Image: "x", Ports: []PortSpec{{ContainerPort: tierAIntPtr(80), HostPort: tierAIntPtr(0)}}}},
		{"zero service port", &ComputeSpec{Image: "x", Ports: []PortSpec{{ContainerPort: tierAIntPtr(80), ServicePort: tierAIntPtr(0)}}}},
		{"volume ref missing", &ComputeSpec{Image: "x", VolumeMounts: []VolumeMountSpec{{Volume: "missing", Path: "/data"}}}},
		{"volume path relative", &ComputeSpec{Image: "x", VolumeMounts: []VolumeMountSpec{{Volume: "vol", Path: "data"}}}},
		{"config ref missing", &ComputeSpec{Image: "x", ConfigMounts: []ConfigMountSpec{{Config: "missing", Path: "/etc/app"}}}},
		{"config path relative", &ComputeSpec{Image: "x", ConfigMounts: []ConfigMountSpec{{Config: "cfg", Path: "etc"}}}},
		{"config file not base", &ComputeSpec{Image: "x", ConfigMounts: []ConfigMountSpec{{Config: "cfg", Path: "/etc/app", File: "nested/file"}}}},
		{"secret file not base", &ComputeSpec{Image: "x", SecretMounts: []SecretMountSpec{{Secret: "sec", Path: "/etc/app", File: ".."}}}},
		{"host bind source relative", &ComputeSpec{Image: "x", HostBindMounts: []HostBindMountSpec{{Source: "host", Target: "/container"}}}},
		{"host bind target relative", &ComputeSpec{Image: "x", HostBindMounts: []HostBindMountSpec{{Source: "/host", Target: "container"}}}},
		{"zero health check retries", &ComputeSpec{Image: "x", HealthCheck: &HealthCheckSpec{Retries: tierAIntPtr(0)}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var spec any = tt.spec
			if tt.spec == nil {
				spec = "not-a-compute-spec"
			}
			if err := (computeDefinition{}).Validate(spec, ctx); err == nil {
				t.Fatalf("Validate(%+v) error = nil", tt.spec)
			}
		})
	}

	valid := &ComputeSpec{
		Image:                  "ghcr.io/acme/api:1",
		ImagePullPolicy:        "IfNotPresent",
		ObserveExisting:        true,
		ExistingDeploymentName: "web",
		ExistingServiceName:    "web",
		Replicas:               tierAIntPtr(2),
		Capabilities:           []string{"NET_ADMIN"},
		Labels:                 map[string]string{"app": "web"},
		Ports: []PortSpec{{
			ContainerPort:   tierAIntPtr(8080),
			Port:            tierAIntPtr(80),
			HostPort:        tierAIntPtr(8081),
			ServicePort:     tierAIntPtr(443),
			DynamicHostname: "",
		}},
		VolumeMounts:   []VolumeMountSpec{{Volume: "vol", Path: "/data"}},
		ConfigMounts:   []ConfigMountSpec{{Config: "cfg", Path: "/etc/app", File: "app.conf"}},
		SecretMounts:   []SecretMountSpec{{Secret: "sec", Path: "/etc/secret", File: "tls.crt"}},
		HostBindMounts: []HostBindMountSpec{{Source: "/host", Target: "/container"}},
		HealthCheck:    &HealthCheckSpec{Retries: tierAIntPtr(3)},
	}
	unsafeCtx := ctx
	unsafeCtx.AllowUnsafeWorkloads = true
	if err := (computeDefinition{}).Validate(valid, unsafeCtx); err != nil {
		t.Fatalf("Validate(valid) error = %v", err)
	}
}

func probeWithSteps(spec *ProbeSpec, steps ...ProbeStep) *ProbeSpec {
	spec.Steps = steps
	return spec
}

func TestProbeValidationErrors(t *testing.T) {
	ctx := ValidationContext{AssetTypes: map[string]string{"web": "Compute"}}
	longSteps := make([]ProbeStep, 33)
	for i := range longSteps {
		longSteps[i] = ProbeStep{URL: "http://example"}
	}
	tests := []struct {
		name string
		spec *ProbeSpec
	}{
		{"unsupported type", &ProbeSpec{Type: "smtp"}},
		{"target not defined", &ProbeSpec{Target: "ghost"}},
		{"no destination", &ProbeSpec{}},
		{"invalid expect status", &ProbeSpec{URL: "http://x", ExpectStatus: []int{99}}},
		{"invalid port", &ProbeSpec{URL: "http://x", Port: -1}},
		{"invalid interval", &ProbeSpec{URL: "http://x", Interval: "0s"}},
		{"invalid timeout", &ProbeSpec{URL: "http://x", Timeout: "-1s"}},
		{"negative retries", &ProbeSpec{URL: "http://x", Retries: tierAIntPtr(-1)}},
		{"too many steps", &ProbeSpec{Steps: longSteps}},
		{"steps type unsupported", probeWithSteps(&ProbeSpec{Type: "tcp"}, ProbeStep{URL: "http://x"})},
		{"invalid step name", probeWithSteps(&ProbeSpec{URL: "http://x"}, ProbeStep{Name: "1bad", URL: "http://x"})},
		{"grpc inferred from method", probeWithSteps(&ProbeSpec{URL: "http://x"}, ProbeStep{GRPCMethod: "Ping"})},
		{"grpc method without service", probeWithSteps(&ProbeSpec{URL: "http://x"}, ProbeStep{Type: "grpc", GRPCMethod: "Ping"})},
		{"invalid grpc service", probeWithSteps(&ProbeSpec{URL: "http://x"}, ProbeStep{Type: "grpc", Service: "bad service"})},
		{"invalid http expect status", probeWithSteps(&ProbeSpec{URL: "http://x"}, ProbeStep{URL: "http://x", ExpectStatus: []int{42}})},
		{"invalid grpc method", probeWithSteps(&ProbeSpec{URL: "http://x"}, ProbeStep{Type: "grpc", Service: "pkg.Svc", GRPCMethod: "bad method"})},
		{"invalid grpc status", probeWithSteps(&ProbeSpec{URL: "http://x"}, ProbeStep{Type: "grpc", Service: "pkg.Svc", ExpectStatus: []int{17}})},
		{"unsupported step type", probeWithSteps(&ProbeSpec{URL: "http://x"}, ProbeStep{Type: "redis"})},
		{"invalid step port", probeWithSteps(&ProbeSpec{URL: "http://x"}, ProbeStep{URL: "http://x", Port: -1})},
		{"invalid step timeout", probeWithSteps(&ProbeSpec{URL: "http://x"}, ProbeStep{URL: "http://x", Timeout: "0s"})},
		{"empty capture expression", probeWithSteps(&ProbeSpec{URL: "http://x"}, ProbeStep{URL: "http://x", Capture: map[string]string{"v": " "}})},
		{"empty expect json path", probeWithSteps(&ProbeSpec{URL: "http://x"}, ProbeStep{URL: "http://x", ExpectJSON: map[string]any{"": "x"}})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := (probeDefinition{}).Validate(tt.spec, ctx); err == nil {
				t.Fatalf("Validate(%+v) error = nil", tt.spec)
			}
		})
	}
	if err := (probeDefinition{}).Validate("not-a-probe-spec", ctx); err == nil {
		t.Fatal("Validate(wrong type) error = nil")
	}

	valid := &ProbeSpec{
		Type:  "http",
		URL:   "http://web/healthz",
		Steps: []ProbeStep{{Name: "first", URL: "http://web/healthz"}},
	}
	if err := (probeDefinition{}).Validate(valid, ctx); err != nil {
		t.Fatalf("Validate(valid) error = %v", err)
	}
}

func TestImageBuildValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		spec *ImageBuildSpec
	}{
		{"missing repository", &ImageBuildSpec{}},
		{"buildSource with buildContext", &ImageBuildSpec{Repository: "r", BuildSource: "/.repos/a", BuildContext: "."}},
		{"buildSource with sourceImage", &ImageBuildSpec{Repository: "r", BuildSource: "/.repos/a", SourceImage: "img"}},
		{"buildSource not repos", &ImageBuildSpec{Repository: "r", BuildSource: "src", Dockerfile: "Dockerfile"}},
		{"buildSource traversal", &ImageBuildSpec{Repository: "r", BuildSource: "/.repos/../x", Dockerfile: "Dockerfile"}},
		{"buildSource missing dockerfile", &ImageBuildSpec{Repository: "r", BuildSource: "/.repos/a"}},
		{"invalid build tag", &ImageBuildSpec{Repository: "r", BuildSource: "/.repos/a", Dockerfile: "Dockerfile", BuildTag: "bad tag"}},
		{"missing build input", &ImageBuildSpec{Repository: "r"}},
		{"buildContext missing dockerfile", &ImageBuildSpec{Repository: "r", BuildContext: "."}},
		{"buildTag without buildSource", &ImageBuildSpec{Repository: "r", SourceImage: "img", BuildTag: "v1"}},
		{"invalid instrumentation", &ImageBuildSpec{Repository: "r", SourceImage: "img", Instrumentation: "jaeger"}},
		{"empty build args key", &ImageBuildSpec{Repository: "r", SourceImage: "img", BuildArgs: map[string]string{" ": "v"}}},
		{"empty build args value", &ImageBuildSpec{Repository: "r", SourceImage: "img", BuildArgs: map[string]string{"k": " "}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := (imageBuildDefinition{}).Validate(tt.spec, ValidationContext{}); err == nil {
				t.Fatalf("Validate(%+v) error = nil", tt.spec)
			}
		})
	}
	if err := (imageBuildDefinition{}).Validate("not-a-spec", ValidationContext{}); err == nil {
		t.Fatal("Validate(wrong type) error = nil")
	}

	valid := &ImageBuildSpec{
		Repository:      "ghcr.io/acme/api",
		BuildSource:     "/.repos/github.com/acme/api",
		Dockerfile:      "Dockerfile",
		BuildTag:        "v1.2.3",
		Instrumentation: "otelc",
		BuildArgs:       map[string]string{"KEY": "value"},
	}
	if err := (imageBuildDefinition{}).Validate(valid, ValidationContext{}); err != nil {
		t.Fatalf("Validate(valid) error = %v", err)
	}
}

func TestSecretValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		spec *SecretSpec
		ctx  ValidationContext
	}{
		{"key not base", &SecretSpec{Key: "nested/key", Value: "x"}, ValidationContext{}},
		{"key traversal", &SecretSpec{Key: "..", Value: "x"}, ValidationContext{}},
		{"existing secret with value and ref", &SecretSpec{ExistingSecret: "s", Value: "x", SecretRef: "r"}, ValidationContext{}},
		{"missing value and ref", &SecretSpec{}, ValidationContext{}},
		{"value and ref", &SecretSpec{Value: "x", SecretRef: "r"}, ValidationContext{}},
		{"inline value disallowed", &SecretSpec{Value: "x"}, ValidationContext{RequireSecretRefs: true}},
		{"blank secret ref", &SecretSpec{SecretRef: "   "}, ValidationContext{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := (secretDefinition{}).Validate(tt.spec, tt.ctx); err == nil {
				t.Fatalf("Validate(%+v) error = nil", tt.spec)
			}
		})
	}
	if err := (secretDefinition{}).Validate("not-a-spec", ValidationContext{}); err == nil {
		t.Fatal("Validate(wrong type) error = nil")
	}
	for _, spec := range []*SecretSpec{
		{Value: "x"},
		{SecretRef: "k8s:secret"},
		{ExistingSecret: "s"},
	} {
		if err := (secretDefinition{}).Validate(spec, ValidationContext{}); err != nil {
			t.Fatalf("Validate(%+v) error = %v", spec, err)
		}
	}
}

func TestObservabilityVolumeRef(t *testing.T) {
	spec := &ObservabilitySpec{Mode: "sidecar", Volume: "missing"}
	if err := (observabilityDefinition{}).Validate(spec, ValidationContext{}); err == nil {
		t.Fatal("Validate(invalid volume ref) error = nil")
	}
	valid := &ObservabilitySpec{Mode: "sidecar", Volume: "vol"}
	if err := (observabilityDefinition{}).Validate(valid, ValidationContext{AssetTypes: map[string]string{"vol": "Volume"}}); err != nil {
		t.Fatalf("Validate(valid) error = %v", err)
	}
}

func TestTraefikRouteDefinitionValidate(t *testing.T) {
	if err := (traefikRouteDefinition{}).Validate("not-a-spec", ValidationContext{}); err == nil {
		t.Fatal("Validate(wrong type) error = nil")
	}
	if err := (traefikRouteDefinition{}).Validate(&TraefikRouteSpec{Target: "web"}, ValidationContext{}); err == nil {
		t.Fatal("Validate(no hostname) error = nil")
	}
}

func TestAWSResourceTypeMismatch(t *testing.T) {
	if err := (awsResourceDefinition{}).Validate("not-a-spec", ValidationContext{}); err == nil {
		t.Fatal("Validate(wrong type) error = nil")
	}
}

func TestStringListUnmarshalErrors(t *testing.T) {
	var list StringList
	if err := list.UnmarshalJSON([]byte("null")); err != nil || list != nil {
		t.Fatalf("UnmarshalJSON(null) = %v, %v", list, err)
	}
	if err := list.UnmarshalJSON([]byte(`"   "`)); err == nil {
		t.Fatal("UnmarshalJSON(blank string) error = nil")
	}
	if err := list.UnmarshalJSON([]byte(`["ok", "  "]`)); err == nil {
		t.Fatal("UnmarshalJSON(blank entry) error = nil")
	}
	if err := list.UnmarshalJSON([]byte(`42`)); err == nil {
		t.Fatal("UnmarshalJSON(number) error = nil")
	}
	if err := list.UnmarshalJSON([]byte(`"one"`)); err != nil || len(list) != 1 || list[0] != "one" {
		t.Fatalf("UnmarshalJSON(string) = %v, %v", list, err)
	}
}

func TestRequireAbsolutePathEmpty(t *testing.T) {
	if err := requireAbsolutePath("", "path"); err == nil {
		t.Fatal("requireAbsolutePath(empty) error = nil")
	}
	if err := requireAbsolutePath("relative", "path"); err == nil {
		t.Fatal("requireAbsolutePath(relative) error = nil")
	}
}

func TestConfigBinaryWhitespaceDecoding(t *testing.T) {
	valid := &ConfigSpec{Format: "binary", Content: "aGVs\nbG8="}
	if err := (configDefinition{}).Validate(valid, ValidationContext{}); err != nil {
		t.Fatalf("Validate(binary whitespace) error = %v", err)
	}
	validData := &ConfigSpec{Format: "binary", Data: map[string]string{"key": "aGVs bG8="}}
	if err := (configDefinition{}).Validate(validData, ValidationContext{}); err != nil {
		t.Fatalf("Validate(binary data whitespace) error = %v", err)
	}
}

func TestAllDefinitionSpecs(t *testing.T) {
	for _, assetType := range []string{
		assetdomain.TypeConfig,
		assetdomain.TypeK8sResource,
		assetdomain.TypeLoadBalancer,
		assetdomain.TypeNetwork,
		assetdomain.TypeObjectStore,
		assetdomain.TypeObservedResource,
		assetdomain.TypeVolume,
		assetdomain.TypeTraefikRoute,
	} {
		def, ok := DefinitionFor(assetType)
		if !ok {
			t.Fatalf("DefinitionFor(%q) not found", assetType)
		}
		if def.Type() != assetType {
			t.Fatalf("Type() = %q, want %q", def.Type(), assetType)
		}
		if def.NewSpec() == nil {
			t.Fatalf("NewSpec(%q) = nil", assetType)
		}
	}

	if _, _, err := Decode(assetdomain.Spec{Type: assetdomain.TypeCompute}); err != nil {
		t.Fatalf("Decode(nil properties) error = %v", err)
	}
	if err := Validate(assetdomain.Spec{
		Type:       assetdomain.TypeCompute,
		Properties: map[string]any{"image": "ghcr.io/acme/api:1"},
	}, ValidationContext{}); err != nil {
		t.Fatalf("Validate(valid) error = %v", err)
	}
}

func TestCatalogIncludesUnknownExtraEntries(t *testing.T) {
	const extraType = "ZZTestOnly"
	savedCompute, hadCompute := catalogTemplates["Compute"]
	delete(catalogTemplates, "Compute")
	catalogTemplates[extraType] = CatalogTemplate{Type: extraType, Title: "extra"}
	defer func() {
		delete(catalogTemplates, extraType)
		if hadCompute {
			catalogTemplates["Compute"] = savedCompute
		}
	}()

	items := Catalog()
	seen := map[string]bool{}
	for _, item := range items {
		seen[item.Type] = true
	}
	if seen["Compute"] {
		t.Fatal("Catalog() returned a template that is no longer registered")
	}
	if !seen[extraType] {
		t.Fatal("Catalog() dropped an extra template entry")
	}
}
