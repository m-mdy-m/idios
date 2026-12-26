package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"idios/internal/ai"
	"idios/internal/domain"
	"idios/internal/storage/sqlite"
)

func TestAIRuntimeStatusAndProviderSecretsStayPrivate(t *testing.T) {
	server := &Server{}
	status := httptest.NewRecorder()
	server.getAIRuntimeStatus(status, httptest.NewRequest(http.MethodGet, "/api/ai/status", nil))
	if status.Code != http.StatusOK {
		t.Fatalf("status code = %d, want %d: %s", status.Code, http.StatusOK, status.Body.String())
	}
	if !strings.Contains(status.Body.String(), `"mode":"local-first"`) {
		t.Fatalf("default execution mode missing: %s", status.Body.String())
	}

	testProviderSecret := strings.Join([]string{"test", "credential", "not-real"}, "-")
	input, err := json.Marshal(map[string]any{"provider": ai.ProviderConfig{ID: "test-local", Name: "Test local", Type: ai.ProviderOpenAI, BaseURL: "http://127.0.0.1:1234/v1", APIKey: testProviderSecret, DefaultModel: "test-model", Enabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	created := httptest.NewRecorder()
	server.createAIProvider(created, httptest.NewRequest(http.MethodPost, "/api/ai/providers", strings.NewReader(string(input))))
	if created.Code != http.StatusCreated {
		t.Fatalf("create provider status = %d, want %d: %s", created.Code, http.StatusCreated, created.Body.String())
	}
	if strings.Contains(created.Body.String(), testProviderSecret) || strings.Contains(created.Body.String(), `"api_key"`) {
		t.Fatalf("provider response leaked secret: %s", created.Body.String())
	}

	listed := httptest.NewRecorder()
	server.listAIProviders(listed, httptest.NewRequest(http.MethodGet, "/api/ai/providers", nil))
	if listed.Code != http.StatusOK {
		t.Fatalf("list provider status = %d: %s", listed.Code, listed.Body.String())
	}
	if strings.Contains(listed.Body.String(), testProviderSecret) {
		t.Fatalf("provider list leaked secret: %s", listed.Body.String())
	}
}

func TestAIModelsEndpointReturnsEmptyArrayInsteadOfNull(t *testing.T) {
	server := &Server{}
	response := httptest.NewRecorder()
	server.listAIModels(response, httptest.NewRequest(http.MethodGet, "/api/ai/models", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"models":[]`) {
		t.Fatalf("empty model collection must be JSON [], not null: %s", response.Body.String())
	}
}

func TestRefreshAIModelsContactsOnlySelectedProvider(t *testing.T) {
	var firstRequests atomic.Int32
	var secondRequests atomic.Int32
	newCatalogueServer := func(counter *atomic.Int32, modelID string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			counter.Add(1)
			if r.URL.Path != "/v1/models" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"` + modelID + `"}]}`))
		}))
	}
	first := newCatalogueServer(&firstRequests, "first-model")
	defer first.Close()
	second := newCatalogueServer(&secondRequests, "second-model")
	defer second.Close()

	server := &Server{}
	manager, err := server.aiManager()
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	for _, provider := range []ai.ProviderConfig{
		{ID: "first", Name: "First provider", Type: ai.ProviderOpenAI, BaseURL: first.URL + "/v1", Enabled: true, TrustedLocal: true},
		{ID: "second", Name: "Second provider", Type: ai.ProviderOpenAI, BaseURL: second.URL + "/v1", Enabled: true, TrustedLocal: true},
	} {
		if _, err := manager.UpsertProvider(provider, false); err != nil {
			t.Fatalf("UpsertProvider(%s): %v", provider.ID, err)
		}
	}
	// Seed the unselected provider's cache, then reset its counter. A targeted refresh
	// must preserve this cached model without sending another request to that provider.
	if _, err := manager.RefreshProviderModels(httptest.NewRequest(http.MethodPost, "/", nil).Context(), "second"); err != nil {
		t.Fatalf("seed second provider catalogue: %v", err)
	}
	secondRequests.Store(0)

	request := httptest.NewRequest(http.MethodPost, "/api/ai/models/refresh", strings.NewReader(`{"provider_id":"first"}`))
	response := httptest.NewRecorder()
	server.refreshAIModels(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("refresh status = %d, want 200: %s", response.Code, response.Body.String())
	}
	if firstRequests.Load() != 1 {
		t.Fatalf("selected provider requests = %d, want 1", firstRequests.Load())
	}
	if secondRequests.Load() != 0 {
		t.Fatalf("unselected provider requests = %d, want 0", secondRequests.Load())
	}
	if !strings.Contains(response.Body.String(), `"provider_id":"first"`) || !strings.Contains(response.Body.String(), `"first-model"`) {
		t.Fatalf("response does not identify selected provider and its model: %s", response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"second-model"`) {
		t.Fatalf("refresh discarded the unselected provider's cached catalogue: %s", response.Body.String())
	}
}

func TestRefreshAIModelsRejectsRemoteProviderInOfflineOnly(t *testing.T) {
	server := &Server{}
	manager, err := server.aiManager()
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	config := manager.RuntimeConfig()
	config.Mode = ai.ModeOfflineOnly
	if err := manager.UpdateRuntimeConfig(config); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.UpsertProvider(ai.ProviderConfig{ID: "remote", Name: "Remote", Type: ai.ProviderOpenAI, BaseURL: "https://example.invalid/v1", Enabled: true}, false); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/ai/models/refresh", strings.NewReader(`{"provider_id":"remote"}`))
	response := httptest.NewRecorder()
	server.refreshAIModels(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 in Offline-only: %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "offline_policy_blocked") {
		t.Fatalf("expected server-side offline policy error: %s", response.Body.String())
	}
}

func TestRefreshAIModelsRequiresProviderSelection(t *testing.T) {
	server := &Server{}
	response := httptest.NewRecorder()
	server.refreshAIModels(response, httptest.NewRequest(http.MethodPost, "/api/ai/models/refresh", strings.NewReader(`{}`)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 when no provider is selected: %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "Choose one provider") {
		t.Fatalf("missing provider-selection guidance: %s", response.Body.String())
	}
}

func TestOfflineOnlyBlocksLegacyShelfCloudRequest(t *testing.T) {
	server := &Server{}
	manager, err := server.aiManager()
	if err != nil {
		t.Fatal(err)
	}
	config := manager.RuntimeConfig()
	config.Mode = ai.ModeOfflineOnly
	config.AllowCloudFallback = true // even a stale/contradictory fallback flag cannot bypass Offline-only
	if err := manager.UpdateRuntimeConfig(config); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/shelf/ai/chat", strings.NewReader(`{"base_url":"https://openrouter.ai/api/v1","model":"provider/model","messages":[{"role":"user","content":"must not go online"}]}`))
	response := httptest.NewRecorder()
	server.shelfAIChat(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusForbidden, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "offline_policy_blocked") {
		t.Fatalf("expected explicit Offline-only policy error: %s", response.Body.String())
	}
}

func TestAIRuntimeRoutesRegisterWithoutPatternConflict(t *testing.T) {
	// Go's ServeMux panics on conflicting patterns. Constructing the real router verifies
	// the complete AI route surface remains compatible with the rest of the application.
	_ = (&Server{}).routes()
}

func TestAIModelTestEndpointReturnsPerModelAvailability(t *testing.T) {
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"local-check-model"}]}`))
		case "/v1/chat/completions":
			_, _ = w.Write([]byte(`{"model":"local-check-model","choices":[{"message":{"content":"OK"}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer providerServer.Close()

	server := &Server{}
	manager, err := server.aiManager()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.UpsertProvider(ai.ProviderConfig{ID: "check-local", Name: "Check local", Type: ai.ProviderOpenAI, BaseURL: providerServer.URL + "/v1", Enabled: true, TrustedLocal: true}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.RefreshModels(httptest.NewRequest(http.MethodPost, "/", nil).Context()); err != nil {
		t.Fatal(err)
	}
	body := `{"provider_id":"check-local","model_id":"local-check-model"}`
	request := httptest.NewRequest(http.MethodPost, "/api/ai/models/test", strings.NewReader(body))
	response := httptest.NewRecorder()
	server.testAIModel(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("model test status = %d, want 200: %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"availability":"available"`) {
		t.Fatalf("model test response does not expose availability: %s", response.Body.String())
	}
}

func TestAIAdaptersEndpointListsBuiltInAdapters(t *testing.T) {
	server := &Server{}
	response := httptest.NewRecorder()
	server.listAIAdapters(response, httptest.NewRequest(http.MethodGet, "/api/ai/adapters", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", response.Code, response.Body.String())
	}
	for _, adapterID := range []string{"openrouter", "openai-compatible", "ollama-native"} {
		if !strings.Contains(response.Body.String(), `"id":"`+adapterID+`"`) {
			t.Fatalf("adapter %q missing from catalogue: %s", adapterID, response.Body.String())
		}
	}
}

func TestAIChatStreamDeliversProviderTranslationDeltas(t *testing.T) {
	const source = "The section headings and the index will guide the reader."

	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var input struct {
			Stream   bool `json:"stream"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		if !input.Stream {
			http.Error(w, "stream=true is required", http.StatusBadRequest)
			return
		}
		if len(input.Messages) == 0 || !strings.Contains(input.Messages[len(input.Messages)-1].Content, source) {
			http.Error(w, "source passage missing", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, ok := w.(http.Flusher)
		if !ok {
			return
		}
		reasoningPayload, err := json.Marshal(map[string]any{
			"choices": []any{map[string]any{"delta": map[string]string{
				"reasoning_content": "PRIVATE RAW CHAIN OF THOUGHT",
				"reasoning_summary": "I should preserve the source meaning.",
			}}},
		})
		if err != nil {
			return
		}
		_, _ = fmt.Fprintf(w, "data: %s\n\n", reasoningPayload)
		flusher.Flush()
		for _, delta := range []string{
			`{"translation":"سرعنوان‌های بخش‌ها،`,
			` و نمایه، خواننده را به مطالب کتاب راهنمایی می‌کنند.","segments":[],"terms":[],"grammar":[],"ielts":[]}`,
		} {
			payload, err := json.Marshal(map[string]any{
				"choices": []any{map[string]any{"delta": map[string]string{"content": delta}}},
			})
			if err != nil {
				return
			}
			_, _ = fmt.Fprintf(w, "data: %s", payload)
			_, _ = w.Write([]byte{10, 10})
			flusher.Flush()
		}
		_, _ = fmt.Fprint(w, "data: [DONE]")
		_, _ = w.Write([]byte{10, 10})
		flusher.Flush()
	}))
	defer providerServer.Close()

	server := &Server{}
	manager, err := server.aiManager()
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if _, err := manager.UpsertProvider(ai.ProviderConfig{
		ID: "reader-stream-test", Name: "Reader stream test", Type: ai.ProviderOpenAI,
		BaseURL: providerServer.URL + "/v1", DefaultModel: "rawls-stream-test",
		Enabled: true, TimeoutSeconds: 30, MaxConcurrent: 1, TrustedLocal: true,
	}, false); err != nil {
		t.Fatalf("configure mock provider: %v", err)
	}

	body := `{"provider_id":"reader-stream-test","model":"rawls-stream-test","task":"translation","timeout_seconds":30,"messages":[{"role":"user","content":"The section headings and the index will guide the reader."}]}`
	request := httptest.NewRequest(http.MethodPost, "/api/ai/chat/stream", strings.NewReader(body))
	response := httptest.NewRecorder()
	server.aiChatStream(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("stream status = %d, want 200: %s", response.Code, response.Body.String())
	}
	stream := response.Body.String()
	for _, expected := range []string{"event: start", "event: reasoning_summary", "I should preserve the source meaning.", "event: delta", "event: done", "سرعنوان‌های بخش‌ها", "راهنمایی می‌کنند"} {
		if !strings.Contains(stream, expected) {
			t.Fatalf("stream does not contain %q: %s", expected, stream)
		}
	}
	if strings.Contains(stream, "PRIVATE RAW CHAIN OF THOUGHT") || strings.Contains(stream, "event: reasoning\\n") {
		t.Fatalf("private chain-of-thought must not be forwarded to the API client: %s", stream)
	}
}

func TestAIAgentMemoryEndpointsCreateListUpdateAndDelete(t *testing.T) {
	server := &Server{}
	defer server.closeAIRuntime()
	defer server.closeAIWorkspaceStore()

	input := `{"agent_id":"reader","content":"Preserve source evidence and separate it from inference."}`
	created := httptest.NewRecorder()
	server.createAIAgentMemory(created, httptest.NewRequest(http.MethodPost, "/api/ai/agent-memories", strings.NewReader(input)))
	if created.Code != http.StatusCreated {
		t.Fatalf("create memory status = %d, want %d: %s", created.Code, http.StatusCreated, created.Body.String())
	}
	var memory ai.AgentMemory
	if err := json.Unmarshal(created.Body.Bytes(), &memory); err != nil {
		t.Fatal(err)
	}
	if memory.ID == "" || memory.AgentID != "reader" || memory.Content == "" {
		t.Fatalf("unexpected created memory: %#v", memory)
	}

	listed := httptest.NewRecorder()
	server.listAIAgentMemories(listed, httptest.NewRequest(http.MethodGet, "/api/ai/agent-memories?agent_id=reader", nil))
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), memory.ID) {
		t.Fatalf("list memory status/body = %d %s", listed.Code, listed.Body.String())
	}

	updated := httptest.NewRecorder()
	updateRequest := httptest.NewRequest(http.MethodPut, "/api/ai/agent-memories/"+memory.ID, strings.NewReader(`{"content":"Revised memory note."}`))
	updateRequest.SetPathValue("id", memory.ID)
	server.updateAIAgentMemory(updated, updateRequest)
	if updated.Code != http.StatusOK || !strings.Contains(updated.Body.String(), "Revised memory note.") {
		t.Fatalf("update memory status/body = %d %s", updated.Code, updated.Body.String())
	}

	deleted := httptest.NewRecorder()
	deleteRequest := httptest.NewRequest(http.MethodDelete, "/api/ai/agent-memories/"+memory.ID, nil)
	deleteRequest.SetPathValue("id", memory.ID)
	server.deleteAIAgentMemory(deleted, deleteRequest)
	if deleted.Code != http.StatusOK || !strings.Contains(deleted.Body.String(), `"deleted":true`) {
		t.Fatalf("delete memory status/body = %d %s", deleted.Code, deleted.Body.String())
	}
}

func TestAIAgentConversationEndpointsPersistCRUD(t *testing.T) {
	server := &Server{}
	defer server.closeAIRuntime()
	defer server.closeAIWorkspaceStore()

	createdAt := time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
	input, err := json.Marshal(map[string]any{
		"id":         "conversation-http-test",
		"agent_id":   "reader",
		"title":      "Evidence and inference",
		"scope":      "books",
		"created_at": createdAt,
		"messages": []map[string]string{
			{"id": "message-user", "role": "user", "content": "Explain this passage.", "created_at": createdAt.Format(time.RFC3339Nano)},
			{"id": "message-assistant", "role": "assistant", "content": "It separates evidence from inference.", "created_at": createdAt.Format(time.RFC3339Nano)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	saved := httptest.NewRecorder()
	server.saveAIAgentConversation(saved, httptest.NewRequest(http.MethodPut, "/api/ai/agent-conversations", strings.NewReader(string(input))))
	if saved.Code != http.StatusOK {
		t.Fatalf("save conversation status = %d: %s", saved.Code, saved.Body.String())
	}
	var conversation sqlite.AIConversation
	if err := json.Unmarshal(saved.Body.Bytes(), &conversation); err != nil {
		t.Fatal(err)
	}
	if conversation.ID != "conversation-http-test" || conversation.AgentID != "reader" || len(conversation.Messages) != 2 {
		t.Fatalf("unexpected saved conversation: %#v", conversation)
	}

	listed := httptest.NewRecorder()
	server.listAIAgentConversations(listed, httptest.NewRequest(http.MethodGet, "/api/ai/agent-conversations?agent_id=reader", nil))
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), conversation.ID) {
		t.Fatalf("list conversation status/body = %d %s", listed.Code, listed.Body.String())
	}

	conversation.Title = "Updated thread"
	updatedBody, _ := json.Marshal(conversation)
	updated := httptest.NewRecorder()
	server.saveAIAgentConversation(updated, httptest.NewRequest(http.MethodPut, "/api/ai/agent-conversations", strings.NewReader(string(updatedBody))))
	if updated.Code != http.StatusOK || !strings.Contains(updated.Body.String(), "Updated thread") {
		t.Fatalf("update conversation status/body = %d %s", updated.Code, updated.Body.String())
	}

	deleted := httptest.NewRecorder()
	deleteRequest := httptest.NewRequest(http.MethodDelete, "/api/ai/agent-conversations/"+conversation.ID+"?agent_id=reader", nil)
	deleteRequest.SetPathValue("id", conversation.ID)
	server.deleteAIAgentConversation(deleted, deleteRequest)
	if deleted.Code != http.StatusOK || !strings.Contains(deleted.Body.String(), `"deleted":true`) {
		t.Fatalf("delete conversation status/body = %d %s", deleted.Code, deleted.Body.String())
	}
}

func TestAgentMemoryMigratesFromRuntimeJSONIntoWorkspaceSQLite(t *testing.T) {
	root := t.TempDir()
	options := Options{
		ConfigPath: filepath.Join(root, "config.json"),
		DBPath:     filepath.Join(root, "idios.db"),
	}
	first := &Server{opts: options}
	manager, err := first.aiManager()
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := manager.CreateAgentMemory("reader", "A legacy note to migrate exactly once.")
	if err != nil {
		t.Fatal(err)
	}

	store, err := first.aiWorkspaceStore()
	if err != nil {
		t.Fatal(err)
	}
	items, err := store.ListAIAgentMemories(context.Background(), "reader")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != legacy.ID {
		t.Fatalf("migrated memory = %#v, want legacy record %#v", items, legacy)
	}
	if remaining := manager.AgentMemories(""); len(remaining) != 0 {
		t.Fatalf("legacy runtime JSON memory was not cleared after import: %#v", remaining)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	first.aiStore = nil
	manager.Close()
	first.aiRuntime = nil

	second := &Server{opts: options}
	defer second.closeAIRuntime()
	defer second.closeAIWorkspaceStore()
	reloaded, err := second.aiWorkspaceStore()
	if err != nil {
		t.Fatal(err)
	}
	persisted, err := reloaded.ListAIAgentMemories(context.Background(), "reader")
	if err != nil {
		t.Fatal(err)
	}
	if len(persisted) != 1 || persisted[0].Content != legacy.Content {
		t.Fatalf("memory after server restart = %#v", persisted)
	}
}

func TestAIAgentChatRunEndpointsCreateAndReadPersistentTask(t *testing.T) {
	server := &Server{}
	defer server.closeAIRuntime()

	manager, err := server.aiManager()
	if err != nil {
		t.Fatal(err)
	}
	agent, err := manager.UpsertAgent(ai.AgentDefinition{
		ID: "custom-http-runner", Name: "HTTP runner", Role: "test runner",
		Instructions: "Respond to the supplied question.", Tasks: []string{"chat"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	body, _ := json.Marshal(map[string]any{
		"agent_id": agent.ID,
		"request": map[string]any{
			"task":       "chat",
			"messages":   []map[string]string{{"role": "user", "content": "Summarize this supplied note."}},
			"max_tokens": 128,
		},
	})
	created := httptest.NewRecorder()
	server.startAIAgentChatRun(created, httptest.NewRequest(http.MethodPost, "/api/ai/agents/runs/chat", strings.NewReader(string(body))))
	if created.Code != http.StatusAccepted {
		t.Fatalf("create agent run status = %d: %s", created.Code, created.Body.String())
	}
	var task ai.Task
	if err := json.Unmarshal(created.Body.Bytes(), &task); err != nil {
		t.Fatal(err)
	}
	if task.ID == "" || task.Kind != "agent_run" || task.AgentID != agent.ID {
		t.Fatalf("created task = %#v", task)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/ai/agent-runs/"+task.ID, nil)
	read := httptest.NewRecorder()
	server.routes().ServeHTTP(read, request)
	if read.Code != http.StatusOK || !strings.Contains(read.Body.String(), task.ID) {
		t.Fatalf("read agent run status/body = %d %s", read.Code, read.Body.String())
	}

	listRequest := httptest.NewRequest(http.MethodGet, "/api/ai/agents/runs?agent_id="+agent.ID, nil)
	listed := httptest.NewRecorder()
	server.listAIAgentRuns(listed, listRequest)
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), task.ID) {
		t.Fatalf("list agent runs status/body = %d %s", listed.Code, listed.Body.String())
	}
}

func TestAIAgentLifecycleStatusControlAndEventsEndpoints(t *testing.T) {
	server := &Server{}
	defer server.closeAIRuntime()

	manager, err := server.aiManager()
	if err != nil {
		t.Fatal(err)
	}
	agent, err := manager.UpsertAgent(ai.AgentDefinition{
		ID: "lifecycle-http-agent", Name: "Lifecycle HTTP", Role: "test",
		Instructions: "Handle the supplied request.", Tasks: []string{"chat"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	statusRequest := httptest.NewRequest(http.MethodGet, "/api/ai/agents/"+agent.ID+"/status", nil)
	statusRequest.SetPathValue("id", agent.ID)
	statusResponse := httptest.NewRecorder()
	server.getAIAgentRuntimeStatus(statusResponse, statusRequest)
	if statusResponse.Code != http.StatusOK || !strings.Contains(statusResponse.Body.String(), `"state":"idle"`) {
		t.Fatalf("agent runtime status = %d %s", statusResponse.Code, statusResponse.Body.String())
	}

	controlRequest := httptest.NewRequest(http.MethodPost, "/api/ai/agents/"+agent.ID+"/control", strings.NewReader(`{"action":"stop"}`))
	controlRequest.SetPathValue("id", agent.ID)
	controlResponse := httptest.NewRecorder()
	server.controlAIAgent(controlResponse, controlRequest)
	if controlResponse.Code != http.StatusOK || !strings.Contains(controlResponse.Body.String(), `"enabled":false`) {
		t.Fatalf("agent stop response = %d %s", controlResponse.Code, controlResponse.Body.String())
	}

	eventsRequest := httptest.NewRequest(http.MethodGet, "/api/ai/agents/"+agent.ID+"/events", nil)
	eventsRequest.SetPathValue("id", agent.ID)
	eventsResponse := httptest.NewRecorder()
	server.listAIAgentEvents(eventsResponse, eventsRequest)
	if eventsResponse.Code != http.StatusOK || !strings.Contains(eventsResponse.Body.String(), "agent.created") ||
		!strings.Contains(eventsResponse.Body.String(), "agent.stopped") {
		t.Fatalf("agent event history = %d %s", eventsResponse.Code, eventsResponse.Body.String())
	}

	missingRequest := httptest.NewRequest(http.MethodGet, "/api/ai/tasks/missing/events", nil)
	missingRequest.SetPathValue("id", "missing")
	missingResponse := httptest.NewRecorder()
	server.listAITaskEvents(missingResponse, missingRequest)
	if missingResponse.Code != http.StatusNotFound {
		t.Fatalf("missing task event status = %d, want 404: %s", missingResponse.Code, missingResponse.Body.String())
	}
}

func TestAIAgentControlRejectsUnknownAction(t *testing.T) {
	server := &Server{}
	defer server.closeAIRuntime()
	manager, err := server.aiManager()
	if err != nil {
		t.Fatal(err)
	}
	agents := manager.Agents()
	if len(agents) == 0 {
		t.Fatal("expected built-in agent")
	}

	request := httptest.NewRequest(http.MethodPost, "/api/ai/agents/"+agents[0].ID+"/control", strings.NewReader(`{"action":"pause"}`))
	request.SetPathValue("id", agents[0].ID)
	response := httptest.NewRecorder()
	server.controlAIAgent(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("unsupported agent action status = %d, want 400: %s", response.Code, response.Body.String())
	}
}

func TestAIAgentCapabilityApprovalCheckRevokeAndAuditEndpoints(t *testing.T) {
	server := &Server{}
	defer server.closeAIRuntime()
	defer func() {
		if server.aiStore != nil {
			_ = server.aiStore.Close()
		}
	}()

	manager, err := server.aiManager()
	if err != nil {
		t.Fatal(err)
	}
	agent, err := manager.UpsertAgent(ai.AgentDefinition{
		ID: "capability-http-agent", Name: "Capability HTTP", Role: "test",
		Instructions: "Use only explicit local context.", Tasks: []string{"chat"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	caps := httptest.NewRecorder()
	capsRequest := httptest.NewRequest(http.MethodGet, "/api/ai/agents/"+agent.ID+"/capabilities", nil)
	capsRequest.SetPathValue("id", agent.ID)
	server.getAIAgentCapabilities(caps, capsRequest)
	if caps.Code != http.StatusOK || !strings.Contains(caps.Body.String(), `"default_policy":"deny"`) ||
		!strings.Contains(caps.Body.String(), domain.AgentCapabilityFilesystemWrite) {
		t.Fatalf("capability catalogue = %d %s", caps.Code, caps.Body.String())
	}

	check := func(resource string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{
			"capability": domain.AgentCapabilityFilesystemRead,
			"resource":   resource,
		})
		request := httptest.NewRequest(http.MethodPost, "/api/ai/agents/"+agent.ID+"/capabilities/check", strings.NewReader(string(body)))
		request.SetPathValue("id", agent.ID)
		response := httptest.NewRecorder()
		server.checkAIAgentCapability(response, request)
		return response
	}

	denied := check("/workspace/project/README.md")
	if denied.Code != http.StatusOK || !strings.Contains(denied.Body.String(), `"allowed":false`) {
		t.Fatalf("ungranted capability check = %d %s", denied.Code, denied.Body.String())
	}

	approvalBody := `{"capability":"filesystem.read","resource":"/workspace/project/README.md","reason":"Read one approved project document","expires_in_seconds":3600}`
	createRequest := httptest.NewRequest(http.MethodPost, "/api/ai/agents/"+agent.ID+"/capability-approvals", strings.NewReader(approvalBody))
	createRequest.SetPathValue("id", agent.ID)
	created := httptest.NewRecorder()
	server.createAIAgentCapabilityApproval(created, createRequest)
	if created.Code != http.StatusCreated {
		t.Fatalf("create approval status = %d: %s", created.Code, created.Body.String())
	}
	var approval domain.AgentCapabilityApproval
	if err := json.Unmarshal(created.Body.Bytes(), &approval); err != nil {
		t.Fatal(err)
	}
	if approval.ID == "" || approval.Status != "pending" || approval.GrantTTLSeconds != 3600 {
		t.Fatalf("created approval = %+v", approval)
	}

	unconfirmedRequest := httptest.NewRequest(http.MethodPost, "/api/ai/agents/"+agent.ID+"/capability-approvals/"+approval.ID+"/approve", strings.NewReader(`{"confirmed":false}`))
	unconfirmedRequest.SetPathValue("id", agent.ID)
	unconfirmedRequest.SetPathValue("approvalID", approval.ID)
	unconfirmed := httptest.NewRecorder()
	server.approveAIAgentCapability(unconfirmed, unconfirmedRequest)
	if unconfirmed.Code != http.StatusBadRequest {
		t.Fatalf("unconfirmed approval status = %d, want 400: %s", unconfirmed.Code, unconfirmed.Body.String())
	}

	approveRequest := httptest.NewRequest(http.MethodPost, "/api/ai/agents/"+agent.ID+"/capability-approvals/"+approval.ID+"/approve", strings.NewReader(`{"confirmed":true}`))
	approveRequest.SetPathValue("id", agent.ID)
	approveRequest.SetPathValue("approvalID", approval.ID)
	approved := httptest.NewRecorder()
	server.approveAIAgentCapability(approved, approveRequest)
	if approved.Code != http.StatusOK || !strings.Contains(approved.Body.String(), `"status":"approved"`) {
		t.Fatalf("approve response = %d %s", approved.Code, approved.Body.String())
	}

	allowed := check("/workspace/project/README.md")
	if allowed.Code != http.StatusOK || !strings.Contains(allowed.Body.String(), `"allowed":true`) {
		t.Fatalf("approved exact-resource check = %d %s", allowed.Code, allowed.Body.String())
	}
	outside := check("/workspace/project/secret.txt")
	if outside.Code != http.StatusOK || !strings.Contains(outside.Body.String(), `"allowed":false`) {
		t.Fatalf("different resource check = %d %s", outside.Code, outside.Body.String())
	}

	store, err := server.aiWorkspaceStore()
	if err != nil {
		t.Fatal(err)
	}
	grants, err := store.ListAIAgentCapabilityGrants(httptest.NewRequest(http.MethodGet, "/", nil).Context(), agent.ID, true)
	if err != nil || len(grants) != 1 || grants[0].ExpiresAt == nil || grants[0].ExpiresAt.Sub(grants[0].GrantedAt) != time.Hour {
		t.Fatalf("grants = %+v err=%v", grants, err)
	}

	revokeRequest := httptest.NewRequest(http.MethodDelete, "/api/ai/agents/"+agent.ID+"/capabilities/"+grants[0].ID, nil)
	revokeRequest.SetPathValue("id", agent.ID)
	revokeRequest.SetPathValue("grantID", grants[0].ID)
	revoked := httptest.NewRecorder()
	server.revokeAIAgentCapability(revoked, revokeRequest)
	if revoked.Code != http.StatusOK || !strings.Contains(revoked.Body.String(), `"status":"revoked"`) {
		t.Fatalf("revoke response = %d %s", revoked.Code, revoked.Body.String())
	}
	afterRevoke := check("/workspace/project/README.md")
	if afterRevoke.Code != http.StatusOK || !strings.Contains(afterRevoke.Body.String(), `"allowed":false`) {
		t.Fatalf("revoked resource check = %d %s", afterRevoke.Code, afterRevoke.Body.String())
	}

	auditRequest := httptest.NewRequest(http.MethodGet, "/api/ai/agents/"+agent.ID+"/capability-audit?limit=50", nil)
	auditRequest.SetPathValue("id", agent.ID)
	audit := httptest.NewRecorder()
	server.listAIAgentCapabilityAudit(audit, auditRequest)
	if audit.Code != http.StatusOK || !strings.Contains(audit.Body.String(), "access.allowed") ||
		!strings.Contains(audit.Body.String(), "access.denied") || !strings.Contains(audit.Body.String(), "grant.revoked") {
		t.Fatalf("capability audit response = %d %s", audit.Code, audit.Body.String())
	}
	// Exported records must not leak URL credentials, signed query values, or
	// credential-like values accidentally included in an operator's reason text.
	_, err = store.CreateAIAgentCapabilityApproval(httptest.NewRequest(http.MethodGet, "/", nil).Context(), domain.AgentCapabilityApproval{
		AgentID: agent.ID, Capability: domain.AgentCapabilityNetworkRequest,
		Resource: "https://user:pass@api.example.test/v1#private-fragment",
		Reason:          `Operator note token=ultra-secret and JSON {"client_secret":"json-secret"}`,
		GrantTTLSeconds: 3600,
	})
	if err != nil {
		t.Fatal(err)
	}

	storedAudit, err := store.ListAIAgentCapabilityAudit(context.Background(), agent.ID, 100)
	if err != nil {
		t.Fatal(err)
	}
	var requestAudit *domain.AgentCapabilityAuditEvent
	for index := range storedAudit {
		if storedAudit[index].Event == "approval.requested" &&
			storedAudit[index].Capability == domain.AgentCapabilityNetworkRequest {
			requestAudit = &storedAudit[index]
		}
	}
	if requestAudit == nil || requestAudit.Resource != "https://api.example.test/v1" ||
		strings.Contains(requestAudit.Resource, "ultra-secret") ||
		strings.Contains(requestAudit.Reason, "ultra-secret") ||
		strings.Contains(requestAudit.Reason, "json-secret") ||
		!strings.Contains(requestAudit.Reason, "[REDACTED]") {
		t.Fatalf("audit row was not redacted before persistence: %+v", requestAudit)
	}

	filteredRequest := httptest.NewRequest(http.MethodGet,
		"/api/ai/agents/"+agent.ID+"/capability-audit?event=approval.requested&decision=pending&limit=10", nil)
	filteredRequest.SetPathValue("id", agent.ID)
	filteredResponse := httptest.NewRecorder()
	server.listAIAgentCapabilityAudit(filteredResponse, filteredRequest)
	var filteredItems []domain.AgentCapabilityAuditEvent
	if filteredResponse.Code != http.StatusOK ||
		json.Unmarshal(filteredResponse.Body.Bytes(), &filteredItems) != nil ||
		len(filteredItems) != 2 || filteredItems[0].Event != "approval.requested" ||
		filteredItems[0].Decision != "pending" || filteredItems[1].Event != "approval.requested" ||
		filteredItems[1].Decision != "pending" {
		t.Fatalf("filtered capability audit response = %d %s", filteredResponse.Code, filteredResponse.Body.String())
	}

	invalidFilterRequest := httptest.NewRequest(http.MethodGet,
		"/api/ai/agents/"+agent.ID+"/capability-audit?event=bad%20event", nil)
	invalidFilterRequest.SetPathValue("id", agent.ID)
	invalidFilterResponse := httptest.NewRecorder()
	server.listAIAgentCapabilityAudit(invalidFilterResponse, invalidFilterRequest)
	if invalidFilterResponse.Code != http.StatusBadRequest {
		t.Fatalf("invalid capability audit filter status = %d, want 400", invalidFilterResponse.Code)
	}

	exportJSONRequest := httptest.NewRequest(http.MethodGet,
		"/api/ai/agents/"+agent.ID+"/capability-audit/export?format=json&event=approval.requested&decision=pending", nil)
	exportJSONRequest.SetPathValue("id", agent.ID)
	exportJSON := httptest.NewRecorder()
	server.exportAIAgentCapabilityAudit(exportJSON, exportJSONRequest)
	if exportJSON.Code != http.StatusOK ||
		!strings.Contains(exportJSON.Body.String(), "https://api.example.test/v1") ||
		strings.Contains(exportJSON.Body.String(), "ultra-secret") ||
		strings.Contains(exportJSON.Body.String(), "json-secret") ||
		strings.Contains(exportJSON.Body.String(), "user:pass") ||
		strings.Contains(exportJSON.Body.String(), "#fragment") ||
		!strings.Contains(exportJSON.Body.String(), "[REDACTED]") {
		t.Fatalf("redacted audit JSON export = %d %s", exportJSON.Code, exportJSON.Body.String())
	}
	if exportJSON.Header().Get("Cache-Control") != "no-store" ||
		exportJSON.Header().Get("Content-Disposition") == "" {
		t.Fatalf("audit JSON export headers = %v", exportJSON.Header())
	}

	exportCSVRequest := httptest.NewRequest(http.MethodGet, "/api/ai/agents/"+agent.ID+"/capability-audit/export?format=csv", nil)
	exportCSVRequest.SetPathValue("id", agent.ID)
	exportCSV := httptest.NewRecorder()
	server.exportAIAgentCapabilityAudit(exportCSV, exportCSVRequest)
	if exportCSV.Code != http.StatusOK || !strings.Contains(exportCSV.Header().Get("Content-Type"), "text/csv") ||
		strings.Contains(exportCSV.Body.String(), "ultra-secret") || strings.Contains(exportCSV.Body.String(), "json-secret") || !strings.Contains(exportCSV.Body.String(), "[REDACTED]") {
		t.Fatalf("redacted audit CSV export = %d %s", exportCSV.Code, exportCSV.Body.String())
	}
	if safeCapabilityAuditCSVCell("=HYPERLINK(\"https://example.test\")") != "'=HYPERLINK(\"https://example.test\")" {
		t.Fatal("CSV export must neutralize spreadsheet formulas")
	}
	for _, formula := range []string{"\n=1+1", "\t=1+1", "\r=1+1"} {
		if got := safeCapabilityAuditCSVCell(formula); !strings.HasPrefix(got, "'") {
			t.Fatalf("CSV formula prefix %q was not neutralized: %q", formula, got)
		}
	}
	if got := redactCapabilityAuditURL("https://user:pass@bad host/secret"); got != "[REDACTED_URL]" {
		t.Fatalf("malformed audit URL = %q, want redacted placeholder", got)
	}

	invalidExportRequest := httptest.NewRequest(http.MethodGet, "/api/ai/agents/"+agent.ID+"/capability-audit/export?format=xml", nil)
	invalidExportRequest.SetPathValue("id", agent.ID)
	invalidExport := httptest.NewRecorder()
	server.exportAIAgentCapabilityAudit(invalidExport, invalidExportRequest)
	if invalidExport.Code != http.StatusBadRequest {
		t.Fatalf("unknown audit export format status = %d, want 400", invalidExport.Code)
	}

}

func TestAIAgentCapabilityApprovalRejectsWildcardAndCrossAgentDecision(t *testing.T) {
	server := &Server{}
	defer server.closeAIRuntime()
	defer func() {
		if server.aiStore != nil {
			_ = server.aiStore.Close()
		}
	}()
	manager, err := server.aiManager()
	if err != nil {
		t.Fatal(err)
	}
	first, err := manager.UpsertAgent(ai.AgentDefinition{
		ID: "capability-owner-a", Name: "Owner A", Role: "test", Instructions: "test",
		Tasks: []string{"chat"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := manager.UpsertAgent(ai.AgentDefinition{
		ID: "capability-owner-b", Name: "Owner B", Role: "test", Instructions: "test",
		Tasks: []string{"chat"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	body := `{"capability":"filesystem.read","resource":"/workspace/*","reason":"not exact"}`
	request := httptest.NewRequest(http.MethodPost, "/api/ai/agents/"+first.ID+"/capability-approvals", strings.NewReader(body))
	request.SetPathValue("id", first.ID)
	response := httptest.NewRecorder()
	server.createAIAgentCapabilityApproval(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("wildcard approval status = %d, want 400: %s", response.Code, response.Body.String())
	}

	store, err := server.aiWorkspaceStore()
	if err != nil {
		t.Fatal(err)
	}
	item, err := store.CreateAIAgentCapabilityApproval(httptest.NewRequest(http.MethodPost, "/", nil).Context(), domain.AgentCapabilityApproval{
		AgentID: first.ID, Capability: domain.AgentCapabilityFilesystemRead, Resource: "/workspace/docs",
	})
	if err != nil {
		t.Fatal(err)
	}
	crossRequest := httptest.NewRequest(http.MethodPost, "/api/ai/agents/"+second.ID+"/capability-approvals/"+item.ID+"/approve", strings.NewReader(`{"confirmed":true}`))
	crossRequest.SetPathValue("id", second.ID)
	crossRequest.SetPathValue("approvalID", item.ID)
	cross := httptest.NewRecorder()
	server.approveAIAgentCapability(cross, crossRequest)
	if cross.Code != http.StatusNotFound {
		t.Fatalf("cross-agent approval status = %d, want 404: %s", cross.Code, cross.Body.String())
	}
}
