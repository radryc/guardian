// Package noop provides the default feature flag provider. Every evaluation
// returns the caller's declared default, so the feature can ship dark.
package noop

import (
	"context"

	"github.com/radryc/guardian/flags/provider"
)

// Provider is a flag provider that resolves nothing.
type Provider struct{}

func New() *Provider { return &Provider{} }

func (p *Provider) Name() string { return "noop" }

func (p *Provider) Flags(context.Context) ([]provider.Flag, error) { return []provider.Flag{}, nil }

func (p *Provider) Evaluate(_ context.Context, key string, _ provider.EvalContext, defaultValue any) (provider.Result, error) {
	return provider.Result{
		FlagKey: key,
		Value:   defaultValue,
		Reason:  provider.ReasonDefault,
	}, nil
}
