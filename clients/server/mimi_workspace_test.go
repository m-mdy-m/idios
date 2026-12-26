package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"idios/internal/config"
	"idios/internal/mimi/workspace"
)

func TestMimiWorkspaceGrantReadRevokeLifecycle(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("IDIOS_CONFIG", configPath)

	rootPath := filepath.Join(t.TempDir(), "personal-workspace")
	if err := os.MkdirAll(filepath.Join(rootPath, "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "README.md"), []byte("# Private workspace"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, ".env"), []byte("TOKEN=do-not-read"), 0o600); err != nil {
		t.Fatal(err)
	}

	s := &Server{cfg: config.DefaultAppConfig()}
	payload, _ := json.Marshal(map[string]any{"path": rootPath, "name": "Personal", "confirm_read": true})
	request := httptest.NewRequest(http.MethodPost, "/api/mimi/workspace", bytes.NewReader(payload))
	response := httptest.NewRecorder()
	s.configureMimiWorkspace(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("configure status = %d, body = %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	s.getMimiWorkspace(response, httptest.NewRequest(http.MethodGet, "/api/mimi/workspace", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("get workspace status = %d", response.Code)
	}
	var state mimiWorkspacePayload
	if err := json.Unmarshal(response.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if !state.Configured || !state.ReadEnabled || state.Name != "Personal" {
		t.Fatalf("workspace state = %+v", state)
	}

	response = httptest.NewRecorder()
	s.listMimiWorkspaceDirectory(response, httptest.NewRequest(http.MethodGet, "/api/mimi/workspace/tree", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("list directory status = %d, body = %s", response.Code, response.Body.String())
	}
	if bytes.Contains(response.Body.Bytes(), []byte(".env")) {
		t.Fatal("sensitive .env file appeared in the workspace listing")
	}

	response = httptest.NewRecorder()
	s.readMimiWorkspaceFile(response, httptest.NewRequest(http.MethodGet, "/api/mimi/workspace/file?path=README.md", nil))
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte("Private workspace")) {
		t.Fatalf("read text file status = %d, body = %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	s.searchMimiWorkspace(response, httptest.NewRequest(http.MethodGet, "/api/mimi/workspace/search?q=Private", nil))
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte("README.md")) {
		t.Fatalf("workspace search status = %d, body = %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	s.revokeMimiWorkspace(response, httptest.NewRequest(http.MethodDelete, "/api/mimi/workspace", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("revoke status = %d, body = %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	s.listMimiWorkspaceDirectory(response, httptest.NewRequest(http.MethodGet, "/api/mimi/workspace/tree", nil))
	if response.Code != http.StatusConflict {
		t.Fatalf("read after revoke status = %d, want %d", response.Code, http.StatusConflict)
	}
}

func TestMimiWorkspaceRequiresExplicitReadConsent(t *testing.T) {
	t.Setenv("IDIOS_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	s := &Server{cfg: config.DefaultAppConfig()}
	payload, _ := json.Marshal(map[string]any{"path": t.TempDir(), "confirm_read": false})
	response := httptest.NewRecorder()
	s.configureMimiWorkspace(response, httptest.NewRequest(http.MethodPost, "/api/mimi/workspace", bytes.NewReader(payload)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("configure without consent status = %d, want %d", response.Code, http.StatusBadRequest)
	}
	if s.cfg.Mimi.ReadEnabled || s.cfg.Mimi.Root != "" {
		t.Fatalf("workspace was granted without explicit confirmation: %+v", s.cfg.Mimi)
	}
}

func TestMimiWorkspaceRejectsDirectoryReplacementAfterGrant(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory symlink creation may require elevated Windows permissions")
	}
	t.Setenv("IDIOS_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	base := t.TempDir()
	rootPath := filepath.Join(base, "workspace")
	replacement := filepath.Join(base, "replacement")
	moved := filepath.Join(base, "workspace-original")
	if err := os.Mkdir(rootPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(replacement, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "README.md"), []byte("trusted"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(replacement, "README.md"), []byte("replacement"), 0o600); err != nil {
		t.Fatal(err)
	}

	s := &Server{cfg: config.DefaultAppConfig()}
	defer s.closeMimiWorkspace()
	payload, _ := json.Marshal(map[string]any{"path": rootPath, "confirm_read": true})
	response := httptest.NewRecorder()
	s.configureMimiWorkspace(response, httptest.NewRequest(http.MethodPost, "/api/mimi/workspace", bytes.NewReader(payload)))
	if response.Code != http.StatusOK {
		t.Fatalf("configure status = %d, body = %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	s.readMimiWorkspaceFile(response, httptest.NewRequest(http.MethodGet, "/api/mimi/workspace/file?path=README.md", nil))
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte("trusted")) {
		t.Fatalf("initial read status = %d, body = %s", response.Code, response.Body.String())
	}

	if err := os.Rename(rootPath, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(replacement, rootPath); err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	s.readMimiWorkspaceFile(response, httptest.NewRequest(http.MethodGet, "/api/mimi/workspace/file?path=README.md", nil))
	if response.Code != http.StatusGone {
		t.Fatalf("read after directory replacement status = %d, want %d; body=%s", response.Code, http.StatusGone, response.Body.String())
	}
	if bytes.Contains(response.Body.Bytes(), []byte("replacement")) {
		t.Fatal("Mimi read content from the replacement directory")
	}
}

func TestMimiWorkspaceLazyOpenAllowsConcurrentReaders(t *testing.T) {
	rootPath, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: config.DefaultAppConfig()}
	s.cfg.Mimi = config.MimiWorkspaceConfig{
		Root: rootPath, Name: "Lazy workspace", GrantID: "grant-lazy", ReadEnabled: true,
	}
	defer s.closeMimiWorkspace()

	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- s.withMimiWorkspace(func(_ *workspace.Root) error {
			close(firstStarted)
			<-releaseFirst
			return nil
		})
	}()
	<-firstStarted

	secondDone := make(chan error, 1)
	go func() {
		secondDone <- s.withMimiWorkspace(func(_ *workspace.Root) error {
			return nil
		})
	}()
	select {
	case err := <-secondDone:
		if err != nil {
			t.Fatalf("second reader: %v", err)
		}
	case <-time.After(time.Second):
		close(releaseFirst)
		<-firstDone
		t.Fatal("a second workspace reader was blocked behind the first lazy-open operation")
	}

	close(releaseFirst)
	if err := <-firstDone; err != nil {
		t.Fatalf("first reader: %v", err)
	}
}

func TestMimiWorkspaceRevocationWaitsForActiveRead(t *testing.T) {
	t.Setenv("IDIOS_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	rootPath := filepath.Join(t.TempDir(), "workspace")
	if err := os.Mkdir(rootPath, 0o700); err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: config.DefaultAppConfig()}
	defer s.closeMimiWorkspace()
	payload, _ := json.Marshal(map[string]any{"path": rootPath, "confirm_read": true})
	response := httptest.NewRecorder()
	s.configureMimiWorkspace(response, httptest.NewRequest(http.MethodPost, "/api/mimi/workspace", bytes.NewReader(payload)))
	if response.Code != http.StatusOK {
		t.Fatalf("configure status = %d, body = %s", response.Code, response.Body.String())
	}

	started := make(chan struct{})
	release := make(chan struct{})
	readDone := make(chan error, 1)
	go func() {
		readDone <- s.withMimiWorkspace(func(root *workspace.Root) error {
			close(started)
			<-release
			_, err := root.List(".")
			return err
		})
	}()
	<-started

	revokeDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		recorder := httptest.NewRecorder()
		s.revokeMimiWorkspace(recorder, httptest.NewRequest(http.MethodDelete, "/api/mimi/workspace", nil))
		revokeDone <- recorder
	}()
	select {
	case recorder := <-revokeDone:
		t.Fatalf("revoke returned before the active workspace read finished: %d %s", recorder.Code, recorder.Body.String())
	case <-time.After(40 * time.Millisecond):
	}

	close(release)
	if err := <-readDone; err != nil {
		t.Fatalf("active workspace read: %v", err)
	}
	recorder := <-revokeDone
	if recorder.Code != http.StatusOK {
		t.Fatalf("revoke status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if err := s.withMimiWorkspace(func(_ *workspace.Root) error { return nil }); !errors.Is(err, errMimiWorkspaceNotConfigured) {
		t.Fatalf("workspace access after revoke error = %v, want not configured", err)
	}
}

func TestGenericSettingsSaveCannotChangeMimiWorkspaceGrant(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("IDIOS_CONFIG", configPath)
	originalRoot := filepath.Join(t.TempDir(), "original")
	otherRoot := filepath.Join(t.TempDir(), "other")
	if err := os.Mkdir(originalRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(otherRoot, 0o700); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultAppConfig()
	cfg.Mimi = config.MimiWorkspaceConfig{Root: originalRoot, Name: "Personal", ReadEnabled: true}
	if err := config.SaveAppConfig(cfg); err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: cfg}

	for _, attemptedGrant := range []config.MimiWorkspaceConfig{
		{},
		{Root: otherRoot, Name: "Injected", ReadEnabled: true},
	} {
		stalePayload := cfg
		stalePayload.Mimi = attemptedGrant
		body, err := json.Marshal(map[string]any{"config": stalePayload})
		if err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		s.updateConfig(response, httptest.NewRequest(http.MethodPut, "/api/config", bytes.NewReader(body)))
		if response.Code != http.StatusOK {
			t.Fatalf("generic settings update status = %d, body = %s", response.Code, response.Body.String())
		}
		if got := s.mimiWorkspaceConfig(); got != cfg.Mimi {
			t.Fatalf("generic settings save changed the Mimi grant: got %+v, want %+v", got, cfg.Mimi)
		}
		loaded, err := config.LoadAppConfig()
		if err != nil {
			t.Fatal(err)
		}
		if loaded.Mimi != cfg.Mimi {
			t.Fatalf("persisted Mimi grant = %+v, want %+v", loaded.Mimi, cfg.Mimi)
		}
		cfg = loaded
	}
}

func mimiBrokerTestRequest(method, target, sessionID, token string) *http.Request {
	request := httptest.NewRequest(method, target, nil)
	request.SetPathValue("session", sessionID)
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	return request
}

func TestMimiWorkspaceBrokerTokenIsSessionAndGrantScoped(t *testing.T) {
	t.Setenv("IDIOS_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	rootPath := filepath.Join(t.TempDir(), "workspace")
	if err := os.Mkdir(rootPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "README.md"), []byte("# Brokered workspace"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: config.DefaultAppConfig()}
	defer s.closeMimiWorkspace()

	configureBody, _ := json.Marshal(map[string]any{
		"path": rootPath, "name": "Broker test", "confirm_read": true,
	})
	configureResponse := httptest.NewRecorder()
	s.configureMimiWorkspace(configureResponse, httptest.NewRequest(http.MethodPost, "/api/mimi/workspace", bytes.NewReader(configureBody)))
	if configureResponse.Code != http.StatusOK {
		t.Fatalf("configure status = %d, body = %s", configureResponse.Code, configureResponse.Body.String())
	}

	credentials, err := s.createMimiWorkspaceBrokerSession("mimi-session-1")
	if err != nil {
		t.Fatalf("create broker session: %v", err)
	}
	if credentials.Token == "" || credentials.GrantID == "" || credentials.Endpoint == "" {
		t.Fatalf("incomplete broker credentials: %+v", credentials)
	}
	if strings.Contains(credentials.Token, credentials.SessionID) {
		t.Fatal("broker token must be independent from the session ID")
	}

	unauthorized := httptest.NewRecorder()
	s.mimiBrokerFile(unauthorized, mimiBrokerTestRequest(http.MethodGet, "/api/mimi/broker/mimi-session-1/file?path=README.md", "mimi-session-1", ""))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("request without token status = %d, want 401", unauthorized.Code)
	}

	request := mimiBrokerTestRequest(http.MethodGet, "/api/mimi/broker/mimi-session-1/file?path=README.md", "mimi-session-1", credentials.Token)
	authorized := httptest.NewRecorder()
	s.mimiBrokerFile(authorized, request)
	if authorized.Code != http.StatusOK || !bytes.Contains(authorized.Body.Bytes(), []byte("Brokered workspace")) {
		t.Fatalf("authorized broker file read status = %d, body = %s", authorized.Code, authorized.Body.String())
	}

	secondSession, err := s.createMimiWorkspaceBrokerSession("mimi-session-2")
	if err != nil {
		t.Fatalf("create second broker session: %v", err)
	}
	if credentials.Token == secondSession.Token || credentials.SessionID == secondSession.SessionID {
		t.Fatal("each Nodecode session must receive a distinct broker token and session identity")
	}

	if err := s.replaceMimiWorkspace(config.MimiWorkspaceConfig{}, nil); err != nil {
		t.Fatalf("revoke workspace: %v", err)
	}
	for _, item := range []mimiWorkspaceBrokerCredentials{credentials, secondSession} {
		request := mimiBrokerTestRequest(http.MethodGet, "/api/mimi/broker/"+item.SessionID+"/file?path=README.md", item.SessionID, item.Token)
		response := httptest.NewRecorder()
		s.mimiBrokerFile(response, request)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("broker request after grant revoke status = %d, want 401", response.Code)
		}
	}
}

func TestMimiWorkspaceBrokerCanRevokeOneSessionWithoutAffectingOthers(t *testing.T) {
	t.Setenv("IDIOS_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	rootPath := filepath.Join(t.TempDir(), "workspace")
	if err := os.Mkdir(rootPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "README.md"), []byte("readable"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: config.DefaultAppConfig()}
	defer s.closeMimiWorkspace()
	body, _ := json.Marshal(map[string]any{"path": rootPath, "confirm_read": true})
	created := httptest.NewRecorder()
	s.configureMimiWorkspace(created, httptest.NewRequest(http.MethodPost, "/api/mimi/workspace", bytes.NewReader(body)))
	if created.Code != http.StatusOK {
		t.Fatalf("configure status = %d, body = %s", created.Code, created.Body.String())
	}
	first, err := s.createMimiWorkspaceBrokerSession("session-to-revoke")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.createMimiWorkspaceBrokerSession("session-to-keep")
	if err != nil {
		t.Fatal(err)
	}

	revoke := mimiBrokerTestRequest(http.MethodDelete, "/api/mimi/broker/session-to-revoke", "session-to-revoke", first.Token)
	response := httptest.NewRecorder()
	s.revokeMimiBrokerSession(response, revoke)
	if response.Code != http.StatusOK {
		t.Fatalf("single-session revoke status = %d, body = %s", response.Code, response.Body.String())
	}

	revokedRead := mimiBrokerTestRequest(http.MethodGet, "/api/mimi/broker/session-to-revoke/file?path=README.md", "session-to-revoke", first.Token)
	response = httptest.NewRecorder()
	s.mimiBrokerFile(response, revokedRead)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("revoked session status = %d, want 401", response.Code)
	}

	keptRead := mimiBrokerTestRequest(http.MethodGet, "/api/mimi/broker/session-to-keep/file?path=README.md", "session-to-keep", second.Token)
	response = httptest.NewRecorder()
	s.mimiBrokerFile(response, keptRead)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte("readable")) {
		t.Fatalf("other session was affected by revoke: status = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestMimiWorkspaceBrokerSessionIDsAreSafeAndExpiredSessionsAreReclaimed(t *testing.T) {
	t.Setenv("IDIOS_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	rootPath := filepath.Join(t.TempDir(), "workspace")
	if err := os.Mkdir(rootPath, 0o700); err != nil {
		t.Fatal(err)
	}
	s := &Server{
		cfg:                config.DefaultAppConfig(),
		mimiBrokerSessions: make(map[string]mimiWorkspaceBrokerSession),
	}
	defer s.closeMimiWorkspace()
	body, _ := json.Marshal(map[string]any{"path": rootPath, "confirm_read": true})
	response := httptest.NewRecorder()
	s.configureMimiWorkspace(response, httptest.NewRequest(http.MethodPost, "/api/mimi/workspace", bytes.NewReader(body)))
	if response.Code != http.StatusOK {
		t.Fatalf("configure status = %d, body = %s", response.Code, response.Body.String())
	}

	for _, invalid := range []string{"", ".", "..", "../escape", "a/b", "a\\b", "a?b", "a#b", "a\rb", "a\nb", "a\x00b", strings.Repeat("x", 129)} {
		if _, err := s.createMimiWorkspaceBrokerSession(invalid); err == nil {
			t.Fatalf("broker accepted unsafe session ID %q", invalid)
		}
	}

	expiredID := "expired-session"
	s.mimiBrokerSessions[expiredID] = mimiWorkspaceBrokerSession{
		sessionID: expiredID,
		grantID:   s.cfg.Mimi.GrantID,
		expiresAt: time.Now().Add(-time.Second),
	}
	credentials, err := s.createMimiWorkspaceBrokerSession(expiredID)
	if err != nil {
		t.Fatalf("expired session ID should be reusable after its token expires: %v", err)
	}
	if credentials.SessionID != expiredID {
		t.Fatalf("credentials session ID = %q, want %q", credentials.SessionID, expiredID)
	}
	if len(s.mimiBrokerSessions) != 1 {
		t.Fatalf("expired broker sessions were not reclaimed: %d active", len(s.mimiBrokerSessions))
	}
}

func TestMimiWorkspaceBrokerRejectsExpiredAndCrossSessionTokens(t *testing.T) {
	s := &Server{cfg: config.DefaultAppConfig()}
	s.mimiBrokerSessions = map[string]mimiWorkspaceBrokerSession{
		"session-a": {
			sessionID: "session-a", grantID: "grant-a",
			tokenHash: sha256.Sum256([]byte("token-a")),
			expiresAt: time.Now().Add(time.Hour),
		},
		"session-expired": {
			sessionID: "session-expired", grantID: "grant-a",
			tokenHash: sha256.Sum256([]byte("token-expired")),
			expiresAt: time.Now().Add(-time.Second),
		},
	}
	wrongToken := mimiBrokerTestRequest(http.MethodGet, "/api/mimi/broker/session-a/file?path=README.md", "session-a", "token-b")
	response := httptest.NewRecorder()
	s.mimiBrokerFile(response, wrongToken)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("cross-session token status = %d, want 401", response.Code)
	}

	expired := mimiBrokerTestRequest(http.MethodGet, "/api/mimi/broker/session-expired/file?path=README.md", "session-expired", "token-expired")
	response = httptest.NewRecorder()
	s.mimiBrokerFile(response, expired)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("expired token status = %d, want 401", response.Code)
	}
}
