package session

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"idios/internal/domain"
)

func log(turns int, answer func(int) string) []domain.MimiSessionEntry {
	var out []domain.MimiSessionEntry
	for i := 1; i <= turns; i++ {
		out = append(out,
			domain.MimiSessionEntry{Turn: i, Kind: domain.MimiEntryQuestion, Content: fmt.Sprintf("question-%d", i)},
			domain.MimiSessionEntry{Turn: i, Kind: domain.MimiEntryAnswer, Content: answer(i)})
	}
	return out
}

func TestContextDropsOldTurnsButKeepsAnIndex(t *testing.T) {
	entries := log(8, func(i int) string { return fmt.Sprintf("answer-%d", i) })
	got := Context(entries, 8)
	for _, want := range []string{"turn 1: question-1", "[turn 7]", "answer-7", "answer-4"} {
		if !strings.Contains(got, want) {
			t.Fatalf("context lacks %q:\n%s", want, got)
		}
	}
	for _, absent := range []string{"answer-3", "question-8", "answer-8"} {
		if strings.Contains(got, absent) {
			t.Fatalf("context must not hold %q:\n%s", absent, got)
		}
	}
	long := Context(log(30, func(int) string { return strings.Repeat("س", 5000) }), 31)
	if len(long) > recentBytes+indexedTurns*(indexPreview+20)+200 || !strings.Contains(long, "recall turn 30") {
		t.Fatalf("context is not bounded: %d bytes", len(long))
	}
}

func TestRecallReturnsTheLogVerbatimInPages(t *testing.T) {
	long := "Needle " + strings.Repeat("é", 6000) + " END"
	entries := log(2, func(int) string { return long })
	tool := Tool(3, func(context.Context) ([]domain.MimiSessionEntry, error) { return entries, nil })
	run := func(args map[string]string) string {
		out, err := tool.Run(context.Background(), args)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	first := run(map[string]string{"turn": "1"})
	page, next, found := strings.Cut(first, "\n[more: recall turn 1 with offset ")
	if !found || len(first) > 8000 {
		t.Fatalf("first page = %d bytes", len(first))
	}
	second := run(map[string]string{"turn": "1", "offset": strings.TrimSuffix(next, "]")})
	if page+second != "question: question-1\nanswer: "+long+"\n" {
		t.Fatal("pages do not join back into the log")
	}
	if got := run(map[string]string{"query": "needle"}); !strings.Contains(got, "turn 2 answer") {
		t.Fatalf("search = %q", got)
	}
	if _, err := tool.Run(context.Background(), map[string]string{"turn": "9"}); err == nil {
		t.Fatal("unknown turn must fail")
	}
}
