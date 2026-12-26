package sqlite

import (
	"context"
	"strings"

	"idios/internal/domain"
)

const maxMimiSessionsListed = 50

// CreateMimiSession starts an empty session log.
func (s *Store) CreateMimiSession(ctx context.Context, directory, title string) (domain.MimiSession, error) {
	now := domain.Now()
	item := domain.MimiSession{ID: domain.NewID(), Directory: directory, Title: title, CreatedAt: now, UpdatedAt: now}
	_, err := s.p().changes(ctx, `INSERT INTO mimi_sessions(id,directory,title,created_at,updated_at) VALUES(?,?,?,?,?)`,
		item.ID, item.Directory, item.Title, timeText(now), timeText(now))
	if err != nil {
		return domain.MimiSession{}, err
	}
	return item, nil
}

func mimiSessionFromRow(row Row) domain.MimiSession {
	return domain.MimiSession{
		ID: str(row, "id"), Directory: str(row, "directory"), Title: str(row, "title"),
		CreatedAt: parseTime(row["created_at"]), UpdatedAt: parseTime(row["updated_at"]),
	}
}

func (s *Store) MimiSession(ctx context.Context, id string) (domain.MimiSession, error) {
	row, err := s.p().must(ctx, "Mimi session "+id, `SELECT * FROM mimi_sessions WHERE id=?`, strings.TrimSpace(id))
	if err != nil {
		return domain.MimiSession{}, err
	}
	return mimiSessionFromRow(row), nil
}

// MimiSessions lists the newest sessions about one directory.
func (s *Store) MimiSessions(ctx context.Context, directory string) ([]domain.MimiSession, error) {
	rows, err := s.p().all(ctx, `SELECT * FROM mimi_sessions WHERE directory=? ORDER BY updated_at DESC,id LIMIT ?`, directory, maxMimiSessionsListed)
	if err != nil {
		return nil, err
	}
	return collect(rows, mimiSessionFromRow), nil
}

// DeleteMimiSession removes a session together with its log.
func (s *Store) DeleteMimiSession(ctx context.Context, id string) error {
	changed, err := s.p().changes(ctx, `DELETE FROM mimi_sessions WHERE id=?`, strings.TrimSpace(id))
	if err == nil && changed == 0 {
		return domain.ErrNotFound
	}
	return err
}

// AppendMimiEntry adds one entry and returns its turn. A question opens a new
// turn; every other kind must name the turn it belongs to.
func (s *Store) AppendMimiEntry(ctx context.Context, sessionID, kind string, turn int, content string) (int, error) {
	now := nowText()
	err := s.run(ctx, func(p provider) error {
		row, err := p.must(ctx, "Mimi session log", `SELECT COALESCE(MAX(seq),0) AS seq, COALESCE(MAX(turn),0) AS turn FROM mimi_session_entries WHERE session_id=?`, sessionID)
		if err != nil {
			return err
		}
		if kind == domain.MimiEntryQuestion {
			turn = int(i64(row["turn"])) + 1
		}
		if _, err := p.changes(ctx, `INSERT INTO mimi_session_entries(session_id,seq,turn,kind,content,created_at) VALUES(?,?,?,?,?,?)`,
			sessionID, i64(row["seq"])+1, turn, kind, content, now); err != nil {
			return err
		}
		_, err = p.changes(ctx, `UPDATE mimi_sessions SET updated_at=? WHERE id=?`, now, sessionID)
		return err
	})
	return turn, err
}

// MimiEntries returns the whole log in the order it was written.
func (s *Store) MimiEntries(ctx context.Context, sessionID string) ([]domain.MimiSessionEntry, error) {
	rows, err := s.p().all(ctx, `SELECT turn,kind,content,created_at FROM mimi_session_entries WHERE session_id=? ORDER BY seq`, sessionID)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(row Row) domain.MimiSessionEntry {
		return domain.MimiSessionEntry{Turn: int(i64(row["turn"])), Kind: str(row, "kind"), Content: str(row, "content"), CreatedAt: parseTime(row["created_at"])}
	}), nil
}
