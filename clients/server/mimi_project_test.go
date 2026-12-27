package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMimiProjectIsUnknownThenCurrentThenStale(t *testing.T) {
	s, root, sent := mimiAgentFixture(t, nil, `{"answer":"x"}`)
	get := func() mimiProjectPayload {
		t.Helper()
		response := httptest.NewRecorder()
		s.getMimiProject(response, httptest.NewRequest(http.MethodGet, "/api/mimi/project", nil))
		var payload mimiProjectPayload
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil || response.Code != http.StatusOK {
			t.Fatalf("GET = %d %s", response.Code, response.Body.String())
		}
		return payload
	}
	if got := get(); got.State != "unknown" || len(got.Facts) != 0 {
		t.Fatalf("before mapping = %+v", got)
	}
	response := httptest.NewRecorder()
	s.refreshMimiProject(response, httptest.NewRequest(http.MethodPost, "/api/mimi/project", strings.NewReader(`{}`)))
	if response.Code != http.StatusOK {
		t.Fatalf("POST = %d %s", response.Code, response.Body.String())
	}
	if got := get(); got.State != "current" || len(got.Facts) == 0 || got.Coverage.Indexed == 0 {
		t.Fatalf("after mapping = %+v", got)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := get(); got.State != "stale" || len(got.Changes.Modified) != 1 {
		t.Fatalf("after a change = %+v", got)
	}
	if len(*sent) != 0 {
		t.Fatal("mapping a project must not call a model")
	}
}
