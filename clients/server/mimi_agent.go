package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"idios/internal/ai"
	"idios/internal/config"
	"idios/internal/mimi/agent"
	"idios/internal/mimi/knowledge"
	"idios/internal/mimi/workspace"
)

const (
	mimiAgentTimeout     = 10 * time.Minute
	mimiAgentStepSeconds = 120
	maxMimiQuestionRunes = 12000
	maxMimiHistoryTurns  = 6
	maxMimiHistoryBytes  = 6000
)

var errMimiGrantChanged = errors.New("folder access was revoked or changed while Mimi was working")

type mimiAgentTurn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type mimiAgentRequest struct {
	Question string `json:"question"`
	// Root is the folder the user saw when sending. It must still be the granted one.
	Root       string          `json:"root"`
	ProviderID string          `json:"provider_id"`
	Model      string          `json:"model"`
	AllowCloud bool            `json:"allow_cloud"`
	History    []mimiAgentTurn `json:"history"`
}

type mimiAgentEvent struct {
	Type       string `json:"type"`
	Step       int    `json:"step,omitempty"`
	Tool       string `json:"tool,omitempty"`
	Target     string `json:"target,omitempty"`
	Failed     bool   `json:"failed,omitempty"`
	Text       string `json:"text,omitempty"`
	ProviderID string `json:"provider_id,omitempty"`
	Model      string `json:"model,omitempty"`
	Local      bool   `json:"local,omitempty"`
	Code       string `json:"code,omitempty"`
	Message    string `json:"message,omitempty"`
	Notes      string `json:"notes,omitempty"` // "current" or "stale" saved notes in use
}

// grantedFiles rechecks the folder grant for every access, so a revoke or a
// folder switch stops a running agent.
type grantedFiles struct {
	server  *Server
	grantID string
}

func (g grantedFiles) with(operation func(*workspace.Root) error) error {
	err := g.server.withMimiWorkspace(func(root *workspace.Root) error {
		if g.server.mimiWorkspaceConfig().GrantID != g.grantID {
			return errMimiGrantChanged
		}
		return operation(root)
	})
	if errors.Is(err, errMimiWorkspaceNotConfigured) {
		return errMimiGrantChanged
	}
	return err
}

func (g grantedFiles) check() error {
	return g.with(func(*workspace.Root) error { return nil })
}

func (g grantedFiles) List(path string) (entries []workspace.Entry, err error) {
	err = g.with(func(root *workspace.Root) error {
		entries, err = root.List(path)
		return err
	})
	return entries, err
}

func (g grantedFiles) Read(path string) (file workspace.File, err error) {
	err = g.with(func(root *workspace.Root) error {
		file, err = root.Read(path)
		return err
	})
	return file, err
}

func (g grantedFiles) Search(ctx context.Context, query string) (report workspace.SearchReport, err error) {
	err = g.with(func(root *workspace.Root) error {
		report, err = root.Search(ctx, query)
		return err
	})
	return report, err
}

type mimiAgentModel struct {
	manager *ai.Manager
	request ai.GenerateRequest
	files   grantedFiles
}

// Complete sends nothing once the grant is gone: the history holds file contents.
func (m mimiAgentModel) Complete(ctx context.Context, messages []agent.Message) (string, error) {
	if err := m.files.check(); err != nil {
		return "", err
	}
	request := m.request
	for _, message := range messages {
		request.Messages = append(request.Messages, ai.Message{Role: message.Role, Content: message.Content})
	}
	response, err := m.manager.Generate(ctx, request)
	return response.Content, err
}

// streamMimiAgent runs one read-only agent task in the granted folder and
// reports each tool call as a server-sent event.
func (s *Server) streamMimiAgent(w http.ResponseWriter, r *http.Request) {
	var input mimiAgentRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	question := strings.TrimSpace(input.Question)
	if question == "" || utf8.RuneCountInString(question) > maxMimiQuestionRunes {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ask a question of at most 12,000 characters"})
		return
	}
	cfg := s.mimiWorkspaceConfig()
	if !cfg.ReadEnabled || cfg.Root == "" {
		workspaceRequestError(w, errMimiWorkspaceNotConfigured)
		return
	}
	if input.Root != cfg.Root {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "the connected folder changed; check it and send again"})
		return
	}
	files := grantedFiles{server: s, grantID: cfg.GrantID}
	if err := files.check(); err != nil {
		workspaceRequestError(w, err)
		return
	}
	manager, err := s.aiManager()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI runtime configuration could not be loaded"})
		return
	}
	request := ai.GenerateRequest{
		ProviderID: input.ProviderID, Model: input.Model, Task: "chat",
		PrivacySensitive: !input.AllowCloud, TimeoutSeconds: mimiAgentStepSeconds,
	}
	providerID, model, local, err := manager.ResolveRoute(request)
	if err != nil {
		writeAIError(w, err)
		return
	}
	if !local && !input.AllowCloud {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "this model is not local; allow cloud for this question or choose a local model"})
		return
	}
	// Pin the checked route so later steps cannot move to another provider.
	request.ProviderID, request.Model, request.NoFallback = providerID, model, true
	flusher, ok := responseFlusher(w)
	if !ok {
		writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "Streaming is not supported by this HTTP response writer"})
		return
	}
	// The run is bounded by mimiAgentTimeout instead of the server write timeout.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	ctx, cancel := context.WithTimeout(r.Context(), mimiAgentTimeout)
	defer cancel()
	send := func(event mimiAgentEvent) {
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.Type, mustJSON(event)); err != nil {
			cancel()
			return
		}
		flusher.Flush()
	}
	notes, fresh, notesStatus := s.mimiSavedNotes(files)
	send(mimiAgentEvent{Type: "start", ProviderID: providerID, Model: model, Local: local, Notes: notesStatus})

	history := input.History
	if !local {
		// Earlier answers may quote files; cloud consent covers this question only.
		history = nil
	}
	runner := &agent.Agent{
		Model: mimiAgentModel{manager: manager, request: request, files: files},
		// Current notes may answer on their own; otherwise the files must be read.
		Tools: agent.WorkspaceTools(files), RequireTool: !fresh,
		OnEvent: func(e agent.Event) {
			send(mimiAgentEvent{Type: "tool", Step: e.Step, Tool: e.Tool, Target: e.Args["path"] + e.Args["query"], Failed: e.Err != nil})
		},
	}
	reference := strings.TrimSpace(notes + "\n\n" + mimiHistoryReference(history))
	answer, err := runner.Run(ctx, question, reference)
	if err == nil {
		err = files.check()
	}
	switch {
	case err == nil:
		send(mimiAgentEvent{Type: "answer", Text: answer})
		send(mimiAgentEvent{Type: "done"})
	case r.Context().Err() != nil: // the user stopped the run
	case errors.Is(err, errMimiGrantChanged):
		send(mimiAgentEvent{Type: "error", Code: "grant_changed", Message: err.Error()})
	case errors.Is(err, agent.ErrStepLimit):
		send(mimiAgentEvent{Type: "error", Code: "step_limit", Message: "Mimi reached its step limit without an answer. Ask a narrower question."})
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		send(mimiAgentEvent{Type: "error", Code: "timeout", Message: "Mimi ran out of time on this question."})
	default:
		item := aiError(err)
		send(mimiAgentEvent{Type: "error", Code: item.Code, Message: item.Message})
	}
}

// mimiSavedNotes returns what `idios mimi learn` saved for the granted folder,
// and whether every source is unchanged. A missing note never blocks a question.
func (s *Server) mimiSavedNotes(files grantedFiles) (reference string, fresh bool, status string) {
	var directory string
	if err := files.with(func(root *workspace.Root) error { directory = root.Path(); return nil }); err != nil {
		return "", false, ""
	}
	store := knowledge.Store{Dir: filepath.Join(config.ConfigDir(), "mimi", "knowledge")}
	note, err := store.Find(directory)
	if err != nil || note.Directory != directory {
		return "", false, ""
	}
	if changed := note.Changed(files); len(changed) > 0 {
		return note.Reference(changed), false, "stale"
	}
	return note.Reference(nil), len(note.Sources) > 0, "current"
}

// mimiHistoryReference keeps the newest chat turns that fit, oldest first.
func mimiHistoryReference(turns []mimiAgentTurn) string {
	var kept []string
	size := 0
	for i := len(turns) - 1; i >= 0 && len(kept) < maxMimiHistoryTurns; i-- {
		role := turns[i].Role
		content := strings.TrimSpace(turns[i].Content)
		if (role != "user" && role != "assistant") || content == "" {
			continue
		}
		line := role + ": " + content
		if size+len(line) > maxMimiHistoryBytes {
			break
		}
		size += len(line)
		kept = append([]string{line}, kept...)
	}
	if len(kept) == 0 {
		return ""
	}
	return "Earlier conversation:\n" + strings.Join(kept, "\n")
}
