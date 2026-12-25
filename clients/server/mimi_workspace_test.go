package server

import (
	"bytes"
	"errors"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"runtime"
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
	if _, err := s.withMimiWorkspace(func(_ *workspace.Root) error { return nil }); !errors.Is(err, errMimiWorkspaceNotConfigured) {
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

