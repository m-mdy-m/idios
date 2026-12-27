package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"idios/internal/mimi/learning"
)

func TestSkillToolLoadsOnlyEnabledSkillsAsInstructions(t *testing.T) {
	if _, ok := skillTool(nil); ok {
		t.Fatal("no skills must add no tool")
	}
	tool, ok := skillTool([]mimiSkill{{Name: "Review", Description: "review code", Content: "Read the diff first."}})
	if !ok || !tool.Instructions || !strings.Contains(tool.Description, "Review") || strings.Contains(tool.Description, "Read the diff") {
		t.Fatalf("tool = %+v", tool)
	}
	if content, err := tool.Run(t.Context(), map[string]string{"name": "review"}); err != nil || content != "Read the diff first." {
		t.Fatalf("content = %q, %v", content, err)
	}
	if _, err := tool.Run(t.Context(), map[string]string{"name": "other"}); err == nil {
		t.Fatal("unknown skill must fail")
	}
}

func TestMimiAgentLearnsAnotherFolderOnlyWhenApproved(t *testing.T) {
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "NOTES.md"), []byte("talken is a chat server"), 0o600); err != nil {
		t.Fatal(err)
	}
	call, _ := json.Marshal(map[string]any{"tool": "learn", "args": map[string]string{"path": other}})
	for _, approve := range []bool{false, true} {
		replies := []string{string(call), `{"answer":"done"}`}
		if approve {
			replies = []string{string(call), `{"tool":"read","args":{"path":"NOTES.md"}}`, `{"answer":"learned-talken"}`, `{"answer":"done"}`}
		}
		s, root, sent := mimiAgentFixture(t, nil, replies...)
		events := drive(t, actingServer(t, s), mimiAgentRequest{Question: "learn talken", Root: root}, func() bool { return approve })
		var asked bool
		for _, event := range events {
			asked = asked || event.Type == "approval" && event.Kind == kindLearn && strings.Contains(event.Title, filepath.Base(other))
		}
		all := strings.Join(*sent, "\n")
		notes, err := learning.Store().List()
		if !asked || err != nil {
			t.Fatalf("no approval was asked: %+v %v", events, err)
		}
		if !approve && (len(notes) != 0 || strings.Contains(all, "chat server")) {
			t.Fatal("a declined folder was read")
		}
		if approve && (len(notes) != 1 || notes[0].Body != "learned-talken" || len(notes[0].Sources) != 1) {
			t.Fatalf("notes = %+v", notes)
		}
	}
}

func TestMimiAgentLearnRequestSavesListsAndForgets(t *testing.T) {
	s, root, sent := mimiAgentFixture(t, nil,
		`{"tool":"read","args":{"path":"README.md"}}`, `{"answer":"falcon-note"}`, `{"answer":"ok"}`)
	body := runMimiAgentRequest(s, mimiAgentRequest{Question: "Learn this folder", Root: root, Learn: true}).Body.String()
	if !strings.Contains(body, "falcon-note") || !strings.Contains(body, "event: done") {
		t.Fatalf("stream = %s", body)
	}
	list := httptest.NewRecorder()
	s.listMimiNotes(list, httptest.NewRequest(http.MethodGet, "/api/mimi/knowledge", nil))
	var notes []mimiNotePayload
	if err := json.Unmarshal(list.Body.Bytes(), &notes); err != nil || len(notes) != 1 || notes[0].Status != "current" {
		t.Fatalf("list = %s, %v", list.Body.String(), err)
	}
	// The next question has the index and the folder's note in context.
	runMimiAgentRequest(s, mimiAgentRequest{Question: "q", Root: root})
	if last := (*sent)[len(*sent)-1]; !strings.Contains(last, "Folders you have learned") || !strings.Contains(last, "falcon-note") {
		t.Fatalf("notes missing from context: %s", last)
	}
	request := httptest.NewRequest(http.MethodDelete, "/api/mimi/knowledge/"+notes[0].ID, nil)
	request.SetPathValue("id", notes[0].ID)
	response := httptest.NewRecorder()
	s.forgetMimiNote(response, request)
	if left, _ := learning.Store().List(); response.Code != http.StatusOK || len(left) != 0 {
		t.Fatalf("forget: %d %v", response.Code, left)
	}
}

func TestMimiAgentOneRunGrantKeepsTheConnectedFolderAndSavesNothing(t *testing.T) {
	s, connected, _ := mimiAgentFixture(t, nil, `{"tool":"read","args":{"path":"a.txt"}}`, `{"answer":"other folder"}`)
	s.opts.DBPath = filepath.Join(t.TempDir(), "engine.sqlite3")
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := runMimiAgentRequest(s, mimiAgentRequest{Question: "q", Root: other}).Code; got != http.StatusConflict {
		t.Fatalf("unconfirmed folder: %d", got)
	}
	body := runMimiAgentRequest(s, mimiAgentRequest{Question: "q", Root: other, ConfirmRead: true, NoSave: true}).Body.String()
	if !strings.Contains(body, "other folder") || s.mimiWorkspaceConfig().Root != connected {
		t.Fatalf("stream = %s", body)
	}
	store, err := s.aiWorkspaceStore()
	if err != nil {
		t.Fatal(err)
	}
	canonical, _ := filepath.EvalSymlinks(other)
	if sessions, err := store.MimiSessions(t.Context(), canonical); err != nil || len(sessions) != 0 {
		t.Fatalf("sessions = %+v, %v", sessions, err)
	}
}
