package assets

import (
	"testing"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
)

func validCtx() ValidationContext {
	return ValidationContext{AssetTypes: map[string]string{
		"api":    assetdomain.TypeCompute,
		"data":   assetdomain.TypeVolume,
		"cfg":    assetdomain.TypeConfig,
		"secret": assetdomain.TypeSecret,
	}}
}

func TestConfigValidate(t *testing.T) {
	t.Parallel()

	valid := []*ConfigSpec{
		{},
		{Format: "yaml", Data: map[string]string{"a": "b"}},
		{Format: "json", Content: `{"a":1}`},
		{Format: "binary", Content: "aGVsbG8=", Data: map[string]string{"a": "aGVsbG8="}},
		{Format: "toml", Data: map[string]string{"a": "b"}},
		{Format: "ini"},
		{Format: "cfg"},
	}
	for _, spec := range valid {
		if err := (configDefinition{}).Validate(spec, validCtx()); err != nil {
			t.Fatalf("Validate(%+v): %v", spec, err)
		}
	}

	invalid := []*ConfigSpec{
		{Format: "xml"},
		{Format: "yaml", Data: map[string]string{"": "x"}},
		{Format: "yaml", Data: map[string]string{"a": " "}},
		{Format: "binary", Content: "not-base64!"},
		{Format: "binary", Data: map[string]string{"a": "not-base64!"}},
	}
	for _, spec := range invalid {
		if err := (configDefinition{}).Validate(spec, validCtx()); err == nil {
			t.Fatalf("Validate accepted %+v", spec)
		}
	}
	if err := (configDefinition{}).Validate("wrong", validCtx()); err == nil {
		t.Fatal("Validate accepted a wrong spec type")
	}
}

func TestNetworkAndVolumeValidate(t *testing.T) {
	t.Parallel()

	validNetworks := []*NetworkSpec{
		{}, {Driver: "bridge"}, {Driver: "overlay", Scope: "partition"},
		{Driver: "host", Scope: "cluster"}, {Driver: "none", CIDR: "10.0.0.0/24"},
	}
	for _, spec := range validNetworks {
		if err := (networkDefinition{}).Validate(spec, validCtx()); err != nil {
			t.Fatalf("network %+v: %v", spec, err)
		}
	}
	for _, spec := range []*NetworkSpec{
		{Driver: "macvlan"}, {Scope: "global"}, {CIDR: "not-a-cidr"},
	} {
		if err := (networkDefinition{}).Validate(spec, validCtx()); err == nil {
			t.Fatalf("network accepted %+v", spec)
		}
	}
	if err := (networkDefinition{}).Validate(1, validCtx()); err == nil {
		t.Fatal("network accepted a wrong spec type")
	}

	ephemeral := true
	validVolumes := []*VolumeSpec{
		{}, {AccessMode: "ReadWriteOnce"}, {AccessMode: "ReadWriteMany"},
		{AccessMode: "ReadOnlyMany"}, {Ephemeral: &ephemeral},
		{ObserveExisting: true, ExistingID: "vol-1"},
	}
	for _, spec := range validVolumes {
		if err := (volumeDefinition{}).Validate(spec, validCtx()); err != nil {
			t.Fatalf("volume %+v: %v", spec, err)
		}
	}
	for _, spec := range []*VolumeSpec{
		{AccessMode: "ReadWriteOncePod"},
		{ObserveExisting: true, Ephemeral: &ephemeral},
	} {
		if err := (volumeDefinition{}).Validate(spec, validCtx()); err == nil {
			t.Fatalf("volume accepted %+v", spec)
		}
	}
	if err := (volumeDefinition{}).Validate(1, validCtx()); err == nil {
		t.Fatal("volume accepted a wrong spec type")
	}
}

func TestLoadBalancerValidate(t *testing.T) {
	t.Parallel()

	port := 8080
	external := 18080
	valid := []*LoadBalancerSpec{
		{Targets: []string{"api"}, Listeners: []ListenerSpec{{Port: &port}}},
		{ExistingName: "existing", Listeners: []ListenerSpec{{Port: &port, ExternalPort: &external}}},
		{Targets: []string{"api"}, Config: "cfg", ServiceType: "NodePort", Listeners: []ListenerSpec{{Port: &port, Dynamic: true}}},
	}
	for _, spec := range valid {
		if err := (loadBalancerDefinition{}).Validate(spec, validCtx()); err != nil {
			t.Fatalf("lb %+v: %v", spec, err)
		}
	}

	invalid := []*LoadBalancerSpec{
		{Listeners: []ListenerSpec{{Port: &port}}},
		{Targets: []string{"missing"}, Listeners: []ListenerSpec{{Port: &port}}},
		{Targets: []string{"api"}},
		{Targets: []string{"api"}, Listeners: []ListenerSpec{{}}},
		{Targets: []string{"api"}, Listeners: []ListenerSpec{{Port: &port, ExternalPort: intPtr(0)}}},
		{Targets: []string{"api"}, Listeners: []ListenerSpec{{Port: &port, Dynamic: true, ExternalPort: &external}}},
		{Targets: []string{"api"}, Config: "missing", Listeners: []ListenerSpec{{Port: &port}}},
		{Targets: []string{"api"}, ServiceType: "Ingress", Listeners: []ListenerSpec{{Port: &port}}},
	}
	for _, spec := range invalid {
		if err := (loadBalancerDefinition{}).Validate(spec, validCtx()); err == nil {
			t.Fatalf("lb accepted %+v", spec)
		}
	}
	if err := (loadBalancerDefinition{}).Validate("wrong", validCtx()); err == nil {
		t.Fatal("lb accepted a wrong spec type")
	}
}

func TestObjectStoreValidate(t *testing.T) {
	t.Parallel()

	valid := []*ObjectStoreSpec{
		{Engine: "minio"},
		{Engine: "s3", Endpoint: "https://s3.example", Buckets: []string{"a"}},
		{Engine: "minio", Volume: "data"},
		{Engine: "minio", Config: "cfg"},
		{Engine: "s3", AccessKeyID: "a", SecretAccessKey: "b"},
	}
	for _, spec := range valid {
		if err := (objectStoreDefinition{}).Validate(spec, validCtx()); err != nil {
			t.Fatalf("objectstore %+v: %v", spec, err)
		}
	}
	for _, spec := range []*ObjectStoreSpec{
		{},
		{Engine: "minio", Volume: "missing"},
		{Engine: "minio", Config: "missing"},
		{Engine: "s3", AccessKeyID: "a"},
		{Engine: "s3", SecretAccessKey: "b"},
		{Engine: "s3", Buckets: []string{""}},
	} {
		if err := (objectStoreDefinition{}).Validate(spec, validCtx()); err == nil {
			t.Fatalf("objectstore accepted %+v", spec)
		}
	}
	if err := (objectStoreDefinition{}).Validate(1, validCtx()); err == nil {
		t.Fatal("objectstore accepted a wrong spec type")
	}
}

func TestObservabilityValidate(t *testing.T) {
	t.Parallel()

	valid := []*ObservabilitySpec{
		{Mode: "auto"},
		{Config: "cfg"},
		{Endpoint: "http://collector:4317"},
		{Exporters: []string{"otlp"}},
		{Provider: "otel", Mode: "sidecar", Targets: []string{"api"}, Receivers: []string{"otlp"}, Exporters: []string{"otlp"}},
	}
	for _, spec := range valid {
		if err := (observabilityDefinition{}).Validate(spec, validCtx()); err != nil {
			t.Fatalf("observability %+v: %v", spec, err)
		}
	}
	for _, spec := range []*ObservabilitySpec{
		{},
		{Provider: "datadog"},
		{Mode: "daemon"},
		{Config: "missing"},
		{Volume: "missing"},
		{Mode: "auto", Targets: []string{"missing"}},
		{Mode: "auto", Targets: []string{""}},
		{Mode: "auto", Receivers: []string{""}},
		{Mode: "auto", Exporters: []string{""}},
	} {
		if err := (observabilityDefinition{}).Validate(spec, validCtx()); err == nil {
			t.Fatalf("observability accepted %+v", spec)
		}
	}
	if err := (observabilityDefinition{}).Validate(1, validCtx()); err == nil {
		t.Fatal("observability accepted a wrong spec type")
	}
}

func TestSQLDatabaseValidate(t *testing.T) {
	t.Parallel()

	port := 5432
	valid := []*SQLDatabaseSpec{
		{Engine: "postgres"},
		{Engine: "mysql", Volume: "data", Config: "cfg", Port: &port},
	}
	for _, def := range []string{assetdomain.TypeDatabase, assetdomain.TypeSQLDatabase} {
		d := sqlDatabaseDefinition{typeName: def}
		for _, spec := range valid {
			if err := d.Validate(spec, validCtx()); err != nil {
				t.Fatalf("%s %+v: %v", def, spec, err)
			}
		}
		for _, spec := range []*SQLDatabaseSpec{
			{},
			{Engine: "postgres", Volume: "missing"},
			{Engine: "postgres", Config: "missing"},
			{Engine: "postgres", Port: intPtr(0)},
			{Engine: "postgres", Port: intPtr(-1)},
		} {
			if err := d.Validate(spec, validCtx()); err == nil {
				t.Fatalf("%s accepted %+v", def, spec)
			}
		}
		if err := d.Validate(1, validCtx()); err == nil {
			t.Fatalf("%s accepted a wrong spec type", def)
		}
	}
}

func TestCDKStackAndObservedResourceValidate(t *testing.T) {
	t.Parallel()

	if err := (cdkStackDefinition{}).Validate(&CDKStackSpec{Context: map[string]string{"a": "b"}}, validCtx()); err != nil {
		t.Fatalf("cdk: %v", err)
	}
	for _, spec := range []*CDKStackSpec{
		{Context: map[string]string{"": "b"}},
		{Context: map[string]string{"a": ""}},
		{Env: map[string]any{"": 1}},
	} {
		if err := (cdkStackDefinition{}).Validate(spec, validCtx()); err == nil {
			t.Fatalf("cdk accepted %+v", spec)
		}
	}
	if err := (cdkStackDefinition{}).Validate(1, validCtx()); err == nil {
		t.Fatal("cdk accepted a wrong spec type")
	}

	if err := (observedResourceDefinition{}).Validate(&ObservedResourceSpec{Provider: "gcp"}, validCtx()); err != nil {
		t.Fatalf("observed: %v", err)
	}
	if err := (observedResourceDefinition{}).Validate(&ObservedResourceSpec{}, validCtx()); err == nil {
		t.Fatal("observed accepted a missing provider")
	}
	if err := (observedResourceDefinition{}).Validate(1, validCtx()); err == nil {
		t.Fatal("observed accepted a wrong spec type")
	}

	if err := (k8sResourceDefinition{}).Validate(&K8sResourceSpec{Namespace: "ns"}, validCtx()); err != nil {
		t.Fatalf("k8s resource: %v", err)
	}
	if err := (k8sResourceDefinition{}).Validate(1, validCtx()); err == nil {
		t.Fatal("k8s resource accepted a wrong spec type")
	}
}

func TestWrongSpecTypeForEveryDefinition(t *testing.T) {
	t.Parallel()

	for _, item := range Catalog() {
		def, ok := DefinitionFor(item.Type)
		if !ok {
			t.Fatalf("no definition for %s", item.Type)
		}
		if err := def.Validate("wrong", validCtx()); err == nil {
			t.Fatalf("%s accepted a wrong spec type", item.Type)
		}
	}
}

func TestHintHelpers(t *testing.T) {
	t.Parallel()

	paths := map[string]string{
		" ports[0].name ":     "ports[].name",
		".ports[12].hostPort": "ports[].hostPort",
		"":                    "",
	}
	for in, want := range paths {
		if got := NormalizeHintPath(in); got != want {
			t.Fatalf("NormalizeHintPath(%q) = %q, want %q", in, got, want)
		}
	}

	if err := ValidateAssetHints([]assetdomain.Hint{{Path: "a", Description: "d"}}); err != nil {
		t.Fatalf("ValidateAssetHints: %v", err)
	}
	for _, hints := range [][]assetdomain.Hint{
		{{Path: "", Description: "d"}},
		{{Path: "a", Description: ""}},
		{{Path: "assets.x.y", Description: "d"}},
		{{Path: "outputs.x", Description: "d"}},
	} {
		if err := ValidateAssetHints(hints); err == nil {
			t.Fatalf("ValidateAssetHints accepted %+v", hints)
		}
	}

	names := map[string]struct{}{"api": {}}
	if err := ValidateIntentHints([]assetdomain.Hint{
		{Path: "outputs.url", Description: "d"},
		{Path: "assets.api.port", Description: "d"},
	}, names); err != nil {
		t.Fatalf("ValidateIntentHints: %v", err)
	}
	for _, hints := range [][]assetdomain.Hint{
		{{Path: "outputs.", Description: "d"}},
		{{Path: "assets.api", Description: "d"}},
		{{Path: "assets.missing.port", Description: "d"}},
		{{Path: "plain", Description: "d"}},
		{{Path: "", Description: "d"}},
		{{Path: "outputs.x", Description: ""}},
	} {
		if err := ValidateIntentHints(hints, names); err == nil {
			t.Fatalf("ValidateIntentHints accepted %+v", hints)
		}
	}
}

func TestResolveHints(t *testing.T) {
	t.Parallel()

	resolved := ResolveAssetHints(
		assetdomain.TypeCompute,
		"api",
		[]assetdomain.Hint{{Path: "image", Description: "override"}},
		[]assetdomain.Hint{
			{Path: "assets.api.replicas", Description: "intent"},
			{Path: "assets.other.replicas", Description: "ignore"},
			{Path: "outputs.url", Description: "ignore"},
		},
	)
	if len(resolved) == 0 {
		t.Fatal("ResolveAssetHints returned nothing")
	}
	foundImage, foundReplicas := false, false
	for _, hint := range resolved {
		switch hint.Path {
		case "image":
			foundImage = true
			if hint.Description != "override" {
				t.Fatalf("image hint = %+v", hint)
			}
		case "replicas":
			foundReplicas = true
			if hint.Description != "intent" {
				t.Fatalf("replicas hint = %+v", hint)
			}
		}
	}
	if !foundImage || !foundReplicas {
		t.Fatalf("resolved hints = %+v", resolved)
	}

	outputs := ResolveIntentOutputHints([]assetdomain.Hint{
		{Path: "outputs.url", Description: "url"},
		{Path: "assets.api.port", Description: "ignore"},
	})
	if len(outputs) != 1 || outputs[0].Path != "outputs.url" {
		t.Fatalf("output hints = %+v", outputs)
	}

	if hints := defaultHintsForType("Nope"); hints != nil {
		t.Fatalf("defaultHintsForType unknown = %+v", hints)
	}
	if hints := defaultHintsForType(assetdomain.TypeCompute); len(hints) == 0 {
		t.Fatal("defaultHintsForType compute is empty")
	}
}

func TestMergeAndCloneHints(t *testing.T) {
	t.Parallel()

	base := []CatalogHint{
		{Path: "a", Description: "base-a"},
		{Path: "b[0].x", Description: "base-b"},
	}
	merged := mergeCatalogHints(base,
		[]CatalogHint{{Path: "a", Description: "new-a"}, {Path: "", Description: "skip"}},
		[]CatalogHint{{Path: "c", Description: "new-c"}},
	)
	if len(merged) != 3 {
		t.Fatalf("merged = %+v", merged)
	}
	if merged[0].Description != "new-a" || merged[1].Path != "b[].x" || merged[2].Path != "c" {
		t.Fatalf("merged = %+v", merged)
	}

	if clone := cloneCatalogHints(nil); clone != nil {
		t.Fatalf("clone nil = %+v", clone)
	}
	clone := cloneCatalogHints(base)
	if len(clone) != len(base) || clone[1].Path != "b[].x" {
		t.Fatalf("clone = %+v", clone)
	}
	clone[0].Description = "mutated"
	if base[0].Description != "base-a" {
		t.Fatal("clone aliased the base slice")
	}
}

func TestCatalogSurface(t *testing.T) {
	t.Parallel()

	catalog := Catalog()
	if len(catalog) == 0 {
		t.Fatal("Catalog is empty")
	}
	for _, item := range catalog {
		if item.Type == "" || item.Title == "" || item.Category == "" {
			t.Fatalf("incomplete catalog item: %+v", item)
		}
		if _, ok := CatalogFor(item.Type); !ok {
			t.Fatalf("CatalogFor(%q) missing", item.Type)
		}
	}
	if _, ok := CatalogFor("Nope"); ok {
		t.Fatal("CatalogFor found an unknown type")
	}
}

func intPtr(v int) *int { return &v }

func TestRequiredStringHelpers(t *testing.T) {
	t.Parallel()

	if err := requireString("x", "f"); err != nil {
		t.Fatal(err)
	}
	if err := requireString(" ", "f"); err == nil {
		t.Fatal("requireString accepted blank")
	}
	if err := requirePositiveInt(intPtr(1), "f"); err != nil {
		t.Fatal(err)
	}
	if err := requirePositiveInt(intPtr(0), "f"); err == nil {
		t.Fatal("requirePositiveInt accepted 0")
	}
	if err := optionalPositiveInt(intPtr(0), "f"); err == nil {
		t.Fatal("optionalPositiveInt accepted 0")
	}
	if err := optionalPositiveInt(nil, "f"); err != nil {
		t.Fatalf("optionalPositiveInt(nil) = %v", err)
	}
	if err := requireAbsolutePath("/x", "f"); err != nil {
		t.Fatal(err)
	}
	if err := requireAbsolutePath("x", "f"); err == nil {
		t.Fatal("requireAbsolutePath accepted a relative path")
	}
	if err := validateStringList([]string{"a"}, "f"); err != nil {
		t.Fatal(err)
	}
	if err := validateStringList([]string{""}, "f"); err == nil {
		t.Fatal("validateStringList accepted blank")
	}
	if err := validateAssetRef(validCtx(), "api", assetdomain.TypeCompute, "f"); err != nil {
		t.Fatal(err)
	}
	if err := validateAssetRef(validCtx(), "api", assetdomain.TypeConfig, "f"); err == nil {
		t.Fatal("validateAssetRef accepted a mismatched type")
	}
	if err := validateAssetRef(validCtx(), "", assetdomain.TypeCompute, "f"); err == nil {
		t.Fatal("validateAssetRef accepted an empty ref")
	}
}

func TestStringListUnmarshal(t *testing.T) {
	t.Parallel()

	var list StringList
	if err := list.UnmarshalJSON([]byte(`["a","b"]`)); err != nil || len(list) != 2 {
		t.Fatalf("UnmarshalJSON = %+v, %v", list, err)
	}
	if err := list.UnmarshalJSON([]byte(`"single"`)); err != nil || len(list) != 1 || list[0] != "single" {
		t.Fatalf("UnmarshalJSON single = %+v, %v", list, err)
	}
	if err := list.UnmarshalJSON([]byte(`123`)); err == nil {
		t.Fatal("UnmarshalJSON accepted a number")
	}
	if err := list.UnmarshalJSON([]byte(`["a", 1]`)); err == nil {
		t.Fatal("UnmarshalJSON accepted a non-string element")
	}
	if err := list.UnmarshalJSON([]byte(`not json`)); err == nil {
		t.Fatal("UnmarshalJSON accepted garbage")
	}
}
