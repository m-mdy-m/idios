package project

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Symbol is a declaration found in a source file.
type Symbol struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Line int    `json:"line"`
}

// Analysis is what one file says. It depends only on the path and content, so it
// is reused while the content hash is unchanged.
type Analysis struct {
	Language string   `json:"language,omitempty"`
	Symbols  []Symbol `json:"symbols,omitempty"`
	// Method is "go/parser" for exact symbols and "pattern" for the fallback.
	Method  string   `json:"method,omitempty"`
	Imports []string `json:"imports,omitempty"`
	Main    bool     `json:"main,omitempty"`
	Todos   []string `json:"todos,omitempty"` // "line: text"
}

const (
	maxSymbols = 200
	maxImports = 100
	maxTodos   = 10
)

var languages = map[string]string{
	".go": "Go", ".rs": "Rust", ".py": "Python", ".js": "JavaScript", ".jsx": "JavaScript",
	".ts": "TypeScript", ".tsx": "TypeScript", ".java": "Java", ".kt": "Kotlin", ".cs": "C#",
	".c": "C", ".h": "C", ".cc": "C++", ".cpp": "C++", ".hpp": "C++", ".rb": "Ruby", ".php": "PHP",
	".swift": "Swift", ".dart": "Dart", ".scala": "Scala", ".lisp": "Lisp", ".asd": "Lisp",
	".el": "Emacs Lisp", ".clj": "Clojure", ".lua": "Lua", ".ex": "Elixir", ".exs": "Elixir",
	".zig": "Zig", ".sh": "Shell", ".ps1": "PowerShell", ".sql": "SQL", ".vue": "Vue",
	".svelte": "Svelte", ".css": "CSS", ".scss": "CSS", ".html": "HTML",
}

type pattern struct {
	kind string
	re   *regexp.Regexp
}

func declarations(pairs ...string) []pattern {
	out := make([]pattern, 0, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, pattern{pairs[i], regexp.MustCompile(pairs[i+1])})
	}
	return out
}

var (
	scriptSymbols = declarations(
		"function", `^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s+([A-Za-z_$][\w$]*)`,
		"class", `^\s*(?:export\s+)?(?:default\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][\w$]*)`,
		"type", `^\s*(?:export\s+)?(?:type|interface|enum)\s+([A-Za-z_$][\w$]*)`,
		"const", `^export\s+const\s+([A-Za-z_$][\w$]*)`,
	)
	fallbackSymbols = map[string][]pattern{
		"JavaScript": scriptSymbols, "TypeScript": scriptSymbols,
		"Python": declarations("function", `^\s*(?:async\s+)?def\s+(\w+)`, "class", `^\s*class\s+(\w+)`),
		"Rust":   declarations("function", `^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?fn\s+(\w+)`, "type", `^\s*(?:pub(?:\([^)]*\))?\s+)?(?:struct|enum|trait)\s+(\w+)`),
		"Lisp":   declarations("function", `^\((?:defun|defmacro|defgeneric|defmethod)\s+([^\s()]+)`, "type", `^\((?:defclass|defstruct)\s+\(?([^\s()]+)`),
		"Java":   declarations("type", `^\s*(?:public\s+|protected\s+|private\s+|abstract\s+|final\s+)*(?:class|interface|enum|record)\s+(\w+)`),
		"C#":     declarations("type", `^\s*(?:public\s+|internal\s+|abstract\s+|sealed\s+|partial\s+|static\s+)*(?:class|interface|enum|record|struct)\s+(\w+)`),
		"Kotlin": declarations("function", `^\s*(?:\w+\s+)*fun\s+(\w+)`, "type", `^\s*(?:\w+\s+)*(?:class|interface|object)\s+(\w+)`),
		"Ruby":   declarations("function", `^\s*def\s+([\w.?!]+)`, "type", `^\s*(?:class|module)\s+([\w:]+)`),
		"PHP":    declarations("function", `^\s*(?:\w+\s+)*function\s+(\w+)`, "type", `^\s*(?:abstract\s+|final\s+)?(?:class|interface|trait)\s+(\w+)`),
		"Shell":  declarations("function", `^\s*(?:function\s+)?([\w-]+)\s*\(\)\s*\{`),
	}
	scriptImport = regexp.MustCompile(`(?:\bfrom\s+|\bimport\s*\(?\s*|\brequire\(\s*)['"]([^'"\n]+)['"]`)
	todoMarker   = regexp.MustCompile(`(?://|#|;|/\*|<!--)\s*((?:TODO|FIXME)\b.*)`)
	openCheckbox = regexp.MustCompile(`^\s*[-*]\s+\[ \]\s+(.+)`)
)

func analyze(name, content string) Analysis {
	ext := strings.ToLower(path.Ext(name))
	a := Analysis{Language: languages[ext]}
	lines := strings.Split(content, "\n")
	if ext == ".go" && analyzeGo(&a, content) {
		return a // TODOs come from real comments, not from string literals
	}
	stem := strings.ToLower(path.Base(name))
	// Checkboxes are open work only in plans; elsewhere they are forms and checklists.
	plan := strings.HasPrefix(stem, "todo") || strings.HasPrefix(stem, "roadmap") || strings.HasPrefix(stem, "plan") || strings.HasPrefix(stem, "readme")
	for i, line := range lines {
		if len(a.Todos) == maxTodos {
			break
		}
		var match []string
		if ext == ".md" && plan {
			match = openCheckbox.FindStringSubmatch(line)
		} else if a.Language != "" && ext != ".md" {
			match = todoMarker.FindStringSubmatch(line)
		}
		if match != nil {
			a.Todos = append(a.Todos, strconv.Itoa(i+1)+": "+cut(strings.TrimSpace(match[1]), 160))
		}
	}
	patterns := fallbackSymbols[a.Language]
	if patterns == nil {
		return a
	}
	a.Method = "pattern"
	for i, line := range lines {
		for _, p := range patterns {
			if match := p.re.FindStringSubmatch(line); match != nil && len(a.Symbols) < maxSymbols {
				a.Symbols = append(a.Symbols, Symbol{match[1], p.kind, i + 1})
				break
			}
		}
		if a.Language == "Python" && strings.HasPrefix(line, "if __name__ ==") {
			a.Main = true
		}
	}
	if a.Language == "JavaScript" || a.Language == "TypeScript" {
		for _, match := range scriptImport.FindAllStringSubmatch(content, maxImports) {
			a.Imports = append(a.Imports, match[1])
		}
	}
	return a
}

// analyzeGo reports false for a file that does not parse, so the fallback applies.
func analyzeGo(a *Analysis, content string) bool {
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, "source.go", content, parser.SkipObjectResolution|parser.ParseComments)
	if err != nil {
		return false
	}
	a.Method = "go/parser"
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if match := todoMarker.FindStringSubmatch(comment.Text); match != nil && len(a.Todos) < maxTodos {
				a.Todos = append(a.Todos, strconv.Itoa(set.Position(comment.Pos()).Line)+": "+cut(strings.TrimSpace(match[1]), 160))
			}
		}
	}
	add := func(name *ast.Ident, kind string) {
		if name.Name != "_" && len(a.Symbols) < maxSymbols {
			a.Symbols = append(a.Symbols, Symbol{name.Name, kind, set.Position(name.Pos()).Line})
		}
	}
	for _, spec := range file.Imports {
		if value, err := strconv.Unquote(spec.Path.Value); err == nil && len(a.Imports) < maxImports {
			a.Imports = append(a.Imports, value)
		}
	}
	for _, declaration := range file.Decls {
		switch d := declaration.(type) {
		case *ast.FuncDecl:
			kind := "function"
			if d.Recv != nil {
				kind = "method"
			}
			if file.Name.Name == "main" && d.Name.Name == "main" && d.Recv == nil {
				a.Main = true
			}
			add(d.Name, kind)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				if t, ok := spec.(*ast.TypeSpec); ok {
					add(t.Name, "type")
				}
			}
		}
	}
	return true
}

func cut(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "…"
}

type packageJSON struct {
	Main            string            `json:"main"`
	Bin             json.RawMessage   `json:"bin"`
	PackageManager  string            `json:"packageManager"`
	Engines         map[string]string `json:"engines"`
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
}
