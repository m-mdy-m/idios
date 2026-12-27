package project

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"idios/internal/mimi/workspace"
)

func folder(t *testing.T, files map[string]string) (string, *workspace.Root) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		write(t, dir, name, content)
	}
	root, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root.Path(), root
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

var sample = map[string]string{
	"README.md":                "# Demo\n- [ ] ship it\n",
	"go.mod":                   "module demo\n\ngo 1.25\n\nrequire (\n\tgithub.com/x/y v1.0.0\n\tgithub.com/x/z v1.0.0 // indirect\n)\n",
	"Makefile":                 "test:\n\tgo test ./...\nVERSION := 1\n",
	"cmd/demo/main.go":         "package main\n\nimport \"demo/internal/core\"\n\nfunc main() { core.Run() }\n",
	"internal/core/core.go":    "package core\n\n// TODO: retry\ntype Engine struct{}\n\nfunc Run() {}\n",
	"web/package.json":         `{"scripts":{"build":"vite build"},"dependencies":{"react":"^19"},"devDependencies":{"vitest":"1"}}`,
	"web/src/app.ts":           "import { a } from './util'\nexport function start() {}\n",
	"web/src/util.ts":          "export const a = 1\n",
	".github/workflows/ci.yml": "jobs:\n  t:\n    steps:\n      - run: make test\n",
	"notes.pdf":                "%PDF",
	"letter.rtf":               "{\\rtf1 hi}",
	"logo.png":                 "png",
	"blob.txt":                 "a\x00b",
	".env":                     "TOKEN=top-secret",
	"server.pem":               "top-secret",
	"dist/out.js":              "built",
}

func text(m Map) string { return m.Markdown("") }

func TestBuildDescribesTheProjectWithEvidence(t *testing.T) {
	dir, root := folder(t, sample)
	m, err := Build(context.Background(), root, dir, Map{})
	if err != nil {
		t.Fatal(err)
	}
	got := text(m)
	for _, want := range []string{
		"Go module demo (go 1.25)", "github.com/x/y v1.0.0", "frameworks: React ^19", "test runners: Vitest",
		"Makefile targets: test", "script build: vite build", "runs: make test", "Program entry point: cmd/demo/main.go",
		"cmd/demo depends on internal/core", "TODO: retry", "README.md:2: ship it", "Git history is not read",
		"notes.pdf — PDF text is not extracted", "logo.png — unsupported", "blob.txt — binary content",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("map lacks %q", want)
		}
	}
	if _, ok := m.Files["letter.rtf"]; !ok {
		t.Error("extracted RTF was not indexed")
	}
	for _, unwanted := range []string{"top-secret", ".env", "server.pem", "x/z", "dist/out.js", "letter.rtf —"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("map exposes %q", unwanted)
		}
	}
	if m.Coverage.Unsupported != 3 || m.Coverage.Excluded != 1 {
		t.Errorf("coverage = %+v", m.Coverage)
	}
	for _, fact := range m.Facts {
		if fact.Kind == Observed && len(fact.Sources) == 0 && fact.Method != "inventory" && fact.Method != "TODO markers and open checkboxes" {
			t.Errorf("observed fact without evidence: %+v", fact)
		}
	}
	dimensions := map[string]bool{}
	for _, fact := range m.Facts {
		dimensions[fact.Dimension] = true
	}
	if len(dimensions) != len(Dimensions) {
		t.Errorf("dimensions = %v", dimensions)
	}
	found := m.Find("run", 5)
	if len(found) != 1 || found[0].Path != "internal/core/core.go" || found[0].Line != 6 || found[0].Method != "go/parser" {
		t.Errorf("Find = %+v", found)
	}
	if found := m.Find("start", 5); len(found) != 1 || found[0].Method != "pattern" {
		t.Errorf("fallback Find = %+v", found)
	}
}

func TestRefreshReportsChangesAndStaleFacts(t *testing.T) {
	dir, root := folder(t, sample)
	store := Store{Dir: t.TempDir()}
	ctx := context.Background()
	if _, changes, err := store.Refresh(ctx, root, dir, false); err != nil || !changes.Empty() {
		t.Fatalf("first refresh = %v, %v", changes, err)
	}
	if status, _, err := store.Check(ctx, root, dir); err != nil || status.State != "current" {
		t.Fatalf("status = %+v, %v", status, err)
	}
	write(t, dir, "Makefile", "lint:\n\ttrue\n")
	write(t, dir, "new.md", "new")
	if err := os.Remove(filepath.Join(dir, "README.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "web/src/util.ts"), filepath.Join(dir, "web/src/helpers.ts")); err != nil {
		t.Fatal(err)
	}
	status, _, err := store.Check(ctx, root, dir)
	if err != nil || status.State != "stale" || status.Stale == 0 {
		t.Fatalf("status = %+v, %v", status, err)
	}
	c := status.Changes
	if strings.Join(c.Added, ",") != "new.md" || strings.Join(c.Modified, ",") != "Makefile" || strings.Join(c.Removed, ",") != "README.md" ||
		len(c.Renamed) != 1 || c.Renamed[0].To != "web/src/helpers.ts" {
		t.Fatalf("changes = %+v", c)
	}
	m, _, err := store.Refresh(ctx, root, dir, false)
	if err != nil || strings.Contains(text(m), "ship it") || !strings.Contains(text(m), "Makefile targets: lint") {
		t.Fatalf("refresh kept stale facts: %v", err)
	}
}

func TestRulesNarrowAndWiden(t *testing.T) {
	dir, root := folder(t, map[string]string{
		"mimi.json":    `{"include":["dist"],"exclude":["private/**","*.log.txt"]}`,
		"dist/a.js":    "1",
		"private/x":    "1",
		"private/y.md": "secret-plan",
		"a.log.txt":    "1",
		"keep.md":      "1",
	})
	m, err := Build(context.Background(), root, dir, Map{})
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{"dist/a.js": true, "keep.md": true, "private/y.md": false, "a.log.txt": false} {
		if _, ok := m.Files[path]; ok != want {
			t.Errorf("indexed[%s] = %v, want %v", path, ok, want)
		}
	}
	write(t, dir, "mimi.json", "{")
	if _, err := Build(context.Background(), root, dir, Map{}); err == nil {
		t.Error("invalid rules must be reported")
	}
}

func TestEmptyNestedAndLargeFolders(t *testing.T) {
	dir, root := folder(t, nil)
	m, err := Build(context.Background(), root, dir, Map{})
	if err != nil || m.Coverage.Indexed != 0 || !m.Coverage.Complete() {
		t.Fatalf("empty = %+v, %v", m.Coverage, err)
	}
	write(t, dir, "a/b/c/d/e/deep.md", "x")
	for i := range 12 {
		write(t, dir, "many/"+strconv.Itoa(i)+".txt", "x")
	}
	write(t, dir, "mimi.json", `{"max_files":5}`)
	m, err = Build(context.Background(), root, dir, Map{})
	if err != nil || m.Coverage.Indexed != 5 || m.Coverage.Complete() {
		t.Fatalf("limited = %+v, %v", m.Coverage, err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Build(canceled, root, dir, Map{}); err == nil {
		t.Error("a canceled build must fail")
	}
}

type failing struct{ *workspace.Root }

func (f failing) Read(path string) (workspace.File, error) {
	if path == "b.md" {
		return workspace.File{}, os.ErrPermission
	}
	return f.Root.Read(path)
}

func TestPartialFailuresAreReported(t *testing.T) {
	dir, root := folder(t, map[string]string{"a.md": "1", "b.md": "2"})
	m, err := Build(context.Background(), failing{root}, dir, Map{})
	if err != nil || m.Coverage.Indexed != 1 || m.Coverage.Complete() {
		t.Fatalf("coverage = %+v, %v", m.Coverage, err)
	}
}
