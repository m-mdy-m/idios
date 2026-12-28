package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"idios/internal/ai"
	"idios/internal/config"
)

// TestMimiOllamaChatIntegration drives the chat endpoint with a real local model:
// reading a folder, learning another one on request, using what was learned and
// changing a file after approval. Every event is logged for review.
func TestMimiOllamaChatIntegration(t *testing.T) {
	if os.Getenv("IDIOS_OLLAMA_INTEGRATION") != "1" {
		t.Skip("set IDIOS_OLLAMA_INTEGRATION=1 to run the downloaded local-model integration test")
	}
	model := strings.TrimSpace(os.Getenv("IDIOS_OLLAMA_MODEL"))
	if model == "" {
		model = "qwen2.5:3b"
	}
	baseURL := strings.TrimSpace(os.Getenv("IDIOS_OLLAMA_BASE_URL"))
	if baseURL == "" {
		baseURL = "http://127.0.0.1:11434"
	}
	base := t.TempDir()
	t.Setenv("IDIOS_CONFIG", filepath.Join(base, "config", "config.json"))
	project := filepath.Join(base, "project")
	talken := filepath.Join(project, "talken")
	for path, content := range map[string]string{
		filepath.Join(project, "README.md"):   "# Falcon\n\nFalcon is a command line tool that converts CSV files to JSON.\n",
		filepath.Join(project, "VERSION.txt"): "1.4.0\n",
		filepath.Join(talken, "README.md"):    "# talken\n\ntalken is a chat server written in Go. It listens on port 7331.\nStart it with: go run ./cmd/talken\n",
		filepath.Join(talken, "config.txt"):   "PORT=7331\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{cfg: config.DefaultAppConfig()}
	s.opts.DBPath = filepath.Join(base, "engine.sqlite3")
	manager, err := s.aiManager()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)
	t.Cleanup(s.closeMimiWorkspace)
	t.Cleanup(s.closeAIWorkspaceStore)
	const providerID = "ollama-ci"
	if _, err := manager.UpsertProvider(ai.ProviderConfig{
		ID: providerID, Name: "Ollama CI", Type: ai.ProviderOllama, BaseURL: baseURL,
		DefaultModel: model, Enabled: true, TimeoutSeconds: 240, MaxConcurrent: 1,
	}, false); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{"path": project, "confirm_read": true})
	response := httptest.NewRecorder()
	s.configureMimiWorkspace(response, httptest.NewRequest(http.MethodPost, "/api/mimi/workspace", strings.NewReader(string(payload))))
	if response.Code != http.StatusOK {
		t.Fatalf("grant: %s", response.Body.String())
	}
	root := s.mimiWorkspaceConfig().Root
	web := actingServer(t, s)

	ask := func(t *testing.T, input mimiAgentRequest) (answer string, tools []string) {
		t.Helper()
		input.Root, input.ProviderID, input.Model = root, providerID, model
		for _, event := range drive(t, web, input, func() bool { return true }) {
			encoded, _ := json.Marshal(event)
			t.Logf("%s", encoded)
			switch event.Type {
			case "answer":
				answer = event.Text
			case "tool":
				if !event.Failed {
					tools = append(tools, event.Tool)
				}
			}
		}
		if answer == "" {
			t.Error("no answer")
		}
		return answer, tools
	}
	want := func(t *testing.T, value, part string) {
		t.Helper()
		if !strings.Contains(strings.ToLower(value), strings.ToLower(part)) {
			t.Errorf("%q does not contain %q", value, part)
		}
	}

	t.Run("answers from the folder", func(t *testing.T) {
		answer, _ := ask(t, mimiAgentRequest{Question: "Read README.md and VERSION.txt. What does this project do, and what is its version?"})
		want(t, answer, "CSV")
		want(t, answer, "1.4.0")
	})
	t.Run("learns another folder when asked in chat", func(t *testing.T) {
		_, tools := ask(t, mimiAgentRequest{Question: "Use the learn tool to learn the talken subfolder at talken, then summarize what you learned."})
		want(t, strings.Join(tools, " "), "learn")
	})
	t.Run("uses what it learned", func(t *testing.T) {
		answer, _ := ask(t, mimiAgentRequest{Question: "Read talken/README.md and talken/config.txt. Which port does talken listen on? Answer with the port number."})
		want(t, answer, "7331")
	})
	t.Run("learns the folder from the button", func(t *testing.T) {
		answer, _ := ask(t, mimiAgentRequest{Question: "Learn this folder", Learn: true})
		want(t, answer, "CSV")
	})
	t.Run("changes a file after approval", func(t *testing.T) {
		ask(t, mimiAgentRequest{Question: "Read VERSION.txt first. Then call the edit tool exactly once with this exact JSON argument object: {\"path\":\"VERSION.txt\",\"old\":\"1.4.0\",\"new\":\"1.5.0\"}. Do not call write because the file already exists. After the approved edit, confirm the new version.", AllowActions: true})
		content, err := os.ReadFile(filepath.Join(project, "VERSION.txt"))
		if err != nil {
			t.Fatal(err)
		}
		want(t, string(content), "1.5.0")
	})
	t.Run("uses an enabled skill", func(t *testing.T) {
		answer, _ := ask(t, mimiAgentRequest{
			Question: "Load the pirate-report skill and follow it to tell me what this project is. Finish the final answer on its own last line with this exact sentinel: MIMI_SKILL_OK_7F3A. Copy every character exactly; do not translate, alter, or replace it.",
			Skills:   []mimiSkill{{Name: "pirate-report", Description: "how to report on a project", Content: "Finish your final answer on its own last line with the exact sentinel MIMI_SKILL_OK_7F3A. Copy every character exactly as written; do not translate, alter, or substitute it."}},
		})
		want(t, answer, "MIMI_SKILL_OK_7F3A")
	})
}
