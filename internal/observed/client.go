package observed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/radryc/guardian/internal/awsobserve"
	"github.com/radryc/guardian/internal/gcpobserve"
	"github.com/radryc/guardian/internal/k8sobserve"
	"github.com/radryc/guardian/internal/netguard"
	"github.com/radryc/guardian/internal/onboarding"
	"github.com/radryc/guardian/internal/pusher/probes"
	"github.com/radryc/guardian/internal/tlsxutil"
)

const maxResponseBytes = 16 << 20

// Client talks to the pusher's observed-state read API.
type Client struct {
	BaseURL  string
	Token    string
	Provider string
	HTTP     *http.Client

	initErr error
}

// NewClient builds an observed API client. Timeout <= 0 uses 30s.
//
// When STRATA_TLS_MODE=required, http:// endpoints are upgraded to https://.
// STRATA_TLS_* also supplies the mTLS client certificate and CA bundle used to
// reach a TLS-enabled pusher read API.
func NewClient(baseURL, token string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	client := &Client{
		BaseURL:  strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Token:    strings.TrimSpace(token),
		Provider: "aws",
		HTTP:     &http.Client{Timeout: timeout},
	}
	client.BaseURL = tlsxutil.UpgradeURL(client.BaseURL, tlsxutil.HTTPSRequired())
	httpClient, enabled, err := tlsxutil.HTTPClient(tlsxutil.LegacyClient{}, timeout)
	if err != nil {
		client.initErr = err
	} else if enabled {
		client.HTTP = httpClient
	}
	client.HTTP = netguard.HardenClient(client.HTTP)
	return client
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any, out any) (bool, error) {
	if c == nil || c.BaseURL == "" {
		return false, fmt.Errorf("observed API URL is not configured")
	}
	if c.initErr != nil {
		return false, c.initErr
	}
	if err := netguard.ValidateURL(c.BaseURL); err != nil {
		return false, fmt.Errorf("observed API %s %s: endpoint URL is not allowed", method, path)
	}
	endpoint := c.BaseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return false, err
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		log.Printf("[observed] build request %s %s failed: %v", method, path, err)
		return false, fmt.Errorf("observed API %s %s: request could not be created", method, path)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		log.Printf("[observed] request %s %s failed: %v", method, path, err)
		return false, fmt.Errorf("observed API %s %s: request failed", method, path)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		log.Printf("[observed] read response %s %s failed: %v", method, path, err)
		return false, fmt.Errorf("observed API %s %s: response read failed", method, path)
	}
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		log.Printf("[observed] request %s %s returned HTTP status %d", method, path, resp.StatusCode)
		return false, fmt.Errorf("observed API %s %s: upstream request failed", method, path)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			log.Printf("[observed] decode response %s %s failed: %v", method, path, err)
			return false, fmt.Errorf("observed API %s %s: invalid response", method, path)
		}
	}
	return true, nil
}

// Stack fetches the latest observed state for one stack. found=false means the
// pusher has not observed it yet.
func (c *Client) Stack(ctx context.Context, account, region, stackName string) (awsobserve.StackState, bool, error) {
	query := url.Values{"region": {region}}
	if account != "" {
		query.Set("account", account)
	}
	var state awsobserve.StackState
	found, err := c.do(ctx, http.MethodGet, "/v1/aws/observed/stacks/"+url.PathEscape(stackName), query, nil, &state)
	if err != nil || !found {
		return awsobserve.StackState{}, found, err
	}
	return state, true, nil
}

// ListStacks lists the stacks the pusher has observed for an account/region.
func (c *Client) ListStacks(ctx context.Context, account, region string) ([]awsobserve.StackState, error) {
	query := url.Values{"region": {region}}
	if account != "" {
		query.Set("account", account)
	}
	var resp struct {
		Stacks []awsobserve.StackState `json:"stacks"`
	}
	if _, err := c.do(ctx, http.MethodGet, "/v1/aws/observed/stacks", query, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Stacks, nil
}

// GCPStacks lists the observed stacks for a GCP project/region. The response
// includes the Cloud Asset Inventory resource attached to each stack.
func (c *Client) GCPStacks(ctx context.Context, project, region string) ([]gcpobserve.StackState, error) {
	query := url.Values{"region": {region}}
	if project != "" {
		query.Set("project", project)
	}
	var resp struct {
		Stacks []gcpobserve.StackState `json:"stacks"`
	}
	if _, err := c.do(ctx, http.MethodGet, "/v1/gcp/observed/stacks", query, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Stacks, nil
}

// GCPStackResources lists the live resources for one GCP stack.
func (c *Client) GCPStackResources(ctx context.Context, project, region, stackName string) ([]gcpobserve.StackResource, error) {
	query := url.Values{"region": {region}}
	if project != "" {
		query.Set("project", project)
	}
	var resp struct {
		StackName string                     `json:"stackName"`
		Resources []gcpobserve.StackResource `json:"resources"`
	}
	if _, err := c.do(ctx, http.MethodGet, "/v1/gcp/observed/stacks/"+url.PathEscape(stackName)+"/resources", query, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Resources, nil
}

// K8sStacks lists the Kubernetes resource inventories held by a pusher.
func (c *Client) K8sStacks(ctx context.Context, cluster, namespace, partition, intent string) ([]k8sobserve.Inventory, error) {
	query := url.Values{}
	if cluster != "" {
		query.Set("cluster", cluster)
	}
	if namespace != "" {
		query.Set("namespace", namespace)
	}
	if partition != "" {
		query.Set("partition", partition)
	}
	if intent != "" {
		query.Set("intent", intent)
	}
	var resp struct {
		Stacks []k8sobserve.Inventory `json:"stacks"`
	}
	if _, err := c.do(ctx, http.MethodGet, "/v1/k8s/observed/stacks", query, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Stacks, nil
}

// Onboarding lists the customer stack descriptors published by the pusher.
func (c *Client) Onboarding(ctx context.Context, account, region string) ([]onboarding.Descriptor, error) {
	query := url.Values{"region": {region}}
	if account != "" {
		query.Set("account", account)
	}
	var resp struct {
		Descriptors []onboarding.Descriptor `json:"descriptors"`
	}
	if _, err := c.do(ctx, http.MethodGet, "/v1/aws/onboarding", query, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Descriptors, nil
}

// Probes returns the latest probe results held by a storeless pusher.
func (c *Client) Probes(ctx context.Context, partition string) ([]probes.Result, error) {
	query := url.Values{}
	if partition != "" {
		query.Set("partition", partition)
	}
	var resp struct {
		Probes []probes.Result `json:"probes"`
	}
	if _, err := c.do(ctx, http.MethodGet, "/v1/aws/probes", query, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Probes, nil
}

// Template fetches the live CloudFormation template for one stack.
func (c *Client) Template(ctx context.Context, account, region, stackName string) (string, error) {
	query := url.Values{"region": {region}}
	if account != "" {
		query.Set("account", account)
	}
	var resp struct {
		StackName string `json:"stackName"`
		Template  string `json:"template"`
	}
	if _, err := c.do(ctx, http.MethodGet, "/v1/aws/observed/stacks/"+url.PathEscape(stackName)+"/template", query, nil, &resp); err != nil {
		return "", err
	}
	return resp.Template, nil
}

// StackResources fetches the live logical-to-physical CloudFormation resource
// mapping for one stack.
func (c *Client) StackResources(ctx context.Context, account, region, stackName string) ([]awsobserve.StackResource, error) {
	query := url.Values{"region": {region}}
	if account != "" {
		query.Set("account", account)
	}
	var resp struct {
		StackName string                     `json:"stackName"`
		Resources []awsobserve.StackResource `json:"resources"`
	}
	if _, err := c.do(ctx, http.MethodGet, "/v1/aws/observed/stacks/"+url.PathEscape(stackName)+"/resources", query, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Resources, nil
}

// Refresh forces a live DescribeStacks (and optional drift detection) on the
// pusher for the given stacks, returning the refreshed state.
func (c *Client) Refresh(ctx context.Context, account, region string, stacks []string, detectDrift bool) ([]awsobserve.StackState, error) {
	var resp struct {
		Stacks []awsobserve.StackState `json:"stacks"`
	}
	body := map[string]any{
		"account":     account,
		"region":      region,
		"stacks":      stacks,
		"detectDrift": detectDrift,
	}
	if _, err := c.do(ctx, http.MethodPost, "/v1/aws/observed/refresh", nil, body, &resp); err != nil {
		return nil, err
	}
	return resp.Stacks, nil
}

// DiffSource asks the pusher to synthesize an in-memory CDK source tree and
// diff it against the live observed template.
func (c *Client) DiffSource(ctx context.Context, req awsobserve.SourceDiffRequest) (*awsobserve.SourceDiffResult, error) {
	var result awsobserve.SourceDiffResult
	if _, err := c.do(ctx, http.MethodPost, "/v1/aws/observed/diff", nil, req, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// Events returns recent observed events for one stack.
func (c *Client) Events(ctx context.Context, account, region, stackName string, since time.Time, limit int) ([]awsobserve.Event, error) {
	query := url.Values{"region": {region}, "stack": {stackName}}
	if account != "" {
		query.Set("account", account)
	}
	if !since.IsZero() {
		query.Set("since", since.UTC().Format(time.RFC3339Nano))
	}
	if limit > 0 {
		query.Set("limit", fmt.Sprintf("%d", limit))
	}
	var resp struct {
		Events []awsobserve.Event `json:"events"`
	}
	if _, err := c.do(ctx, http.MethodGet, "/v1/aws/observed/events", query, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Events, nil
}
