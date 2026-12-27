package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"idios/internal/domain"
)

func TestMimiSessionLogIsAppendOnlyAndSurvivesReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "engine.sqlite3")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateMimiSession(ctx, "/work", "title")
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.AppendMimiEntry(ctx, session.ID, domain.MimiEntryQuestion, 0, "one")
	if err != nil || first != 1 {
		t.Fatalf("first turn = %d, %v", first, err)
	}
	if _, err := store.AppendMimiEntry(ctx, session.ID, domain.MimiEntryAnswer, first, "answer one"); err != nil {
		t.Fatal(err)
	}
	if second, err := store.AppendMimiEntry(ctx, session.ID, domain.MimiEntryQuestion, 0, "two"); err != nil || second != 2 {
		t.Fatalf("second turn = %d, %v", second, err)
	}
	for _, statement := range []string{`UPDATE mimi_session_entries SET content='x'`, `DELETE FROM mimi_session_entries`} {
		if _, err := store.db.ExecContext(ctx, statement); err == nil {
			t.Fatalf("%s must be rejected", statement)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	entries, err := store.MimiEntries(ctx, session.ID)
	if err != nil || len(entries) != 3 || entries[1].Content != "answer one" {
		t.Fatalf("entries after reopen = %+v, %v", entries, err)
	}
	if err := store.DeleteMimiSession(ctx, session.ID); err != nil {
		t.Fatal(err)
	}
	if entries, _ := store.MimiEntries(ctx, session.ID); len(entries) != 0 {
		t.Fatal("deleting a session must remove its log")
	}
	if _, err := store.AppendMimiEntry(ctx, session.ID, domain.MimiEntryQuestion, 0, "late"); err == nil {
		t.Fatal("a deleted session must not accept entries")
	}
	if err := store.DeleteMimiSession(ctx, session.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("second delete = %v", err)
	}
}
