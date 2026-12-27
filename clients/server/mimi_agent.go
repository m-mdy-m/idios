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
	"idios/internal/domain"
	"idios/internal/mimi/action"
	"idios/internal/mimi/agent"
	"idios/internal/mimi/knowledge"
	mimisession "idios/internal/mimi/session"
	"idios/internal/mimi/workspace"
)

const (
	mimiAgentTimeout     = 10 * time.Minute
	mimiAgentStepSeconds = 120
	maxMimiQuestionRunes = 12000
)

var errMimiGrantChanged = errors.New("folder access was revoked or changed while Mimi was working")

type mimiAgentRequest struct {
	Question string `json:"question"`
	// Root is the folder the user saw when sending. It must still be the granted one.
	Root       string `json:"root"`
	ProviderID string `json:"provider_id"`
	Model      string `json:"model"`
	AllowCloud bool   `json:"allow_cloud"`
	// SessionID continues a saved session; empty starts a new one.
	// AllowActions lets Mimi propose file changes and commands for approval.
	AllowActions bool   `json:"allow_actions"`
	SessionID    string `json:"session_id"`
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
	ApprovalID string `json:"approval_id,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Title      string `json:"title,omitempty"`
	Detail     string `json:"detail,omitempty"`
	Declined   bool   `json:"declined,omitempty"`
	SessionID  string `json:"session_id,omitempty"`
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
	log     *mimisession.Turn
}

// Complete sends nothing once the grant is gone: the history holds file contents.
func (m mimiAgentModel) Complete(ctx context.Context, messages []agent.Message) (string, error) {
	if err := m.files.check(); err != nil {
		return "", err
	}
	// A run whose log cannot be written stops, so the log never has silent gaps.
	if err := m.log.Err(); err != nil {
		return "", err
	}
	request := m.request
	for _, message := range messages {
		request.Messages = append(request.Messages, ai.Message{Role: message.Role, Content: message.Content})
	}
	response, err := m.manager.Generate(ctx, request)
	return response.Content, err
}

// streamMimiAgent runs one agent task in the granted folder. It is read-only
// unless the request allows actions, and every action then waits for approval.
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
		ContextTokens:    agent.ContextTokens(),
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
	if input.AllowActions && !local {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "changes and commands work with local models only"})
		return
	}
	// Pin the checked route so later steps cannot move to another provider.
	request.ProviderID, request.Model, request.NoFallback = providerID, model, true
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Mimi session storage is unavailable"})
		return
	}
	var session domain.MimiSession
	if input.SessionID != "" {
		session, err = store.MimiSession(r.Context(), input.SessionID)
		if err != nil {
			writeError(w, err)
			return
		}
		if session.Directory != cfg.Root {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "this session belongs to another folder; start a new session"})
			return
		}
	}
	flusher, ok := responseFlusher(w)
	if !ok {
		writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "Streaming is not supported by this HTTP response writer"})
		return
	}
	if session.ID != "" {
		// Two runs in one session would read each other's half-written turns.
		if _, busy := s.mimiBusySessions.LoadOrStore(session.ID, true); busy {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Mimi is still answering in this session"})
			return
		}
		defer s.mimiBusySessions.Delete(session.ID)
	}
	turn, err := mimisession.Begin(r.Context(), store, session, cfg.Root, question)
	if err != nil {
		writeError(w, err)
		return
	}
	if session.ID == "" {
		s.mimiBusySessions.Store(turn.Session.ID, true)
		defer s.mimiBusySessions.Delete(turn.Session.ID)
	}
	// The run is bounded by mimiAgentTimeout instead of the server write timeout.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	limit := mimiAgentTimeout
	if input.AllowActions {
		limit = mimiActionTimeout
	}
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	send := func(event mimiAgentEvent) {
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.Type, mustJSON(event)); err != nil {
			cancel()
			return
		}
		flusher.Flush()
	}
	notes, fresh, notesStatus := s.mimiSavedNotes(files)
	send(mimiAgentEvent{Type: "start", ProviderID: providerID, Model: model, Local: local, Notes: notesStatus, SessionID: turn.Session.ID})

	tools := agent.WorkspaceTools(files)
	background := ""
	guidance := ""
	// Earlier turns may quote files; cloud consent covers this question only, so
	// a non-local model gets neither the session context nor recall.
	if local {
		earlier, recall, err := turn.Context(ctx, files.check)
		if err != nil {
			turn.Record(domain.MimiEntryError, "could not load the session")
			send(mimiAgentEvent{Type: "error", Code: "session_unavailable", Message: "Mimi could not load this session."})
			return
		}
		// Recall also restores results dropped from context during this turn.
		background, tools = earlier, append(tools, recall)
		if input.AllowActions {
			executor := &action.Executor{Access: files.with, Store: store, SessionID: turn.Session.ID, Approve: s.approveMimiAction(files, send)}
			tools, guidance = append(tools, executor.Tools()...), action.Guidance
		}
	}
	runner := &agent.Agent{
		Guidance: guidance,
		Model:    mimiAgentModel{manager: manager, request: request, files: files, log: turn},
		// Current notes may answer on their own; otherwise the files must be read.
		Tools: tools, RequireTool: !fresh, HistoryBytes: agent.HistoryBytes(request.ContextTokens),
		OnEvent: func(e agent.Event) {
			// Stream activity before the durable write so slow storage does not
			// make the UI appear idle. A log failure stops the next model call.
			event := mimiAgentEvent{Type: "tool", Step: e.Step, Tool: e.Tool, Target: mimisession.Target(e), Failed: e.Err != nil, Declined: errors.Is(e.Err, agent.ErrDeclined)}
			if e.Tool == action.KindRun {
				event.Text = e.Result
			}
			send(event)
			turn.Event(e)
		},
	}
	answer, err := runner.Run(ctx, question, strings.TrimSpace(notes+"\n\n"+background))
	if err == nil {
		err = files.check()
	}
	if err == nil {
		turn.Record(domain.MimiEntryAnswer, answer)
		err = turn.Err()
	} else {
		reason := err.Error()
		if r.Context().Err() != nil {
			reason = "stopped by the user"
		}
		turn.Record(domain.MimiEntryError, reason)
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

// listMimiSessions lists the saved sessions of the granted folder.
func (s *Server) listMimiSessions(w http.ResponseWriter, r *http.Request) {
	cfg := s.mimiWorkspaceConfig()
	if !cfg.ReadEnabled || cfg.Root == "" {
		workspaceRequestError(w, errMimiWorkspaceNotConfigured)
		return
	}
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Mimi session storage is unavailable"})
		return
	}
	sessions, err := store.MimiSessions(r.Context(), cfg.Root)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sessions)
}

// getMimiSession returns a saved conversation so the chat can show it again. It
// may quote files, so it needs the grant on the session's folder.
func (s *Server) getMimiSession(w http.ResponseWriter, r *http.Request) {
	cfg := s.mimiWorkspaceConfig()
	if !cfg.ReadEnabled || cfg.Root == "" {
		workspaceRequestError(w, errMimiWorkspaceNotConfigured)
		return
	}
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Mimi session storage is unavailable"})
		return
	}
	session, err := store.MimiSession(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	if session.Directory != cfg.Root {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "this session belongs to another folder"})
		return
	}
	entries, err := store.MimiEntries(r.Context(), session.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, mimiSessionDetail{Session: session, Turns: mimisession.Transcript(entries)})
}

type mimiSessionDetail struct {
	Session domain.MimiSession           `json:"session"`
	Turns   []mimisession.TranscriptTurn `json:"turns"`
}

// deleteMimiSession forgets a session. It needs no grant: the user may remove
// what was logged after revoking the folder.
func (s *Server) deleteMimiSession(w http.ResponseWriter, r *http.Request) {
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Mimi session storage is unavailable"})
		return
	}
	if err := store.DeleteMimiSession(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
