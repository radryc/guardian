package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/radryc/guardian/internal/clitoken"
	"github.com/radryc/guardian/internal/rollout"
)

// rolloutAPI is a thin client for the Guardian rollout operator API. It lets
// guardianctl read and act on KVS-backed rollouts without a local state dir.
type rolloutAPI struct {
	baseURL string
	token   string
	client  *http.Client
}

func defaultGuardianURL() string {
	for _, key := range []string{"GUARDIAN_URL", "GUARDIAN_UI_URL", "GUARDIAN_UI_BASE_URL"} {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	return ""
}

func newRolloutAPI(baseURL, token string) (*rolloutAPI, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, nil
	}
	if _, err := url.ParseRequestURI(baseURL); err != nil {
		return nil, fmt.Errorf("invalid Guardian URL %q: %w", baseURL, err)
	}
	if strings.TrimSpace(token) == "" {
		token = clitoken.Bearer()
	}
	if strings.TrimSpace(token) == "" {
		token = strings.TrimSpace(os.Getenv("GUARDIAN_TOKEN"))
	}
	return &rolloutAPI{
		baseURL: baseURL,
		token:   strings.TrimSpace(token),
		client:  &http.Client{Timeout: 20 * time.Second},
	}, nil
}

func (c *rolloutAPI) do(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	response, err := c.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var payload struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &payload)
		message := strings.TrimSpace(payload.Error)
		if message == "" {
			message = strings.TrimSpace(string(data))
		}
		if message == "" {
			message = response.Status
		}
		return fmt.Errorf("guardian API %s %s: %s", method, path, message)
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

func (c *rolloutAPI) list(ctx context.Context, all bool, partition, intent string) ([]*rollout.Execution, error) {
	query := url.Values{}
	if all {
		query.Set("all", "true")
	}
	if partition != "" {
		query.Set("partition", partition)
	}
	if intent != "" {
		query.Set("intent", intent)
	}
	path := "/api/rollouts"
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var payload struct {
		Rollouts []*rollout.Execution `json:"rollouts"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Rollouts, nil
}

func (c *rolloutAPI) get(ctx context.Context, id string) (*rollout.Execution, error) {
	var exec rollout.Execution
	if err := c.do(ctx, http.MethodGet, "/api/rollouts/"+url.PathEscape(id), nil, &exec); err != nil {
		return nil, err
	}
	return &exec, nil
}

func (c *rolloutAPI) delete(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/rollouts/"+url.PathEscape(id), nil, nil)
}

func (c *rolloutAPI) action(ctx context.Context, id, action, actor, reason string) (*rollout.Execution, error) {
	body := map[string]string{"actor": actor, "reason": reason}
	var exec rollout.Execution
	if err := c.do(ctx, http.MethodPost, "/api/rollouts/"+url.PathEscape(id)+"/"+action, body, &exec); err != nil {
		return nil, err
	}
	return &exec, nil
}
