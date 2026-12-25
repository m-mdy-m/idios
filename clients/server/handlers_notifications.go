package server

import (
	"net/http"
	"strconv"
)

func (s *Server) getNativeNotificationDeliveries(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if value := r.URL.Query().Get("limit"); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			limit = parsed
		}
	}
	items, err := s.app.ListNativeNotificationDeliveries(r.Context(), limit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) retryNativeNotificationDelivery(w http.ResponseWriter, r *http.Request) {
	if err := s.app.RetryNativeNotificationDelivery(r.Context(), r.PathValue("ref")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "queued"})
}
