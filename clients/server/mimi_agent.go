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
	"idios/internal/mimi/agent"
	"idios/internal/mimi/knowledge"
	mimisession "idios/internal/mimi/session"
	"idios/internal/mimi/workspace"
)

const (
	mimiAgentTimeout     = 10 * time.Minute
	mimiAgentStepSeconds = 120
	maxMimiQuestionRunes = 12000
	maxMimiTitleRunes    = 72
	maxMimiLogBytes      = 64 * 1024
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
	SessionID string `json:"session_id"`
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
	logErr  *error
}

// Complete sends nothing once the grant is gone: the history holds file contents.
func (m mimiAgentModel) Complete(ctx context.Context, messages []agent.Message) (string, error) {
	if err := m.files.check(); err != nil {
		return "", err
	}
	// A run whose log cannot be written stops, so the log never has silent gaps.
	if *m.logErr != nil {
		return "", *m.logErr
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
	if session.ID == "" {
		session, err = store.CreateMimiSession(r.Context(), cfg.Root, mimiSessionTitle(question))
		if err != nil {
			writeError(w, err)
			return
		}
	}
	turn, err := store.AppendMimiEntry(r.Context(), session.ID, domain.MimiEntryQuestion, 0, question)
	if err != nil {
		writeError(w, err)
		return
	}
	// The log must record how a run ended even after the client disconnects.
	logContext := context.WithoutCancel(r.Context())
	var logErr error
	record := func(kind, content string) {
		if len(content) > maxMimiLogBytes {
			content = strings.ToValidUTF8(content[:maxMimiLogBytes], "") + "\n[truncated]"
		}
		if _, err := store.AppendMimiEntry(logContext, session.ID, kind, turn, content); err != nil && logErr == nil {
			logErr = err
		}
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
	send(mimiAgentEvent{Type: "start", ProviderID: providerID, Model: model, Local: local, Notes: notesStatus, SessionID: session.ID})

	tools := agent.WorkspaceTools(files)
	background := ""
	// Earlier turns may quote files; cloud consent covers this question only, so
	// a non-local model gets neither the session context nor recall.
	if local {
		load := func(ctx context.Context) ([]domain.MimiSessionEntry, error) {
			if err := files.check(); err != nil {
				return nil, err
			}
			return store.MimiEntries(ctx, session.ID)
		}
		entries, err := load(ctx)
		if err != nil {
			record(domain.MimiEntryError, "could not load the session")
			send(mimiAgentEvent{Type: "error", Code: "session_unavailable", Message: "Mimi could not load this session."})
			return
		}
		background = mimisession.Context(entries, turn)
		// Recall also restores results dropped from context during this turn.
		tools = append(tools, mimisession.Tool(turn, load))
	}
	runner := &agent.Agent{
		Model: mimiAgentModel{manager: manager, request: request, files: files, logErr: &logErr},
		// Current notes may answer on their own; otherwise the files must be read.
		Tools: tools, RequireTool: !fresh,
		OnEvent: func(e agent.Event) {
			target := e.Args["path"] + e.Args["query"]
			content := e.Result
			if e.Err != nil {
				content = "failed: " + e.Err.Error()
			}
			if e.Tool == mimisession.RecallTool {
				// Recalled text is already in the log; record only the call.
				target, content = strings.TrimSpace(e.Args["turn"]+" "+e.Args["query"]), ""
			}
			record(domain.MimiEntryTool, strings.TrimSpace(e.Tool+" "+target+"\n"+content))
			send(mimiAgentEvent{Type: "tool", Step: e.Step, Tool: e.Tool, Target: target, Failed: e.Err != nil})
		},
	}
	answer, err := runner.Run(ctx, question, strings.TrimSpace(notes+"\n\n"+background))
	if err == nil {
		err = files.check()
	}
	if err == nil {
		record(domain.MimiEntryAnswer, answer)
		err = logErr
	} else {
		reason := err.Error()
		if r.Context().Err() != nil {
			reason = "stopped by the user"
		}
		record(domain.MimiEntryError, reason)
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

func mimiSessionTitle(question string) string {
	title := []rune(strings.Join(strings.Fields(question), " "))
	if len(title) > maxMimiTitleRunes {
		title = append(title[:maxMimiTitleRunes-1], '…')
	}
	return string(title)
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
