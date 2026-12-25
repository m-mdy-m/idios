package server

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"idios/internal/mimi/workspace"
)

var (
	errMimiWorkspaceBrokerUnauthorized = errors.New("Mimi workspace broker session is not authorized")
	errMimiWorkspaceBrokerUnavailable  = errors.New("Mimi workspace broker grant is no longer available")
)

const mimiWorkspaceBrokerSessionTTL = 12 * time.Hour

type mimiWorkspaceBrokerSession struct {
	sessionID string
	grantID   string
	tokenHash [32]byte
	expiresAt time.Time
}

type mimiWorkspaceBrokerCredentials struct {
	SessionID string
	GrantID   string
	Endpoint  string
	Token     string
	ExpiresAt time.Time
}

// createMimiWorkspaceBrokerSession issues a random, session-scoped, read-only
// token. The raw workspace path is never passed to Nodecode; the engine receives
// only this loopback origin, the session ID, and the scoped bearer token.
func (s *Server) createMimiWorkspaceBrokerSession(sessionID string) (mimiWorkspaceBrokerCredentials, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" || len(sessionID) > 128 || strings.ContainsAny(sessionID, "/\\\\?#") {
		return mimiWorkspaceBrokerCredentials{}, errors.New("a valid Mimi broker session ID is required")
	}

	s.mimiWorkspaceMu.RLock()
	defer s.mimiWorkspaceMu.RUnlock()
	cfg := s.mimiWorkspaceConfig()
	if !cfg.ReadEnabled || strings.TrimSpace(cfg.Root) == "" || strings.TrimSpace(cfg.GrantID) == "" {
		return mimiWorkspaceBrokerCredentials{}, errMimiWorkspaceBrokerUnavailable
	}
	root := s.mimiWorkspaceRoot
	if root == nil || root.Path() != cfg.Root || root.ValidateCanonical() != nil {
		return mimiWorkspaceBrokerCredentials{}, errMimiWorkspaceBrokerUnavailable
	}

	address, err := s.Address()
	if err != nil {
		return mimiWorkspaceBrokerCredentials{}, err
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return mimiWorkspaceBrokerCredentials{}, fmt.Errorf("resolve loopback IDIOS address: %w", err)
	}
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return mimiWorkspaceBrokerCredentials{}, errors.New("Mimi workspace broker must use the local loopback server")
	}
	endpoint := (&url.URL{Scheme: "http", Host: address}).String()

	var randomToken [32]byte
	if _, err := rand.Read(randomToken[:]); err != nil {
		return mimiWorkspaceBrokerCredentials{}, fmt.Errorf("generate Mimi workspace broker token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(randomToken[:])
	hash := sha256.Sum256([]byte(token))
	expiresAt := time.Now().UTC().Add(mimiWorkspaceBrokerSessionTTL)

	s.mimiBrokerMu.Lock()
	defer s.mimiBrokerMu.Unlock()
	if s.mimiBrokerSessions == nil {
		s.mimiBrokerSessions = make(map[string]mimiWorkspaceBrokerSession)
	}
	if _, exists := s.mimiBrokerSessions[sessionID]; exists {
		return mimiWorkspaceBrokerCredentials{}, errors.New("a Mimi workspace broker session with this ID already exists")
	}
	s.mimiBrokerSessions[sessionID] = mimiWorkspaceBrokerSession{
		sessionID: sessionID, grantID: cfg.GrantID, tokenHash: hash, expiresAt: expiresAt,
	}
	return mimiWorkspaceBrokerCredentials{
		SessionID: sessionID, GrantID: cfg.GrantID, Endpoint: endpoint,
		Token: token, ExpiresAt: expiresAt,
	}, nil
}

// revokeMimiWorkspaceBrokerSession invalidates one session token immediately.
func (s *Server) revokeMimiWorkspaceBrokerSession(sessionID string) {
	s.mimiWorkspaceMu.RLock()
	defer s.mimiWorkspaceMu.RUnlock()
	s.mimiBrokerMu.Lock()
	delete(s.mimiBrokerSessions, strings.TrimSpace(sessionID))
	s.mimiBrokerMu.Unlock()
}

// invalidateMimiWorkspaceBrokerSessionsLocked is called while the workspace
// write lock is held, before the old workspace handle is released.
func (s *Server) invalidateMimiWorkspaceBrokerSessionsLocked(grantID string) {
	s.mimiBrokerMu.Lock()
	defer s.mimiBrokerMu.Unlock()
	for sessionID, session := range s.mimiBrokerSessions {
		if grantID == "" || session.grantID == grantID {
			delete(s.mimiBrokerSessions, sessionID)
		}
	}
}

// withMimiBrokerWorkspace validates a bearer token and holds the workspace read
// lock for the complete operation. Grant identity is checked under that same
// lock, so revocation cannot race between authorization and file access.
func (s *Server) withMimiBrokerWorkspace(sessionID, bearer string, operation func(*workspace.Root) error) error {
	sessionID = strings.TrimSpace(sessionID)
	bearer = strings.TrimSpace(bearer)
	if sessionID == "" || bearer == "" {
		return errMimiWorkspaceBrokerUnauthorized
	}
	hash := sha256.Sum256([]byte(bearer))

	s.mimiWorkspaceMu.RLock()
	defer s.mimiWorkspaceMu.RUnlock()

	s.mimiBrokerMu.Lock()
	session, exists := s.mimiBrokerSessions[sessionID]
	if exists && time.Now().UTC().After(session.expiresAt) {
		delete(s.mimiBrokerSessions, sessionID)
		exists = false
	}
	s.mimiBrokerMu.Unlock()
	if !exists || subtle.ConstantTimeCompare(hash[:], session.tokenHash[:]) != 1 {
		return errMimiWorkspaceBrokerUnauthorized
	}

	cfg := s.mimiWorkspaceConfig()
	if !cfg.ReadEnabled || cfg.GrantID == "" || cfg.GrantID != session.grantID || cfg.Root == "" {
		return errMimiWorkspaceBrokerUnavailable
	}
	root := s.mimiWorkspaceRoot
	if root == nil || root.Path() != cfg.Root {
		return errMimiWorkspaceBrokerUnavailable
	}
	if err := root.ValidateCanonical(); err != nil {
		return err
	}
	return operation(root)
}

func (s *Server) revokeMimiBrokerSession(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.PathValue("session"))
	token := brokerBearerToken(r)
	if sessionID == "" || token == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "workspace broker token is invalid or expired"})
		return
	}
	hash := sha256.Sum256([]byte(token))
	s.mimiWorkspaceMu.RLock()
	defer s.mimiWorkspaceMu.RUnlock()
	s.mimiBrokerMu.Lock()
	defer s.mimiBrokerMu.Unlock()
	session, exists := s.mimiBrokerSessions[sessionID]
	if !exists || time.Now().UTC().After(session.expiresAt) || subtle.ConstantTimeCompare(hash[:], session.tokenHash[:]) != 1 {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "workspace broker token is invalid or expired"})
		return
	}
	delete(s.mimiBrokerSessions, sessionID)
	writeJSON(w, http.StatusOK, map[string]bool{"revoked": true})
}

func brokerBearerToken(r *http.Request) string {
	value := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "Bearer "
	if !strings.HasPrefix(value, prefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(value, prefix))
}

func (s *Server) mimiBrokerTree(w http.ResponseWriter, r *http.Request) {
	var entries []workspace.Entry
	path := r.URL.Query().Get("path")
	err := s.withMimiBrokerWorkspace(r.PathValue("session"), brokerBearerToken(r), func(root *workspace.Root) error {
		var err error
		entries, err = root.List(path)
		return err
	})
	if err != nil {
		writeMimiBrokerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": path, "entries": entries, "limit": workspace.MaxDirectoryEntries})
}

func (s *Server) mimiBrokerFile(w http.ResponseWriter, r *http.Request) {
	var file workspace.File
	err := s.withMimiBrokerWorkspace(r.PathValue("session"), brokerBearerToken(r), func(root *workspace.Root) error {
		var err error
		file, err = root.Read(r.URL.Query().Get("path"))
		return err
	})
	if err != nil {
		writeMimiBrokerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, file)
}

func (s *Server) mimiBrokerSearch(w http.ResponseWriter, r *http.Request) {
	var report workspace.SearchReport
	err := s.withMimiBrokerWorkspace(r.PathValue("session"), brokerBearerToken(r), func(root *workspace.Root) error {
		var err error
		report, err = root.Search(r.Context(), r.URL.Query().Get("q"))
		return err
	})
	if err != nil {
		writeMimiBrokerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func writeMimiBrokerError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errMimiWorkspaceBrokerUnauthorized):
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "workspace broker token is invalid or expired"})
	case errors.Is(err, errMimiWorkspaceBrokerUnavailable), errors.Is(err, errMimiWorkspaceNotConfigured):
		writeJSON(w, http.StatusGone, map[string]string{"error": "the workspace grant is no longer available"})
	default:
		workspaceRequestError(w, err)
	}
}
