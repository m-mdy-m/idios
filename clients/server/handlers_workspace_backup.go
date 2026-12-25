package server

import (
	"fmt"
	"io"
	"net/http"
	"time"

	"idios/internal/diagnostics"
)

func (s *Server) downloadWorkspaceBackup(w http.ResponseWriter, r *http.Request) {
	backup, size, err := s.app.CreateWorkspaceBackup(requestContext(r))
	if err != nil {
		writeError(w, fmt.Errorf("create workspace backup: %w", err))
		return
	}
	defer func() {
		if err := backup.Close(); err != nil {
			diagnostics.Write("WARN", "close temporary workspace backup: "+err.Error(), s.debugEnabled())
		}
	}()

	filename := "idios-workspace-" + time.Now().UTC().Format("20060102-150405") + ".sqlite3"
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", size))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, backup); err != nil {
		diagnostics.Write("WARN", "stream workspace backup: "+err.Error(), s.debugEnabled())
	}
}
