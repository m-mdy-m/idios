package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"idios/internal/domain"
	"idios/internal/mimi/action"
)

const (
	mimiApprovalTimeout = 5 * time.Minute
	mimiActionTimeout   = 30 * time.Minute
)

func (s *Server) approveMimiAction(files grantedFiles, send func(mimiAgentEvent)) action.Approver {
	return func(ctx context.Context, request action.Request) (bool, error) {
		id := domain.NewID()
		decision := make(chan bool, 1)
		s.mimiApprovals.Store(id, decision)
		defer s.mimiApprovals.Delete(id)
		send(mimiAgentEvent{Type: "approval", ApprovalID: id, Kind: request.Kind, Title: request.Title, Detail: request.Detail})
		timeout := time.NewTimer(mimiApprovalTimeout)
		defer timeout.Stop()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case approved := <-decision:
				if err := files.check(); err != nil {
					return false, err
				}
				return approved, nil
			case <-ctx.Done():
				return false, ctx.Err()
			case <-timeout.C:
				return false, nil
			case <-ticker.C:
				if err := files.check(); err != nil {
					return false, err
				}
			}
		}
	}
}

func (s *Server) decideMimiApproval(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Approve bool `json:"approve"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	waiting, ok := s.mimiApprovals.LoadAndDelete(r.PathValue("id"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "this request is no longer waiting"})
		return
	}
	waiting.(chan bool) <- input.Approve
	writeJSON(w, http.StatusOK, map[string]bool{"approved": input.Approve})
}

func (s *Server) listMimiChanges(w http.ResponseWriter, r *http.Request) {
	cfg := s.mimiWorkspaceConfig()
	if !cfg.ReadEnabled || cfg.Root == "" {
		workspaceRequestError(w, errMimiWorkspaceNotConfigured)
		return
	}
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Mimi storage is unavailable"})
		return
	}
	changes, err := store.MimiChanges(r.Context(), cfg.Root)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, changes)
}

func (s *Server) undoMimiChange(w http.ResponseWriter, r *http.Request) {
	cfg := s.mimiWorkspaceConfig()
	if !cfg.ReadEnabled || cfg.Root == "" {
		workspaceRequestError(w, errMimiWorkspaceNotConfigured)
		return
	}
	store, err := s.aiWorkspaceStore()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Mimi storage is unavailable"})
		return
	}
	files := grantedFiles{server: s, grantID: cfg.GrantID}
	change, err := action.Undo(context.WithoutCancel(r.Context()), files.with, store, r.PathValue("id"))
	switch {
	case errors.Is(err, action.ErrCannotUndo):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
	case err != nil:
		writeError(w, err)
	default:
		writeJSON(w, http.StatusOK, change)
	}
}
