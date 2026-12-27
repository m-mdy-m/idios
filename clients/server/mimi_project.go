package server

import (
	"errors"
	"net/http"

	"idios/internal/mimi/learning"
	"idios/internal/mimi/project"
	"idios/internal/mimi/workspace"
)

// mimiProjectPayload is the map of the connected folder. File hashes and symbols
// stay on the server; the page shows facts and coverage.
type mimiProjectPayload struct {
	Directory string `json:"directory"`
	project.Status
	Coverage  project.Coverage    `json:"coverage"`
	Facts     []project.Fact      `json:"facts"`
	Important []project.Important `json:"important"`
}

func projectPayload(directory string, status project.Status, m project.Map) mimiProjectPayload {
	return mimiProjectPayload{Directory: directory, Status: status, Coverage: m.Coverage,
		Facts: append([]project.Fact{}, m.Facts...), Important: append([]project.Important{}, m.Important...)}
}

// connectedMimiFiles is the granted folder, rechecked on every access.
func (s *Server) connectedMimiFiles(w http.ResponseWriter) (grantedFiles, string, bool) {
	cfg := s.mimiWorkspaceConfig()
	files := grantedFiles{server: s, grantID: cfg.GrantID}
	var directory string
	err := files.with(func(root *workspace.Root) error { directory = root.Path(); return nil })
	if err != nil {
		workspaceRequestError(w, errMimiWorkspaceNotConfigured)
		return grantedFiles{}, "", false
	}
	return files, directory, true
}

// getMimiProject reports the saved map and whether the folder still matches it.
func (s *Server) getMimiProject(w http.ResponseWriter, r *http.Request) {
	files, directory, ok := s.connectedMimiFiles(w)
	if !ok {
		return
	}
	status, saved, err := learning.Projects().Check(r.Context(), files, directory)
	if err != nil && !errors.Is(err, project.ErrNotFound) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "could not check the project map: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, projectPayload(directory, status, saved))
}

// refreshMimiProject maps the folder again. No model is involved.
func (s *Server) refreshMimiProject(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Rebuild bool `json:"rebuild"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	files, directory, ok := s.connectedMimiFiles(w)
	if !ok {
		return
	}
	m, changes, err := learning.Projects().Refresh(r.Context(), files, directory, input.Rebuild)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "could not map the folder: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, projectPayload(directory, project.Status{State: "current", Extracted: m.Extracted, Changes: changes}, m))
}
