// Package flagsdk is the Go feature flag SDK. It caches a snapshot from
// strata-flags (polling or SSE) and evaluates locally with deterministic
// bucketing so flag evaluation never requires a network round trip.
package flagsdk

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/radryc/guardian/flags/provider"
)

type snapshot struct {
	Version int64           `json:"version"`
	Flags   []provider.Flag `json:"flags"`
}

// Client caches flag definitions for one tenant/partition.
type Client struct {
	BaseURL      string
	Token        string
	Tenant       string
	Partition    string
	HTTPClient   *http.Client
	PollInterval time.Duration
	RetryDelay   time.Duration

	mu      sync.RWMutex
	flags   map[string]provider.Flag
	version int64
}

// NewClient creates a client pointed at a strata-flags base URL.
func NewClient(baseURL, token, tenant, partition string) *Client {
	if strings.TrimSpace(tenant) == "" {
		tenant = "default"
	}
	if strings.TrimSpace(partition) == "" {
		partition = "default"
	}
	return &Client{
		BaseURL:      strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Token:        strings.TrimSpace(token),
		Tenant:       tenant,
		Partition:    partition,
		HTTPClient:   &http.Client{Timeout: 10 * time.Second},
		PollInterval: 2 * time.Second,
		RetryDelay:   500 * time.Millisecond,
		flags:        map[string]provider.Flag{},
	}
}

// Version returns the last applied snapshot version.
func (c *Client) Version() int64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.version
}

// Flags returns a copy of the cached flags.
func (c *Client) Flags() []provider.Flag {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]provider.Flag, 0, len(c.flags))
	for _, flag := range c.flags {
		out = append(out, flag)
	}
	return out
}

// SetSnapshot replaces the cached snapshot; useful for offline SDK use/tests.
func (c *Client) SetSnapshot(flags []provider.Flag, version int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.flags = make(map[string]provider.Flag, len(flags))
	for _, flag := range flags {
		c.flags[flag.Key] = flag
	}
	c.version = version
}

func (c *Client) apply(snap snapshot) {
	c.SetSnapshot(snap.Flags, snap.Version)
}

// Refresh fetches a fresh snapshot.
func (c *Client) Refresh(ctx context.Context) error {
	if c.BaseURL == "" {
		return fmt.Errorf("flags sdk: base URL is required")
	}
	u, err := url.Parse(c.BaseURL + "/v1/flags")
	if err != nil {
		return err
	}
	q := u.Query()
	q.Set("tenant", c.Tenant)
	q.Set("partition", c.Partition)
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("flags sdk: refresh: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("flags sdk: refresh HTTP %d", resp.StatusCode)
	}
	var snap snapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		return fmt.Errorf("flags sdk: decode snapshot: %w", err)
	}
	c.apply(snap)
	return nil
}

// StartPolling refreshes the snapshot on an interval until ctx is cancelled.
// The first refresh runs immediately.
func (c *Client) StartPolling(ctx context.Context) {
	interval := c.PollInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	go func() {
		_ = c.Refresh(ctx)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = c.Refresh(ctx)
			}
		}
	}()
}

// Watch streams SSE snapshots and reconnects with backoff until ctx is
// cancelled. A flag update or kill switch is visible on the next evaluation.
func (c *Client) Watch(ctx context.Context) error {
	if c.BaseURL == "" {
		return fmt.Errorf("flags sdk: base URL is required")
	}
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := c.watchOnce(ctx); err != nil && ctx.Err() == nil {
			delay := c.RetryDelay
			if delay <= 0 {
				delay = 500 * time.Millisecond
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}
	}
}

func (c *Client) watchOnce(ctx context.Context) error {
	u, err := url.Parse(c.BaseURL + "/v1/flags/stream")
	if err != nil {
		return err
	}
	q := u.Query()
	q.Set("tenant", c.Tenant)
	q.Set("partition", c.Partition)
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("flags sdk: stream HTTP %d", resp.StatusCode)
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var data strings.Builder
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data:") {
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
			continue
		}
		if strings.TrimSpace(line) == "" && data.Len() > 0 {
			var snap snapshot
			if err := json.Unmarshal([]byte(data.String()), &snap); err == nil {
				c.apply(snap)
			}
			data.Reset()
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return nil
}

// Evaluate resolves a flag locally from the cached snapshot. Unknown flags
// return defaultValue with reason DEFAULT; no error is returned.
func (c *Client) Evaluate(key string, evalCtx provider.EvalContext, defaultValue any) provider.Result {
	if strings.TrimSpace(evalCtx.Tenant) == "" {
		evalCtx.Tenant = c.Tenant
	}
	if strings.TrimSpace(evalCtx.Partition) == "" {
		evalCtx.Partition = c.Partition
	}
	c.mu.RLock()
	flag, ok := c.flags[key]
	c.mu.RUnlock()
	if !ok {
		return provider.Result{FlagKey: key, Value: defaultValue, Reason: provider.ReasonDefault}
	}
	result, err := provider.EvaluateFlag(flag, evalCtx, defaultValue)
	if err != nil {
		return provider.Result{FlagKey: key, Value: defaultValue, Reason: provider.ReasonDefault, Warning: err.Error()}
	}
	return result
}

func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return http.DefaultClient
}
