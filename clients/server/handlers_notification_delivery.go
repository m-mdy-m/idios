package server

import "net/http"

func (s *Server) retryDesktopNotificationDelivery(w http.ResponseWriter, r *http.Request) {
	if err := s.app.RetryDesktopNotificationDelivery(requestContext(r), r.PathValue("ref")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "queued"})
}
