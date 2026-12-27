package ports

import (
	"context"

	"idios/internal/domain"
)

// MimiStore keeps Mimi's session logs.
type MimiStore interface {
	CreateMimiSession(ctx context.Context, directory, title string) (domain.MimiSession, error)
	MimiSession(ctx context.Context, id string) (domain.MimiSession, error)
	MimiSessions(ctx context.Context, directory string) ([]domain.MimiSession, error)
	DeleteMimiSession(ctx context.Context, id string) error
	AppendMimiEntry(ctx context.Context, sessionID, kind string, turn int, content string) (int, error)
	MimiEntries(ctx context.Context, sessionID string) ([]domain.MimiSessionEntry, error)
}
