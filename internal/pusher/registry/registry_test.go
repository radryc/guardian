package registry

import (
	"context"
	"testing"

	taskdomain "github.com/radryc/guardian/internal/domain/task"
)

type fakeDriver struct {
	typ      string
	validate error
}

func (f *fakeDriver) Type() string { return f.typ }

func (f *fakeDriver) Validate(map[string]any) error { return f.validate }

func (f *fakeDriver) Check(context.Context, AssetInput) error { return nil }

func (f *fakeDriver) Diff(context.Context, AssetInput) (taskdomain.DriftReport, error) {
	return taskdomain.DriftReport{}, nil
}

func (f *fakeDriver) Apply(context.Context, AssetInput) (AssetResult, error) {
	return AssetResult{}, nil
}

func (f *fakeDriver) Destroy(context.Context, AssetInput) error { return nil }

func TestRegisterAndGet(t *testing.T) {
	t.Parallel()

	reg := New()
	driver := &fakeDriver{typ: "Compute"}
	reg.Register(driver)

	got, ok := reg.Get("Compute")
	if !ok || got != driver {
		t.Fatalf("Get(Compute) = (%v, %v)", got, ok)
	}
	if _, ok := reg.Get("Missing"); ok {
		t.Fatal("Get(Missing) returned a driver")
	}
}

func TestRegisterNilIsIgnored(t *testing.T) {
	t.Parallel()

	reg := New()
	reg.Register(nil)
	reg.RegisterAs("Compute", nil)
	if _, ok := reg.Get("Compute"); ok {
		t.Fatal("nil driver was registered")
	}
}

func TestRegisterAsOverrides(t *testing.T) {
	t.Parallel()

	reg := New()
	first := &fakeDriver{typ: "Kind"}
	second := &fakeDriver{typ: "Kind"}
	reg.Register(first)
	reg.RegisterAs("Alias", second)

	if got, _ := reg.Get("Kind"); got != first {
		t.Fatalf("Get(Kind) = %v, want first", got)
	}
	if got, _ := reg.Get("Alias"); got != second {
		t.Fatalf("Get(Alias) = %v, want second", got)
	}
}

func TestNilRegistryGet(t *testing.T) {
	t.Parallel()

	var reg *Registry
	if _, ok := reg.Get("Compute"); ok {
		t.Fatal("nil registry returned a driver")
	}
}

func TestRegisterAsInitializesMap(t *testing.T) {
	t.Parallel()

	reg := &Registry{}
	driver := &fakeDriver{typ: "Config"}
	reg.RegisterAs("Config", driver)
	if got, ok := reg.Get("Config"); !ok || got != driver {
		t.Fatalf("Get(Config) = (%v, %v)", got, ok)
	}
}
