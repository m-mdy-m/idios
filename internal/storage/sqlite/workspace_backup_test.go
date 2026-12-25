package sqlite

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceBackupIsConsistentAndCanBeOpenedSeparately(t *testing.T) {
	ctx := context.Background()
	livePath := filepath.Join(t.TempDir(), "live.sqlite3")
	live, err := OpenStore(livePath)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()

	repository, err := live.CreateRepository(ctx, "backup-fixture", "Workspace backup fixture")
	if err != nil {
		t.Fatal(err)
	}
	const expected = "backup snapshot keeps private repository content intact"
	if _, err := live.SaveRepositoryFile(ctx, repository.ID, "src/private.txt", expected); err != nil {
		t.Fatal(err)
	}

	stream, size, err := live.CreateWorkspaceBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if size <= 0 {
		t.Fatalf("workspace backup size = %d; want a non-empty snapshot", size)
	}
	backupPath := filepath.Join(t.TempDir(), "downloaded-backup.sqlite3")
	output, err := os.Create(backupPath)
	if err != nil {
		_ = stream.Close()
		t.Fatal(err)
	}
	written, copyErr := io.Copy(output, stream)
	outputErr := output.Close()
	streamErr := stream.Close()
	if copyErr != nil || outputErr != nil || streamErr != nil {
		t.Fatalf("copy backup: copy=%v output-close=%v stream-close=%v", copyErr, outputErr, streamErr)
	}
	if written != size {
		t.Fatalf("downloaded %d bytes; reported backup size %d", written, size)
	}

	restored, err := OpenStore(backupPath)
	if err != nil {
		t.Fatalf("open downloaded workspace backup: %v", err)
	}
	defer restored.Close()
	files, err := restored.ListRepositoryFiles(ctx, repository.ID)
	if err != nil {
		t.Fatal(err)
	}
	var found string
	for _, file := range files {
		if file.Path == "src/private.txt" {
			found = file.Content
		}
	}
	if found != expected {
		t.Fatalf("restored repository file = %q; want %q", found, expected)
	}
}
