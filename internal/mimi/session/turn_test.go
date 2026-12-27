package session

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"idios/internal/domain"
	"idios/internal/ports"
	"idios/internal/storage/sqlite"
)

type countingStore struct {
	ports.MimiStore
	entryReads int
}

func (s *countingStore) MimiEntries(ctx context.Context, id string) ([]domain.MimiSessionEntry, error) {
	s.entryReads++
	return s.MimiStore.MimiEntries(ctx, id)
}

func TestTurnRecallUsesOneRunLocalLogSnapshot(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.OpenStore(filepath.Join(t.TempDir(), "engine.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	counted := &countingStore{MimiStore: store}
	turn, err := Begin(ctx, counted, domain.MimiSession{}, "/work", "question")
	if err != nil {
		t.Fatal(err)
	}
	_, recall, err := turn.Context(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	turn.Record(domain.MimiEntryTool, "read README.md\nproject details")
	first, err := recall.Run(ctx, map[string]string{"turn": "1"})
	if err != nil {
		t.Fatal(err)
	}
	turn.Record(domain.MimiEntryAnswer, "answer")
	second, err := recall.Run(ctx, map[string]string{"turn": "1"})
	if err != nil {
		t.Fatal(err)
	}
	if counted.entryReads != 1 {
		t.Fatalf("session log reads = %d, want one read per run", counted.entryReads)
	}
	for _, want := range []string{"question: question", "read README.md", "answer: answer"} {
		if !strings.Contains(first+second, want) {
			t.Fatalf("recall output lacks %q:\n%s\n%s", want, first, second)
		}
	}
}
