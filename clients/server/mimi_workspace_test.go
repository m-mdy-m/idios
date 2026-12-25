package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"idios/internal/config"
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
