package learning

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"idios/internal/mimi/knowledge"
)

func TestResolveFindsPathsSiblingsAndLearnedNames(t *testing.T) {
	base := t.TempDir()
	current, sibling := filepath.Join(base, "project"), filepath.Join(base, "talken")
	elsewhere := filepath.Join(t.TempDir(), "faraway")
	for _, dir := range []string{filepath.Join(current, "docs"), sibling, elsewhere} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	store := knowledge.Store{Dir: t.TempDir()}
	if _, err := store.Save(knowledge.Note{Directory: elsewhere, Learned: time.Now(), Body: "x"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", base)
	t.Setenv("USERPROFILE", base)
	for ref, want := range map[string]string{
		"":         current,
		"docs":     filepath.Join(current, "docs"),
		"talken":   sibling,
		"~/talken": sibling,
		sibling:    sibling,
		"faraway":  elsewhere,
	} {
		if got, err := Resolve(store, current, ref); err != nil || got != want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", ref, got, err, want)
		}
	}
	if _, err := Resolve(store, current, "missing"); err == nil {
		t.Error("an unknown name must fail")
	}
}
