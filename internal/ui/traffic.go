package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	coreauthz "github.com/radryc/monofs/pkg/authz"

	"github.com/radryc/guardian/internal/traffic"
)

// handleLBInventory serves the provider-neutral load-balancer inventory.
func (s *Server) handleLBInventory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, http.MethodGet)
		return
	}
	inventory, err := traffic.List(r.Context(), s.store, traffic.Options{
		Providers:  traffic.ParseProviders(splitQueryValues(r.URL.Query()["provider"])),
		Sources:    traffic.ParseSources(splitQueryValues(r.URL.Query()["source"])),
		Partitions: splitQueryValues(r.URL.Query()["partition"]),
		Query:      strings.TrimSpace(r.URL.Query().Get("q")),
		Edge:       traffic.EdgeConfigFromEnv(),
		Allow: func(partition string) bool {
			return s.canSeePartition(r.Context(), partition)
		},
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	// Apply the partition access policy after collection. Records without a
	// partition (lb-edge) are visible to signed-in callers.
	identity, _ := coreauthz.IdentityFromContext(r.Context())
	authenticated := !identity.IsAnonymous()
	visible := inventory.Records[:0]
	for _, record := range inventory.Records {
		switch {
		case record.Partition != "":
			if s.canSeePartition(r.Context(), record.Partition) {
				visible = append(visible, record)
			}
		case authenticated || !s.requireAuthentication:
			// lb-edge records have no Guardian partition. They are visible to
			// signed-in callers (or in explicitly unauthenticated dev mode).
			visible = append(visible, record)
		}
	}
	inventory.Records = visible
	inventory.Recount()
	writeJSON(w, http.StatusOK, inventory)
}

// trafficActionRequest is one operator drain/restore request.
type trafficActionRequest struct {
	Provider    string `json:"provider"`
	Action      string `json:"action"`
	Port        int32  `json:"port"`
	BackendIP   string `json:"backendIP,omitempty"`
	BackendPort int32  `json:"backendPort,omitempty"`
	Reason      string `json:"reason,omitempty"`
	TTL         string `json:"ttl,omitempty"`
}

// handleLBTrafficAction drains or restores an lb-edge route/backend. Cloud
// providers return 501 until their pusher action APIs exist; this endpoint
// never pretends a cloud target was drained.
func (s *Server) handleLBTrafficAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, http.MethodPost)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var request trafficActionRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("decode request: %w", err))
		return
	}
	provider := strings.ToLower(strings.TrimSpace(request.Provider))
	switch provider {
	case "lb-edge", "lb_edge", "lbedges":
	case "aws", "gcp", "kubernetes":
		writeError(w, http.StatusNotImplemented, fmt.Errorf(
			"%s drain is not implemented in Guardian yet; it requires that provider's pusher action API", provider))
		return
	case "":
		writeError(w, http.StatusBadRequest, fmt.Errorf("provider is required"))
		return
	default:
		writeError(w, http.StatusBadRequest, fmt.Errorf("unknown provider %q", request.Provider))
		return
	}

	cfg := traffic.EdgeConfigFromEnv()
	if cfg == nil {
		writeError(w, http.StatusConflict, fmt.Errorf("lb-edge is not configured; set LB_EDGE_URL"))
		return
	}
	result, err := traffic.EdgeAction(r.Context(), *cfg, traffic.EdgeActionRequest{
		Action:      request.Action,
		Port:        request.Port,
		BackendIP:   request.BackendIP,
		BackendPort: request.BackendPort,
		Reason:      request.Reason,
		TTL:         request.TTL,
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"provider": "lb-edge",
		"action":   strings.ToLower(strings.TrimSpace(request.Action)),
		"port":     request.Port,
		"result":   result,
	})
}

// splitQueryValues expands repeated and comma-separated query parameters.
func splitQueryValues(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}
