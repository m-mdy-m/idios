-- Mimi chat sessions over one folder. The entry log is append-only: an entry can
-- never be changed, and it is removed only when its whole session is deleted.
CREATE TABLE mimi_sessions (
    id TEXT PRIMARY KEY,
    directory TEXT NOT NULL,
    title TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX idx_mimi_sessions_directory ON mimi_sessions(directory, updated_at DESC);

CREATE TABLE mimi_session_entries (
    session_id TEXT NOT NULL REFERENCES mimi_sessions(id) ON DELETE CASCADE,
    seq INTEGER NOT NULL,
    turn INTEGER NOT NULL,
    kind TEXT NOT NULL CHECK(kind IN ('question','tool','answer','error')),
    content TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (session_id, seq)
);

CREATE TRIGGER mimi_session_entries_no_update
BEFORE UPDATE ON mimi_session_entries
BEGIN
  SELECT RAISE(ABORT, 'Mimi session log is append-only');
END;

-- The cascade from deleting a session runs after its row is gone.
CREATE TRIGGER mimi_session_entries_no_delete
BEFORE DELETE ON mimi_session_entries
WHEN EXISTS (SELECT 1 FROM mimi_sessions WHERE id = OLD.session_id)
BEGIN
  SELECT RAISE(ABORT, 'Mimi session log is append-only');
END;
