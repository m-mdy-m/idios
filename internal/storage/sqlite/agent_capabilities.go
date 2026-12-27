package sqlite

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"idios/internal/domain"
)

var (
	capabilityAuditSecretPattern = regexp.MustCompile(`(?i)(["']?)(authorization|proxy-authorization|api[_-]?key|access[_-]?token|refresh[_-]?token|client[_-]?secret|token|password|secret)(["']?)([[:space:]]*[:=][[:space:]]*)("[^"]*"|'[^']*'|[^[:space:]&,;}]+)`)
	capabilityAuditBearerPattern = regexp.MustCompile(`(?i)Bearer[[:space:]]+[A-Za-z0-9._~+/-]+=*`)
	capabilityAuditURLPattern    = regexp.MustCompile(`(?i)https?://[^[:space:]"'<>]+`)
)

func redactCapabilityAuditURL(value string) string {
	parsed, err := url.Parse(value)
	if err != nil {
		return "[REDACTED_URL]"
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String()
}

func redactCapabilityAuditText(value string) string {
	value = capabilityAuditURLPattern.ReplaceAllStringFunc(value, redactCapabilityAuditURL)
	value = capabilityAuditSecretPattern.ReplaceAllString(value, `$1$2$3$4[REDACTED]`)
	return capabilityAuditBearerPattern.ReplaceAllString(value, "Bearer [REDACTED]")
}

func redactCapabilityAuditResource(value string) string {
	value = strings.TrimSpace(value)
	if strings.Contains(value, "://") {
		value = redactCapabilityAuditURL(value)
	} else if index := strings.IndexAny(value, "?#"); index >= 0 {
		value = value[:index]
	}
	return redactCapabilityAuditText(value)
}

const (
	maxCapabilityAgentID      = 128
	maxCapabilityResourceSize = 1024
	maxCapabilityReasonRunes  = 1000
)

func capabilityGrantFrom(row Row) domain.AgentCapabilityGrant {
	return domain.AgentCapabilityGrant{
		ID:         str(row, "id"),
		AgentID:    str(row, "agent_id"),
		Capability: str(row, "capability"),
		Resource:   str(row, "resource"),
		GrantedBy:  str(row, "granted_by"),
		GrantedAt:  parseTime(row["granted_at"]),
		ExpiresAt:  ptrTime(row["expires_at"]),
		RevokedAt:  ptrTime(row["revoked_at"]),
	}
}

func capabilityApprovalFrom(row Row) domain.AgentCapabilityApproval {
	return domain.AgentCapabilityApproval{
		ID:              str(row, "id"),
		AgentID:         str(row, "agent_id"),
		Capability:      str(row, "capability"),
		Resource:        str(row, "resource"),
		Reason:          str(row, "reason"),
		GrantTTLSeconds: i64(row["grant_ttl_seconds"]),
		Status:          str(row, "status"),
		CreatedAt:       parseTime(row["created_at"]),
		DecidedAt:       ptrTime(row["decided_at"]),
		DecidedBy:       str(row, "decided_by"),
	}
}

func capabilityAuditFrom(row Row) domain.AgentCapabilityAuditEvent {
	return domain.AgentCapabilityAuditEvent{
		ID:         str(row, "id"),
		AgentID:    str(row, "agent_id"),
		Capability: str(row, "capability"),
		Resource:   str(row, "resource"),
		Event:      str(row, "event"),
		Decision:   str(row, "decision"),
		Reason:     str(row, "reason"),
		CreatedAt:  parseTime(row["created_at"]),
	}
}

func validateAgentCapabilityRequest(agentID, capability, resource string, requireKnown bool) error {
	agentID = strings.TrimSpace(agentID)
	capability = strings.TrimSpace(capability)
	resource = strings.TrimSpace(resource)
	if agentID == "" || len(agentID) > maxCapabilityAgentID {
		return fmt.Errorf("%w: a valid agent ID is required", domain.ErrInvalid)
	}
	if capability == "" || utf8.RuneCountInString(capability) > 64 {
		return fmt.Errorf("%w: a valid capability name is required", domain.ErrInvalid)
	}
	if requireKnown && !domain.IsAgentCapability(capability) {
		return fmt.Errorf("%w: unknown agent capability", domain.ErrInvalid)
	}
	if resource == "" || utf8.RuneCountInString(resource) > maxCapabilityResourceSize {
		return fmt.Errorf("%w: an exact resource up to %d characters is required", domain.ErrInvalid, maxCapabilityResourceSize)
	}
	if strings.ContainsAny(resource, "*?") {
		return fmt.Errorf("%w: wildcard capability resources are not supported", domain.ErrInvalid)
	}
	return nil
}

func appendAIAgentCapabilityAudit(ctx context.Context, p provider, agentID, capability, resource, event, decision, reason string, at time.Time) error {
	resource = redactCapabilityAuditResource(resource)
	reason = redactCapabilityAuditText(reason)
	_, err := p.changes(ctx, `INSERT INTO ai_agent_capability_audit
		(id,agent_id,capability,resource,event,decision,reason,created_at)
		VALUES(?,?,?,?,?,?,?,?)`,
		domain.NewID(), agentID, capability, resource, event, decision, reason, timeText(at))
	return err
}

func (s *Store) CreateAIAgentCapabilityApproval(ctx context.Context, item domain.AgentCapabilityApproval) (domain.AgentCapabilityApproval, error) {
	item.AgentID = strings.TrimSpace(item.AgentID)
	item.Capability = strings.TrimSpace(item.Capability)
	item.Resource = strings.TrimSpace(item.Resource)
	item.Reason = redactCapabilityAuditText(strings.TrimSpace(item.Reason))
	if err := validateAgentCapabilityRequest(item.AgentID, item.Capability, item.Resource, true); err != nil {
		return domain.AgentCapabilityApproval{}, err
	}
	if utf8.RuneCountInString(item.Reason) > maxCapabilityReasonRunes {
		return domain.AgentCapabilityApproval{}, fmt.Errorf("%w: approval reason is too long", domain.ErrInvalid)
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = domain.Now()
	}
	item.CreatedAt = item.CreatedAt.UTC()
	if item.GrantTTLSeconds == 0 {
		item.GrantTTLSeconds = domain.DefaultAgentCapabilityGrantTTLSeconds
	}
	if item.GrantTTLSeconds < domain.MinAgentCapabilityGrantTTLSeconds ||
		item.GrantTTLSeconds > domain.MaxAgentCapabilityGrantTTLSeconds {
		return domain.AgentCapabilityApproval{}, fmt.Errorf(
			"%w: capability grant lifetime must be between %d seconds and %d seconds",
			domain.ErrInvalid, domain.MinAgentCapabilityGrantTTLSeconds, domain.MaxAgentCapabilityGrantTTLSeconds,
		)
	}
	item.Status = "pending"
	if item.ID == "" {
		item.ID = domain.NewID()
	}

	err := s.run(ctx, func(p provider) error {
		existing, ok, err := p.row(ctx, `SELECT id,agent_id,capability,resource,reason,grant_ttl_seconds,status,created_at,decided_at,decided_by
			FROM ai_agent_capability_approvals
			WHERE agent_id=? AND capability=? AND resource=? AND status='pending'`,
			item.AgentID, item.Capability, item.Resource)
		if err != nil {
			return err
		}
		if ok {
			item = capabilityApprovalFrom(existing)
			return nil
		}
		if _, err := p.changes(ctx, `INSERT INTO ai_agent_capability_approvals
			(id,agent_id,capability,resource,reason,grant_ttl_seconds,status,created_at)
			VALUES(?,?,?,?,?,?, 'pending',?)`,
			item.ID, item.AgentID, item.Capability, item.Resource, item.Reason, item.GrantTTLSeconds, timeText(item.CreatedAt)); err != nil {
			return err
		}
		return appendAIAgentCapabilityAudit(ctx, p, item.AgentID, item.Capability, item.Resource,
			"approval.requested", "pending", item.Reason, item.CreatedAt)
	})
	return item, err
}

func (s *Store) ListAIAgentCapabilityApprovals(ctx context.Context, agentID, status string, limit int) ([]domain.AgentCapabilityApproval, error) {
	if limit < 1 || limit > 500 {
		limit = 100
	}
	query := `SELECT id,agent_id,capability,resource,reason,grant_ttl_seconds,status,created_at,decided_at,decided_by
		FROM ai_agent_capability_approvals WHERE 1=1`
	args := make([]any, 0, 3)
	if agentID = strings.TrimSpace(agentID); agentID != "" {
		query += ` AND agent_id=?`
		args = append(args, agentID)
	}
	if status = strings.TrimSpace(status); status != "" {
		if status != "pending" && status != "approved" && status != "denied" {
			return nil, fmt.Errorf("%w: unknown approval status", domain.ErrInvalid)
		}
		query += ` AND status=?`
		args = append(args, status)
	}
	query += ` ORDER BY created_at DESC,id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.p().all(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	result := make([]domain.AgentCapabilityApproval, 0, len(rows))
	for _, row := range rows {
		result = append(result, capabilityApprovalFrom(row))
	}
	return result, nil
}

func (s *Store) DecideAIAgentCapabilityApproval(ctx context.Context, agentID, id string, approve bool, decidedBy string, now time.Time) (domain.AgentCapabilityApproval, error) {
	agentID = strings.TrimSpace(agentID)
	id = strings.TrimSpace(id)
	decidedBy = strings.TrimSpace(decidedBy)
	if agentID == "" || id == "" || decidedBy == "" {
		return domain.AgentCapabilityApproval{}, fmt.Errorf("%w: agent, approval ID and actor are required", domain.ErrInvalid)
	}
	if now.IsZero() {
		now = domain.Now()
	}
	now = now.UTC()

	var item domain.AgentCapabilityApproval
	err := s.run(ctx, func(p provider) error {
		row, ok, err := p.row(ctx, `SELECT id,agent_id,capability,resource,reason,grant_ttl_seconds,status,created_at,decided_at,decided_by
			FROM ai_agent_capability_approvals WHERE id=? AND agent_id=?`, id, agentID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: agent capability approval", domain.ErrNotFound)
		}
		item = capabilityApprovalFrom(row)
		if item.Status != "pending" {
			return fmt.Errorf("%w: capability approval has already been decided", domain.ErrInvalidTransition)
		}

		status, event, decision := "denied", "approval.denied", "denied"
		if approve {
			status, event, decision = "approved", "approval.approved", "allowed"
		}
		changed, err := p.changes(ctx, `UPDATE ai_agent_capability_approvals
			SET status=?,decided_at=?,decided_by=? WHERE id=? AND agent_id=? AND status='pending'`,
			status, timeText(now), decidedBy, id, agentID)
		if err != nil {
			return err
		}
		if changed == 0 {
			return fmt.Errorf("%w: capability approval was decided concurrently", domain.ErrInvalidTransition)
		}

		if approve {
			grantID := domain.NewID()
			grantTTLSeconds := item.GrantTTLSeconds
			if grantTTLSeconds == 0 {
				grantTTLSeconds = domain.DefaultAgentCapabilityGrantTTLSeconds
			}
			grantExpiresAt := now.Add(time.Duration(grantTTLSeconds) * time.Second)
			_, err := p.changes(ctx, `INSERT INTO ai_agent_capability_grants
				(id,agent_id,capability,resource,granted_by,granted_at,expires_at,revoked_at)
				VALUES(?,?,?,?,?,?,?,NULL)
				ON CONFLICT(agent_id,capability,resource) DO UPDATE SET
					id=excluded.id,granted_by=excluded.granted_by,granted_at=excluded.granted_at,
					expires_at=excluded.expires_at,revoked_at=NULL`,
				grantID, item.AgentID, item.Capability, item.Resource, decidedBy, timeText(now), timeText(grantExpiresAt))
			if err != nil {
				return err
			}
		}
		if err := appendAIAgentCapabilityAudit(ctx, p, item.AgentID, item.Capability, item.Resource,
			event, decision, item.Reason, now); err != nil {
			return err
		}
		item.Status = status
		item.DecidedAt = &now
		item.DecidedBy = decidedBy
		return nil
	})
	return item, err
}

func (s *Store) ListAIAgentCapabilityGrants(ctx context.Context, agentID string, includeRevoked bool) ([]domain.AgentCapabilityGrant, error) {
	query := `SELECT id,agent_id,capability,resource,granted_by,granted_at,expires_at,revoked_at
		FROM ai_agent_capability_grants WHERE 1=1`
	args := make([]any, 0, 2)
	if agentID = strings.TrimSpace(agentID); agentID != "" {
		query += ` AND agent_id=?`
		args = append(args, agentID)
	}
	if !includeRevoked {
		query += ` AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at>?)`
		args = append(args, timeText(domain.Now()))
	}
	query += ` ORDER BY granted_at DESC,id DESC`
	rows, err := s.p().all(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	result := make([]domain.AgentCapabilityGrant, 0, len(rows))
	for _, row := range rows {
		result = append(result, capabilityGrantFrom(row))
	}
	return result, nil
}

func (s *Store) RevokeAIAgentCapabilityGrant(ctx context.Context, agentID, grantID, actor string, now time.Time) error {
	agentID = strings.TrimSpace(agentID)
	grantID = strings.TrimSpace(grantID)
	actor = strings.TrimSpace(actor)
	if agentID == "" || grantID == "" || actor == "" {
		return fmt.Errorf("%w: agent, grant and actor are required", domain.ErrInvalid)
	}
	if now.IsZero() {
		now = domain.Now()
	}
	now = now.UTC()
	return s.run(ctx, func(p provider) error {
		row, ok, err := p.row(ctx, `SELECT id,agent_id,capability,resource,revoked_at
			FROM ai_agent_capability_grants WHERE id=? AND agent_id=?`, grantID, agentID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: agent capability grant", domain.ErrNotFound)
		}
		if str(row, "revoked_at") != "" {
			return nil
		}
		if _, err := p.changes(ctx, `UPDATE ai_agent_capability_grants SET revoked_at=?
			WHERE id=? AND agent_id=? AND revoked_at IS NULL`,
			timeText(now), grantID, agentID); err != nil {
			return err
		}
		return appendAIAgentCapabilityAudit(ctx, p, agentID, str(row, "capability"), str(row, "resource"),
			"grant.revoked", "denied", "Grant revoked by "+actor, now)
	})
}

func (s *Store) CheckAIAgentCapability(ctx context.Context, agentID, capability, resource string, now time.Time) (domain.AgentCapabilityDecision, error) {
	agentID = strings.TrimSpace(agentID)
	capability = strings.TrimSpace(capability)
	resource = strings.TrimSpace(resource)
	if err := validateAgentCapabilityRequest(agentID, capability, resource, false); err != nil {
		return domain.AgentCapabilityDecision{}, err
	}
	if now.IsZero() {
		now = domain.Now()
	}
	now = now.UTC()

	var decision domain.AgentCapabilityDecision
	err := s.run(ctx, func(p provider) error {
		reason := "No active grant matches this exact resource."
		grantID := ""
		known := domain.IsAgentCapability(capability)
		if !known {
			reason = "Unknown capability; access is denied by default."
		} else {
			row, ok, err := p.row(ctx, `SELECT id FROM ai_agent_capability_grants
				WHERE agent_id=? AND capability=? AND resource=? AND revoked_at IS NULL
					AND (expires_at IS NULL OR expires_at>?)
				ORDER BY granted_at DESC LIMIT 1`,
				agentID, capability, resource, timeText(now))
			if err != nil {
				return err
			}
			if ok {
				grantID = str(row, "id")
			}
		}

		allowed := grantID != ""
		event, verdict := "access.denied", "denied"
		if allowed {
			reason = "An active exact-resource grant matches this request."
			event, verdict = "access.allowed", "allowed"
		}
		auditID := domain.NewID()
		if _, err := p.changes(ctx, `INSERT INTO ai_agent_capability_audit
			(id,agent_id,capability,resource,event,decision,reason,created_at)
			VALUES(?,?,?,?,?,?,?,?)`,
			auditID, agentID, capability, redactCapabilityAuditResource(resource), event, verdict, reason, timeText(now)); err != nil {
			return err
		}
		decision = domain.AgentCapabilityDecision{
			Allowed: allowed,
			Reason:  reason,
			GrantID: grantID,
			AuditID: auditID,
		}
		return nil
	})
	return decision, err
}

func (s *Store) ListAIAgentCapabilityAudit(ctx context.Context, agentID string, limit int) ([]domain.AgentCapabilityAuditEvent, error) {
	return s.ListAIAgentCapabilityAuditFiltered(ctx, agentID, "", "", limit)
}

// ListAIAgentCapabilityAuditFiltered applies exact event/decision filters in
// SQLite before the bounded result limit, so sparse filters do not lose matches.
func (s *Store) ListAIAgentCapabilityAuditFiltered(ctx context.Context, agentID, event, decision string, limit int) ([]domain.AgentCapabilityAuditEvent, error) {
	if limit < 1 {
		limit = 200
	}
	if limit > 10001 {
		limit = 10001
	}
	query := `SELECT id,agent_id,capability,resource,event,decision,reason,created_at
		FROM ai_agent_capability_audit WHERE 1=1`
	args := make([]any, 0, 4)
	if agentID = strings.TrimSpace(agentID); agentID != "" {
		query += ` AND agent_id=?`
		args = append(args, agentID)
	}
	if event = strings.TrimSpace(event); event != "" {
		query += ` AND event=?`
		args = append(args, event)
	}
	if decision = strings.TrimSpace(decision); decision != "" {
		query += ` AND decision=?`
		args = append(args, decision)
	}
	query += ` ORDER BY created_at DESC,rowid DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.p().all(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	result := make([]domain.AgentCapabilityAuditEvent, 0, len(rows))
	for _, row := range rows {
		result = append(result, capabilityAuditFrom(row))
	}
	return result, nil
}
