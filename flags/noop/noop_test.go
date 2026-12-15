package noop

import (
	"context"
	"testing"

	"github.com/radryc/guardian/flags/provider"
)

func TestNoopProvider(t *testing.T) {
	p := New()
	if p.Name() != "noop" {
		t.Fatalf("name = %s", p.Name())
	}
	flags, err := p.Flags(context.Background())
	if err != nil || len(flags) != 0 {
		t.Fatalf("flags = %v, %v", flags, err)
	}
	res, err := p.Evaluate(context.Background(), "missing", provider.EvalContext{}, "fallback")
	if err != nil || res.Value != "fallback" || res.Reason != provider.ReasonDefault {
		t.Fatalf("evaluate = %+v, %v", res, err)
	}
}
