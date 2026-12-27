package project

import (
	"context"
	"strings"
	"testing"
)

func TestReferencesFindGoUsesWithEvidence(t *testing.T) {
	dir, root := folder(t, map[string]string{
		"go.mod":            "module demo\n\ngo 1.25\n",
		"core/core.go":      "package core\n\nfunc Target() {}\n\ntype Thing struct{}\n\nfunc Local() { Target() }\n",
		"core/use.go":       "package core\n\n// Target is mentioned here.\nvar text = \"Target\"\n\nfunc Use(t Thing) { Target() }\n",
		"core/core_test.go": "package core_test\n\nimport \"demo/core\"\n\nfunc UseExternal() { core.Target() }\n",
		"app/main.go":       "package main\n\nimport c \"demo/core\"\n\nfunc main() {\n\tvar _ c.Thing\n\tc.Target()\n}\n",
		"broken.go":         "package main\nfunc Broken( {\n",
	})
	m, err := Build(context.Background(), root, dir, Map{})
	if err != nil {
		t.Fatal(err)
	}
	refs := m.FindReferences("Target", 20)
	want := []struct {
		path string
		line int
	}{
		{"app/main.go", 7},
		{"core/core.go", 7},
		{"core/core_test.go", 5},
		{"core/use.go", 6},
	}
	if len(refs) != len(want) {
		t.Fatalf("Target references = %+v, want %d", refs, len(want))
	}
	for i, item := range want {
		if refs[i].Name != "Target" || refs[i].Kind != "function" || refs[i].Path != item.path || refs[i].Line != item.line ||
			refs[i].DeclPath != "core/core.go" || refs[i].DeclLine != 3 {
			t.Errorf("reference %d = %+v, want %s:%d -> core/core.go:3", i, refs[i], item.path, item.line)
		}
	}

	things := m.FindReferences("Thing", 20)
	if len(things) != 2 {
		t.Fatalf("Thing references = %+v", things)
	}
	for _, ref := range things {
		if ref.Kind != "type" || ref.DeclPath != "core/core.go" || ref.DeclLine != 5 {
			t.Errorf("Thing declaration = %+v", ref)
		}
		if (ref.Path != "app/main.go" || ref.Line != 6) && (ref.Path != "core/use.go" || ref.Line != 6) {
			t.Errorf("unexpected Thing reference = %+v", ref)
		}
	}

	if got := m.FindReferences("", 10); got != nil {
		t.Errorf("empty query returned %+v", got)
	}
	if got := m.FindReferences("Target", 0); got != nil {
		t.Errorf("zero limit returned %+v", got)
	}
	if got := m.Find("Target", 0); got != nil {
		t.Errorf("zero Find limit returned %+v", got)
	}
	if got := m.FindReferences("Target", 1); len(got) != 1 {
		t.Errorf("limited references = %+v", got)
	}
}

func TestReferencesAreBounded(t *testing.T) {
	dir, root := folder(t, map[string]string{
		"p.go": "package p\n\nfunc Target() {}\n\nfunc use() {\n" + strings.Repeat("\tTarget()\n", maxReferencesPerSymbol+5) + "}\n",
	})
	m, err := Build(context.Background(), root, dir, Map{})
	if err != nil {
		t.Fatal(err)
	}
	refs := m.FindReferences("Target", 100)
	if len(refs) != maxReferencesPerSymbol {
		t.Fatalf("references = %d, want %d", len(refs), maxReferencesPerSymbol)
	}
	if !m.ReferencesTruncated {
		t.Fatal("bounded reference index must report truncation")
	}
	if refs[0].DeclLine != 3 || refs[0].Path != "p.go" || refs[0].Line != 6 {
		t.Fatalf("first reference = %+v", refs[0])
	}
}
