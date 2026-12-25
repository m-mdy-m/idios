-- Per-agent, exact-resource grants, approvals and append-only decision audit.
CREATE TABLE ai_agent_capability_grants (
  id TEXT PRIMARY KEY,
  agent_id TEXT NOT NULL,
  capability TEXT NOT NULL,
  resource TEXT NOT NULL,
  granted_by TEXT NOT NULL,
  granted_at TEXT NOT NULL,
  expires_at TEXT,
  revoked_at TEXT,
  UNIQUE(agent_id,capability,resource)
);
CREATE INDEX ai_agent_capability_grants_agent_idx
  ON ai_agent_capability_grants(agent_id,revoked_at,capability);

CREATE TABLE ai_agent_capability_approvals (
  id TEXT PRIMARY KEY,
  agent_id TEXT NOT NULL,
  capability TEXT NOT NULL,
  resource TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL CHECK(status IN ('pending','approved','denied')),
  created_at TEXT NOT NULL,
  decided_at TEXT,
  decided_by TEXT NOT NULL DEFAULT ''
);
CREATE INDEX ai_agent_capability_approvals_agent_idx
  ON ai_agent_capability_approvals(agent_id,status,created_at DESC);
CREATE UNIQUE INDEX ai_agent_capability_approvals_pending_unique
  ON ai_agent_capability_approvals(agent_id,capability,resource)
  WHERE status='pending';

CREATE TABLE ai_agent_capability_audit (
  id TEXT PRIMARY KEY,
  agent_id TEXT NOT NULL,
  capability TEXT NOT NULL,
  resource TEXT NOT NULL,
  event TEXT NOT NULL,
  decision TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE INDEX ai_agent_capability_audit_agent_idx
  ON ai_agent_capability_audit(agent_id,created_at DESC);
