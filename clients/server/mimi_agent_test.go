package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"idios/internal/ai"
	"idios/internal/config"
	"idios/internal/mimi/knowledge"
	"idios/internal/mimi/workspace"
)

// mimiAgentFixture grants a folder and configures a scripted OpenAI-compatible
// model. onCall runs before each reply; sent collects the request bodies.
func mimiAgentFixture(t *testing.T, onCall func(*Server, int), replies ...string) (*Server, string, *[]string) {
	t.Helper()
	t.Setenv("IDIOS_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# Falcon project"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: config.DefaultAppConfig()}
	sent := &[]string{}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*sent = append(*sent, string(body))
		index := len(*sent) - 1
		if onCall != nil {
			onCall(s, index)
		}
		content := replies[min(index, len(replies)-1)]
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}}})
	}))
	t.Cleanup(provider.Close)
	manager, err := s.aiManager()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)
	t.Cleanup(s.closeMimiWorkspace)
	t.Cleanup(s.closeAIWorkspaceStore)
	if _, err := manager.UpsertProvider(ai.ProviderConfig{
		ID: "scripted", Name: "Scripted", Type: ai.ProviderOpenAI, BaseURL: provider.URL + "/v1",
		DefaultModel: "m", Enabled: true, TimeoutSeconds: 30, MaxConcurrent: 1,
	}, false); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{"path": root, "confirm_read": true})
	response := httptest.NewRecorder()
	s.configureMimiWorkspace(response, httptest.NewRequest(http.MethodPost, "/api/mimi/workspace", strings.NewReader(string(payload))))
	if response.Code != http.StatusOK {
		t.Fatalf("grant: %s", response.Body.String())
	}
	return s, s.mimiWorkspaceConfig().Root, sent
}

func runMimiAgentRequest(s *Server, input mimiAgentRequest) *httptest.ResponseRecorder {
	payload, _ := json.Marshal(input)
	response := httptest.NewRecorder()
	s.streamMimiAgent(response, httptest.NewRequest(http.MethodPost, "/api/mimi/agent/stream", strings.NewReader(string(payload))))
	return response
}

func TestMimiAgentStreamsToolActivityAndAnswer(t *testing.T) {
	s, root, sent := mimiAgentFixture(t, nil,
		`{"tool":"read","args":{"path":"README.md"}}`, `{"answer":"It is Falcon."}`)
	response := runMimiAgentRequest(s, mimiAgentRequest{Question: "What is this?", Root: root})
	body := response.Body.String()
	for _, want := range []string{"event: start", `"tool":"read"`, `"target":"README.md"`, "It is Falcon.", "event: done"} {
		if !strings.Contains(body, want) {
			t.Fatalf("stream lacks %q: %s", want, body)
		}
	}
	if !strings.Contains((*sent)[1], "Falcon project") {
		t.Fatal("the file content did not reach the model")
	}
}

func TestMimiAgentRevokeStopsFurtherModelCalls(t *testing.T) {
	s, root, sent := mimiAgentFixture(t, func(s *Server, call int) {
		if call == 0 {
			s.revokeMimiWorkspace(httptest.NewRecorder(), httptest.NewRequest(http.MethodDelete, "/api/mimi/workspace", nil))
		}
	}, `{"tool":"read","args":{"path":"README.md"}}`, `{"answer":"leak"}`)
	body := runMimiAgentRequest(s, mimiAgentRequest{Question: "q", Root: root}).Body.String()
	if !strings.Contains(body, "grant_changed") || strings.Contains(body, "event: answer") {
		t.Fatalf("stream = %s", body)
	}
	if len(*sent) != 1 {
		t.Fatalf("model calls after revoke = %d, want 1", len(*sent))
	}
}

func TestMimiAgentRejectsBadRequests(t *testing.T) {
	s, root, sent := mimiAgentFixture(t, nil, `{"answer":"x"}`)
	for name, tc := range map[string]struct {
		input  mimiAgentRequest
		status int
	}{
		"empty question":   {mimiAgentRequest{Root: root}, http.StatusBadRequest},
		"different folder": {mimiAgentRequest{Question: "q", Root: root + "-other"}, http.StatusConflict},
	} {
		if got := runMimiAgentRequest(s, tc.input).Code; got != tc.status {
			t.Fatalf("%s: status = %d, want %d", name, got, tc.status)
		}
	}
	if len(*sent) != 0 {
		t.Fatal("a rejected request reached the model")
	}
}

func TestMimiAgentNeedsConsentForCloud(t *testing.T) {
	s, root, sent := mimiAgentFixture(t, nil, `{"answer":"x"}`)
	manager, err := s.aiManager()
	if err != nil {
		t.Fatal(err)
	}
	// A public address is not local. It is never contacted without consent.
	if _, err := manager.UpsertProvider(ai.ProviderConfig{
		ID: "cloud", Name: "Cloud", Type: ai.ProviderOpenAI, BaseURL: "https://api.example.com/v1",
		DefaultModel: "m", Enabled: true, TimeoutSeconds: 5, MaxConcurrent: 1,
	}, false); err != nil {
		t.Fatal(err)
	}
	response := runMimiAgentRequest(s, mimiAgentRequest{Question: "q", Root: root, ProviderID: "cloud"})
	if response.Code == http.StatusOK || len(*sent) != 0 {
		t.Fatalf("cloud route without consent: %d %s", response.Code, response.Body.String())
	}
}

func TestMimiAgentUsesSavedNotes(t *testing.T) {
	s, root, sent := mimiAgentFixture(t, nil, `{"answer":"from notes"}`)
	var source knowledge.Source
	if err := s.withMimiWorkspace(func(dir *workspace.Root) error {
		file, err := dir.Read("README.md")
		source = knowledge.FileSource(file)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	store := knowledge.Store{Dir: filepath.Join(config.ConfigDir(), "mimi", "knowledge")}
	if _, err := store.Save(knowledge.Note{Directory: root, Learned: time.Now(), Body: "learned-marker", Sources: []knowledge.Source{source}}); err != nil {
		t.Fatal(err)
	}
	body := runMimiAgentRequest(s, mimiAgentRequest{Question: "q", Root: root}).Body.String()
	if !strings.Contains(body, `"notes":"current"`) || !strings.Contains(body, "from notes") || !strings.Contains((*sent)[0], "learned-marker") {
		t.Fatalf("current notes: %s", body)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	body = runMimiAgentRequest(s, mimiAgentRequest{Question: "q", Root: root}).Body.String()
	if !strings.Contains(body, `"notes":"stale"`) || strings.Contains(body, "event: answer") {
		t.Fatalf("stale notes must require reading the files: %s", body)
	}
}

func TestMimiAgentSessionSurvivesRestartAndRecalls(t *testing.T) {
	s, root, sent := mimiAgentFixture(t, nil,
		`{"tool":"read","args":{"path":"README.md"}}`, `{"answer":"first-answer"}`,
		`{"tool":"recall","args":{"turn":1}}`, `{"answer":"second-answer"}`)
	s.opts.DBPath = filepath.Join(t.TempDir(), "engine.sqlite3")
	body := runMimiAgentRequest(s, mimiAgentRequest{Question: "first-question", Root: root}).Body.String()
	store, err := s.aiWorkspaceStore()
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := store.MimiSessions(t.Context(), root)
	if err != nil || len(sessions) != 1 || !strings.Contains(body, sessions[0].ID) {
		t.Fatalf("sessions = %+v, %v; stream = %s", sessions, err, body)
	}
	// A restarted server has only the database.
	s.closeAIWorkspaceStore()

	body = runMimiAgentRequest(s, mimiAgentRequest{Question: "second-question", Root: root, SessionID: sessions[0].ID}).Body.String()
	if !strings.Contains(body, "second-answer") {
		t.Fatalf("stream = %s", body)
	}
	if !strings.Contains((*sent)[2], "first-answer") {
		t.Fatalf("recent turn missing from context: %s", (*sent)[2])
	}
	// The file read in turn one left the context and came back through recall.
	if strings.Contains((*sent)[2], "Falcon project") || !strings.Contains((*sent)[3], "Falcon project") {
		t.Fatal("recall did not restore the old tool result")
	}
	if store, err = s.aiWorkspaceStore(); err != nil {
		t.Fatal(err)
	}
	entries, err := store.MimiEntries(t.Context(), sessions[0].ID)
	if err != nil || len(entries) != 6 {
		t.Fatalf("log = %+v, %v", entries, err)
	}
}

func TestMimiAgentSessionIsBoundToItsFolder(t *testing.T) {
	s, root, sent := mimiAgentFixture(t, nil, `{"answer":"x"}`)
	store, err := s.aiWorkspaceStore()
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateMimiSession(t.Context(), "/another", "other")
	if err != nil {
		t.Fatal(err)
	}
	for id, status := range map[string]int{other.ID: http.StatusConflict, "missing": http.StatusNotFound} {
		if got := runMimiAgentRequest(s, mimiAgentRequest{Question: "q", Root: root, SessionID: id}).Code; got != status {
			t.Fatalf("session %s: status = %d, want %d", id, got, status)
		}
	}
	if len(*sent) != 0 {
		t.Fatal("a rejected request reached the model")
	}
}

func TestMimiSessionCanBeReadBackAndRefusesAParallelRun(t *testing.T) {
	var sessionID string
	var parallel int
	s, root, _ := mimiAgentFixture(t, func(s *Server, call int) {
		if call == 2 { // while the second turn of the session is running
			parallel = runMimiAgentRequest(s, mimiAgentRequest{Question: "again", Root: s.mimiWorkspaceConfig().Root, SessionID: sessionID}).Code
		}
	}, `{"tool":"read","args":{"path":"README.md"}}`, `{"answer":"first"}`, `{"tool":"read","args":{"path":"README.md"}}`, `{"answer":"second"}`)
	s.opts.DBPath = filepath.Join(t.TempDir(), "engine.sqlite3")
	runMimiAgentRequest(s, mimiAgentRequest{Question: "one", Root: root})
	store, err := s.aiWorkspaceStore()
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := store.MimiSessions(t.Context(), root)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("sessions = %+v, %v", sessions, err)
	}
	sessionID = sessions[0].ID
	runMimiAgentRequest(s, mimiAgentRequest{Question: "two", Root: root, SessionID: sessionID})
	if parallel != http.StatusConflict {
		t.Fatalf("parallel run status = %d, want %d", parallel, http.StatusConflict)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/mimi/sessions/"+sessionID, nil)
	request.SetPathValue("id", sessionID)
	response := httptest.NewRecorder()
	s.getMimiSession(response, request)
	var detail mimiSessionDetail
	if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil || response.Code != http.StatusOK {
		t.Fatalf("%d %s %v", response.Code, response.Body.String(), err)
	}
	if len(detail.Turns) != 2 || detail.Turns[1].Answer != "second" || detail.Turns[0].Tools[0] != "read README.md" {
		t.Fatalf("turns = %+v", detail.Turns)
	}
	if strings.Contains(response.Body.String(), "Falcon") {
		t.Fatal("the transcript must not carry tool results")
	}
}

// actingServer runs the fixture behind a real HTTP server, so that approvals
// travel the same way they do from the chat.
func actingServer(t *testing.T, s *Server) *httptest.Server {
	t.Helper()
	s.opts.DBPath = filepath.Join(t.TempDir(), "engine.sqlite3")
	mux := http.NewServeMux()
	mux.HandleFunc("POST /stream", s.streamMimiAgent)
	mux.HandleFunc("POST /approvals/{id}", s.decideMimiApproval)
	mux.HandleFunc("POST /actions/{id}/undo", s.undoMimiChange)
	web := httptest.NewServer(mux)
	t.Cleanup(web.Close)
	return web
}

// drive reads the stream and answers every approval request with decide.
func drive(t *testing.T, web *httptest.Server, input mimiAgentRequest, decide func() bool) []mimiAgentEvent {
	t.Helper()
	payload, _ := json.Marshal(input)
	response, err := http.Post(web.URL+"/stream", "application/json", strings.NewReader(string(payload)))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var events []mimiAgentEvent
	scanner := bufio.NewScanner(response.Body)
	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data: ")
		if !ok {
			continue
		}
		var event mimiAgentEvent
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			t.Fatal(err)
		}
		events = append(events, event)
		if event.Type == "approval" {
			body := fmt.Sprintf(`{"approve":%t}`, decide())
			answered, err := http.Post(web.URL+"/approvals/"+event.ApprovalID, "application/json", strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			answered.Body.Close()
			again, err := http.Post(web.URL+"/approvals/"+event.ApprovalID, "application/json", strings.NewReader(`{"approve":true}`))
			if err != nil || again.StatusCode != http.StatusNotFound {
				t.Fatalf("a request was answered twice: %v %v", again, err)
			}
			again.Body.Close()
		}
	}
	return events
}

const editReply = `{"tool":"edit","args":{"path":"README.md","old":"Falcon","new":"Eagle"}}`

func TestMimiAgentEditsOnlyWhenApprovedAndUndoes(t *testing.T) {
	for _, approve := range []bool{false, true} {
		s, root, _ := mimiAgentFixture(t, nil, editReply, `{"answer":"done"}`)
		web := actingServer(t, s)
		events := drive(t, web, mimiAgentRequest{Question: "rename", Root: root, AllowActions: true}, func() bool { return approve })
		var asked, declined, answered bool
		for _, e := range events {
			asked = asked || e.Type == "approval" && strings.Contains(e.Detail, "+# Eagle project")
			declined = declined || e.Declined
			answered = answered || e.Type == "answer"
		}
		data, _ := os.ReadFile(filepath.Join(root, "README.md"))
		if want := map[bool]string{false: "# Falcon project", true: "# Eagle project"}[approve]; string(data) != want {
			t.Fatalf("approve=%t content = %q", approve, data)
		}
		if !asked || declined == approve || !answered {
			t.Fatalf("approve=%t events = %+v", approve, events)
		}
		if !approve {
			continue
		}
		store, err := s.aiWorkspaceStore()
		if err != nil {
			t.Fatal(err)
		}
		changes, err := store.MimiChanges(t.Context(), root)
		if err != nil || len(changes) != 1 {
			t.Fatalf("changes = %+v, %v", changes, err)
		}
		response, err := http.Post(web.URL+"/actions/"+changes[0].ID+"/undo", "application/json", nil)
		if err != nil || response.StatusCode != http.StatusOK {
			t.Fatalf("undo: %v %v", response, err)
		}
		response.Body.Close()
		if data, _ = os.ReadFile(filepath.Join(root, "README.md")); string(data) != "# Falcon project" {
			t.Fatalf("after undo = %q", data)
		}
	}
}

func TestMimiAgentRevokeVoidsAPendingApproval(t *testing.T) {
	s, root, _ := mimiAgentFixture(t, nil, editReply, `{"answer":"done"}`)
	web := actingServer(t, s)
	events := drive(t, web, mimiAgentRequest{Question: "q", Root: root, AllowActions: true}, func() bool {
		s.revokeMimiWorkspace(httptest.NewRecorder(), httptest.NewRequest(http.MethodDelete, "/api/mimi/workspace", nil))
		return true
	})
	data, _ := os.ReadFile(filepath.Join(root, "README.md"))
	if string(data) != "# Falcon project" || events[len(events)-1].Code != "grant_changed" {
		t.Fatalf("content = %q, events = %+v", data, events)
	}
}

func TestMimiAgentWritesFileByDefaultButRequiresApproval(t *testing.T) {
	s, root, _ := mimiAgentFixture(t, nil,
		`{"tool":"read","args":{"path":"meow.txt"}}`,
		`{"tool":"write","args":{"path":"meow.txt","content":"hello mahdi"}}`,
		`{"answer":"Updated meow.txt to hello mahdi."}`)
	file := filepath.Join(root, "meow.txt")
	if err := os.WriteFile(file, []byte("hello world"), 0o600); err != nil {
		t.Fatal(err)
	}
	events := drive(t, actingServer(t, s), mimiAgentRequest{
		Question: "Open meow.txt and write hello mahdi.", Root: root,
	}, func() bool { return true })

	var read, asked, answered bool
	for _, event := range events {
		read = read || event.Type == "tool" && event.Tool == "read" && !event.Failed
		asked = asked || event.Type == "approval" && strings.Contains(event.Detail, "+hello mahdi")
		answered = answered || event.Type == "answer"
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello mahdi" || !read || !asked || !answered {
		t.Fatalf("content=%q read=%t asked=%t answered=%t events=%+v", data, read, asked, answered, events)
	}
}

func TestMimiAgentProposesFileEditsByDefaultButRequiresApproval(t *testing.T) {
	for _, approve := range []bool{false, true} {
		s, root, _ := mimiAgentFixture(t, nil, editReply, `{"answer":"done"}`)
		events := drive(t, actingServer(t, s), mimiAgentRequest{Question: "rename", Root: root}, func() bool {
			return approve
		})
		var asked, declined, answered bool
		for _, event := range events {
			asked = asked || event.Type == "approval" && strings.Contains(event.Detail, "+# Eagle project")
			declined = declined || event.Declined
			answered = answered || event.Type == "answer"
		}
		data, _ := os.ReadFile(filepath.Join(root, "README.md"))
		want := "# Falcon project"
		if approve {
			want = "# Eagle project"
		}
		if string(data) != want || !asked || declined == approve || !answered {
			t.Fatalf("approve=%t content=%q events=%+v", approve, data, events)
		}
	}
}
