package rollout

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func doctorServer(t *testing.T, values map[string]float64, token string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token != "" && r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		query := r.URL.Query().Get("query")
		value := 0.0
		for key, v := range values {
			if strings.Contains(query, key) {
				value = v
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "success",
			"data": map[string]any{
				"resultType": "vector",
				"result": []any{map[string]any{
					"metric": map[string]any{},
					"value":  []any{1796910349.603, formatFloat(value)},
				}},
			},
		})
	}))
}

func formatFloat(v float64) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func doctorExecution(queries []AnalysisQuery) *Execution {
	return &Execution{
		ID: "ro-1", Partition: "p", Intent: "i", Asset: "a", Strategy: StrategyCanary,
		ToRevision: "new",
		Spec:       Spec{Analysis: AnalysisPolicy{Queries: queries}},
	}
}

func TestDoctorAnalyzerComparesTracks(t *testing.T) {
	server := doctorServer(t, map[string]float64{
		`track="baseline"`: 0.10,
		`track="canary"`:   0.12,
	}, "tok")
	defer server.Close()

	analyzer := NewDoctorAnalyzer(server.URL, "tok")
	result, err := analyzer.Analyze(context.Background(), AnalysisRequest{
		Execution: doctorExecution([]AnalysisQuery{{
			Name:              "error_rate",
			Query:             `rate(errors{track="$track"}[$window])`,
			MaxDeviationRatio: 1.5,
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Pass || result.Insufficient {
		t.Fatalf("result = %+v", result)
	}
}

func TestDoctorAnalyzerFailsDeviationAndHardCap(t *testing.T) {
	server := doctorServer(t, map[string]float64{
		`track="baseline"`: 0.10,
		`track="canary"`:   0.40,
	}, "")
	defer server.Close()

	analyzer := NewDoctorAnalyzer(server.URL, "")
	result, err := analyzer.Analyze(context.Background(), AnalysisRequest{
		Execution: doctorExecution([]AnalysisQuery{
			{Name: "error_rate", Query: `x{track="$track"}`, MaxDeviationRatio: 1.5},
			{Name: "latency", Query: `y{track="$track"}`, HardCap: 0.20},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Pass || len(result.Failures) != 2 {
		t.Fatalf("result = %+v", result)
	}
}

func TestDoctorAnalyzerMinValue(t *testing.T) {
	server := doctorServer(t, map[string]float64{
		`track="baseline"`: 1,
		`track="canary"`:   0,
	}, "")
	defer server.Close()

	analyzer := NewDoctorAnalyzer(server.URL, "")
	result, err := analyzer.Analyze(context.Background(), AnalysisRequest{
		Execution: doctorExecution([]AnalysisQuery{{
			Name: "ready", Query: `ready{track="$track"}`, MinValue: 1,
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Pass || len(result.Failures) != 1 || !strings.Contains(result.Failures[0], "minValue") {
		t.Fatalf("result = %+v", result)
	}
}

func TestDoctorAnalyzerReportsInsufficientSamples(t *testing.T) {
	server := doctorServer(t, map[string]float64{}, "")
	defer server.Close()

	analyzer := NewDoctorAnalyzer(server.URL, "")
	result, err := analyzer.Analyze(context.Background(), AnalysisRequest{
		Execution: doctorExecution([]AnalysisQuery{{
			Name: "errors", Query: `x{track="$track"}`, MaxDeviationRatio: 1.1,
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Insufficient || !result.Pass {
		t.Fatalf("result = %+v", result)
	}
}
