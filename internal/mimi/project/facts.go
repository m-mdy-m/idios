package project

import (
	"encoding/json"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Dimensions of project knowledge, in the order they are shown.
var Dimensions = []string{"structural", "technical", "architectural", "convention", "operational", "historical", "task"}

// Fact kinds keep what was read apart from what was concluded and what is missing.
const (
	Observed = "observed"
	Inferred = "inferred"
	Unknown  = "unknown"
)

// Fact is one statement about the project and the files it came from.
type Fact struct {
	Dimension string   `json:"dimension"`
	Kind      string   `json:"kind"`
	Text      string   `json:"text"`
	Method    string   `json:"method"`
	Sources   []Source `json:"sources,omitempty"`
}

// Source identifies the exact content a fact was derived from.
type Source struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// Important is a file worth reading first, and why.
type Important struct {
	Path    string   `json:"path"`
	Score   int      `json:"score"`
	Reasons []string `json:"reasons"`
}

const (
	maxFactSources = 20
	maxListItems   = 30
	maxImportant   = 25
)

type builder struct {
	files    map[string]Record
	paths    []string // sorted
	contents map[string]string
	facts    []Fact
}

func (b *builder) add(dimension, kind, method, text string, paths ...string) {
	fact := Fact{Dimension: dimension, Kind: kind, Method: method, Text: text}
	for _, p := range paths {
		if record, ok := b.files[p]; ok && len(fact.Sources) < maxFactSources {
			fact.Sources = append(fact.Sources, Source{p, record.SHA256})
		}
	}
	b.facts = append(b.facts, fact)
}

func (b *builder) named(match func(name string) bool) []string {
	var out []string
	for _, p := range b.paths {
		if match(strings.ToLower(path.Base(p))) {
			out = append(out, p)
		}
	}
	return out
}

func list(items []string) string {
	if len(items) > maxListItems {
		return strings.Join(items[:maxListItems], ", ") + " and " + strconv.Itoa(len(items)-maxListItems) + " more"
	}
	return strings.Join(items, ", ")
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (b *builder) build() ([]Fact, []Important) {
	b.structural()
	b.technical()
	references := b.architectural()
	b.convention()
	b.operational()
	b.historical()
	b.task()
	seen := map[string]bool{}
	for _, f := range b.facts {
		seen[f.Dimension] = true
	}
	for _, dimension := range Dimensions {
		if !seen[dimension] {
			b.add(dimension, Unknown, "inventory", "Nothing in the indexed files describes this.")
		}
	}
	order := map[string]int{}
	for i, d := range Dimensions {
		order[d] = i
	}
	sort.SliceStable(b.facts, func(i, j int) bool { return order[b.facts[i].Dimension] < order[b.facts[j].Dimension] })
	return b.facts, b.important(references)
}

func (b *builder) structural() {
	counts := map[string]int{}
	for _, p := range b.paths {
		top, _, nested := strings.Cut(p, "/")
		if !nested {
			top = "."
		}
		counts[top]++
	}
	var parts []string
	for top := range counts {
		parts = append(parts, top)
	}
	sort.Strings(parts)
	for i, top := range parts {
		parts[i] = top + " (" + strconv.Itoa(counts[top]) + " files)"
	}
	b.add("structural", Observed, "inventory", "Top level: "+list(parts))
	if owners := b.named(func(n string) bool { return n == "codeowners" }); len(owners) > 0 {
		b.add("structural", Observed, "inventory", "Ownership is declared in "+list(owners), owners...)
	}
}

var frameworks = map[string]string{
	"react": "React", "vue": "Vue", "svelte": "Svelte", "next": "Next.js", "@angular/core": "Angular", "express": "Express",
	"vite": "Vite", "electron": "Electron", "django": "Django", "flask": "Flask", "fastapi": "FastAPI",
}

var testRunners = map[string]string{"vitest": "Vitest", "jest": "Jest", "@playwright/test": "Playwright", "mocha": "Mocha", "pytest": "pytest"}

func (b *builder) technical() {
	counts, byLanguage := map[string]int{}, map[string][]string{}
	for _, p := range b.paths {
		if language := b.files[p].Language; language != "" {
			counts[language]++
			byLanguage[language] = append(byLanguage[language], p)
		}
	}
	var names []string
	for name := range counts {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if counts[names[i]] != counts[names[j]] {
			return counts[names[i]] > counts[names[j]]
		}
		return names[i] < names[j]
	})
	for _, name := range names {
		b.add("technical", Observed, "file extensions", name+": "+strconv.Itoa(counts[name])+" files", byLanguage[name]...)
	}
	for _, p := range b.paths {
		content := b.contents[p]
		switch strings.ToLower(path.Base(p)) {
		case "go.mod":
			var module, version string
			var direct []string
			block := false
			for _, line := range strings.Split(content, "\n") {
				fields := strings.Fields(line)
				switch {
				case len(fields) == 0:
				case fields[0] == "module" && len(fields) > 1:
					module = fields[1]
				case fields[0] == "go" && len(fields) > 1:
					version = fields[1]
				case fields[0] == "require" && len(fields) == 2 && fields[1] == "(":
					block = true
				case fields[0] == ")":
					block = false
				case strings.Contains(line, "// indirect"):
				case block && len(fields) >= 2:
					direct = append(direct, fields[0]+" "+fields[1])
				case fields[0] == "require" && len(fields) >= 3:
					direct = append(direct, fields[1]+" "+fields[2])
				}
			}
			b.add("technical", Observed, "go.mod", "Go module "+module+" (go "+version+"), built and tested with the Go toolchain", p)
			if len(direct) > 0 {
				b.add("technical", Observed, "go.mod", "Direct Go dependencies: "+list(direct), p)
			}
		case "package.json":
			var manifest packageJSON
			if json.Unmarshal([]byte(content), &manifest) != nil {
				b.add("technical", Unknown, "package.json", p+" is not valid JSON", p)
				continue
			}
			all := map[string]string{}
			for k, v := range manifest.DevDependencies {
				all[k] = v
			}
			for k, v := range manifest.Dependencies {
				all[k] = v
			}
			var used, runners, dependencies []string
			for _, name := range keys(all) {
				if f := frameworks[name]; f != "" {
					used = append(used, f+" "+all[name])
				}
				if r := testRunners[name]; r != "" {
					runners = append(runners, r)
				}
				dependencies = append(dependencies, name+" "+all[name])
			}
			if len(used) > 0 {
				b.add("technical", Observed, "package.json", p+" frameworks: "+list(used), p)
			}
			if len(runners) > 0 {
				b.add("technical", Observed, "package.json", p+" test runners: "+list(runners), p)
			}
			if len(dependencies) > 0 {
				b.add("technical", Observed, "package.json", p+" dependencies: "+list(dependencies), p)
			}
			if manifest.PackageManager != "" {
				b.add("technical", Observed, "package.json", p+" package manager: "+manifest.PackageManager, p)
			}
			for _, name := range keys(manifest.Engines) {
				b.add("technical", Observed, "package.json", p+" requires "+name+" "+manifest.Engines[name], p)
			}
		case "cargo.toml":
			b.add("technical", Observed, "manifest", "Rust crate built with Cargo: "+p, p)
		case "pyproject.toml", "requirements.txt", "setup.py":
			b.add("technical", Observed, "manifest", "Python project manifest: "+p, p)
		case "pom.xml", "build.gradle", "build.gradle.kts":
			b.add("technical", Observed, "manifest", "JVM build: "+p, p)
		case "cmakelists.txt":
			b.add("technical", Observed, "manifest", "CMake build: "+p, p)
		case "gemfile", "composer.json", "mix.exs", "pubspec.yaml":
			b.add("technical", Observed, "manifest", "Package manifest: "+p, p)
		}
	}
}

// architectural derives module dependencies from imports and returns how many
// files refer to each file.
func (b *builder) architectural() map[string]int {
	modules := map[string]string{} // go.mod directory -> module path
	for _, p := range b.named(func(n string) bool { return n == "go.mod" }) {
		for _, line := range strings.Split(b.contents[p], "\n") {
			if fields := strings.Fields(line); len(fields) > 1 && fields[0] == "module" {
				modules[path.Dir(p)] = fields[1]
				break
			}
		}
	}
	goDirs := map[string][]string{}
	for _, p := range b.paths {
		if strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
			goDirs[path.Dir(p)] = append(goDirs[path.Dir(p)], p)
		}
	}
	references := map[string]int{}
	uses := map[string]map[string]bool{}
	evidence := map[string][]string{}
	area := func(p string) string {
		parts := strings.Split(path.Dir(p), "/")
		return strings.Join(parts[:min(len(parts), 2)], "/")
	}
	link := func(from, to string) {
		references[to]++
		source, target := area(from), area(to)
		if source == target {
			return
		}
		if uses[source] == nil {
			uses[source] = map[string]bool{}
		}
		if !uses[source][target] {
			uses[source][target] = true
			evidence[source] = append(evidence[source], from)
		}
	}
	for _, p := range b.paths {
		for _, imported := range b.files[p].Imports {
			if strings.HasSuffix(p, ".go") {
				for root, module := range modules {
					rest, ok := strings.CutPrefix(imported, module+"/")
					if !ok {
						continue
					}
					// An import names a package; credit the file that stands for it.
					if dir := path.Join(root, rest); len(goDirs[dir]) > 0 {
						link(p, b.representative(dir, goDirs[dir]))
					}
				}
			} else if strings.HasPrefix(imported, ".") {
				base := path.Join(path.Dir(p), imported)
				for _, suffix := range []string{"", ".ts", ".tsx", ".js", ".jsx", "/index.ts", "/index.tsx", "/index.js"} {
					if _, ok := b.files[base+suffix]; ok {
						link(p, base+suffix)
						break
					}
				}
			}
		}
	}
	var sources []string
	for source := range uses {
		sources = append(sources, source)
	}
	sort.Strings(sources)
	for i, source := range sources {
		if i == maxListItems {
			break
		}
		var targets []string
		for target := range uses[source] {
			targets = append(targets, target)
		}
		sort.Strings(targets)
		b.add("architectural", Inferred, "import statements", source+" depends on "+list(targets), evidence[source]...)
	}
	for _, p := range b.paths {
		if b.files[p].Main {
			b.add("architectural", Observed, b.files[p].Method, "Program entry point: "+p, p)
		}
	}
	contracts := b.named(func(n string) bool {
		return strings.HasSuffix(n, ".proto") || strings.HasSuffix(n, ".graphql") || strings.HasPrefix(n, "openapi.") || strings.HasPrefix(n, "swagger.")
	})
	if len(contracts) > 0 {
		b.add("architectural", Observed, "inventory", "API contracts: "+list(contracts), contracts...)
	}
	var extraRouteFiles []string
	listedRouteFiles := 0
	for _, p := range b.paths {
		routes, truncated := fileRoutes(p, b.contents[p])
		if len(routes) == 0 {
			continue
		}
		if listedRouteFiles == maxListItems {
			extraRouteFiles = append(extraRouteFiles, p)
			continue
		}
		listedRouteFiles++
		count := strconv.Itoa(len(routes))
		if truncated {
			count += "+"
		}
		b.add("architectural", Observed, "route declarations",
			"HTTP API routes in "+p+" ("+count+"): "+list(routes), p)
	}
	if len(extraRouteFiles) > 0 {
		b.add("architectural", Observed, "route declarations",
			"HTTP API routes are also declared in "+list(extraRouteFiles), extraRouteFiles...)
	}
	return references
}

// representative is the file named after its package, else the one declaring most.
func (b *builder) representative(dir string, files []string) string {
	best := files[0]
	for _, p := range files {
		switch path.Base(p) {
		case path.Base(dir) + ".go", "doc.go":
			return p
		}
		if len(b.files[p].Symbols) > len(b.files[best].Symbols) {
			best = p
		}
	}
	return best
}

var instructionFiles = map[string]bool{"agents.md": true, "claude.md": true, "contributing.md": true}

func (b *builder) convention() {
	if rules := b.named(func(n string) bool { return instructionFiles[n] }); len(rules) > 0 {
		b.add("convention", Observed, "inventory", "Written project rules: "+list(rules), rules...)
	}
	configs := b.named(func(n string) bool {
		return n == ".editorconfig" || strings.HasPrefix(n, "eslint.config.") || strings.HasPrefix(n, ".eslintrc") ||
			n == ".golangci.yml" || n == ".golangci.yaml" || n == "rustfmt.toml" || n == "tsconfig.json"
	})
	if len(configs) > 0 {
		b.add("convention", Observed, "inventory", "Style and type rules: "+list(configs), configs...)
	}
}

var (
	makeTarget = regexp.MustCompile(`^([a-zA-Z0-9][\w.-]*)\s*:(?:[^=]|$)`)
	runStep    = regexp.MustCompile(`^\s*(?:-\s+)?run:\s*(.+)$`)
)

func (b *builder) operational() {
	for _, p := range b.paths {
		lower, content := strings.ToLower(path.Base(p)), b.contents[p]
		switch {
		case lower == "makefile" || strings.HasPrefix(lower, "makefile."):
			var targets []string
			seen := map[string]bool{}
			for _, line := range strings.Split(content, "\n") {
				if m := makeTarget.FindStringSubmatch(line); m != nil && !seen[m[1]] {
					seen[m[1]] = true
					targets = append(targets, m[1])
				}
			}
			if len(targets) > 0 {
				b.add("operational", Observed, "Makefile targets", p+" targets: "+list(targets), p)
			}
		case lower == "package.json":
			var manifest packageJSON
			if json.Unmarshal([]byte(content), &manifest) == nil {
				for i, name := range keys(manifest.Scripts) {
					if i == maxListItems {
						break
					}
					b.add("operational", Observed, "package.json scripts", p+" script "+name+": "+cut(manifest.Scripts[name], 160), p)
				}
			}
		case strings.HasPrefix(p, ".github/workflows/"):
			var commands []string
			for _, line := range strings.Split(content, "\n") {
				if m := runStep.FindStringSubmatch(line); m != nil && !strings.HasPrefix(m[1], "|") && !strings.HasPrefix(m[1], ">") {
					commands = append(commands, cut(strings.TrimSpace(m[1]), 120))
				}
			}
			text := "CI workflow " + p
			if len(commands) > 0 {
				text += " runs: " + list(commands)
			}
			b.add("operational", Observed, "workflow file", text, p)
		case lower == "dockerfile" || strings.HasPrefix(lower, "dockerfile.") || lower == "docker-compose.yml" || lower == "compose.yaml":
			b.add("operational", Observed, "inventory", "Container definition: "+p, p)
		}
	}
}

func (b *builder) historical() {
	history := b.named(func(n string) bool {
		return strings.HasPrefix(n, "changelog") || strings.HasPrefix(n, "history.") || strings.HasPrefix(n, "adr-")
	})
	for _, p := range b.paths {
		if strings.Contains("/"+p, "/adr/") || strings.Contains("/"+p, "/decisions/") {
			history = append(history, p)
		}
	}
	if len(history) > 0 {
		b.add("historical", Observed, "inventory", "Recorded history and decisions: "+list(history), history...)
	}
	b.add("historical", Unknown, "inventory", "Git history is not read: Mimi does not open .git or run git to build this map.")
}

func (b *builder) task() {
	if plans := b.named(func(n string) bool { return strings.HasPrefix(n, "todo") || strings.HasPrefix(n, "roadmap") }); len(plans) > 0 {
		b.add("task", Observed, "inventory", "Plans: "+list(plans), plans...)
	}
	count := 0
	for _, p := range b.paths {
		for _, todo := range b.files[p].Todos {
			if count < maxListItems {
				b.add("task", Observed, "TODO markers and open checkboxes", p+":"+todo, p)
			}
			count++
		}
	}
	if count > maxListItems {
		b.add("task", Observed, "TODO markers and open checkboxes", strconv.Itoa(count-maxListItems)+" more open items are not listed")
	}
}

func (b *builder) important(references map[string]int) []Important {
	var out []Important
	for _, p := range b.paths {
		item := Important{Path: p}
		reason := func(score int, text string) {
			item.Score += score
			item.Reasons = append(item.Reasons, text)
		}
		name, depth := strings.ToLower(path.Base(p)), strings.Count(p, "/")
		if strings.HasPrefix(name, "readme") {
			reason(max(10, 100-30*depth), "readme")
		}
		if instructionFiles[name] {
			reason(max(10, 70-20*depth), "project instructions")
		}
		switch name {
		case "go.mod", "package.json", "cargo.toml", "pyproject.toml", "pom.xml", "build.gradle", "cmakelists.txt", "makefile":
			reason(max(10, 80-20*depth), "project manifest or build file")
		}
		if b.files[p].Main {
			reason(60, "program entry point")
		}
		if n := references[p]; n >= 2 {
			reason(min(n*5, 75), "imported "+strconv.Itoa(n)+" times")
		}
		if item.Score > 0 {
			out = append(out, item)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out[:min(len(out), maxImportant)]
}
