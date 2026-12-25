package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"idios/internal/config"
	"idios/internal/domain"
	"idios/internal/mimi/workspace"
)

var errMimiWorkspaceNotConfigured = errors.New("Mimi workspace is not configured for reading")

type mimiWorkspacePayload struct {
	Configured  bool   `json:"configured"`
	Root        string `json:"root,omitempty"`
	Name        string `json:"name,omitempty"`
	ReadEnabled bool   `json:"read_enabled"`
}

func (s *Server) mimiWorkspaceConfig() config.MimiWorkspaceConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.Mimi
}

// replaceMimiWorkspace atomically changes the durable grant and the server-owned
// directory handle. The workspace lock waits for in-flight readers before closing
// the previous root, so a successful revoke prevents all later requests from using it.
func (s *Server) replaceMimiWorkspace(next config.MimiWorkspaceConfig, candidate *workspace.Root) error {
	s.mimiWorkspaceMu.Lock()
	s.mu.Lock()
	cfg := s.cfg
	cfg.Mimi = next
	if err := config.SaveAppConfig(cfg); err != nil {
		s.mu.Unlock()
		s.mimiWorkspaceMu.Unlock()
		return err
	}
	previous := s.mimiWorkspaceRoot
	previousGrantID := s.cfg.Mimi.GrantID
	s.mimiWorkspaceRoot = candidate
	s.cfg = cfg
	s.mu.Unlock()
	if previousGrantID != next.GrantID {
		s.invalidateMimiWorkspaceBrokerSessionsLocked(previousGrantID)
	}
	s.mimiWorkspaceMu.Unlock()

	if previous != nil && previous != candidate {
		_ = previous.Close()
	}
	return nil
}

// withMimiWorkspace holds the workspace read lock for the entire filesystem
// operation. A revoke/replacement therefore waits for active reads and cannot
// return while a request still has access through the old directory handle.
func (s *Server) withMimiWorkspace(operation func(*workspace.Root) error) error {
	s.mimiWorkspaceMu.RLock()
	cfg := s.mimiWorkspaceConfig()
	if strings.TrimSpace(cfg.Root) == "" || !cfg.ReadEnabled {
		s.mimiWorkspaceMu.RUnlock()
		return errMimiWorkspaceNotConfigured
	}
	root := s.mimiWorkspaceRoot
	if root != nil && root.Path() == cfg.Root {
		if err := root.ValidateCanonical(); err != nil {
			s.mimiWorkspaceMu.RUnlock()
			return err
		}
		err := operation(root)
		s.mimiWorkspaceMu.RUnlock()
		return err
	}
	s.mimiWorkspaceMu.RUnlock()

	// Lazy-open only while holding the exclusive lock. Drop that lock before
	// doing any directory work, then reacquire a shared lock and revalidate the
	// grant/root pair. If revoke or replacement won the race, do not use the
	// previously opened handle.
	s.mimiWorkspaceMu.Lock()
	cfg = s.mimiWorkspaceConfig()
	if strings.TrimSpace(cfg.Root) == "" || !cfg.ReadEnabled {
		s.mimiWorkspaceMu.Unlock()
		return errMimiWorkspaceNotConfigured
	}
	root = s.mimiWorkspaceRoot
	if root == nil || root.Path() != cfg.Root {
		candidate, err := workspace.OpenCanonical(cfg.Root)
		if err != nil {
			s.mimiWorkspaceMu.Unlock()
			return err
		}
		if root != nil {
			_ = root.Close()
		}
		root = candidate
		s.mimiWorkspaceRoot = root
	}
	if err := root.ValidateCanonical(); err != nil {
		s.mimiWorkspaceMu.Unlock()
		return err
	}
	s.mimiWorkspaceMu.Unlock()

	s.mimiWorkspaceMu.RLock()
	cfg = s.mimiWorkspaceConfig()
	root = s.mimiWorkspaceRoot
	if !cfg.ReadEnabled || strings.TrimSpace(cfg.Root) == "" ||
		root == nil || root.Path() != cfg.Root {
		s.mimiWorkspaceMu.RUnlock()
		return errMimiWorkspaceNotConfigured
	}
	if err := root.ValidateCanonical(); err != nil {
		s.mimiWorkspaceMu.RUnlock()
		return err
	}
	err := operation(root)
	s.mimiWorkspaceMu.RUnlock()
	return err
}

func (s *Server) closeMimiWorkspace() {
	s.mimiWorkspaceMu.Lock()
	s.invalidateMimiWorkspaceBrokerSessionsLocked("")
	root := s.mimiWorkspaceRoot
	s.mimiWorkspaceRoot = nil
	if root != nil {
		_ = root.Close()
	}
	s.mimiWorkspaceMu.Unlock()
}

func (s *Server) getMimiWorkspace(w http.ResponseWriter, _ *http.Request) {
	cfg := s.mimiWorkspaceConfig()
	configured := strings.TrimSpace(cfg.Root) != "" && cfg.ReadEnabled
	writeJSON(w, http.StatusOK, mimiWorkspacePayload{
		Configured: configured, Root: cfg.Root, Name: cfg.Name, ReadEnabled: cfg.ReadEnabled,
	})
}

func (s *Server) configureMimiWorkspace(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Path        string `json:"path"`
		Name        string `json:"name"`
		ConfirmRead bool   `json:"confirm_read"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if !input.ConfirmRead {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "explicit read permission confirmation is required"})
		return
	}
	candidate, err := workspace.Open(input.Path)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "choose an existing absolute folder that IDIOS can open"})
		return
	}
	canonical := candidate.Path()
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = filepath.Base(canonical)
	}
	if len([]rune(name)) > 80 {
		_ = candidate.Close()
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "workspace name must be 80 characters or fewer"})
		return
	}
	next := config.MimiWorkspaceConfig{Root: canonical, Name: name, GrantID: domain.NewID(), ReadEnabled: true}
	if err := s.replaceMimiWorkspace(next, candidate); err != nil {
		_ = candidate.Close()
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, mimiWorkspacePayload{Configured: true, Root: canonical, Name: name, ReadEnabled: true})
}

func (s *Server) revokeMimiWorkspace(w http.ResponseWriter, _ *http.Request) {
	if err := s.replaceMimiWorkspace(config.MimiWorkspaceConfig{}, nil); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"revoked": true})
}

func workspaceRequestError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errMimiWorkspaceNotConfigured):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "select a workspace and enable read access first"})
	case errors.Is(err, workspace.ErrInvalidRoot):
		writeJSON(w, http.StatusGone, map[string]string{"error": "the selected workspace folder is no longer available at its original path; reconnect it to continue"})
	case errors.Is(err, workspace.ErrInvalidSearchQuery):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "enter a search term between 2 and 120 characters"})
	case errors.Is(err, workspace.ErrPathRejected):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "that path is outside the selected workspace or is not allowed"})
	case errors.Is(err, workspace.ErrNotText):
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "only supported text files can be previewed"})
	case errors.Is(err, workspace.ErrWriteConfirmationRequired):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "explicit confirmation is required before writing a workspace file"})
	case errors.Is(err, workspace.ErrWriteConflict):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "the file changed after it was reviewed; reopen it and review the latest version"})
	case errors.Is(err, workspace.ErrWriteTooLarge):
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "file content is too large (1 MiB maximum)"})
	case errors.Is(err, workspace.ErrTooLarge):
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "file is too large to preview (1 MiB maximum)"})
	case errors.Is(err, os.ErrNotExist):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "workspace path does not exist"})
	case errors.Is(err, context.Canceled):
		// The browser navigated away or the user stopped the search; this is
		// not a server error and the client no longer needs a response body.
		return
	case errors.Is(err, context.DeadlineExceeded):
		writeJSON(w, http.StatusGatewayTimeout, map[string]string{"error": "workspace operation timed out"})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not access the selected workspace"})
	}
}

func (s *Server) listMimiWorkspaceDirectory(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	var items []workspace.Entry
	err := s.withMimiWorkspace(func(root *workspace.Root) error {
		var err error
		items, err = root.List(path)
		return err
	})
	if err != nil {
		workspaceRequestError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": path, "entries": items, "limit": workspace.MaxDirectoryEntries})
}

func (s *Server) readMimiWorkspaceFile(w http.ResponseWriter, r *http.Request) {
	var item workspace.File
	err := s.withMimiWorkspace(func(root *workspace.Root) error {
		var err error
		item, err = root.Read(r.URL.Query().Get("path"))
		return err
	})
	if err != nil {
		workspaceRequestError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) searchMimiWorkspace(w http.ResponseWriter, r *http.Request) {
	var report workspace.SearchReport
	err := s.withMimiWorkspace(func(root *workspace.Root) error {
		var err error
		report, err = root.Search(r.Context(), r.URL.Query().Get("q"))
		return err
	})
	if err != nil {
		workspaceRequestError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) writeMimiWorkspaceFile(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Path           string `json:"path"`
		Content        string `json:"content"`
		ExpectedSHA256 string `json:"expected_sha256"`
		ConfirmWrite   bool   `json:"confirm_write"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var result workspace.WriteResult
	err := s.withMimiWorkspace(func(root *workspace.Root) error {
		var err error
		result, err = root.Write(input.Path, input.Content, input.ExpectedSHA256, input.ConfirmWrite)
		return err
	})
	if err != nil {
		workspaceRequestError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
