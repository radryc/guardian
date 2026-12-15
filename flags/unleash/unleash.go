// Package unleash provides an OpenFeature-style provider backed by an Unleash
// client feature API, with last-known-good caching.
package unleash

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/radryc/guardian/flags/provider"
)

// Provider fetches toggles from Unleash and evaluates locally.
type Provider struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
	CacheTTL   time.Duration
	now        func() time.Time
	mu         sync.Mutex
	flags      map[string]provider.Flag
	fetchedAt  time.Time
}

// New creates an Unleash provider pointed at the base URL (for example
// https://unleash.example/api). The client features endpoint is appended.
func New(baseURL, token string, client *http.Client) *Provider {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	return &Provider{
		BaseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Token:      strings.TrimSpace(token),
		HTTPClient: client,
		CacheTTL:   5 * time.Second,
		now:        time.Now,
		flags:      map[string]provider.Flag{},
	}
}

func (p *Provider) Name() string { return "unleash" }

type unleashFeature struct {
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	Variants []struct {
		Name    string `json:"name"`
		Payload struct {
			Type  string `json:"type"`
			Value string `json:"value"`
		} `json:"payload"`
	} `json:"variants"`
}

type unleashResponse struct {
	Features []unleashFeature `json:"features"`
}

// Flags returns the cached snapshot, refreshing when stale.
func (p *Provider) Flags(ctx context.Context) ([]provider.Flag, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.flags) > 0 && p.now().Sub(p.fetchedAt) < p.CacheTTL {
		return p.snapshotLocked(), nil
	}
	if err := p.refreshLocked(ctx); err != nil {
		if len(p.flags) > 0 {
			return p.snapshotLocked(), nil
		}
		return nil, err
	}
	return p.snapshotLocked(), nil
}

func (p *Provider) snapshotLocked() []provider.Flag {
	keys := make([]string, 0, len(p.flags))
	for k := range p.flags {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]provider.Flag, 0, len(keys))
	for _, k := range keys {
		out = append(out, p.flags[k])
	}
	return out
}

func (p *Provider) refreshLocked(ctx context.Context) error {
	if p.BaseURL == "" {
		return fmt.Errorf("unleash: base URL is required")
	}
	endpoint := p.BaseURL
	if !strings.HasSuffix(endpoint, "/client/features") {
		endpoint += "/client/features"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if p.Token != "" {
		req.Header.Set("Authorization", p.Token)
	}
	resp, err := p.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("unleash: fetch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("unleash: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	var payload unleashResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return fmt.Errorf("unleash: decode: %w", err)
	}
	flags := make(map[string]provider.Flag, len(payload.Features))
	for _, feature := range payload.Features {
		name := strings.TrimSpace(feature.Name)
		if name == "" {
			continue
		}
		variants := map[string]any{"off": false, "on": true}
		declared := make([]string, 0, len(feature.Variants))
		for _, variant := range feature.Variants {
			if variant.Name == "" {
				continue
			}
			value := parsePayloadValue(variant.Payload.Value)
			variants[variant.Name] = value
			declared = append(declared, variant.Name)
		}
		defaultVariant := "off"
		if feature.Enabled {
			if len(declared) > 0 {
				sort.Strings(declared)
				defaultVariant = declared[0]
				for _, name := range declared {
					if name == "on" {
						defaultVariant = "on"
						break
					}
				}
			} else {
				defaultVariant = "on"
			}
		}
		flags[name] = provider.Flag{
			Key:            name,
			Variants:       variants,
			DefaultVariant: defaultVariant,
		}
	}
	p.flags = flags
	p.fetchedAt = p.now()
	return nil
}

func parsePayloadValue(raw string) any {
	trimmed := strings.TrimSpace(raw)
	if strings.EqualFold(trimmed, "true") {
		return true
	}
	if strings.EqualFold(trimmed, "false") {
		return false
	}
	if n, err := strconv.ParseFloat(trimmed, 64); err == nil {
		return n
	}
	var parsed any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
		return parsed
	}
	return raw
}

// Evaluate resolves a flag against the cached snapshot. Unknown flags and
// unavailable upstream return the caller default with reason DEFAULT.
func (p *Provider) Evaluate(ctx context.Context, key string, evalCtx provider.EvalContext, defaultValue any) (provider.Result, error) {
	flags, err := p.Flags(ctx)
	if err != nil {
		return provider.Result{FlagKey: key, Value: defaultValue, Reason: provider.ReasonDefault, Warning: err.Error()}, nil
	}
	for _, flag := range flags {
		if flag.Key == key {
			return provider.EvaluateFlag(flag, evalCtx, defaultValue)
		}
	}
	return provider.Result{FlagKey: key, Value: defaultValue, Reason: provider.ReasonDefault}, nil
}
