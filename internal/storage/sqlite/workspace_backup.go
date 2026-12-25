package sqlite

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// workspaceBackupFile keeps the temporary snapshot inside a private directory and removes
// both the snapshot and its directory when the response stream is closed.
type workspaceBackupFile struct {
	*os.File
	directory string
}

func (f *workspaceBackupFile) Close() error {
	closeErr := f.File.Close()
	removeErr := os.Remove(f.Name())
	directoryErr := os.Remove(f.directory)
	return errors.Join(closeErr, removeErr, directoryErr)
}

// CreateWorkspaceBackup uses SQLite's online backup-capable VACUUM INTO operation to produce
// a consistent snapshot while the live workspace continues accepting writes. The temporary
// directory is mode 0700; provider credentials remain encrypted and the encryption key is
// deliberately not copied into the backup.
func (s *Store) CreateWorkspaceBackup(ctx context.Context) (io.ReadCloser, int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	directory, err := os.MkdirTemp("", "idios-workspace-backup-*")
	if err != nil {
		return nil, 0, fmt.Errorf("create private workspace backup directory: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(directory) }
	if err := os.Chmod(directory, 0o700); err != nil {
		cleanup()
		return nil, 0, fmt.Errorf("secure workspace backup directory: %w", err)
	}
	path := filepath.Join(directory, "workspace.sqlite3")
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		cleanup()
		return nil, 0, fmt.Errorf("create consistent SQLite workspace snapshot: %w", err)
	}
	file, err := os.Open(path)
	if err != nil {
		cleanup()
		return nil, 0, fmt.Errorf("open workspace backup snapshot: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		cleanup()
		return nil, 0, fmt.Errorf("inspect workspace backup snapshot: %w", err)
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		cleanup()
		return nil, 0, fmt.Errorf("workspace backup snapshot is not a regular file")
	}
	return &workspaceBackupFile{File: file, directory: directory}, info.Size(), nil
}
