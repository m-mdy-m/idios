package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"idios/internal/ai"
	"idios/internal/diagnostics"
	"idios/internal/domain"
	"idios/internal/storage/sqlite"
)

func (s *Server) aiManager() (*ai.Manager, error) {
	s.aiMu.Lock()
	defer s.aiMu.Unlock()
	if s.aiRuntime != nil {
		return s.aiRuntime, nil
	}
	if s.aiRuntimeErr != nil {
		return nil, s.aiRuntimeErr
	}
	statePath := ""
	if strings.TrimSpace(s.opts.ConfigPath) != "" {
		statePath = filepath.Join(filepath.Dir(s.opts.ConfigPath), "ai-runtime.json")
	}
	manager, err := ai.NewManager(statePath)
	if err != nil {
		s.aiRuntimeErr = err
		return nil, err
	}
	s.aiRuntime = manager
	return manager, nil
}

func (s *Server) closeAIRuntime() {
	s.aiMu.Lock()
	manager := s.aiRuntime
	s.aiMu.Unlock()
	if manager != nil {
		manager.Close()
	}
}

func (s *Server) aiWorkspaceStore() (*sqlite.Store, error) {
	s.aiStoreMu.Lock()
	defer s.aiStoreMu.Unlock()
	if s.aiStore != nil {
		return s.aiStore, nil
	}
	if s.aiStoreErr != nil {
		return nil, s.aiStoreErr
	}
	path := strings.TrimSpace(s.opts.DBPath)
	if path == "" {
		path = ":memory:"
	}
	store, err := sqlite.OpenStore(path)
	if err != nil {
		s.aiStoreErr = err
		return nil, err
	}

	// Migrate legacy notes from ai-runtime.json exactly once. Import is idempotent,
	// so a failed legacy-file cleanup is safe to retry on the next server start.
	manager, err := s.aiManager()
	if err != nil {
		_ = store.Close()
		s.aiStoreErr = err
		return nil, err
	}
	legacy := manager.AgentMemories("")
	if len(legacy) > 0 {
		items := make([]sqlite.AIAgentMemory, 0, len(legacy))
		for _, memory := range legacy {
			items = append(items, sqlite.AIAgentMemory{
				ID: memory.ID, AgentID: memory.AgentID, Content: memory.Content,
				CreatedAt: memory.CreatedAt, UpdatedAt: memory.UpdatedAt,
			})
		}
		if err := store.ImportAIAgentMemories(context.Background(), items); err != nil {
			_ = store.Close()
			s.aiStoreErr = err
			return nil, err
		}
		if err := manager.ClearAgentMemories(); err != nil {
			diagnostics.Write("WARN", "agent memories were imported into SQLite but legacy JSON cleanup failed: "+err.Error(), s.debugEnabled())
		}
	}
	s.aiStore = store
	return store, nil
}

func (s *Server) closeAIWorkspaceStore() {
	s.aiStoreMu.Lock()
	store := s.aiStore
	s.aiStore = nil
	s.aiStoreMu.Unlock()
	if store != nil {
		_ = store.Close()
	}
}

func (s *Server) getAIRuntimeStatus(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	writeJSON(w, http.StatusOK, manager.Status())
}

func (s *Server) getAIRuntimeConfig(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	writeJSON(w, http.StatusOK, manager.RuntimeConfig())
}

func (s *Server) putAIRuntimeConfig(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	var input ai.RuntimeConfig
	if !decodeJSON(w, r, &input) {
		return
	}
	if err := manager.UpdateRuntimeConfig(input); err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, manager.RuntimeConfig())
}

func (s *Server) listAIAdapters(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, ai.AvailableProviderAdapters())
}

func (s *Server) listAIProviders(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	writeJSON(w, http.StatusOK, manager.Providers())
}

type aiProviderInput struct {
	Config      ai.ProviderConfig `json:"provider"`
	ClearAPIKey bool              `json:"clear_api_key,omitempty"`
}

func (s *Server) createAIProvider(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	var input aiProviderInput
	if !decodeJSON(w, r, &input) {
		return
	}
	provider, err := manager.UpsertProvider(input.Config, input.ClearAPIKey)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, provider)
}

func (s *Server) updateAIProvider(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	var input aiProviderInput
	if !decodeJSON(w, r, &input) {
		return
	}
	input.Config.ID = r.PathValue("id")
	provider, err := manager.UpsertProvider(input.Config, input.ClearAPIKey)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, provider)
}

func (s *Server) deleteAIProvider(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	if err := manager.DeleteProvider(r.PathValue("id")); err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) testAIProvider(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	health, err := manager.TestProvider(ctx, r.PathValue("id"))
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, health)
}

func (s *Server) listAIModels(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	models := manager.Models()
	providerID := strings.TrimSpace(r.URL.Query().Get("provider_id"))
	if providerID != "" {
		filtered := make([]ai.Model, 0)
		for _, model := range models {
			if model.ProviderID == providerID {
				filtered = append(filtered, model)
			}
		}
		models = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models, "last_refresh": manager.Status().LastRefresh})
}

type refreshAIModelsRequest struct {
	ProviderID string `json:"provider_id"`
}

func (s *Server) refreshAIModels(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var input refreshAIModelsRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	providerID := strings.TrimSpace(input.ProviderID)
	if providerID == "" {
		writeAIError(w, &ai.Error{Code: "invalid_request", Message: "Choose one provider before refreshing its model catalogue"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	models, err := manager.RefreshProviderModels(ctx, providerID)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models, "provider_id": providerID, "last_refresh": manager.Status().LastRefresh})
}

type testAIModelRequest struct {
	ProviderID string `json:"provider_id"`
	ModelID    string `json:"model_id"`
}

func (s *Server) testAIModel(w http.ResponseWriter, r *http.Request) {
	// Per-model probes can take a while on a cold local inference server. The request
	// remains bounded by its context timeout below, so the shared server write deadline
	// should not truncate a valid probe response at the same instant.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var input testAIModelRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	// Local Ollama checks may need to load model weights into RAM/VRAM before
	// returning. TestModel still applies the configured, bounded per-provider timeout.
	ctx, cancel := context.WithTimeout(r.Context(), 11*time.Minute)
	defer cancel()
	model, err := manager.TestModel(ctx, input.ProviderID, input.ModelID)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, model)
}

func (s *Server) aiChat(w http.ResponseWriter, r *http.Request) {
	// AI generation can take longer than the server-wide short write deadline.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	var input ai.GenerateRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(runtimeRequestTimeout(input.TimeoutSeconds))*time.Second)
	defer cancel()
	response, err := manager.Generate(ctx, input)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func responseFlusher(w http.ResponseWriter) (http.Flusher, bool) {
	for w != nil {
		if flusher, ok := w.(http.Flusher); ok {
			return flusher, true
		}
		unwrapper, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return nil, false
		}
		w = unwrapper.Unwrap()
	}
	return nil, false
}

func (s *Server) aiChatStream(w http.ResponseWriter, r *http.Request) {
	// Keep the SSE connection open for the bounded provider request timeout.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	var input ai.GenerateRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	flusher, ok := responseFlusher(w)
	if !ok {
		writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "Streaming is not supported by this HTTP response writer"})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(runtimeRequestTimeout(input.TimeoutSeconds))*time.Second)
	defer cancel()
	err = manager.Stream(ctx, input, func(event ai.StreamEvent) error {
		if _, writeErr := fmt.Fprintf(w, "event: %s\ndata: ", event.Type); writeErr != nil {
			return writeErr
		}
		encoded, marshalErr := jsonMarshal(event)
		if marshalErr != nil {
			return marshalErr
		}
		if _, writeErr := fmt.Fprintf(w, "%s\n\n", encoded); writeErr != nil {
			return writeErr
		}
		flusher.Flush()
		return nil
	})
	if err != nil {
		apiErr := aiError(err)
		_, _ = fmt.Fprintf(w, "event: error\ndata: %s\n\n", mustJSON(apiErr))
		flusher.Flush()
	}
}

func runtimeRequestTimeout(seconds int) int {
	if seconds <= 0 {
		return 120
	}
	if seconds > 600 {
		return 600
	}
	return seconds
}

func (s *Server) createAITask(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	var input ai.GenerateRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	task, err := manager.StartChatTask(input)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, task)
}

func (s *Server) listAITasks(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	writeJSON(w, http.StatusOK, manager.Tasks())
}

func (s *Server) getAITask(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	task, ok := manager.Task(r.PathValue("id"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "AI task not found"})
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) cancelAITask(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	if err := manager.CancelTask(r.PathValue("id")); err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "cancellation_requested"})
}

type aiAgentMemoryInput struct {
	AgentID string `json:"agent_id,omitempty"`
	Content string `json:"content"`
}

type aiAgentConversationInput struct {
	ID string `json:"id"`
	AgentID string `json:"agent_id"`
	Title string `json:"title"`
	Scope string `json:"scope"`
	Messages []sqlite.AIConversationMessage `json:"messages"`
	CreatedAt time.Time `json:"created_at,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitempty"`
}

func (s *Server) listAIAgentConversations(w http.ResponseWriter, r *http.Request) {
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI workspace storage could not be opened"})
		return
	}
	agentID := strings.TrimSpace(r.URL.Query().Get("agent_id"))
	if agentID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "agent_id is required"})
		return
	}
	items, err := store.ListAIConversations(r.Context(), agentID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) saveAIAgentConversation(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	var input aiAgentConversationInput
	if !decodeJSON(w, r, &input) {
		return
	}
	found := false
	for _, agent := range manager.Agents() {
		if agent.ID == strings.TrimSpace(input.AgentID) {
			found = true
			break
		}
	}
	if !found {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the selected AI agent does not exist"})
		return
	}
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI workspace storage could not be opened"})
		return
	}
	item, err := store.SaveAIConversation(r.Context(), sqlite.AIConversation{
		ID: input.ID, AgentID: input.AgentID, Title: input.Title, Scope: input.Scope,
		Messages: input.Messages, CreatedAt: input.CreatedAt,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) deleteAIAgentConversation(w http.ResponseWriter, r *http.Request) {
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI workspace storage could not be opened"})
		return
	}
	agentID := strings.TrimSpace(r.URL.Query().Get("agent_id"))
	if agentID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "agent_id is required"})
		return
	}
	if err := store.DeleteAIConversation(r.Context(), r.PathValue("id"), agentID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) listAIAgentMemories(w http.ResponseWriter, r *http.Request) {
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI workspace storage could not be opened"})
		return
	}
	items, err := store.ListAIAgentMemories(r.Context(), strings.TrimSpace(r.URL.Query().Get("agent_id")))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) createAIAgentMemory(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	var input aiAgentMemoryInput
	if !decodeJSON(w, r, &input) {
		return
	}
	found := false
	for _, agent := range manager.Agents() {
		if agent.ID == strings.TrimSpace(input.AgentID) {
			found = true
			break
		}
	}
	if !found {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the selected AI agent does not exist"})
		return
	}
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI workspace storage could not be opened"})
		return
	}
	item, err := store.CreateAIAgentMemory(r.Context(), sqlite.AIAgentMemory{
		ID: domain.NewID(), AgentID: input.AgentID, Content: input.Content, CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) updateAIAgentMemory(w http.ResponseWriter, r *http.Request) {
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI workspace storage could not be opened"})
		return
	}
	var input aiAgentMemoryInput
	if !decodeJSON(w, r, &input) {
		return
	}
	item, err := store.UpdateAIAgentMemory(r.Context(), r.PathValue("id"), input.Content)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) deleteAIAgentMemory(w http.ResponseWriter, r *http.Request) {
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI workspace storage could not be opened"})
		return
	}
	if err := store.DeleteAIAgentMemory(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) listAIAgents(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	writeJSON(w, http.StatusOK, manager.Agents())
}

func (s *Server) upsertAIAgent(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	var input ai.AgentDefinition
	if !decodeJSON(w, r, &input) {
		return
	}
	if id := r.PathValue("id"); id != "" {
		input.ID = id
	}
	created := input.ID == ""
	agent, err := manager.UpsertAgent(input)
	if err != nil {
		writeAIError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, agent)
}

func (s *Server) deleteAIAgent(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	id := r.PathValue("id")
	if err := manager.DeleteAgent(id); err != nil {
		writeAIError(w, err)
		return
	}
	// The profile is authoritative in the AI Runtime; workspace records are now safe
	// to cascade-delete. A failed cleanup is logged and retried during reconciliation.
	store, err := s.aiWorkspaceStore()
	if err != nil {
		diagnostics.Write("WARN", "deleted agent "+id+" but could not open workspace storage for cleanup: "+err.Error(), s.debugEnabled())
	} else {
		if err := store.DeleteAIAgentMemories(r.Context(), id); err != nil {
			diagnostics.Write("WARN", "delete agent memory records for "+id+": "+err.Error(), s.debugEnabled())
		}
		if err := store.DeleteAIAgentConversations(r.Context(), id); err != nil {
			diagnostics.Write("WARN", "delete agent conversations for "+id+": "+err.Error(), s.debugEnabled())
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) startAIAgentRun(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 3<<20)
	var input ai.DiscussionRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	task, err := manager.StartDiscussion(input)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, task)
}

type aiAgentChatRunInput struct {
	AgentID string             `json:"agent_id"`
	Request ai.GenerateRequest `json:"request"`
}

func (s *Server) startAIAgentChatRun(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var input aiAgentChatRunInput
	if !decodeJSON(w, r, &input) {
		return
	}
	task, err := manager.StartAgentRun(input.AgentID, input.Request)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, task)
}

func (s *Server) listAIAgentRuns(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	agentID := strings.TrimSpace(r.URL.Query().Get("agent_id"))
	if agentID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "agent_id is required"})
		return
	}
	items := manager.Tasks()
	result := make([]ai.Task, 0, 20)
	for _, item := range items {
		if item.Kind == "agent_run" && item.AgentID == agentID {
			result = append(result, item)
			if len(result) == 20 {
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) getAIAgentRun(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	task, ok := manager.Task(r.PathValue("id"))
	if !ok || (task.Kind != "book_discussion" && task.Kind != "agent_run") {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "AI agent run not found"})
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) cancelAIAgentRun(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	task, ok := manager.Task(r.PathValue("id"))
	if !ok || (task.Kind != "book_discussion" && task.Kind != "agent_run") {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "AI agent run not found"})
		return
	}
	if err := manager.CancelTask(task.ID); err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "cancellation_requested"})
}

func aiError(err error) *ai.Error {
	var typed *ai.Error
	if errors.As(err, &typed) {
		return &ai.Error{Code: typed.Code, Message: typed.Message}
	}
	return &ai.Error{Code: "provider_unavailable", Message: "The AI operation failed; check provider configuration and diagnostics"}
}

func writeAIError(w http.ResponseWriter, err error) {
	item := aiError(err)
	status := http.StatusBadGateway
	switch item.Code {
	case "invalid_request", "invalid_provider_configuration", "model_not_found", "unsupported_capability":
		status = http.StatusBadRequest
	case "offline_policy_blocked":
		status = http.StatusForbidden
	case "resource_limit_exceeded", "rate_limited":
		status = http.StatusTooManyRequests
	case "request_cancelled":
		status = http.StatusConflict
	case "authentication_failed":
		status = http.StatusUnauthorized
	case "task_not_found":
		status = http.StatusNotFound
	}
	writeJSON(w, status, map[string]any{"error": item})
}

// Helper functions live here so streaming and ordinary response handling use the same JSON shape.
func jsonMarshal(value any) ([]byte, error) { return json.Marshal(value) }
func mustJSON(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return `{"code":"internal_error","message":"Could not encode event"}`
	}
	return string(data)
}


// getAIAgentRuntimeStatus exposes profile activation and task counts from the resident runtime.
func (s *Server) getAIAgentRuntimeStatus(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	id := r.PathValue("id")
	for _, status := range manager.AgentStatuses() {
		if status.Agent.ID == id {
			writeJSON(w, http.StatusOK, status)
			return
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "AI agent was not found"})
}

func (s *Server) controlAIAgent(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var input struct {
		Action string `json:"action"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	status, err := manager.ControlAgent(r.PathValue("id"), input.Action)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) listAIAgentEvents(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	id := r.PathValue("id")
	found := false
	for _, agent := range manager.Agents() {
		if agent.ID == id {
			found = true
			break
		}
	}
	if !found {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "AI agent was not found"})
		return
	}
	writeJSON(w, http.StatusOK, manager.AgentEvents(id))
}

func (s *Server) listAITaskEvents(w http.ResponseWriter, r *http.Request) {
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	id := r.PathValue("id")
	events, ok := manager.TaskEvents(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "AI task was not found"})
		return
	}
	writeJSON(w, http.StatusOK, events)
}
