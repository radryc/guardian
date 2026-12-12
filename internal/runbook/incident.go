package runbook

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// NewIncidentNoteHook posts runbook lifecycle events to an incident timeline.
func NewIncidentNoteHook(baseURL, token string, client HTTPDoer) IncidentHook {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil
	}
	return func(ctx context.Context, run *Run, event string) error {
		if run == nil || strings.TrimSpace(run.IncidentID) == "" {
			return nil
		}
		message := fmt.Sprintf("runbook %s (%s): %s", run.RunbookID, run.ID, event)
		payload, err := json.Marshal(map[string]string{"message": message})
		if err != nil {
			return err
		}
		query := url.Values{}
		if run.Tenant != "" {
			query.Set("tenant", run.Tenant)
		}
		if run.Partition != "" {
			query.Set("partition", run.Partition)
		}
		endpoint := baseURL + "/v1/incidents/" + url.PathEscape(run.IncidentID) + "/notes"
		if encoded := query.Encode(); encoded != "" {
			endpoint += "?" + encoded
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		if strings.TrimSpace(token) != "" {
			req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
		}
		doer := client
		if doer == nil {
			doer = &http.Client{Timeout: 10 * time.Second}
		}
		resp, err := doer.Do(req)
		if err != nil {
			return err
		}
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("incident note: HTTP %d", resp.StatusCode)
		}
		return nil
	}
}
