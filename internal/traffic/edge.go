package traffic

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// EdgeConfig points the inventory at an lb-edge registry. The registry is
// optional: when URL is empty the lb-edge provider is simply absent.
type EdgeConfig struct {
	URL                string
	Token              string
	CAFile             string
	InsecureSkipVerify bool
	Timeout            time.Duration
}

// EdgeConfigFromEnv reads LB_EDGE_* settings. It returns nil when LB_EDGE_URL
// is unset so callers can skip the provider entirely.
func EdgeConfigFromEnv() *EdgeConfig {
	base := strings.TrimSpace(os.Getenv("LB_EDGE_URL"))
	if base == "" {
		return nil
	}
	timeout := 5 * time.Second
	if raw := strings.TrimSpace(os.Getenv("LB_EDGE_TIMEOUT")); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
			timeout = parsed
		}
	}
	insecure := false
	if raw := strings.TrimSpace(os.Getenv("LB_EDGE_INSECURE_SKIP_VERIFY")); raw != "" {
		if parsed, err := strconv.ParseBool(raw); err == nil {
			insecure = parsed
		}
	}
	return &EdgeConfig{
		URL:                strings.TrimRight(base, "/"),
		Token:              strings.TrimSpace(os.Getenv("LB_EDGE_TOKEN")),
		CAFile:             strings.TrimSpace(os.Getenv("LB_EDGE_CA_FILE")),
		InsecureSkipVerify: insecure,
		Timeout:            timeout,
	}
}

type edgeService struct {
	Account      string `json:"account"`
	ServiceName  string `json:"service_name"`
	Protocol     string `json:"protocol,omitempty"`
	Description  string `json:"description,omitempty"`
	ExternalPort int32  `json:"external_port"`
	Backends     []struct {
		TargetIP   string `json:"target_ip"`
		TargetPort int32  `json:"target_port"`
	} `json:"backends"`
}

type edgeSnapshot struct {
	Services []edgeService `json:"services"`
}

type edgeBackend struct {
	TargetIP            string `json:"target_ip"`
	TargetPort          int32  `json:"target_port"`
	State               string `json:"state"`
	ActiveConnections   int64  `json:"active_connections"`
	ConsecutiveFailures int32  `json:"consecutive_failures"`
	OperatorDrained     bool   `json:"operator_drained"`
}

type edgeRoute struct {
	ExternalPort      int32         `json:"external_port"`
	Health            string        `json:"health"`
	ActiveConnections int64         `json:"active_connections"`
	OperatorDrained   bool          `json:"operator_drained"`
	TLS               bool          `json:"tls,omitempty"`
	Backends          []edgeBackend `json:"backends"`
}

type edgeOverview struct {
	Routes []edgeRoute `json:"routes"`
}

// EdgeActionRequest is one operator action against an lb-edge route or backend.
type EdgeActionRequest struct {
	Action      string
	Port        int32
	BackendIP   string
	BackendPort int32
	Reason      string
	TTL         string
}

// EdgeAction drains or restores a route/backend through the lb-edge registry.
func EdgeAction(ctx context.Context, cfg EdgeConfig, action EdgeActionRequest) (map[string]any, error) {
	if action.Port <= 0 {
		return nil, fmt.Errorf("lb-edge: port must be > 0")
	}
	verb := strings.ToLower(strings.TrimSpace(action.Action))
	if verb != "drain" && verb != "restore" {
		return nil, fmt.Errorf("lb-edge: action must be drain or restore")
	}
	path := fmt.Sprintf("/api/routes/%d/%s", action.Port, verb)
	if backend := strings.TrimSpace(action.BackendIP); backend != "" {
		if action.BackendPort <= 0 {
			return nil, fmt.Errorf("lb-edge: backend port must be > 0")
		}
		path = fmt.Sprintf("/api/routes/%d/backends/%s/%d/%s",
			action.Port, url.PathEscape(backend), action.BackendPort, verb)
	}
	var body map[string]string
	if verb == "drain" {
		body = map[string]string{}
		if reason := strings.TrimSpace(action.Reason); reason != "" {
			body["reason"] = reason
		}
		if ttl := strings.TrimSpace(action.TTL); ttl != "" {
			body["ttl"] = ttl
		}
	}
	client, err := edgeHTTPClient(cfg)
	if err != nil {
		return nil, err
	}
	return edgePost(ctx, client, cfg, path, body)
}

func edgePost(ctx context.Context, client *http.Client, cfg EdgeConfig, path string, body map[string]string) (map[string]any, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL+path, reader)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if cfg.Token != "" {
		request.Header.Set("Authorization", "Bearer "+cfg.Token)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message := strings.TrimSpace(string(payload))
		var decoded struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(payload, &decoded) == nil && strings.TrimSpace(decoded.Error) != "" {
			message = decoded.Error
		}
		if message == "" {
			message = fmt.Sprintf("HTTP %d", response.StatusCode)
		}
		return nil, fmt.Errorf("lb-edge: %s", message)
	}
	result := map[string]any{}
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &result); err != nil {
			return nil, fmt.Errorf("lb-edge: decode action response: %w", err)
		}
	}
	return result, nil
}

func fetchEdgeRecords(ctx context.Context, cfg EdgeConfig) ([]Record, []string, error) {
	client, err := edgeHTTPClient(cfg)
	if err != nil {
		return nil, nil, err
	}
	var snapshot edgeSnapshot
	if err := edgeGet(ctx, client, cfg, "/services", &snapshot); err != nil {
		return nil, nil, fmt.Errorf("lb-edge services: %w", err)
	}

	var warnings []string
	var overview edgeOverview
	if err := edgeGet(ctx, client, cfg, "/api/overview", &overview); err != nil {
		warnings = append(warnings, fmt.Sprintf("lb-edge overview: %v", err))
	}
	overviewByPort := make(map[int32]edgeRoute, len(overview.Routes))
	for _, route := range overview.Routes {
		overviewByPort[route.ExternalPort] = route
	}

	host := ""
	if parsed, err := url.Parse(cfg.URL); err == nil {
		host = parsed.Hostname()
	}

	records := make([]Record, 0, len(snapshot.Services))
	for _, service := range snapshot.Services {
		name := strings.TrimSpace(service.ServiceName)
		if name == "" {
			continue
		}
		account := strings.TrimSpace(service.Account)
		if account == "" {
			account = "default"
		}
		route, hasRoute := overviewByPort[service.ExternalPort]
		record := Record{
			Provider:  ProviderLBEdge,
			Kind:      KindEdgeRoute,
			Source:    SourceRegistry,
			Scope:     account,
			Location:  host,
			Name:      name,
			Status:    "Registered",
			Detail:    edgeDetail(service, nil),
			Endpoint:  edgeEndpoint(host, service.ExternalPort),
			Links:     map[string]string{"lb-edge": cfg.URL},
			Evidence:  "lb-edge /services",
			Listeners: []Listener{{Protocol: strings.ToLower(strings.TrimSpace(service.Protocol)), Port: service.ExternalPort}},
			Backends:  edgeBackends(service, nil),
		}
		if hasRoute {
			record.Status = edgeStatus(route.Health, route.OperatorDrained)
			record.Detail = edgeDetail(service, &route)
			record.Listeners[0].TLS = route.TLS
			record.Backends = edgeBackends(service, &route)
		}
		record.Identity = account + "/" + name
		record.ID = recordID(record)
		records = append(records, record)
	}
	return records, warnings, nil
}

func edgeHTTPClient(cfg EdgeConfig) (*http.Client, error) {
	tlsConfig := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: cfg.InsecureSkipVerify, // #nosec G402 -- explicit opt-in for local development
	}
	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("lb-edge: read CA file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("lb-edge: CA file %q contains no usable certificates", cfg.CAFile)
		}
		tlsConfig.RootCAs = pool
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig: tlsConfig,
		},
	}, nil
}

func edgeGet(ctx context.Context, client *http.Client, cfg EdgeConfig, path string, out any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.URL+path, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	if cfg.Token != "" {
		request.Header.Set("Authorization", "Bearer "+cfg.Token)
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", response.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(response.Body).Decode(out); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}

func edgeEndpoint(host string, port int32) string {
	if port <= 0 {
		return host
	}
	if host == "" {
		return strconv.Itoa(int(port))
	}
	return fmt.Sprintf("%s:%d", host, port)
}

func edgeStatus(health string, drained bool) string {
	if drained {
		return "Drained"
	}
	switch strings.ToLower(strings.TrimSpace(health)) {
	case "healthy":
		return "Healthy"
	case "degraded":
		return "Degraded"
	case "failing", "unhealthy":
		return "Failing"
	case "":
		return "Registered"
	default:
		return health
	}
}

func edgeDetail(service edgeService, route *edgeRoute) string {
	parts := make([]string, 0, 4)
	if description := strings.TrimSpace(service.Description); description != "" {
		parts = append(parts, description)
	}
	if protocol := strings.TrimSpace(service.Protocol); protocol != "" {
		parts = append(parts, "protocol="+protocol)
	}
	if route != nil {
		if route.ActiveConnections > 0 {
			parts = append(parts, fmt.Sprintf("connections=%d", route.ActiveConnections))
		}
		if route.OperatorDrained {
			parts = append(parts, "operator-drained")
		}
	}
	return strings.Join(parts, "; ")
}

func edgeBackends(service edgeService, route *edgeRoute) []Backend {
	states := map[string]string{}
	if route != nil {
		for _, backend := range route.Backends {
			key := fmt.Sprintf("%s:%d", backend.TargetIP, backend.TargetPort)
			switch {
			case backend.OperatorDrained:
				states[key] = "draining"
			case backend.State != "":
				states[key] = backend.State
			}
		}
	}
	out := make([]Backend, 0, len(service.Backends))
	for _, backend := range service.Backends {
		target := fmt.Sprintf("%s:%d", backend.TargetIP, backend.TargetPort)
		state := states[target]
		if state == "" {
			state = "unknown"
		}
		out = append(out, Backend{Target: target, State: state})
	}
	return out
}
