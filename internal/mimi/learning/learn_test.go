package learning

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"idios/internal/mimi/agent"
	"idios/internal/mimi/knowledge"
	"idios/internal/mimi/project"
	"idios/internal/mimi/workspace"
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

type oneReply struct{ seen []agent.Message }

func (m *oneReply) Complete(_ context.Context, messages []agent.Message) (string, error) {
	m.seen = messages
	return "# Notes\nport 7331 (main.go)", nil
}

func TestLearnGivesTheModelTheFilesAndRecordsThem(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"README.md": "readme-text", "README.rtf": `{\rtf1\ansi RTF-fact-value}`,
		"main.go": "const port = 7331", "node_modules/x.js": "ignored",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	store, model := knowledge.Store{Dir: t.TempDir()}, &oneReply{}
	result, err := Learner{Model: model, Store: store}.Learn(t.Context(), root, root.Path())
	if err != nil {
		t.Fatal(err)
	}
	sent := model.seen[1].Content
	if !strings.Contains(sent, "readme-text") || !strings.Contains(sent, "RTF-fact-value") || strings.Contains(sent, "rtf1") ||
		!strings.Contains(sent, "7331") || strings.Contains(sent, "ignored") {
		t.Fatalf("sent = %s", sent)
	}
	if len(result.Note.Sources) != 4 || len(result.Note.Changed(root)) != 0 {
		t.Fatalf("sources = %+v", result.Note.Sources)
	}
	if got := Mentioned(store, "what port does "+filepath.Base(root.Path())+" use?", ""); !strings.Contains(got, "7331") {
		t.Fatalf("mentioned = %q", got)
	}
}

func TestLearnKeepsNotesUntilASourceChanges(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("README.md", "v1")
	root, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	base := t.TempDir()
	model := &oneReply{}
	learner := Learner{Model: model, Store: knowledge.Store{Dir: filepath.Join(base, "knowledge")}}
	learn := func() (Result, bool) {
		t.Helper()
		model.seen = nil
		result, err := learner.Learn(t.Context(), root, root.Path())
		if err != nil {
			t.Fatal(err)
		}
		return result, model.seen != nil
	}
	if _, asked := learn(); !asked {
		t.Fatal("the first learn must ask the model")
	}
	if result, asked := learn(); asked || !result.Reused {
		t.Fatal("unchanged sources must not be summarized again")
	}
	learner.Rebuild = true
	if _, asked := learn(); !asked {
		t.Fatal("rebuild must ask again")
	}
	learner.Rebuild = false
	write("README.md", "v2")
	if result, asked := learn(); !asked || len(result.Changes.Modified) != 1 {
		t.Fatalf("a changed source must be learned again: %+v", result.Changes)
	}
	projects := Projects()
	projects.Dir = filepath.Join(base, "projects")
	tools := ProjectTools(projects, root, root.Path())
	if len(tools) != 3 {
		t.Fatalf("tools = %d", len(tools))
	}
	write("new.py", "def later(): pass\n")
	got, err := tools[1].Run(t.Context(), map[string]string{"name": "later"})
	if err != nil || !strings.Contains(got, "new.py:1: function later (pattern)") {
		t.Fatalf("symbols = %q, %v", got, err)
	}
	write("main.go", "package main\nfunc main() { helper() }\nfunc helper() {}\n")
	got, err = tools[2].Run(t.Context(), map[string]string{"name": "helper"})
	if err != nil || !strings.Contains(got, "main.go:2: function helper declared at main.go:3") {
		t.Fatalf("references = %q, %v", got, err)
	}
	if _, err := Forget(learner.Store, projects, root.Path()); err != nil {
		t.Fatal(err)
	}
	if len(ProjectTools(projects, root, root.Path())) != 0 {
		t.Fatal("forget must remove the map")
	}
}

func TestForgetRemovesProjectMapWithoutKnowledgeNote(t *testing.T) {
	directory := t.TempDir()
	store := knowledge.Store{Dir: t.TempDir()}
	projects := project.Store{Dir: t.TempDir()}
	if err := projects.Save(project.Map{Directory: directory}); err != nil {
		t.Fatal(err)
	}
	if _, err := Forget(store, projects, directory); err != nil {
		t.Fatalf("Forget without a note = %v", err)
	}
	if _, err := projects.Load(directory); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("project map still exists: %v", err)
	}
}
