package server

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"idios/internal/config"
	"idios/internal/mimi/workspace"
)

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

func (s *Server) saveMimiWorkspaceConfig(next config.MimiWorkspaceConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := s.cfg
	cfg.Mimi = next
	if err := config.SaveAppConfig(cfg); err != nil {
		return err
	}
	s.cfg = cfg
	return nil
}

func (s *Server) openMimiWorkspace() (*workspace.Root, error) {
	cfg := s.mimiWorkspaceConfig()
	if strings.TrimSpace(cfg.Root) == "" || !cfg.ReadEnabled {
		return nil, errors.New("Mimi workspace is not configured for reading")
	}
	root, err := workspace.OpenCanonical(cfg.Root)
	if err != nil {
		return nil, err
	}
	return root, nil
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
	root, err := workspace.Open(input.Path)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "choose an existing absolute folder that IDIOS can open"})
		return
	}
	canonical := root.Path()
	_ = root.Close()
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = filepath.Base(canonical)
	}
	if len([]rune(name)) > 80 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "workspace name must be 80 characters or fewer"})
		return
	}
	next := config.MimiWorkspaceConfig{Root: canonical, Name: name, ReadEnabled: true}
	if err := s.saveMimiWorkspaceConfig(next); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, mimiWorkspacePayload{Configured: true, Root: canonical, Name: name, ReadEnabled: true})
}

func (s *Server) revokeMimiWorkspace(w http.ResponseWriter, _ *http.Request) {
	if err := s.saveMimiWorkspaceConfig(config.MimiWorkspaceConfig{}); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"revoked": true})
}

func workspaceRequestError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, workspace.ErrInvalidRoot):
		writeJSON(w, http.StatusGone, map[string]string{"error": "the selected workspace folder is no longer available at its original path; reconnect it to continue"})
	case errors.Is(err, workspace.ErrInvalidSearchQuery):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "enter a search term between 2 and 120 characters"})
	case errors.Is(err, workspace.ErrPathRejected):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "that path is outside the selected workspace or is not allowed"})
	case errors.Is(err, workspace.ErrNotText):
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "only supported text files can be previewed"})
	case errors.Is(err, workspace.ErrTooLarge):
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "file is too large to preview (1 MiB maximum)"})
	case errors.Is(err, os.ErrNotExist):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "workspace path does not exist"})
	case strings.Contains(err.Error(), "not configured"):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "select a workspace and enable read access first"})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not access the selected workspace"})
	}
}

func (s *Server) listMimiWorkspaceDirectory(w http.ResponseWriter, r *http.Request) {
	root, err := s.openMimiWorkspace()
	if err != nil {
		workspaceRequestError(w, err)
		return
	}
	defer root.Close()
	items, err := root.List(r.URL.Query().Get("path"))
	if err != nil {
		workspaceRequestError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": r.URL.Query().Get("path"), "entries": items, "limit": workspace.MaxDirectoryEntries})
}

func (s *Server) readMimiWorkspaceFile(w http.ResponseWriter, r *http.Request) {
	root, err := s.openMimiWorkspace()
	if err != nil {
		workspaceRequestError(w, err)
		return
	}
	defer root.Close()
	item, err := root.Read(r.URL.Query().Get("path"))
	if err != nil {
		workspaceRequestError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) searchMimiWorkspace(w http.ResponseWriter, r *http.Request) {
	root, err := s.openMimiWorkspace()
	if err != nil {
		workspaceRequestError(w, err)
		return
	}
	defer root.Close()
	report, err := root.Search(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		workspaceRequestError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}
