package runbook

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// HTTPDoer is the subset of *http.Client used by the actions. It lets tests
// substitute a recorder.
type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

func doerOr(client HTTPDoer) HTTPDoer {
	if client != nil {
		return client
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// ProbeRun performs an HTTP probe and fails when the response does not match
// the expected status or exceeds the latency budget.
//
// with:
//
//	url          required target
//	method       GET (default), HEAD, or POST
//	expectStatus 200 (default); accepts "200" or "200,204"
//	maxLatency   optional duration (e.g. 750ms)
//	retries      optional extra attempts (default 0)
//	header.NAME  optional request header
func ProbeRun(ctx context.Context, client HTTPDoer, with map[string]string) (string, error) {
	target := strings.TrimSpace(with["url"])
	if target == "" {
		return "", fmt.Errorf("probe.run requires with.url")
	}
	method := strings.ToUpper(strings.TrimSpace(with["method"]))
	if method == "" {
		method = http.MethodGet
	}
	expected := parseStatusList(with["expectStatus"])
	if len(expected) == 0 {
		expected = []int{http.StatusOK}
	}
	maxLatency, err := parseOptionalDuration(with["maxLatency"])
	if err != nil {
		return "", fmt.Errorf("probe.run maxLatency: %w", err)
	}
	retries := 0
	if raw := strings.TrimSpace(with["retries"]); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 || parsed > 10 {
			return "", fmt.Errorf("probe.run retries must be 0-10")
		}
		retries = parsed
	}
	var lastErr error
	for attempt := 0; attempt <= retries; attempt++ {
		started := time.Now()
		req, err := http.NewRequestWithContext(ctx, method, target, nil)
		if err != nil {
			return "", err
		}
		for key, value := range with {
			if name, ok := strings.CutPrefix(key, "header."); ok && strings.TrimSpace(name) != "" {
				req.Header.Set(name, value)
			}
		}
		resp, err := doerOr(client).Do(req)
		elapsed := time.Since(started)
		if err != nil {
			lastErr = err
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		resp.Body.Close()
		if !containsStatus(expected, resp.StatusCode) {
			lastErr = fmt.Errorf("probe.run: status %d not in %v", resp.StatusCode, expected)
			continue
		}
		if maxLatency > 0 && elapsed > maxLatency {
			lastErr = fmt.Errorf("probe.run: latency %s exceeds %s", elapsed.Round(time.Millisecond), maxLatency)
			continue
		}
		return fmt.Sprintf("probe.run %s status=%d latency=%s", target, resp.StatusCode, elapsed.Round(time.Millisecond)), nil
	}
	return "", lastErr
}

// KestrelIssue creates a Kestrel issue (or comment) through its HTTP API.
//
// with:
//
//	url       required Kestrel endpoint
//	title     required issue title
//	body      optional markdown body
//	severity  optional info|warning|critical (default info)
//	tags      optional comma-separated tags
//	runId     set automatically by callers to link the run
func KestrelIssue(ctx context.Context, client HTTPDoer, with map[string]string, fallbackToken string) (string, error) {
	target := strings.TrimSpace(with["url"])
	if target == "" {
		return "", fmt.Errorf("kestrel.issue requires with.url")
	}
	title := strings.TrimSpace(with["title"])
	if title == "" {
		title = "Guardian runbook issue"
	}
	severity := strings.ToLower(strings.TrimSpace(with["severity"]))
	if severity == "" {
		severity = "info"
	}
	if severity != "info" && severity != "warning" && severity != "critical" {
		return "", fmt.Errorf("kestrel.issue severity must be info|warning|critical")
	}
	var tags []string
	for _, tag := range strings.Split(with["tags"], ",") {
		if tag = strings.TrimSpace(tag); tag != "" {
			tags = append(tags, tag)
		}
	}
	payload, err := json.Marshal(map[string]any{
		"title": title, "body": with["body"], "severity": severity,
		"tags": tags, "runId": with["runId"],
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	token := firstNonEmpty(with["token"], fallbackToken)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := doerOr(client).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<14))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("kestrel.issue: status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return fmt.Sprintf("kestrel.issue status=%d", resp.StatusCode), nil
}

func parseStatusList(raw string) []int {
	var out []int
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if code, err := strconv.Atoi(part); err == nil && code >= 100 && code <= 599 {
			out = append(out, code)
		}
	}
	return out
}

func containsStatus(codes []int, code int) bool {
	for _, candidate := range codes {
		if candidate == code {
			return true
		}
	}
	return false
}

func parseOptionalDuration(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	duration, err := time.ParseDuration(raw)
	if err != nil {
		return 0, err
	}
	if duration < 0 {
		return 0, fmt.Errorf("duration must not be negative")
	}
	return duration, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
