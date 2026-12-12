package ui

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"

	guardiansc "github.com/radryc/guardian/internal/supplychain"
	"github.com/radryc/guardian/pkg/guardianapi"
	sc "github.com/radryc/monofs/pkg/supplychain"
	"gopkg.in/yaml.v3"
)

const supplyChainPolicyPath = "/.supplychain/policy.yaml"

// handleSupplyChainAttestation ingests and reads image attestations. The
// pipeline worker posts the same attestation document that Guardian CHECK
// reads under /.supplychain.
func (s *Server) handleSupplyChainAttestation(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		if !s.requestHasInternalToken(r) {
			writeError(w, http.StatusForbidden, errors.New("internal token is required"))
			return
		}
		var att sc.Attestation
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&att); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if strings.TrimSpace(att.Tenant) == "" || strings.TrimSpace(att.Repo) == "" || strings.TrimSpace(att.Digest) == "" {
			writeError(w, http.StatusBadRequest, errors.New("attestation tenant, repo, and digest are required"))
			return
		}
		data, err := json.MarshalIndent(att, "", "  ")
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		path := guardiansc.AttestationPath("/.supplychain", att.Tenant, att.Repo, att.Digest)
		if _, err := s.store.UpsertFiles(r.Context(), guardianapi.MutationBatch{
			Writes: []guardianapi.PathWrite{{LogicalPath: path, Content: data}},
			Context: guardianapi.MutationContext{
				PrincipalID: "supplychain-pipeline",
				Reason:      "image attestation",
			},
		}); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{"path": path})
	case http.MethodGet:
		tenant := strings.TrimSpace(r.URL.Query().Get("tenant"))
		repo := strings.TrimSpace(r.URL.Query().Get("repo"))
		digest := strings.TrimSpace(r.URL.Query().Get("digest"))
		if tenant == "" || repo == "" || digest == "" {
			writeError(w, http.StatusBadRequest, errors.New("tenant, repo, and digest are required"))
			return
		}
		path := guardiansc.AttestationPath("/.supplychain", tenant, repo, digest)
		data, err := s.store.ReadFile(r.Context(), path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				http.NotFound(w, r)
				return
			}
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(data)
	default:
		writeMethodNotAllowed(w, http.MethodGet, http.MethodPost)
	}
}

// handleSupplyChainPolicy returns the current policy document.
func (s *Server) handleSupplyChainPolicy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, http.MethodGet)
		return
	}
	data, err := s.store.ReadFile(r.Context(), supplyChainPolicyPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSON(w, http.StatusOK, sc.DefaultPolicy())
			return
		}
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	policy, err := sc.ParsePolicy(data)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, policy)
}

// handleSupplyChainWaivers lists and appends waivers to the policy document.
func (s *Server) handleSupplyChainWaivers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.handleSupplyChainPolicy(w, r)
	case http.MethodPost:
		if !s.requestHasInternalToken(r) && !s.isMaintainerOrAdmin(r) {
			writeError(w, http.StatusForbidden, errors.New("forbidden"))
			return
		}
		var waiver sc.Waiver
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&waiver); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if strings.TrimSpace(waiver.CVE) == "" || strings.TrimSpace(waiver.Reason) == "" || strings.TrimSpace(waiver.ApprovedBy) == "" {
			writeError(w, http.StatusBadRequest, errors.New("cve, reason, and approvedBy are required"))
			return
		}
		policy := sc.DefaultPolicy()
		if data, err := s.store.ReadFile(r.Context(), supplyChainPolicyPath); err == nil {
			if parsed, parseErr := sc.ParsePolicy(data); parseErr == nil {
				policy = parsed
			}
		}
		replaced := false
		for i := range policy.Vulnerabilities.Allow {
			if strings.EqualFold(policy.Vulnerabilities.Allow[i].CVE, waiver.CVE) {
				policy.Vulnerabilities.Allow[i] = waiver
				replaced = true
				break
			}
		}
		if !replaced {
			policy.Vulnerabilities.Allow = append(policy.Vulnerabilities.Allow, waiver)
		}
		if err := policy.Validate(); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		data, err := yaml.Marshal(policy)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		if _, err := s.store.UpsertFiles(r.Context(), guardianapi.MutationBatch{
			Writes: []guardianapi.PathWrite{{LogicalPath: supplyChainPolicyPath, Content: data}},
			Context: guardianapi.MutationContext{PrincipalID: s.principalIDOr("guardian-ui"), Reason: "supply-chain waiver"},
		}); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusCreated, waiver)
	default:
		writeMethodNotAllowed(w, http.MethodGet, http.MethodPost)
	}
}

func (s *Server) principalIDOr(fallback string) string {
	if strings.TrimSpace(s.principalID) != "" {
		return strings.TrimSpace(s.principalID)
	}
	return fallback
}

func (s *Server) isMaintainerOrAdmin(r *http.Request) bool {
	if s.access == nil {
		return s.allowUnpolicedMutations
	}
	if s.access.IsAdmin(r.Context()) {
		return true
	}
	return s.access.CanModifyAny(r.Context())
}
