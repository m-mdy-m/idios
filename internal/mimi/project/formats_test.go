package project

import (
	"context"
	"strings"
	"testing"
)

func TestSupportedFormatsAndUnsupportedHints(t *testing.T) {
	dir, root := folder(t, map[string]string{
		"README.md":       "# Demo\n- [ ] ship it\n",
		"notes.txt":       "plain notes\n",
		"guide.rtf":       `{\rtf1\ansi{\fonttbl{\f0 Arial;}}RTF \b guide\b0  text\par Second paragraph}`,
		"main.go":         "package main\nfunc main() {}\n",
		"app.py":          "def run():\n    pass\n",
		"go.mod":          "module demo\n\ngo 1.25\n",
		"package.json":    `{"scripts":{"test":"vitest"},"devDependencies":{"vitest":"1"}}`,
		"Cargo.toml":      "[package]\nname = \"demo\"\n",
		"docs/manual.pdf": "%PDF",
		"broken.rtf":      "not an rtf document",
		"image.png":       "binary",
	})
	m, err := Build(context.Background(), root, dir, Map{})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"README.md", "notes.txt", "guide.rtf", "main.go", "app.py", "go.mod", "package.json", "Cargo.toml"} {
		if _, ok := m.Files[path]; !ok {
			t.Errorf("%s was not indexed", path)
		}
	}
	for _, path := range []string{"docs/manual.pdf", "broken.rtf", "image.png"} {
		if _, ok := m.Files[path]; ok {
			t.Errorf("unsupported %s was indexed", path)
		}
	}
	if m.Coverage.Indexed != 8 || m.Coverage.Unsupported != 3 || m.Coverage.Complete() {
		t.Fatalf("coverage = %+v", m.Coverage)
	}
	reasons := map[string]string{}
	for _, skipped := range m.Coverage.Skipped {
		reasons[skipped.Path] = skipped.Reason
	}
	if !strings.Contains(reasons["docs/manual.pdf"], "PDF text is not extracted") {
		t.Errorf("PDF reason = %q", reasons["docs/manual.pdf"])
	}
	if reasons["broken.rtf"] != "RTF could not be extracted" {
		t.Errorf("broken RTF reason = %q", reasons["broken.rtf"])
	}
	if reasons["image.png"] != "unsupported or binary format" {
		t.Errorf("PNG reason = %q", reasons["image.png"])
	}
	got := text(m)
	for _, want := range []string{
		"Go module demo (go 1.25)", "Rust crate built with Cargo: Cargo.toml",
		"test runners: Vitest", "README.md:2: ship it",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("map lacks %q", want)
		}
	}
}
