-- New grants receive a bounded lifetime selected with the approval request.
-- Existing approvals migrate to the conservative 24-hour default.
ALTER TABLE ai_agent_capability_approvals
  ADD COLUMN grant_ttl_seconds INTEGER NOT NULL DEFAULT 86400
  CHECK(grant_ttl_seconds BETWEEN 60 AND 2592000);

-- Existing grants used NULL to mean "never expires". Bound those legacy grants
-- to at most thirty days from their original approval time.
UPDATE ai_agent_capability_grants
SET expires_at = strftime('%Y-%m-%dT%H:%M:%fZ', granted_at, '+30 days')
WHERE expires_at IS NULL;

-- Existing approved requests correspond to the legacy grants above, so expose
-- their migrated 30-day ceiling in the approval UI rather than the new default.
UPDATE ai_agent_capability_approvals
SET grant_ttl_seconds = 2592000
WHERE status = 'approved';

-- Capability audit is append-only. A correction is another event, never an update
-- or deletion of a previous decision.
-- Filtered audit views are scoped by agent and exact event/decision values.
CREATE INDEX ai_agent_capability_audit_filter_idx
  ON ai_agent_capability_audit(agent_id,event,decision,created_at DESC);

CREATE TRIGGER ai_agent_capability_audit_no_update
BEFORE UPDATE ON ai_agent_capability_audit
BEGIN
  SELECT RAISE(ABORT, 'agent capability audit is append-only');
END;

CREATE TRIGGER ai_agent_capability_audit_no_delete
BEFORE DELETE ON ai_agent_capability_audit
BEGIN
  SELECT RAISE(ABORT, 'agent capability audit is append-only');
END;
