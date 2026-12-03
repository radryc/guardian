package probes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestApplyURLPathTierA(t *testing.T) {
	parsed, _ := url.Parse("http://example.com/base")
	applyURLPath(parsed, "next")
	if parsed.Path != "/base/next" {
		t.Fatalf("relative path = %q", parsed.Path)
	}
	parsed, _ = url.Parse("http://example.com/base")
	applyURLPath(parsed, "/absolute?q=1&x=2")
	if parsed.Path != "/absolute" || parsed.RawQuery != "q=1&x=2" {
		t.Fatalf("absolute path = %q query = %q", parsed.Path, parsed.RawQuery)
	}
	parsed, _ = url.Parse("http://example.com/base")
	applyURLPath(parsed, "")
	if parsed.Path != "" {
		t.Fatalf("empty path = %q", parsed.Path)
	}
	parsed, _ = url.Parse("http://example.com")
	applyURLPath(parsed, "relative")
	if parsed.Path != "/relative" {
		t.Fatalf("root relative path = %q", parsed.Path)
	}
}

func TestSetHTTPHeadersTierA(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "http://example.com", nil)
	setHTTPHeaders(req, map[string]string{"Host": "override.example", "X-Test": "v"})
	if req.Host != "override.example" || req.Header.Get("X-Test") != "v" {
		t.Fatalf("request = host %q headers %#v", req.Host, req.Header)
	}
}

func TestExpandStringMapTierA(t *testing.T) {
	vars := newJourneyVars(Target{})
	if got, err := expandStringMap(nil, vars); err != nil || got != nil {
		t.Fatalf("nil expand = %#v %v", got, err)
	}
	vars.values["id"] = "42"
	got, err := expandStringMap(map[string]string{"X-Id": "id-${id}"}, vars)
	if err != nil || got["X-Id"] != "id-42" {
		t.Fatalf("expand = %#v %v", got, err)
	}
	if _, err := expandStringMap(map[string]string{"X-Bad": "${missing}"}, vars); err == nil {
		t.Fatal("expected expansion error")
	}
}

func TestExpandValueTierA(t *testing.T) {
	vars := newJourneyVars(Target{URL: "http://api:8080", Port: 8080, Name: "n"})
	vars.values["foo"] = map[string]any{"id": "42", "items": []any{"a", "b"}}
	vars.values["plain"] = "text"

	if value, err := vars.expandValue(nil); err != nil || value != nil {
		t.Fatalf("nil = %#v %v", value, err)
	}
	value, err := vars.expandValue("${foo}")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := value.(map[string]any); !ok {
		t.Fatalf("exact placeholder = %#v", value)
	}
	value, err = vars.expandValue("prefix-${plain}")
	if err != nil || value != "prefix-text" {
		t.Fatalf("string = %#v %v", value, err)
	}
	if _, err := vars.expandValue("${missing}"); err == nil {
		t.Fatal("expected unknown variable error")
	}
	value, err = vars.expandValue(map[string]any{"a": "${foo.id}", "b": 3})
	if err != nil {
		t.Fatal(err)
	}
	if value.(map[string]any)["a"] != "42" || value.(map[string]any)["b"] != 3 {
		t.Fatalf("map value = %#v", value)
	}
	if _, err := vars.expandValue(map[string]any{"a": "${missing}"}); err == nil || !strings.Contains(err.Error(), "a:") {
		t.Fatalf("map error = %v", err)
	}
	value, err = vars.expandValue(map[string]string{"a": "${plain}"})
	if err != nil || value.(map[string]any)["a"] != "text" {
		t.Fatalf("string map = %#v %v", value, err)
	}
	if _, err := vars.expandValue(map[string]string{"a": "${missing}"}); err == nil || !strings.Contains(err.Error(), "a:") {
		t.Fatalf("string map error = %v", err)
	}
	value, err = vars.expandValue([]any{"${plain}", 1})
	if err != nil || value.([]any)[0] != "text" {
		t.Fatalf("slice = %#v %v", value, err)
	}
	if _, err := vars.expandValue([]any{"${missing}"}); err == nil || !strings.Contains(err.Error(), "[0]") {
		t.Fatalf("slice error = %v", err)
	}
	if value, err := vars.expandValue(7); err != nil || value != 7 {
		t.Fatalf("scalar = %#v %v", value, err)
	}
}

func TestJourneyLookupTierA(t *testing.T) {
	vars := newJourneyVars(Target{
		URL: "https://api.example.com/base", Address: "api:8080", Port: 8080,
		Name: "probe", Service: "demo.api.app", Asset: "app",
	})
	vars.values["nested"] = map[string]any{"items": []any{map[string]any{"name": "widget"}}}
	vars.values["headers"] = map[string]string{"x": "y"}

	if _, err := vars.lookup(""); err == nil {
		t.Fatal("empty lookup should fail")
	}
	if _, err := vars.lookup("$"); err == nil {
		t.Fatal("bare $ lookup should fail")
	}
	if _, err := vars.lookup("missing"); err == nil {
		t.Fatal("unknown variable should fail")
	}
	if _, err := vars.lookup("nested.items[0].name"); err != nil {
		t.Fatalf("nested lookup: %v", err)
	}
	if _, err := vars.lookup("nested.items[9]"); err == nil {
		t.Fatal("out of range index should fail")
	}
	if _, err := vars.lookup("nested.absent"); err == nil {
		t.Fatal("missing nested value should fail")
	}
	if value, err := vars.lookup("headers.x"); err != nil || value != "y" {
		t.Fatalf("string map lookup = %#v %v", value, err)
	}

	fields := map[string]any{
		"target.url":     "https://api.example.com/base",
		"target.address": "api:8080",
		"target.port":    8080,
		"target.host":    "api.example.com",
		"target.scheme":  "https",
		"target.name":    "probe",
		"target.service": "demo.api.app",
		"target.asset":   "app",
	}
	for expression, want := range fields {
		got, err := vars.lookup(expression)
		if err != nil {
			t.Fatalf("%s: %v", expression, err)
		}
		if got != want {
			t.Fatalf("%s = %#v, want %#v", expression, got, want)
		}
	}
	if _, err := vars.lookup("target.unknown"); err == nil {
		t.Fatal("unknown target field should fail")
	}
}

func TestProbeHostAndSchemeTierA(t *testing.T) {
	if got := probeHost(Target{URL: "http://host.example:8080/x"}); got != "host.example" {
		t.Fatalf("probeHost url = %q", got)
	}
	if got := probeHost(Target{Address: "10.0.0.1:80"}); got != "10.0.0.1" {
		t.Fatalf("probeHost address = %q", got)
	}
	if got := probeHost(Target{Address: "bare-host"}); got != "bare-host" {
		t.Fatalf("probeHost bare = %q", got)
	}
	if got := probeScheme(Target{URL: "https://x"}); got != "https" {
		t.Fatalf("probeScheme url = %q", got)
	}
	if got := probeScheme(Target{Type: "HTTPS"}); got != "https" {
		t.Fatalf("probeScheme type = %q", got)
	}
	if got := probeScheme(Target{Type: "tcp"}); got != "http" {
		t.Fatalf("probeScheme default = %q", got)
	}
}

func TestDescendAndStringifyTierA(t *testing.T) {
	if _, ok := descendJourneyValue(map[string]string{"a": "b"}, "a"); !ok {
		t.Fatal("string map descend failed")
	}
	if _, ok := descendJourneyValue([]any{"a"}, "5"); ok {
		t.Fatal("out of range descent should fail")
	}
	if _, ok := descendJourneyValue([]any{"a"}, "x"); ok {
		t.Fatal("non-numeric index should fail")
	}
	if _, ok := descendJourneyValue("scalar", "a"); ok {
		t.Fatal("scalar descend should fail")
	}
	if stringifyJourneyValue(nil) != "" || stringifyJourneyValue("x") != "x" || stringifyJourneyValue(json.Number("3")) != "3" {
		t.Fatal("stringify scalars mismatch")
	}
	if got := stringifyJourneyValue(map[string]any{"a": 1}); got != `{"a":1}` {
		t.Fatalf("stringify map = %q", got)
	}
	ch := make(chan int)
	if stringifyJourneyValue(ch) == "" {
		t.Fatal("stringify unmarshalable value should fall back")
	}
}

func TestEncodeHTTPBodyTierA(t *testing.T) {
	if body, isJSON, err := encodeHTTPBody(nil, nil, nil); err != nil || body != nil || isJSON {
		t.Fatalf("nil body = %#v %v %v", body, isJSON, err)
	}
	vars := newJourneyVars(Target{})
	body, isJSON, err := encodeHTTPBody("plain text", nil, vars)
	if err != nil || string(body) != "plain text" || isJSON {
		t.Fatalf("string body = %q %v %v", body, isJSON, err)
	}
	body, isJSON, err = encodeHTTPBody(map[string]any{"a": 1}, nil, vars)
	if err != nil || string(body) != `{"a":1}` || !isJSON {
		t.Fatalf("json body = %q %v %v", body, isJSON, err)
	}
	body, isJSON, err = encodeHTTPBody(nil, map[string]any{"a": 1}, vars)
	if err != nil || string(body) != `{"a":1}` || !isJSON {
		t.Fatalf("patch nil body = %q %v %v", body, isJSON, err)
	}
	body, _, err = encodeHTTPBody(`{"a":1,"b":2}`, map[string]any{"b": nil, "c": 3, "nested": map[string]any{"x": 1}}, vars)
	if err != nil {
		t.Fatal(err)
	}
	var merged map[string]any
	if err := json.Unmarshal(body, &merged); err != nil {
		t.Fatal(err)
	}
	if merged["a"] != float64(1) || merged["c"] != float64(3) || merged["b"] != nil {
		t.Fatalf("merged = %#v", merged)
	}
	if _, ok := merged["nested"].(map[string]any); !ok {
		t.Fatalf("nested patch = %#v", merged["nested"])
	}
	if _, _, err := encodeHTTPBody("not json", map[string]any{"a": 1}, vars); err == nil {
		t.Fatal("patch on non-json string should fail")
	}
	if _, _, err := encodeHTTPBody("${missing}", nil, vars); err == nil {
		t.Fatal("body expansion error should fail")
	}
	if _, _, err := encodeHTTPBody(nil, map[string]any{"a": "${missing}"}, vars); err == nil {
		t.Fatal("patch expansion error should fail")
	}
	if _, err := encodeGRPCRequest("not json", map[string]any{"a": 1}, vars); err == nil {
		t.Fatal("grpc request patch on non-json string should fail")
	}
}

func TestApplyMergePatchTierA(t *testing.T) {
	if got := applyMergePatch("scalar", map[string]any{"a": 1}); got.(map[string]any)["a"] != 1 {
		t.Fatalf("scalar base = %#v", got)
	}
	base := map[string]any{"a": map[string]any{"x": 1}, "b": 2}
	got := applyMergePatch(base, map[string]any{"a": map[string]any{"y": 2}, "b": nil})
	nested := got.(map[string]any)
	if _, ok := nested["b"]; ok {
		t.Fatalf("nil patch should delete: %#v", nested)
	}
	if nested["a"].(map[string]any)["x"] != 1 || nested["a"].(map[string]any)["y"] != 2 {
		t.Fatalf("nested merge = %#v", nested["a"])
	}
}

func TestCaptureJourneyExpressionsTierA(t *testing.T) {
	vars := newJourneyVars(Target{})
	body := []byte(`{"id":"42"}`)
	headers := http.Header{"X-Trace": []string{"t1"}}
	captured, err := captureJourneyValues(map[string]string{
		"status": "status",
		"body":   "body",
		"json":   "json",
		"id":     "json:$.id",
		"trace":  "header:X-Trace",
		"trace2": "header.X-Trace",
		"path":   "$.id",
	}, body, headerGetter(headers), http.StatusCreated, vars)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(captured, ",") != "body,id,json,path,status,trace,trace2" {
		t.Fatalf("captured = %#v", captured)
	}
	if vars.values["status"] != http.StatusCreated || vars.values["trace"] != "t1" || vars.values["id"] != "42" {
		t.Fatalf("captured values = %#v", vars.values)
	}

	if _, err := captureJourneyValues(map[string]string{"bad": "header:Missing"}, body, headerGetter(headers), 200, vars); err == nil {
		t.Fatal("missing header should fail")
	}
	if _, err := captureJourneyValues(map[string]string{"bad": "header:"}, body, headerGetter(headers), 200, vars); err == nil {
		t.Fatal("empty header name should fail")
	}
	if _, err := captureJourneyValues(map[string]string{"bad": "header:X"}, body, nil, 200, vars); err == nil {
		t.Fatal("nil header getter should fail")
	}
	if _, err := captureJourneyValues(map[string]string{"bad": "json:$.missing"}, body, nil, 200, vars); err == nil {
		t.Fatal("missing json path should fail")
	}
	if _, err := captureJourneyValues(map[string]string{"bad": "json:$"}, []byte("{"), nil, 200, vars); err == nil {
		t.Fatal("invalid json should fail")
	}
}

func TestLookupJourneyPathTierA(t *testing.T) {
	value := map[string]any{"a": []any{map[string]any{"b": "c"}}}
	got, err := lookupJourneyPath(value, "")
	if err != nil || got == nil {
		t.Fatalf("empty path = %#v %v", got, err)
	}
	got, err = lookupJourneyPath(value, "$.a[0].b")
	if err != nil || got != "c" {
		t.Fatalf("nested path = %#v %v", got, err)
	}
	if _, err := lookupJourneyPath(value, "$.missing"); err == nil {
		t.Fatal("missing path should fail")
	}
	if _, err := lookupJourneyJSON(func() (any, error) { return nil, fmt.Errorf("bad") }, "$"); err == nil {
		t.Fatal("json parse error should propagate")
	}
}

func TestCheckExpectJSONTierA(t *testing.T) {
	if err := checkExpectJSON([]byte(`{"a":1}`), nil); err != nil {
		t.Fatalf("empty expectations = %v", err)
	}
	if err := checkExpectJSON([]byte(`{"a":1}`), map[string]any{"$.a": 1}); err != nil {
		t.Fatalf("matching expectation = %v", err)
	}
	if err := checkExpectJSON([]byte(`{"a":1}`), map[string]any{"$.a": 2}); err == nil {
		t.Fatal("mismatched expectation should fail")
	}
	if err := checkExpectJSON([]byte(`{"a":1}`), map[string]any{"$.b": 1}); err == nil {
		t.Fatal("missing expectation path should fail")
	}
	if err := checkExpectJSON([]byte(`not json`), map[string]any{"$.a": 1}); err == nil {
		t.Fatal("invalid json should fail")
	}
	if err := checkExpectJSON(nil, map[string]any{"$.a": 1}); err == nil {
		t.Fatal("empty body with expectations should fail")
	}
}

func TestJourneyBudgetsTierA(t *testing.T) {
	target := Target{Steps: []Step{{Timeout: time.Second}, {Timeout: 2 * time.Second}}}
	if got := journeyBudget(target); got != 3*time.Second {
		t.Fatalf("budget = %v", got)
	}
	if got := journeyBudget(Target{Steps: []Step{{}}, Timeout: time.Second}); got != time.Second {
		t.Fatalf("budget fallback target = %v", got)
	}
	if got := journeyBudget(Target{Steps: []Step{{Timeout: time.Hour}, {Timeout: time.Hour}}}); got != 2*time.Minute {
		t.Fatalf("budget clamp = %v", got)
	}
	if got := journeyBudget(Target{}); got != 30*time.Second {
		t.Fatalf("empty budget = %v", got)
	}
	if stepTimeout(Step{Timeout: time.Second}, Target{Timeout: time.Hour}) != time.Second {
		t.Fatal("step timeout mismatch")
	}
	if stepTimeout(Step{}, Target{Timeout: time.Hour}) != time.Hour {
		t.Fatal("target timeout mismatch")
	}
	if stepTimeout(Step{}, Target{}) != 3*time.Second {
		t.Fatal("default timeout mismatch")
	}
}

func TestRunJourneyStepErrorsTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main", Timeout: time.Second})
	state := newJourneyState(Target{})
	outcome := runner.runJourneyStep(context.Background(), Target{}, Step{Name: "bad", Type: "smtp"}, state)
	if outcome.Success || !strings.Contains(outcome.Error, "unsupported step type") {
		t.Fatalf("unsupported step = %+v", outcome)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		w.Header().Set("X-Value", "v")
		_, _ = w.Write([]byte(`{"a":1}`))
	}))
	defer server.Close()

	base := Target{URL: server.URL, Type: "http", Timeout: time.Second}
	outcome = runner.runJourneyStep(context.Background(), base, Step{
		Name: "body", Type: "http", Path: "/", ExpectBody: "missing",
	}, state)
	if outcome.Success || !strings.Contains(outcome.Error, "does not contain") {
		t.Fatalf("expect body = %+v", outcome)
	}
	outcome = runner.runJourneyStep(context.Background(), base, Step{
		Name: "json", Type: "http", Path: "/", ExpectJSON: map[string]any{"$.a": 2},
	}, state)
	if outcome.Success || !strings.Contains(outcome.Error, "expectJson") {
		t.Fatalf("expect json = %+v", outcome)
	}
	outcome = runner.runJourneyStep(context.Background(), base, Step{
		Name: "capture", Type: "http", Path: "/", Capture: map[string]string{"bad": "header:Missing"},
	}, state)
	if outcome.Success || !strings.Contains(outcome.Error, "capture") {
		t.Fatalf("capture = %+v", outcome)
	}
	outcome = runner.runJourneyStep(context.Background(), base, Step{
		Name: "redirect", Type: "http", Path: "/redirect", ExpectStatus: []int{http.StatusFound},
	}, state)
	if !outcome.Success || outcome.StatusCode != http.StatusFound {
		t.Fatalf("redirect = %+v", outcome)
	}
	outcome = runner.runJourneyStep(context.Background(), base, Step{
		Name: "expand", Type: "http", Path: "/", Headers: map[string]string{"X": "${missing}"},
	}, state)
	if outcome.Success {
		t.Fatalf("header expansion should fail: %+v", outcome)
	}
}

func TestExecuteJourneyRetryCanceledTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main", Timeout: time.Second})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	target := Target{
		ID: "j", Type: "journey", Retries: 2, Timeout: time.Second,
		Steps: []Step{{Name: "one", Type: "http", Address: "127.0.0.1:1"}},
	}
	result := runner.execute(ctx, target)
	if result.Success || result.Status != "down" || !strings.Contains(result.Error, "context canceled") {
		t.Fatalf("result = %+v", result)
	}
	if result.FailedStep != "one" || len(result.Steps) != 0 {
		t.Fatalf("steps = %+v failed = %q", result.Steps, result.FailedStep)
	}
}

func TestRunJourneyOnceCanceledTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	steps, failed, err := runner.runJourneyOnce(ctx, Target{Steps: []Step{{Name: "first", Type: "http"}}})
	if err == nil || failed != "first" || len(steps) != 0 {
		t.Fatalf("steps = %+v failed = %q err = %v", steps, failed, err)
	}
}

func TestResolveHTTPURLVariantsTierA(t *testing.T) {
	vars := newJourneyVars(Target{})
	cases := []struct {
		name string
		base Target
		step Step
		want string
	}{
		{
			name: "step url with path override",
			step: Step{Type: "http", URL: "http://x/a?b=1", Path: "/c"},
			want: "http://x/c?b=1",
		},
		{
			name: "base url with relative path",
			base: Target{URL: "http://x/base"},
			step: Step{Type: "http", Path: "next"},
			want: "http://x/base/next",
		},
		{
			name: "base bare host with path",
			base: Target{URL: "x:8080", Type: "http"},
			step: Step{Type: "http", Path: "p"},
			want: "http://x:8080/p",
		},
		{
			name: "step bare host",
			step: Step{Type: "http", URL: "host:9000", Path: "/p"},
			want: "http://host:9000/p",
		},
		{
			name: "step bare host inherits https",
			base: Target{Type: "https"},
			step: Step{Type: "https", URL: "host:9443"},
			want: "https://host:9443/",
		},
		{
			name: "address with base path",
			base: Target{Address: "api", Port: 8080, Path: "/base"},
			step: Step{Type: "http", Path: "next"},
			want: "http://api:8080/base/next",
		},
		{
			name: "step address port",
			base: Target{Address: "api", Port: 8080},
			step: Step{Type: "http", Address: "other", Port: 8443, Path: "/"},
			want: "http://other:8443/",
		},
		{
			name: "base url no path",
			base: Target{URL: "http://x"},
			step: Step{Type: "http"},
			want: "http://x",
		},
		{
			name: "step url relative path",
			step: Step{Type: "http", URL: "http://x/base", Path: "next"},
			want: "http://x/base/next",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveHTTPURL(tc.base, tc.step, vars)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("url = %q, want %q", got, tc.want)
			}
		})
	}

	if _, err := resolveHTTPURL(Target{}, Step{Type: "http"}, vars); err == nil {
		t.Fatal("missing url and address should fail")
	}
	if _, err := resolveHTTPURL(Target{}, Step{Type: "http", Path: "${missing}"}, vars); err == nil {
		t.Fatal("path expansion should fail")
	}
	if _, err := resolveHTTPURL(Target{}, Step{Type: "http", URL: "http://%zz"}, vars); err == nil {
		t.Fatal("invalid step url should fail")
	}
	if _, err := resolveHTTPURL(Target{URL: "http://%zz"}, Step{Type: "http"}, vars); err == nil {
		t.Fatal("invalid base url should fail")
	}
	if _, err := resolveHTTPURL(Target{}, Step{Type: "http", Address: "${missing}"}, vars); err == nil {
		t.Fatal("address expansion should fail")
	}
}

func TestRunHTTPStepErrorsTierA(t *testing.T) {
	runner := New(Config{Pusher: "k8s-main", Timeout: time.Second})
	vars := newJourneyVars(Target{})
	if _, err := runner.runHTTPStep(context.Background(), Target{}, Step{Type: "http"}, vars); err == nil {
		t.Fatal("missing target should fail")
	}
	if _, err := runner.runHTTPStep(context.Background(), Target{}, Step{Type: "http", URL: "http://%zz"}, vars); err == nil {
		t.Fatal("invalid url should fail")
	}
	if _, err := runner.runHTTPStep(context.Background(), Target{URL: "http://127.0.0.1:1"}, Step{
		Type: "http", Path: "/", Headers: map[string]string{"X": "${missing}"},
	}, vars); err == nil {
		t.Fatal("header expansion should fail")
	}
	if _, err := runner.runHTTPStep(context.Background(), Target{}, Step{
		Type: "http", Address: "127.0.0.1:1", Body: func() {},
	}, vars); err == nil {
		t.Fatal("body encoding should fail")
	}
}

func TestHeaderGetterTierA(t *testing.T) {
	getter := headerGetter(http.Header{"X": []string{"v"}})
	if value, ok := getter("X"); !ok || value != "v" {
		t.Fatalf("header getter = %q %v", value, ok)
	}
	if _, ok := getter("missing"); ok {
		t.Fatal("missing header should not resolve")
	}
}

func TestJourneySplitsAndLookupExpressionsTierA(t *testing.T) {
	if got := splitJourneyPath("a[0].b[1].c"); strings.Join(got, ",") != "a,0,b,1,c" {
		t.Fatalf("split = %#v", got)
	}
	if got := splitJourneyPath(" . . "); len(got) != 0 {
		t.Fatalf("split empty = %#v", got)
	}
}
