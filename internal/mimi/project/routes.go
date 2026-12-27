package project

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const maxRoutesPerFile = 100

var (
	goRouteMethods = map[string]bool{
		"GET": true, "HEAD": true, "POST": true, "PUT": true, "PATCH": true,
		"DELETE": true, "CONNECT": true, "OPTIONS": true, "TRACE": true,
	}
	jsRoutePattern = regexp.MustCompile("(?m)^[ \\t]*(?:app|api|server|router|fastify|koa|[A-Za-z_$][\\w$]*(?:Router|Routes?))\\.(get|post|put|patch|delete|options|head|all)\\(\\s*['\"`](/[^'\"`\\s]*)['\"`]")
	pyMethodRoute  = regexp.MustCompile(`(?m)^[ \t]*@[\w.]+\.(get|post|put|patch|delete|options|head)\(\s*["'](/[^"'\s]*)["']`)
	pySimpleRoute  = regexp.MustCompile(`(?m)^[ \t]*@[\w.]+\.route\(\s*["'](/[^"'\s]*)["']`)
)

// fileRoutes reads literal HTTP route declarations from supported source files.
// It is bounded and does not resolve mounts, class prefixes or dynamic paths.
func fileRoutes(name, content string) ([]string, bool) {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, "_test.go") || strings.Contains(lower, ".test.") || strings.Contains(lower, ".spec.") {
		return nil, false
	}
	var routes []string
	switch strings.ToLower(path.Ext(name)) {
	case ".go":
		routes = goFileRoutes(content)
	case ".js", ".jsx", ".ts", ".tsx":
		for _, match := range jsRoutePattern.FindAllStringSubmatch(content, -1) {
			routes = append(routes, strings.ToUpper(match[1])+" "+match[2])
		}
	case ".py":
		for _, match := range pyMethodRoute.FindAllStringSubmatch(content, -1) {
			routes = append(routes, strings.ToUpper(match[1])+" "+match[2])
		}
		for _, match := range pySimpleRoute.FindAllStringSubmatch(content, -1) {
			routes = append(routes, match[1])
		}
	}
	return cleanRoutes(routes)
}

func goFileRoutes(content string) []string {
	if !strings.Contains(content, "Handle") {
		return nil
	}
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, "routes.go", content, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	var routes []string
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "HandleFunc" && sel.Sel.Name != "Handle") || len(call.Args) == 0 {
			return true
		}
		literal, ok := call.Args[0].(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			return true
		}
		value, err := strconv.Unquote(literal.Value)
		if err != nil {
			return true
		}
		if route := goRoute(value); route != "" {
			routes = append(routes, route)
		}
		return true
	})
	return routes
}

func goRoute(value string) string {
	fields := strings.Fields(value)
	switch len(fields) {
	case 1:
		if validRoutePath(fields[0]) {
			return fields[0]
		}
	case 2:
		method := strings.ToUpper(fields[0])
		if goRouteMethods[method] && validRoutePath(fields[1]) {
			return method + " " + fields[1]
		}
	}
	return ""
}

func validRoutePath(value string) bool {
	if len(value) < 1 || len(value) > 200 || value[0] != '/' {
		return false
	}
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func cleanRoutes(routes []string) ([]string, bool) {
	seen := map[string]bool{}
	out := routes[:0]
	for _, route := range routes {
		if route == "" || seen[route] {
			continue
		}
		seen[route] = true
		out = append(out, route)
	}
	sort.Strings(out)
	if len(out) > maxRoutesPerFile {
		return out[:maxRoutesPerFile], true
	}
	return out, false
}
