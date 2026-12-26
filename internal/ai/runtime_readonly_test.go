package ai

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestNewReadOnlyManagerDoesNotPersist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ai-runtime.json")
	original := []byte(`{"runtime":{"mode":"local-first","max_concurrent":2}}`)
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}

	manager, err := NewReadOnlyManager(path)
	if err != nil {
		t.Fatal(err)
	}
	manager.Close()

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, original) {
		t.Fatalf("read-only manager modified runtime file: got %s", got)
	}

	missing := filepath.Join(dir, "missing.json")
	manager, err = NewReadOnlyManager(missing)
	if err != nil {
		t.Fatal(err)
	}
	manager.Close()
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read-only manager created missing runtime file: %v", err)
	}
}
