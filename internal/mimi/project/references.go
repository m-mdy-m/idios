package project

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"sort"
	"strconv"
	"strings"
)

// Reference is one use of a Go package-level function or type declaration.
// Lines are 1-based. The index is syntactic: it resolves Go imports within the
// indexed modules and same-package identifiers without type-checking.
type Reference struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	DeclPath string `json:"decl_path"`
	DeclLine int    `json:"decl_line"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
}

const (
	maxReferencesPerSymbol = 20
	maxReferenceEntries    = 2000
)

type goModule struct {
	dir  string
	path string
}

type goPackage struct {
	dir  string
	name string
}

type goDecl struct {
	name string
	kind string
	path string
	line int
}

type goReference struct {
	path string
	line int
}

type parsedGoFile struct {
	path string
	pkg  string
	file *ast.File
}

func isReferenceInput(p string) bool {
	return strings.HasSuffix(p, ".go") || strings.ToLower(path.Base(p)) == "go.mod"
}

func referenceInputsChanged(previous, current map[string]Record) bool {
	for p, record := range current {
		if !isReferenceInput(p) {
			continue
		}
		old, ok := previous[p]
		if !ok || old.SHA256 != record.SHA256 {
			return true
		}
	}
	for p := range previous {
		if !isReferenceInput(p) {
			continue
		}
		if _, ok := current[p]; !ok {
			return true
		}
	}
	return false
}

func referenceIndex(files map[string]Record, contents map[string]string) ([]Reference, bool) {
	var paths []string
	for p := range files {
		if strings.HasSuffix(p, ".go") {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return nil, false
	}
	sort.Strings(paths)
	modules := goModules(contents)
	fset := token.NewFileSet()
	parsed := make([]parsedGoFile, 0, len(paths))
	for _, p := range paths {
		file, err := parser.ParseFile(fset, p, contents[p], parser.SkipObjectResolution)
		if err != nil || file.Name == nil {
			continue
		}
		parsed = append(parsed, parsedGoFile{path: p, pkg: file.Name.Name, file: file})
	}
	if len(parsed) == 0 {
		return nil, false
	}

	declarations := map[goPackage]map[string]goDecl{}
	packageNames := map[string]string{}
	for _, file := range parsed {
		pkg := goPackage{dir: path.Dir(file.path), name: file.pkg}
		if declarations[pkg] == nil {
			declarations[pkg] = map[string]goDecl{}
		}
		if !strings.HasSuffix(file.pkg, "_test") || packageNames[pkg.dir] == "" {
			packageNames[pkg.dir] = file.pkg
		}
		for _, declaration := range file.file.Decls {
			switch d := declaration.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name != nil && d.Name.Name != "_" {
					declarations[pkg][d.Name.Name] = goDecl{d.Name.Name, "function", file.path, fset.Position(d.Name.Pos()).Line}
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					if t, ok := spec.(*ast.TypeSpec); ok && t.Name != nil && t.Name.Name != "_" {
						declarations[pkg][t.Name.Name] = goDecl{t.Name.Name, "type", file.path, fset.Position(t.Name.Pos()).Line}
					}
				}
			}
		}
	}

	refs := map[goDecl]map[goReference]struct{}{}
	add := func(decl goDecl, file string, line int) {
		if refs[decl] == nil {
			refs[decl] = map[goReference]struct{}{}
		}
		refs[decl][goReference{path: file, line: line}] = struct{}{}
	}

	for _, source := range parsed {
		skip := map[token.Pos]bool{}
		ast.Inspect(source.file, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.FuncDecl:
				if n.Name != nil {
					skip[n.Name.Pos()] = true
				}
			case *ast.TypeSpec:
				if n.Name != nil {
					skip[n.Name.Pos()] = true
				}
			case *ast.ValueSpec:
				for _, name := range n.Names {
					skip[name.Pos()] = true
				}
			case *ast.Field:
				for _, name := range n.Names {
					skip[name.Pos()] = true
				}
			case *ast.ImportSpec:
				if n.Name != nil {
					skip[n.Name.Pos()] = true
				}
			case *ast.SelectorExpr:
				if n.Sel != nil {
					skip[n.Sel.Pos()] = true
				}
			case *ast.LabeledStmt:
				if n.Label != nil {
					skip[n.Label.Pos()] = true
				}
			case *ast.BranchStmt:
				if n.Label != nil {
					skip[n.Label.Pos()] = true
				}
			case *ast.KeyValueExpr:
				if id, ok := n.Key.(*ast.Ident); ok {
					skip[id.Pos()] = true
				}
			case *ast.AssignStmt:
				if n.Tok == token.DEFINE {
					for _, lhs := range n.Lhs {
						if id, ok := lhs.(*ast.Ident); ok {
							skip[id.Pos()] = true
						}
					}
				}
			case *ast.RangeStmt:
				if n.Tok == token.DEFINE {
					if id, ok := n.Key.(*ast.Ident); ok {
						skip[id.Pos()] = true
					}
					if id, ok := n.Value.(*ast.Ident); ok {
						skip[id.Pos()] = true
					}
				}
			}
			return true
		})

		imports := map[string]map[string]goDecl{}
		for _, spec := range source.file.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				continue
			}
			dir, ok := resolveGoImport(importPath, modules)
			if !ok {
				continue
			}
			name := packageNames[dir]
			if name == "" {
				continue
			}
			alias := name
			if spec.Name != nil {
				alias = spec.Name.Name
				if alias == "_" || alias == "." {
					continue
				}
			}
			target := declarations[goPackage{dir: dir, name: name}]
			if target == nil {
				continue
			}
			imports[alias] = target
		}
		samePackage := declarations[goPackage{dir: path.Dir(source.path), name: source.pkg}]
		ast.Inspect(source.file, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.SelectorExpr:
				if ident, ok := n.X.(*ast.Ident); ok {
					if target, ok := imports[ident.Name]; ok && n.Sel != nil {
						if decl, ok := target[n.Sel.Name]; ok {
							add(decl, source.path, fset.Position(n.Sel.Pos()).Line)
						}
						return false
					}
				}
			case *ast.Ident:
				if skip[n.Pos()] {
					return false
				}
				if decl, ok := samePackage[n.Name]; ok {
					add(decl, source.path, fset.Position(n.Pos()).Line)
				}
			}
			return true
		})
	}

	keys := make([]goDecl, 0, len(refs))
	for decl := range refs {
		keys = append(keys, decl)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].path != keys[j].path {
			return keys[i].path < keys[j].path
		}
		if keys[i].line != keys[j].line {
			return keys[i].line < keys[j].line
		}
		return keys[i].name < keys[j].name
	})
	out := make([]Reference, 0, min(maxReferenceEntries, len(keys)))
	truncated := false
	for _, decl := range keys {
		locs := make([]goReference, 0, len(refs[decl]))
		for loc := range refs[decl] {
			locs = append(locs, loc)
		}
		sort.Slice(locs, func(i, j int) bool {
			if locs[i].path != locs[j].path {
				return locs[i].path < locs[j].path
			}
			return locs[i].line < locs[j].line
		})
		if len(locs) > maxReferencesPerSymbol {
			locs = locs[:maxReferencesPerSymbol]
			truncated = true
		}
		for _, loc := range locs {
			if len(out) == maxReferenceEntries {
				return out, true
			}
			out = append(out, Reference{
				Name: decl.name, Kind: decl.kind,
				DeclPath: decl.path, DeclLine: decl.line,
				Path: loc.path, Line: loc.line,
			})
		}
	}
	return out, truncated
}

func goModules(contents map[string]string) []goModule {
	var modules []goModule
	for p, content := range contents {
		if strings.ToLower(path.Base(p)) != "go.mod" {
			continue
		}
		for _, line := range strings.Split(content, "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[0] == "module" {
				modules = append(modules, goModule{dir: path.Dir(p), path: fields[1]})
				break
			}
		}
	}
	sort.Slice(modules, func(i, j int) bool {
		if len(modules[i].dir) != len(modules[j].dir) {
			return len(modules[i].dir) > len(modules[j].dir)
		}
		return modules[i].dir < modules[j].dir
	})
	return modules
}

func resolveGoImport(importPath string, modules []goModule) (string, bool) {
	for _, module := range modules {
		if importPath == module.path {
			return module.dir, true
		}
		if rest, ok := strings.CutPrefix(importPath, module.path+"/"); ok {
			return path.Join(module.dir, rest), true
		}
	}
	return "", false
}
