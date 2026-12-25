-- Durable, workspace-scoped storage for the global Agents workbench.
-- The agent registry remains in the AI Runtime profile file in this slice; these
-- records are keyed by agent ID and are cleaned up when an agent is deleted.
CREATE TABLE IF NOT EXISTS ai_agent_memories (
    id TEXT PRIMARY KEY,
    agent_id TEXT NOT NULL,
    content TEXT NOT NULL CHECK(length(content) BETWEEN 1 AND 16000),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ai_agent_memories_agent_updated
    ON ai_agent_memories(agent_id, updated_at DESC, id);

CREATE TABLE IF NOT EXISTS ai_agent_conversations (
    id TEXT PRIMARY KEY,
    agent_id TEXT NOT NULL,
    title TEXT NOT NULL,
    scope TEXT NOT NULL,
    messages_json TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ai_agent_conversations_agent_updated
    ON ai_agent_conversations(agent_id, updated_at DESC, id);
