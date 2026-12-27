package sqlite

import (
	"context"
	"strings"

	"idios/internal/domain"
)

// mimiAgentID is the agent name Mimi's actions carry in the capability audit.
const mimiAgentID = "mimi"

const maxMimiChangesListed = 50

// AuditMimiAction appends one event to the capability audit, redacting secrets.
func (s *Store) AuditMimiAction(ctx context.Context, capability, resource, event, decision, reason string) error {
	return appendAIAgentCapabilityAudit(ctx, s.p(), mimiAgentID, capability, resource, event, decision, reason, domain.Now())
}

func (s *Store) CreateMimiChange(ctx context.Context, change domain.MimiChange) (domain.MimiChange, error) {
	now := domain.Now()
	change.ID, change.Status, change.CreatedAt, change.UpdatedAt = domain.NewID(), domain.MimiChangePending, now, now
	_, err := s.p().changes(ctx, `INSERT INTO mimi_changes(id,session_id,directory,path,existed,before_content,after_hash,status,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		change.ID, change.SessionID, change.Directory, change.Path, change.Existed, change.Before, change.AfterHash, change.Status, timeText(now), timeText(now))
	if err != nil {
		return domain.MimiChange{}, err
	}
	return change, nil
}

func (s *Store) SetMimiChangeStatus(ctx context.Context, id, status string) error {
	changed, err := s.p().changes(ctx, `UPDATE mimi_changes SET status=?,updated_at=? WHERE id=?`, status, nowText(), id)
	if err == nil && changed == 0 {
		return domain.ErrNotFound
	}
	return err
}

func mimiChangeFromRow(row Row) domain.MimiChange {
	return domain.MimiChange{
		ID: str(row, "id"), SessionID: str(row, "session_id"), Directory: str(row, "directory"), Path: str(row, "path"),
		Existed: i64(row["existed"]) == 1, Before: str(row, "before_content"), AfterHash: str(row, "after_hash"),
		Status: str(row, "status"), CreatedAt: parseTime(row["created_at"]), UpdatedAt: parseTime(row["updated_at"]),
	}
}

func (s *Store) MimiChange(ctx context.Context, id string) (domain.MimiChange, error) {
	row, err := s.p().must(ctx, "Mimi change "+id, `SELECT * FROM mimi_changes WHERE id=?`, strings.TrimSpace(id))
	if err != nil {
		return domain.MimiChange{}, err
	}
	return mimiChangeFromRow(row), nil
}

// MimiChanges lists the newest changes in one directory, without file contents.
func (s *Store) MimiChanges(ctx context.Context, directory string) ([]domain.MimiChange, error) {
	rows, err := s.p().all(ctx, `SELECT id,session_id,directory,path,existed,status,created_at,updated_at FROM mimi_changes
		WHERE directory=? ORDER BY created_at DESC,rowid DESC LIMIT ?`, directory, maxMimiChangesListed)
	if err != nil {
		return nil, err
	}
	return collect(rows, mimiChangeFromRow), nil
}
