package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"idios/internal/ai"
	"idios/internal/config"
	"idios/internal/mimi/knowledge"
	"idios/internal/mimi/workspace"
)

// mimiAgentFixture grants a folder and configures a scripted OpenAI-compatible
// model. onCall runs before each reply; sent collects the request bodies.
func mimiAgentFixture(t *testing.T, onCall func(*Server, int), replies ...string) (*Server, string, *[]string) {
	t.Helper()
	t.Setenv("IDIOS_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# Falcon project"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: config.DefaultAppConfig()}
	sent := &[]string{}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*sent = append(*sent, string(body))
		index := len(*sent) - 1
		if onCall != nil {
			onCall(s, index)
		}
		content := replies[min(index, len(replies)-1)]
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}}})
	}))
	t.Cleanup(provider.Close)
	manager, err := s.aiManager()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)
	t.Cleanup(s.closeMimiWorkspace)
	if _, err := manager.UpsertProvider(ai.ProviderConfig{
		ID: "scripted", Name: "Scripted", Type: ai.ProviderOpenAI, BaseURL: provider.URL + "/v1",
		DefaultModel: "m", Enabled: true, TimeoutSeconds: 30, MaxConcurrent: 1,
	}, false); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{"path": root, "confirm_read": true})
	response := httptest.NewRecorder()
	s.configureMimiWorkspace(response, httptest.NewRequest(http.MethodPost, "/api/mimi/workspace", strings.NewReader(string(payload))))
	if response.Code != http.StatusOK {
		t.Fatalf("grant: %s", response.Body.String())
	}
	return s, s.mimiWorkspaceConfig().Root, sent
}

func runMimiAgentRequest(s *Server, input mimiAgentRequest) *httptest.ResponseRecorder {
	payload, _ := json.Marshal(input)
	response := httptest.NewRecorder()
	s.streamMimiAgent(response, httptest.NewRequest(http.MethodPost, "/api/mimi/agent/stream", strings.NewReader(string(payload))))
	return response
}

func TestMimiAgentStreamsToolActivityAndAnswer(t *testing.T) {
	s, root, sent := mimiAgentFixture(t, nil,
		`{"tool":"read","args":{"path":"README.md"}}`, `{"answer":"It is Falcon."}`)
	response := runMimiAgentRequest(s, mimiAgentRequest{
		Question: "What is this?", Root: root,
		History: []mimiAgentTurn{{Role: "user", Content: "earlier-turn"}, {Role: "system", Content: "injected-system"}},
	})
	body := response.Body.String()
	for _, want := range []string{"event: start", `"tool":"read"`, `"target":"README.md"`, "It is Falcon.", "event: done"} {
		if !strings.Contains(body, want) {
			t.Fatalf("stream lacks %q: %s", want, body)
		}
	}
	first := (*sent)[0]
	if !strings.Contains(first, "earlier-turn") || strings.Contains(first, "injected-system") {
		t.Fatalf("history = %s", first)
	}
	if !strings.Contains((*sent)[1], "Falcon project") {
		t.Fatal("the file content did not reach the model")
	}
}

func TestMimiAgentRevokeStopsFurtherModelCalls(t *testing.T) {
	s, root, sent := mimiAgentFixture(t, func(s *Server, call int) {
		if call == 0 {
			s.revokeMimiWorkspace(httptest.NewRecorder(), httptest.NewRequest(http.MethodDelete, "/api/mimi/workspace", nil))
		}
	}, `{"tool":"read","args":{"path":"README.md"}}`, `{"answer":"leak"}`)
	body := runMimiAgentRequest(s, mimiAgentRequest{Question: "q", Root: root}).Body.String()
	if !strings.Contains(body, "grant_changed") || strings.Contains(body, "event: answer") {
		t.Fatalf("stream = %s", body)
	}
	if len(*sent) != 1 {
		t.Fatalf("model calls after revoke = %d, want 1", len(*sent))
	}
}

func TestMimiAgentRejectsBadRequests(t *testing.T) {
	s, root, sent := mimiAgentFixture(t, nil, `{"answer":"x"}`)
	for name, tc := range map[string]struct {
		input  mimiAgentRequest
		status int
	}{
		"empty question":   {mimiAgentRequest{Root: root}, http.StatusBadRequest},
		"different folder": {mimiAgentRequest{Question: "q", Root: root + "-other"}, http.StatusConflict},
	} {
		if got := runMimiAgentRequest(s, tc.input).Code; got != tc.status {
			t.Fatalf("%s: status = %d, want %d", name, got, tc.status)
		}
	}
	if len(*sent) != 0 {
		t.Fatal("a rejected request reached the model")
	}
}

func TestMimiAgentNeedsConsentForCloudAndDropsHistory(t *testing.T) {
	s, root, sent := mimiAgentFixture(t, nil, `{"answer":"x"}`)
	manager, err := s.aiManager()
	if err != nil {
		t.Fatal(err)
	}
	// A public address is not local. It is never contacted without consent.
	if _, err := manager.UpsertProvider(ai.ProviderConfig{
		ID: "cloud", Name: "Cloud", Type: ai.ProviderOpenAI, BaseURL: "https://api.example.com/v1",
		DefaultModel: "m", Enabled: true, TimeoutSeconds: 5, MaxConcurrent: 1,
	}, false); err != nil {
		t.Fatal(err)
	}
	response := runMimiAgentRequest(s, mimiAgentRequest{Question: "q", Root: root, ProviderID: "cloud"})
	if response.Code == http.StatusOK || len(*sent) != 0 {
		t.Fatalf("cloud route without consent: %d %s", response.Code, response.Body.String())
	}
}

func TestMimiAgentUsesSavedNotes(t *testing.T) {
	s, root, sent := mimiAgentFixture(t, nil, `{"answer":"from notes"}`)
	var source knowledge.Source
	if err := s.withMimiWorkspace(func(dir *workspace.Root) error {
		file, err := dir.Read("README.md")
		source = knowledge.FileSource(file)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	store := knowledge.Store{Dir: filepath.Join(config.ConfigDir(), "mimi", "knowledge")}
	if _, err := store.Save(knowledge.Note{Directory: root, Learned: time.Now(), Body: "learned-marker", Sources: []knowledge.Source{source}}); err != nil {
		t.Fatal(err)
	}
	body := runMimiAgentRequest(s, mimiAgentRequest{Question: "q", Root: root}).Body.String()
	if !strings.Contains(body, `"notes":"current"`) || !strings.Contains(body, "from notes") || !strings.Contains((*sent)[0], "learned-marker") {
		t.Fatalf("current notes: %s", body)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	body = runMimiAgentRequest(s, mimiAgentRequest{Question: "q", Root: root}).Body.String()
	if !strings.Contains(body, `"notes":"stale"`) || strings.Contains(body, "event: answer") {
		t.Fatalf("stale notes must require reading the files: %s", body)
	}
}
