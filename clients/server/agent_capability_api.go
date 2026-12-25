package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"idios/internal/domain"
)

type agentCapabilityRequest struct {
	Capability string `json:"capability"`
	Resource   string `json:"resource"`
	Reason     string `json:"reason"`
}

func (s *Server) requireAgentCapabilityProfile(w http.ResponseWriter, agentID string) bool {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return false
	}
	for _, agent := range manager.Agents() {
		if agent.ID == agentID {
			return true
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "AI agent was not found"})
	return false
}

func decodeAgentCapabilityRequest(w http.ResponseWriter, r *http.Request, requireKnown bool) (agentCapabilityRequest, bool) {
	var input agentCapabilityRequest
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid capability request body"})
		return input, false
	}
	input.Capability = strings.TrimSpace(input.Capability)
	input.Resource = strings.TrimSpace(input.Resource)
	input.Reason = strings.TrimSpace(input.Reason)
	if input.Capability == "" || input.Resource == "" || strings.ContainsAny(input.Resource, "*?") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "A capability and exact non-wildcard resource are required"})
		return input, false
	}
	if requireKnown && !domain.IsAgentCapability(input.Capability) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Unknown capability"})
		return input, false
	}
	return input, true
}

func (s *Server) getAIAgentCapabilities(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	if !s.requireAgentCapabilityProfile(w, agentID) {
		return
	}
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI workspace storage could not be opened"})
		return
	}
	grants, err := store.ListAIAgentCapabilityGrants(r.Context(), agentID, true)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"available":      domain.AgentCapabilities(),
		"grants":         grants,
		"default_policy": "deny",
		"execution_note": "A grant is an authorization record only. It does not activate a tool that the current agent runtime does not implement.",
	})
}

func (s *Server) listAIAgentCapabilityApprovals(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	if !s.requireAgentCapabilityProfile(w, agentID) {
		return
	}
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI workspace storage could not be opened"})
		return
	}
	items, err := store.ListAIAgentCapabilityApprovals(r.Context(), agentID, r.URL.Query().Get("status"), 200)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) createAIAgentCapabilityApproval(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	if !s.requireAgentCapabilityProfile(w, agentID) {
		return
	}
	input, ok := decodeAgentCapabilityRequest(w, r, true)
	if !ok {
		return
	}
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI workspace storage could not be opened"})
		return
	}
	item, err := store.CreateAIAgentCapabilityApproval(r.Context(), domain.AgentCapabilityApproval{
		AgentID: agentID, Capability: input.Capability, Resource: input.Resource, Reason: input.Reason,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) decideAIAgentCapabilityApproval(w http.ResponseWriter, r *http.Request, approve bool) {
	agentID := r.PathValue("id")
	if !s.requireAgentCapabilityProfile(w, agentID) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var input struct {
		Confirmed bool `json:"confirmed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid approval decision body"})
		return
	}
	if approve && !input.Confirmed {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Explicit confirmation is required to grant an agent capability"})
		return
	}
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI workspace storage could not be opened"})
		return
	}
	item, err := store.DecideAIAgentCapabilityApproval(r.Context(), agentID, r.PathValue("approvalID"), approve, "local-user", domain.Now())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) approveAIAgentCapability(w http.ResponseWriter, r *http.Request) {
	s.decideAIAgentCapabilityApproval(w, r, true)
}

func (s *Server) denyAIAgentCapability(w http.ResponseWriter, r *http.Request) {
	s.decideAIAgentCapabilityApproval(w, r, false)
}

func (s *Server) checkAIAgentCapability(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	if !s.requireAgentCapabilityProfile(w, agentID) {
		return
	}
	input, ok := decodeAgentCapabilityRequest(w, r, false)
	if !ok {
		return
	}
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI workspace storage could not be opened"})
		return
	}
	decision, err := store.CheckAIAgentCapability(r.Context(), agentID, input.Capability, input.Resource, domain.Now())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, decision)
}

func (s *Server) revokeAIAgentCapability(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	if !s.requireAgentCapabilityProfile(w, agentID) {
		return
	}
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI workspace storage could not be opened"})
		return
	}
	if err := store.RevokeAIAgentCapabilityGrant(r.Context(), agentID, r.PathValue("grantID"), "local-user", domain.Now()); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (s *Server) listAIAgentCapabilityAudit(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	if !s.requireAgentCapabilityProfile(w, agentID) {
		return
	}
	limit := 200
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = parsed
		}
	}
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI workspace storage could not be opened"})
		return
	}
	items, err := store.ListAIAgentCapabilityAudit(r.Context(), agentID, limit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}
