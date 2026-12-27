package ports

import (
	"context"

	"idios/internal/domain"
)

// MimiStore keeps Mimi's session logs and the record of what it changed.
type MimiStore interface {
	CreateMimiSession(ctx context.Context, directory, title string) (domain.MimiSession, error)
	MimiSession(ctx context.Context, id string) (domain.MimiSession, error)
	MimiSessions(ctx context.Context, directory string) ([]domain.MimiSession, error)
	DeleteMimiSession(ctx context.Context, id string) error
	AppendMimiEntry(ctx context.Context, sessionID, kind string, turn int, content string) (int, error)

	// AuditMimiAction appends to the capability broker's append-only audit.
	AuditMimiAction(ctx context.Context, capability, resource, event, decision, reason string) error
	CreateMimiChange(ctx context.Context, change domain.MimiChange) (domain.MimiChange, error)
	SetMimiChangeStatus(ctx context.Context, id, status string) error
	MimiChange(ctx context.Context, id string) (domain.MimiChange, error)
	MimiChanges(ctx context.Context, directory string) ([]domain.MimiChange, error)
	MimiEntries(ctx context.Context, sessionID string) ([]domain.MimiSessionEntry, error)
}
