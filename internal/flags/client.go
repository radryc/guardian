package flags

import (
	"context"

	"github.com/radryc/guardian/flags/noop"
	"github.com/radryc/guardian/flags/provider"
	flagsdk "github.com/radryc/guardian/flags/sdk/go"
)

// Client wraps the Go flag SDK for Guardian-side flag reads.
type Client struct {
	sdk *flagsdk.Client
}

// NewClient creates a Guardian flag client for a tenant/partition.
func NewClient(baseURL, token, tenant, partition string) *Client {
	return &Client{sdk: flagsdk.NewClient(baseURL, token, tenant, partition)}
}

// Refresh fetches a snapshot from strata-flags.
func (c *Client) Refresh(ctx context.Context) error {
	if c == nil || c.sdk == nil {
		return nil
	}
	return c.sdk.Refresh(ctx)
}

// Evaluate resolves a flag from the cached snapshot. When c is nil, the noop
// provider is used so every evaluation returns the caller default.
func (c *Client) Evaluate(key string, evalCtx provider.EvalContext, defaultValue any) provider.Result {
	if c == nil || c.sdk == nil {
		result, _ := noop.New().Evaluate(context.Background(), key, evalCtx, defaultValue)
		return result
	}
	return c.sdk.Evaluate(key, evalCtx, defaultValue)
}

// Provider returns the underlying SDK as a provider.Provider.
func (c *Client) Provider() provider.Provider {
	if c == nil || c.sdk == nil {
		return noop.New()
	}
	return &sdkProvider{sdk: c.sdk}
}

type sdkProvider struct {
	sdk *flagsdk.Client
}

func (p *sdkProvider) Name() string { return "strata-flags" }

func (p *sdkProvider) Flags(context.Context) ([]provider.Flag, error) {
	return p.sdk.Flags(), nil
}

func (p *sdkProvider) Evaluate(_ context.Context, key string, evalCtx provider.EvalContext, defaultValue any) (provider.Result, error) {
	return p.sdk.Evaluate(key, evalCtx, defaultValue), nil
}
