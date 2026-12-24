package server

import (
	"net/http"
	"strings"

	"idios/internal/domain"
)

func (s *Server) getHubSyncOperations(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 100, 500)
	items, err := s.app.List(r.Context(), r.URL.Query().Get("status"), limit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) enqueueHubSyncBranch(w http.ResponseWriter, r *http.Request) {
	var input struct {
		HubRepositoryID   string `json:"hub_repository_id"`
		ConnectionID      string `json:"connection_id"`
		LocalRepositoryID string `json:"local_repository_id"`
		LocalBranch       string `json:"local_branch"`
		RemoteBranch      string `json:"remote_branch"`
		IdempotencyKey    string `json:"idempotency_key"`
	}
	if !decodeJSON(w, r, &input) { return }
	item, err := s.app.EnqueueBranchPush(requestContext(r), input.HubRepositoryID, input.ConnectionID,
		input.LocalRepositoryID, input.LocalBranch, input.RemoteBranch, input.IdempotencyKey)
	if err != nil { writeError(w, err); return }
	writeJSON(w, http.StatusAccepted, item)
}

func (s *Server) enqueueHubSyncChange(w http.ResponseWriter, r *http.Request) {
	var input struct {
		HubRepositoryID   string `json:"hub_repository_id"`
		ConnectionID      string `json:"connection_id"`
		LocalRepositoryID string `json:"local_repository_id"`
		LocalBranch       string `json:"local_branch"`
		RemoteBranch      string `json:"remote_branch"`
		TargetBranch      string `json:"target_branch"`
		Title             string `json:"title"`
		Body              string `json:"body"`
		IdempotencyKey    string `json:"idempotency_key"`
	}
	if !decodeJSON(w, r, &input) { return }
	item, err := s.app.EnqueueChangeRequest(requestContext(r), input.HubRepositoryID, input.ConnectionID,
		input.LocalRepositoryID, input.LocalBranch, input.RemoteBranch, input.TargetBranch, input.Title, input.Body, input.IdempotencyKey)
	if err != nil { writeError(w, err); return }
	writeJSON(w, http.StatusAccepted, item)
}

func (s *Server) enqueueHubSyncChangeUpdate(w http.ResponseWriter, r *http.Request) {
	var input struct {
		HubRepositoryID   string `json:"hub_repository_id"`
		ConnectionID      string `json:"connection_id"`
		LocalRepositoryID string `json:"local_repository_id"`
		ChangeNumber      int    `json:"change_number"`
		Title             string `json:"title"`
		Body              string `json:"body"`
		IdempotencyKey    string `json:"idempotency_key"`
	}
	if !decodeJSON(w, r, &input) { return }
	item, err := s.app.EnqueueChangeUpdate(requestContext(r), input.HubRepositoryID, input.ConnectionID,
		input.LocalRepositoryID, input.ChangeNumber, input.Title, input.Body, input.IdempotencyKey)
	if err != nil { writeError(w, err); return }
	writeJSON(w, http.StatusAccepted, item)
}

func (s *Server) enqueueHubSyncTag(w http.ResponseWriter, r *http.Request) {
	var input struct {
		HubRepositoryID   string `json:"hub_repository_id"`
		ConnectionID      string `json:"connection_id"`
		LocalRepositoryID string `json:"local_repository_id"`
		TagName           string `json:"tag_name"`
		IdempotencyKey    string `json:"idempotency_key"`
	}
	if !decodeJSON(w, r, &input) { return }
	item, err := s.app.EnqueueTagPush(requestContext(r), input.HubRepositoryID, input.ConnectionID,
		input.LocalRepositoryID, input.TagName, input.IdempotencyKey)
	if err != nil { writeError(w, err); return }
	writeJSON(w, http.StatusAccepted, item)
}

func (s *Server) enqueueHubSyncRelease(w http.ResponseWriter, r *http.Request) {
	var input struct {
		HubRepositoryID   string `json:"hub_repository_id"`
		ConnectionID      string `json:"connection_id"`
		LocalRepositoryID string `json:"local_repository_id"`
		TagName           string `json:"tag_name"`
		ReleaseName       string `json:"release_name"`
		ReleaseNotes      string `json:"release_notes"`
		Draft             bool   `json:"draft"`
		Prerelease        bool   `json:"prerelease"`
		IdempotencyKey    string `json:"idempotency_key"`
	}
	if !decodeJSON(w, r, &input) { return }
	item, err := s.app.EnqueueRelease(requestContext(r), input.HubRepositoryID, input.ConnectionID,
		input.LocalRepositoryID, input.TagName, input.ReleaseName, input.ReleaseNotes, input.Draft, input.Prerelease, input.IdempotencyKey)
	if err != nil { writeError(w, err); return }
	writeJSON(w, http.StatusAccepted, item)
}

func (s *Server) runHubSync(w http.ResponseWriter, r *http.Request) {
	processed, err := s.app.ProcessPending(requestContext(r), queryInt(r, "limit", 20, 100))
	if err != nil { writeError(w, err); return }
	writeJSON(w, http.StatusOK, map[string]any{"processed": processed})
}

func (s *Server) retryHubSync(w http.ResponseWriter, r *http.Request) {
	item, err := s.app.Retry(requestContext(r), r.PathValue("ref"))
	if err != nil { writeError(w, err); return }
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) discardHubSync(w http.ResponseWriter, r *http.Request) {
	if err := s.app.Discard(requestContext(r), r.PathValue("ref")); err != nil { writeError(w, err); return }
	writeJSON(w, http.StatusOK, map[string]bool{"discarded": true})
}

func (s *Server) reassignHubSync(w http.ResponseWriter, r *http.Request) {
	var input struct { ConnectionID string `json:"connection_id"` }
	if !decodeJSON(w, r, &input) { return }
	item, err := s.app.ReassignConnection(requestContext(r), r.PathValue("ref"), strings.TrimSpace(input.ConnectionID))
	if err != nil { writeError(w, err); return }
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) resolveHubSyncConflict(w http.ResponseWriter, r *http.Request) {
	var input struct { Strategy string `json:"strategy"` }
	if !decodeJSON(w, r, &input) { return }
	if input.Strategy != "rebase" && input.Strategy != "merge" {
		writeError(w, domain.ErrInvalid)
		return
	}
	item, err := s.app.ResolveConflict(requestContext(r), r.PathValue("ref"), input.Strategy)
	if err != nil { writeError(w, err); return }
	writeJSON(w, http.StatusOK, item)
}
