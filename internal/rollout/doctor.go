package rollout

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DoctorAnalyzer evaluates paired baseline/candidate queries through Doctor's
// Prometheus-compatible /api/v1/query endpoint.
type DoctorAnalyzer struct {
	BaseURL string
	Token   string
	Client  *http.Client
	Window  time.Duration
}

// NewDoctorAnalyzer creates an analyzer pointed at doctor-query.
func NewDoctorAnalyzer(baseURL, token string) *DoctorAnalyzer {
	return &DoctorAnalyzer{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Token:   strings.TrimSpace(token),
		Client:  &http.Client{Timeout: 15 * time.Second},
		Window:  5 * time.Minute,
	}
}

// Analyze implements Analyzer.
func (a *DoctorAnalyzer) Analyze(ctx context.Context, req AnalysisRequest) (AnalysisResult, error) {
	if req.Execution == nil {
		return AnalysisResult{}, fmt.Errorf("rollout: nil execution")
	}
	queries := req.Execution.Spec.Analysis.Queries
	if len(queries) == 0 {
		return AnalysisResult{Pass: true}, nil
	}
	if a.BaseURL == "" {
		return AnalysisResult{}, fmt.Errorf("rollout: doctor analyzer URL is required")
	}
	baselineTrack, candidateTrack := tracksForStrategy(req.Execution.Strategy)
	window := a.Window
	if window <= 0 {
		window = 5 * time.Minute
	}
	result := AnalysisResult{Pass: true}
	for _, query := range queries {
		baselineExpr := expandQuery(query.Query, req.Execution, baselineTrack, window)
		candidateExpr := expandQuery(query.Query, req.Execution, candidateTrack, window)
		baseline, err := a.query(ctx, baselineExpr)
		if err != nil {
			return AnalysisResult{}, fmt.Errorf("rollout: doctor baseline %s: %w", query.Name, err)
		}
		candidate, err := a.query(ctx, candidateExpr)
		if err != nil {
			return AnalysisResult{}, fmt.Errorf("rollout: doctor candidate %s: %w", query.Name, err)
		}
		if baseline == 0 && candidate == 0 {
			result.Insufficient = true
			result.Message = fmt.Sprintf("%s: no samples", query.Name)
			return result, nil
		}
		if query.HardCap > 0 && candidate > query.HardCap {
			result.Pass = false
			result.Failures = append(result.Failures, fmt.Sprintf("%s: candidate %.4f > hardCap %.4f", query.Name, candidate, query.HardCap))
		}
		if query.MinValue > 0 && candidate < query.MinValue {
			result.Pass = false
			result.Failures = append(result.Failures, fmt.Sprintf("%s: candidate %.4f < minValue %.4f", query.Name, candidate, query.MinValue))
		}
		if query.MaxDeviationRatio > 0 {
			if baseline == 0 && candidate > 0 {
				result.Pass = false
				result.Failures = append(result.Failures, fmt.Sprintf("%s: baseline 0, candidate %.4f", query.Name, candidate))
			} else if baseline > 0 && candidate > baseline*query.MaxDeviationRatio {
				result.Pass = false
				result.Failures = append(result.Failures, fmt.Sprintf("%s: candidate %.4f > baseline %.4f * %.2f", query.Name, candidate, baseline, query.MaxDeviationRatio))
			}
		}
		result.Evidence = append(result.Evidence, fmt.Sprintf("%s baseline=%.4f candidate=%.4f", query.Name, baseline, candidate))
	}
	if !result.Pass {
		result.Message = strings.Join(result.Failures, "; ")
	}
	return result, nil
}

func tracksForStrategy(strategy Strategy) (baseline, candidate string) {
	switch strategy {
	case StrategyBlueGreen:
		return "blue", "green"
	case StrategyRolling:
		return "old", "new"
	default:
		return "baseline", "canary"
	}
}

func expandQuery(query string, exec *Execution, track string, window time.Duration) string {
	replacer := strings.NewReplacer(
		"$track", track,
		"$revision", exec.ToRevision,
		"$rollout_id", exec.ID,
		"$partition", exec.Partition,
		"$intent", exec.Intent,
		"$asset", exec.Asset,
		"$window", durationLabel(window),
	)
	return replacer.Replace(query)
}

func durationLabel(d time.Duration) string {
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}

func (a *DoctorAnalyzer) query(ctx context.Context, expr string) (float64, error) {
	endpoint := a.BaseURL + "/api/v1/query?query=" + url.QueryEscape(expr)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	if a.Token != "" {
		request.Header.Set("Authorization", "Bearer "+a.Token)
	}
	response, err := a.Client.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return 0, err
	}
	if response.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("doctor HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(data)))
	}
	var payload struct {
		Status string `json:"status"`
		Data   struct {
			Result []struct {
				Value []any `json:"value"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return 0, fmt.Errorf("decode doctor response: %w", err)
	}
	if len(payload.Data.Result) == 0 || len(payload.Data.Result[0].Value) < 2 {
		return 0, nil
	}
	raw, ok := payload.Data.Result[0].Value[1].(string)
	if !ok {
		return 0, nil
	}
	var value float64
	if _, err := fmt.Sscanf(raw, "%f", &value); err != nil {
		return 0, fmt.Errorf("parse doctor value %q: %w", raw, err)
	}
	return value, nil
}
