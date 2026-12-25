package application

import (
	"context"
	"io"

	"idios/internal/ports"
)

// WorkspaceBackupService creates a consistent, read-only snapshot of the workspace database.
// The returned stream owns a temporary, private backup file and removes it when closed.
type WorkspaceBackupService struct {
	store ports.WorkspaceBackupStore
}

func (s *WorkspaceBackupService) CreateWorkspaceBackup(ctx context.Context) (io.ReadCloser, int64, error) {
	return s.store.CreateWorkspaceBackup(ctx)
}
