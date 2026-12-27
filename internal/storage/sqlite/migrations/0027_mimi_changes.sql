-- Undo data for file changes Mimi made with the user's approval. It is kept
-- apart from sessions, so deleting a conversation never loses the way back.
-- What was requested, approved and run is in ai_agent_capability_audit.
CREATE TABLE mimi_changes (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL DEFAULT '',
    directory TEXT NOT NULL,
    path TEXT NOT NULL,
    existed INTEGER NOT NULL CHECK(existed IN (0,1)),
    before_content TEXT NOT NULL,
    after_hash TEXT NOT NULL,
    status TEXT NOT NULL CHECK(status IN ('pending','applied','failed','undone')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX idx_mimi_changes_directory ON mimi_changes(directory, created_at DESC);
