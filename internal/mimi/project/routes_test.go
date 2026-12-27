package project

import (
	"context"
	"strconv"
	"strings"
	"testing"
)

func TestFileRoutesReadsLiteralDeclarations(t *testing.T) {
	goSource := `package server

import "net/http"

func routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/items/{id}", handler)
	mux.HandleFunc("POST /api/items", handler)
	mux.Handle("/health", handler)
	// mux.HandleFunc("GET /commented", handler)
	_ = "mux.HandleFunc(\"GET /ignored\", handler)"
	mux.HandleFunc("/path with space", handler)
	_ = http.MethodGet
}
`
	got, truncated := fileRoutes("internal/server/routes.go", goSource)
	if truncated || strings.Join(got, ", ") != "/health, GET /api/items/{id}, POST /api/items" {
		t.Fatalf("Go routes = %v, truncated = %v", got, truncated)
	}
	jsSource := `app.get('/api/health', handler)
router.post('/api/users/:id', middleware, handler)
apiRouter.put("/api/settings", handler)
// app.delete('/api/commented', handler)
const setting = app.get('env')
`
	got, truncated = fileRoutes("web/src/api.ts", jsSource)
	if truncated || strings.Join(got, ", ") != "GET /api/health, POST /api/users/:id, PUT /api/settings" {
		t.Fatalf("JS routes = %v, truncated = %v", got, truncated)
	}
	pySource := `@app.get("/api/items")
def items(): ...

@router.post('/api/items')
def create(): ...

@app.route("/api/health")
def health(): ...

# @app.delete("/api/commented")
`
	got, truncated = fileRoutes("app.py", pySource)
	if truncated || strings.Join(got, ", ") != "/api/health, GET /api/items, POST /api/items" {
		t.Fatalf("Python routes = %v, truncated = %v", got, truncated)
	}
}

func TestFileRoutesSkipsTestsBrokenGoAndExcessRoutes(t *testing.T) {
	if got, _ := fileRoutes("server_test.go", `func x() { mux.HandleFunc("GET /test", h) }`); len(got) != 0 {
		t.Fatalf("test file routes = %v", got)
	}
	if got, _ := fileRoutes("broken.go", `func x() { mux.HandleFunc("GET /broken", h)`); len(got) != 0 {
		t.Fatalf("broken Go routes = %v", got)
	}
	var many strings.Builder
	for i := range maxRoutesPerFile + 5 {
		many.WriteString("app.get('/api/r")
		many.WriteString(strconv.Itoa(i))
		many.WriteString("', handler)\n")
	}
	got, truncated := fileRoutes("web/src/api.js", many.String())
	if !truncated || len(got) != maxRoutesPerFile {
		t.Fatalf("bounded routes = %d, truncated = %v", len(got), truncated)
	}
}

func TestBuildListsAPIRoutesWithEvidence(t *testing.T) {
	dir, root := folder(t, map[string]string{
		"server.go": `package server

func routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", health)
	mux.HandleFunc("POST /api/items", create)
}
`,
		"web/src/api.ts": "export function register(app) {\n  app.get('/api/health', handler)\n}\n",
	})
	m, err := Build(context.Background(), root, dir, Map{})
	if err != nil {
		t.Fatal(err)
	}
	got := text(m)
	for _, want := range []string{
		"HTTP API routes in server.go (2): GET /api/health, POST /api/items",
		"HTTP API routes in web/src/api.ts (1): GET /api/health",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("map lacks %q:\n%s", want, got)
		}
	}
	for _, fact := range m.Facts {
		if fact.Dimension != "architectural" || fact.Method != "route declarations" {
			continue
		}
		if fact.Kind != Observed || len(fact.Sources) == 0 {
			t.Errorf("route fact lacks evidence: %+v", fact)
		}
	}
}
