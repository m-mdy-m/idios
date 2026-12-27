package knowledge

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"idios/internal/mimi/workspace"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSaveFindForget(t *testing.T) {
	project := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(project); err == nil {
		project = resolved
	}
	store := Store{Dir: filepath.Join(t.TempDir(), "knowledge")}
	note := Note{
		Directory: project, Learned: time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC),
		Sources: []Source{{Path: "a: b.md", SHA256: "x"}, {Path: ".", Dir: true, SHA256: "y"}},
		Body:    "# Notes\n\n---\nstill body",
	}
	if _, err := store.Save(note); err != nil {
		t.Fatal(err)
	}
	got, err := store.Find(project)
	note.ID = ID(project)
	if err != nil || !reflect.DeepEqual(got, note) {
		t.Fatalf("Find = %#v, %v", got, err)
	}
	if _, err := store.Forget(note.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Find(project); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Find after forget = %v", err)
	}
}

func TestForgetStaysInsideTheStore(t *testing.T) {
	base := t.TempDir()
	write(t, filepath.Join(base, "keep.md"), "keep")
	store := Store{Dir: filepath.Join(base, "knowledge")}
	for _, ref := range []string{"../keep", filepath.Join(base, "keep"), ".."} {
		if _, err := store.Forget(ref); err == nil {
			t.Fatalf("Forget(%q) succeeded", ref)
		}
	}
	if _, err := os.Stat(filepath.Join(base, "keep.md")); err != nil {
		t.Fatal(err)
	}
}

func TestLongBodyIsBounded(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	directory := t.TempDir()
	if _, err := store.Save(Note{Directory: directory, Body: strings.Repeat("س", MaxBodyBytes)}); err != nil {
		t.Fatal(err)
	}
	notes, err := store.List()
	if err != nil || len(notes) != 1 || len(notes[0].Body) > MaxBodyBytes+20 {
		t.Fatalf("List = %d notes, %v", len(notes), err)
	}
}

func TestChanged(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "README.md"), "one")
	root, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	file, err := root.Read("README.md")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := root.List(".")
	if err != nil {
		t.Fatal(err)
	}
	note := Note{Sources: []Source{FileSource(file), DirSource(".", entries)}}
	if changed := note.Changed(root); len(changed) != 0 {
		t.Fatalf("unchanged directory reported %v", changed)
	}
	write(t, filepath.Join(dir, "README.md"), "two")
	write(t, filepath.Join(dir, "new.md"), "new")
	if changed := note.Changed(root); !reflect.DeepEqual(changed, []string{"README.md", "./"}) {
		t.Fatalf("Changed = %v", changed)
	}
}
