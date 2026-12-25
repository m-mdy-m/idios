package server

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"idios/internal/domain"
)

type agentCapabilityRequest struct {
	Capability       string `json:"capability"`
	Resource         string `json:"resource"`
	Reason           string `json:"reason"`
	ExpiresInSeconds int64  `json:"expires_in_seconds"`
}

const maxCapabilityAuditExportRecords = 10000

var (
	capabilityAuditSecretPattern = regexp.MustCompile(`(?i)(authorization|proxy-authorization|api[_-]?key|access[_-]?token|refresh[_-]?token|client[_-]?secret|token|password|secret)([[:space:]]*[:=][[:space:]]*)("[^"]*"|'[^']*'|[^[:space:]&,;]+)`)
	capabilityAuditBearerPattern = regexp.MustCompile(`(?i)Bearer[[:space:]]+[A-Za-z0-9._~+/-]+=*`)
	capabilityAuditURLPattern    = regexp.MustCompile(`(?i)https?://[^[:space:]"'<>]+`)
)

func redactCapabilityAuditURL(value string) string {
	parsed, err := url.Parse(value)
	if err != nil {
		return value
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String()
}

func redactCapabilityAuditText(value string) string {
	value = capabilityAuditURLPattern.ReplaceAllStringFunc(value, redactCapabilityAuditURL)
	value = capabilityAuditSecretPattern.ReplaceAllString(value, `$1$2[REDACTED]`)
	return capabilityAuditBearerPattern.ReplaceAllString(value, "Bearer [REDACTED]")
}

func redactCapabilityAuditResource(value string) string {
	value = strings.TrimSpace(value)
	if strings.Contains(value, "://") {
		value = redactCapabilityAuditURL(value)
	} else if index := strings.IndexAny(value, "?#"); index >= 0 {
		// Query strings and fragments are not needed to identify the audited target
		// and may contain signed URLs, tokens, or user data.
		value = value[:index]
	}
	return redactCapabilityAuditText(value)
}

func redactedCapabilityAudit(items []domain.AgentCapabilityAuditEvent) []domain.AgentCapabilityAuditEvent {
	result := append([]domain.AgentCapabilityAuditEvent(nil), items...)
	for i := range result {
		result[i].Resource = redactCapabilityAuditResource(result[i].Resource)
		result[i].Reason = redactCapabilityAuditText(result[i].Reason)
	}
	return result
}

func safeCapabilityAuditCSVCell(value string) string {
	trimmed := strings.TrimLeft(value, " ")
	if len(trimmed) == 0 {
		return value
	}
	switch trimmed[0] {
	case '=', '+', '-', '@', 9, 13:
		return "'" + value
	default:
		return value
	}
}


var capabilityAuditFilterPattern = regexp.MustCompile(`^[a-z0-9._-]{1,64}package server

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"idios/internal/domain"
)

type agentCapabilityRequest struct {
	Capability       string `json:"capability"`
	Resource         string `json:"resource"`
	Reason           string `json:"reason"`
	ExpiresInSeconds int64  `json:"expires_in_seconds"`
}

const maxCapabilityAuditExportRecords = 10000

var (
	capabilityAuditSecretPattern = regexp.MustCompile(`(?i)(authorization|proxy-authorization|api[_-]?key|access[_-]?token|refresh[_-]?token|client[_-]?secret|token|password|secret)([[:space:]]*[:=][[:space:]]*)("[^"]*"|'[^']*'|[^[:space:]&,;]+)`)
	capabilityAuditBearerPattern = regexp.MustCompile(`(?i)Bearer[[:space:]]+[A-Za-z0-9._~+/-]+=*`)
	capabilityAuditURLPattern    = regexp.MustCompile(`(?i)https?://[^[:space:]"'<>]+`)
)

func redactCapabilityAuditURL(value string) string {
	parsed, err := url.Parse(value)
	if err != nil {
		return value
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String()
}

func redactCapabilityAuditText(value string) string {
	value = capabilityAuditURLPattern.ReplaceAllStringFunc(value, redactCapabilityAuditURL)
	value = capabilityAuditSecretPattern.ReplaceAllString(value, `$1$2[REDACTED]`)
	return capabilityAuditBearerPattern.ReplaceAllString(value, "Bearer [REDACTED]")
}

func redactCapabilityAuditResource(value string) string {
	value = strings.TrimSpace(value)
	if strings.Contains(value, "://") {
		value = redactCapabilityAuditURL(value)
	} else if index := strings.IndexAny(value, "?#"); index >= 0 {
		// Query strings and fragments are not needed to identify the audited target
		// and may contain signed URLs, tokens, or user data.
		value = value[:index]
	}
	return redactCapabilityAuditText(value)
}

func redactedCapabilityAudit(items []domain.AgentCapabilityAuditEvent) []domain.AgentCapabilityAuditEvent {
	result := append([]domain.AgentCapabilityAuditEvent(nil), items...)
	for i := range result {
		result[i].Resource = redactCapabilityAuditResource(result[i].Resource)
		result[i].Reason = redactCapabilityAuditText(result[i].Reason)
	}
	return result
}

func safeCapabilityAuditCSVCell(value string) string {
	trimmed := strings.TrimLeft(value, " ")
	if len(trimmed) == 0 {
		return value
	}
	switch trimmed[0] {
	case '=', '+', '-', '@', 9, 13:
		return "'" + value
	default:
		return value
	}
}

)

func readCapabilityAuditFilters(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	event := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("event")))
	decision := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("decision")))
	if (event != "" && !capabilityAuditFilterPattern.MatchString(event)) ||
		(decision != "" && !capabilityAuditFilterPattern.MatchString(decision)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Audit event and decision filters may contain only letters, numbers, dots, underscores and hyphens",
		})
		return "", "", false
	}
	return event, decision, true
}

func filterCapabilityAuditRecords(items []domain.AgentCapabilityAuditEvent, event, decision string) []domain.AgentCapabilityAuditEvent {
	if event == "" && decision == "" {
		return items
	}
	filtered := make([]domain.AgentCapabilityAuditEvent, 0, len(items))
	for _, item := range items {
		if event != "" && item.Event != event {
			continue
		}
		if decision != "" && item.Decision != decision {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered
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
	ttlSeconds := input.ExpiresInSeconds
	if ttlSeconds == 0 {
		ttlSeconds = domain.DefaultAgentCapabilityGrantTTLSeconds
	}
	if ttlSeconds < domain.MinAgentCapabilityGrantTTLSeconds || ttlSeconds > domain.MaxAgentCapabilityGrantTTLSeconds {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Grant lifetime must be between 60 seconds and 30 days",
		})
		return
	}
	item, err := store.CreateAIAgentCapabilityApproval(r.Context(), domain.AgentCapabilityApproval{
		AgentID: agentID, Capability: input.Capability, Resource: input.Resource,
		Reason: input.Reason, GrantTTLSeconds: ttlSeconds,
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
	event, decision, ok := readCapabilityAuditFilters(w, r)
	if !ok {
		return
	}
	limit := 200
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 1000 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "limit must be between 1 and 1000"})
			return
		}
		limit = parsed
	}
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI workspace storage could not be opened"})
		return
	}
	items, err := store.ListAIAgentCapabilityAudit(r.Context(), agentID, maxCapabilityAuditExportRecords+1)
	if err != nil {
		writeError(w, err)
		return
	}
	truncated := len(items) > maxCapabilityAuditExportRecords
	if truncated {
		items = items[:maxCapabilityAuditExportRecords]
	}
	items = filterCapabilityAuditRecords(items, event, decision)
	if len(items) > limit {
		truncated = true
		items = items[:limit]
	}
	items = redactedCapabilityAudit(items)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-IDIOS-Audit-Records", strconv.Itoa(len(items)))
	if truncated {
		w.Header().Set("X-IDIOS-Audit-Truncated", "true")
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) exportAIAgentCapabilityAudit(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("id")
	if !s.requireAgentCapabilityProfile(w, agentID) {
		return
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "csv" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "format must be json or csv"})
		return
	}
	event, decision, ok := readCapabilityAuditFilters(w, r)
	if !ok {
		return
	}
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI workspace storage could not be opened"})
		return
	}
	items, err := store.ListAIAgentCapabilityAudit(r.Context(), agentID, maxCapabilityAuditExportRecords+1)
	if err != nil {
		writeError(w, err)
		return
	}
	truncated := len(items) > maxCapabilityAuditExportRecords
	if truncated {
		items = items[:maxCapabilityAuditExportRecords]
	}
	items = filterCapabilityAuditRecords(items, event, decision)
	if len(items) > maxCapabilityAuditExportRecords {
		truncated = true
		items = items[:maxCapabilityAuditExportRecords]
	}
	items = redactedCapabilityAudit(items)

	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-IDIOS-Audit-Records", strconv.Itoa(len(items)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-IDIOS-Audit-Records", strconv.Itoa(len(items)))
	if truncated {
		w.Header().Set("X-IDIOS-Audit-Truncated", "true")
	}
	if format == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="agent-capability-audit.csv"`)
		writer := csv.NewWriter(w)
		if err := writer.Write([]string{"id", "agent_id", "capability", "resource", "event", "decision", "reason", "created_at"}); err != nil {
			return
		}
		for _, item := range items {
			record := []string{
				item.ID, item.AgentID, item.Capability, item.Resource,
				item.Event, item.Decision, item.Reason, item.CreatedAt.UTC().Format(time.RFC3339Nano),
			}
			for i := range record {
				record[i] = safeCapabilityAuditCSVCell(record[i])
			}
			if err := writer.Write(record); err != nil {
				return
			}
		}
		writer.Flush()
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="agent-capability-audit.json"`)
	_ = json.NewEncoder(w).Encode(items)
}

