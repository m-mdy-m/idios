package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractRTFStripsMarkupAndKeepsText(t *testing.T) {
	for name, tc := range map[string]struct {
		input string
		want  string
	}{
		"basic": {
			`{\rtf1\ansi{\fonttbl{\f0 Arial;}}Hello \b world\b0!\par Second\line line}`,
			"Hello world!\nSecond\nline",
		},
		"escapes": {
			`{\rtf1 \{braces\} and \\ slash\tab tab}`,
			"{braces} and \\ slash\ttab",
		},
		"unicode and hex": {
			`{\rtf1 caf\'e9 \u1575? \'93quoted\'94}`,
			"café ا “quoted”",
		},
		"ignored groups": {
			`{\rtf1{\*\generator Word;}{\fonttbl{\f0 Arial;}}{\info{\title Secret}}Visible {\field{\*\fldinst HYPERLINK "x"}{\fldrslt link}}}`,
			"Visible link",
		},
		"fallback count": {
			`{\rtf1 \uc2\u1575?? kept}`,
			"ا kept",
		},
		"binary skip": {
			`{\rtf1 before\bin3 xyzafter}`,
			"beforeafter",
		},
		"empty": {
			`{\rtf1}`,
			"",
		},
	} {
		got, ok := extractRTF(tc.input)
		if !ok || got != tc.want {
			t.Errorf("%s: extractRTF = %q, %v; want %q, true", name, got, ok, tc.want)
		}
	}
}

func TestExtractRTFRejectsNonRTFAndMalformedGroups(t *testing.T) {
	for _, input := range []string{
		"plain text",
		"%PDF",
		`{\rtf1 unclosed`,
		`{\rtf1 extra}}`,
		`{\rtf1 bad \'zz escape}`,
		`{\rtf1 \bin999999 too short}`,
	} {
		if got, ok := extractRTF(input); ok {
			t.Errorf("extractRTF(%q) = %q, true; want false", input, got)
		}
	}
}

func TestExtractRTFRejectsExcessiveGroupNesting(t *testing.T) {
	input := "{\\\\rtf1" + strings.Repeat("{", maxRTFGroupDepth+1) + "text" + strings.Repeat("}", maxRTFGroupDepth+1) + "}"
	if got, ok := extractRTF(input); ok {
		t.Fatalf("extractRTF accepted excessive nesting and returned %q", got)
	}
}

func TestRootReadsAndSearchesRTFWithoutMakingItWritable(t *testing.T) {
	dir := t.TempDir()
	raw := `{\rtf1\ansi{\fonttbl{\f0 Arial;}}Hello \b RTF\b0  world\par Second line}`
	if err := os.WriteFile(filepath.Join(dir, "README.rtf"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.rtf"), []byte("plain text"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	entries, err := root.List(".")
	if err != nil {
		t.Fatal(err)
	}
	previewable := map[string]bool{}
	for _, entry := range entries {
		previewable[entry.Name] = entry.Previewable
	}
	if !previewable["README.rtf"] || !previewable["broken.rtf"] {
		t.Fatalf("RTF entries should be previewable: %+v", entries)
	}
	file, err := root.Read("README.rtf")
	if err != nil || file.Content != "Hello RTF world\nSecond line" {
		t.Fatalf("Read RTF = %q, %v", file.Content, err)
	}
	if _, err := root.Read("broken.rtf"); !errors.Is(err, ErrNotText) {
		t.Fatalf("malformed RTF error = %v, want ErrNotText", err)
	}
	report, err := root.Search(t.Context(), "RTF world")
	if err != nil || len(report.Results) != 1 || report.Results[0].Path != "README.rtf" || report.Results[0].Line != 1 {
		t.Fatalf("Search RTF = %+v, %v", report, err)
	}
	if _, _, _, err := root.Current("README.rtf"); !errors.Is(err, ErrNotText) {
		t.Fatalf("Current RTF error = %v, want ErrNotText", err)
	}
	if err := root.Replace("README.rtf", Hash(file.Content), "replacement"); !errors.Is(err, ErrNotText) {
		t.Fatalf("Replace RTF error = %v, want ErrNotText", err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "README.rtf")); err != nil || string(data) != raw {
		t.Fatalf("RTF file changed: %q, %v", data, err)
	}
	if !readableTextFile("README.rtf") || textFile("README.rtf") {
		t.Fatal("RTF must be readable but not editable")
	}
	if !strings.Contains(file.Content, "Second line") {
		t.Fatal("extracted RTF lost text")
	}
}
