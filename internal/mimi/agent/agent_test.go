package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"idios/internal/mimi/workspace"
)

type scripted struct {
	replies []string
	seen    [][]Message
}

func (s *scripted) Complete(_ context.Context, m []Message) (string, error) {
	s.seen = append(s.seen, m)
	r := s.replies[0]
	if len(s.replies) > 1 {
		s.replies = s.replies[1:]
	}
	return r, nil
}

func (s *scripted) last() string { m := s.seen[len(s.seen)-1]; return m[len(m)-1].Content }

func testRoot(t *testing.T) *workspace.Root {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "project")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		filepath.Join(dir, "README.md"):   "Talken is a minimal phone.",
		filepath.Join(dir, ".env"):        "TOKEN=hidden-value",
		filepath.Join(base, "secret.txt"): "outside-value",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

func TestRunReadsThenAnswers(t *testing.T) {
	model := &scripted{replies: []string{
		"```json\n{\"tool\":\"read\",\"args\":{\"path\":\"README.md\"}}\n```",
		`{"answer":"A minimal phone."}`,
	}}
	a := &Agent{Model: model, Tools: WorkspaceTools(testRoot(t))}
	got, err := a.Run(context.Background(), "what is this?", "")
	if err != nil || got != "A minimal phone." {
		t.Fatalf("Run = %q, %v", got, err)
	}
	if !strings.Contains(model.last(), "Talken is a minimal phone.") {
		t.Fatalf("tool result not returned to model: %q", model.last())
	}
}

func TestToolsStayInsideTheDirectory(t *testing.T) {
	for _, path := range []string{"../secret.txt", ".env"} {
		model := &scripted{replies: []string{`{"tool":"read","args":{"path":"` + path + `"}}`, `{"answer":"done"}`}}
		a := &Agent{Model: model, Tools: WorkspaceTools(testRoot(t))}
		if _, err := a.Run(context.Background(), "read", ""); err != nil {
			t.Fatal(err)
		}
		if got := model.last(); !strings.HasPrefix(got, "Tool error:") || strings.Contains(got, "-value") {
			t.Fatalf("%s leaked or did not fail: %q", path, got)
		}
	}
}

func TestRequireToolAndStepLimit(t *testing.T) {
	model := &scripted{replies: []string{`{"answer":"guess"}`}}
	a := &Agent{Model: model, Tools: WorkspaceTools(testRoot(t)), MaxSteps: 3, RequireTool: true}
	if _, err := a.Run(context.Background(), "learn", ""); !errors.Is(err, ErrStepLimit) {
		t.Fatalf("err = %v, want step limit", err)
	}
}

func TestTrimKeepsPairsWithinLimit(t *testing.T) {
	var history []Message
	for range 100 {
		history = trim(append(history, Message{"assistant", "a"}, Message{"user", strings.Repeat("x", 4000)}), maxHistoryBytes)
	}
	if len(history)%2 != 0 || len(history) > maxMessages || history[0].Role != "assistant" {
		t.Fatalf("history len = %d", len(history))
	}
}

func TestRequireToolRejectsPlainTextBeforeInspection(t *testing.T) {
	model := &scripted{replies: []string{
		"I already know the answer.",
		`{"tool":"read","args":{"path":"README.md"}}`,
		`{"answer":"A minimal phone."}`,
	}}
	a := &Agent{Model: model, Tools: WorkspaceTools(testRoot(t)), MaxSteps: 4, RequireTool: true}
	got, err := a.Run(context.Background(), "what is this?", "")
	if err != nil || got != "A minimal phone." {
		t.Fatalf("Run = %q, %v", got, err)
	}
	if len(model.seen) < 2 || model.seen[1][len(model.seen[1])-1].Content != "Inspect the files with a tool before answering." {
		t.Fatal("plain-text response bypassed the required inspection step")
	}
}

type cancelingModel struct {
	cancel context.CancelFunc
}

func (m cancelingModel) Complete(context.Context, []Message) (string, error) {
	m.cancel()
	return `{"tool":"read","args":{"path":"README.md"}}`, nil
}

func TestRunDoesNotExecuteToolAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	toolCalled := false
	a := &Agent{
		Model: cancelingModel{cancel: cancel},
		Tools: []Tool{{Name: "read", Run: func(context.Context, map[string]string) (string, error) {
			toolCalled = true
			return "should not run", nil
		}}},
	}
	if _, err := a.Run(ctx, "read the project", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error = %v, want context.Canceled", err)
	}
	if toolCalled {
		t.Fatal("agent executed a tool after its context was canceled")
	}
}

func TestToolOutputIsBoundedBeforeHistory(t *testing.T) {
	model := &scripted{replies: []string{
		`{"tool":"huge","args":{}}`,
		`{"answer":"done"}`,
	}}
	a := &Agent{
		Model: model,
		Tools: []Tool{{Name: "huge", Run: func(context.Context, map[string]string) (string, error) {
			return strings.Repeat("x", maxToolOutput+100), nil
		}}},
	}
	if _, err := a.Run(context.Background(), "inspect", ""); err != nil {
		t.Fatal(err)
	}
	last := model.seen[1][len(model.seen[1])-1].Content
	if !strings.Contains(last, "[truncated]") || len(last) > maxToolOutput+100 {
		t.Fatalf("tool output was not bounded in history: len=%d", len(last))
	}
}

func TestStringArgs(t *testing.T) {
	got := stringArgs(map[string]any{"line": float64(1000000), "path": nil})
	if got["line"] != "1000000" {
		t.Fatalf("line = %q", got["line"])
	}
	if _, ok := got["path"]; ok {
		t.Fatalf("null argument kept: %q", got["path"])
	}
}

func TestLongRunStaysWithinRuntimeMessageLimit(t *testing.T) {
	model := &scripted{replies: []string{`{"tool":"list","args":{}}`}}
	a := &Agent{Model: model, Tools: WorkspaceTools(testRoot(t)), MaxSteps: 30}
	if _, err := a.Run(context.Background(), "loop", "notes"); !errors.Is(err, ErrStepLimit) {
		t.Fatalf("err = %v", err)
	}
	for step, messages := range model.seen {
		if len(messages) > 40 {
			t.Fatalf("step %d sent %d messages", step+1, len(messages))
		}
	}
}

func TestAgentSaysWhenItDroppedEarlierCalls(t *testing.T) {
	model := &capture{replies: []string{`{"tool":"big","args":{}}`, `{"tool":"big","args":{}}`, `{"answer":"ok"}`}}
	a := &Agent{Model: model, HistoryBytes: 6000, Tools: []Tool{{Name: "big", Run: func(context.Context, map[string]string) (string, error) {
		return strings.Repeat("x", 5000), nil
	}}}}
	if _, err := a.Run(context.Background(), "t", ""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(model.systems[0], "dropped") || !strings.Contains(model.systems[2], "dropped") {
		t.Fatalf("notice: first=%q last=%q", model.systems[0], model.systems[2])
	}
}

type capture struct {
	replies, systems []string
}

func (c *capture) Complete(_ context.Context, messages []Message) (string, error) {
	c.systems = append(c.systems, messages[0].Content)
	out := c.replies[0]
	c.replies = c.replies[1:]
	return out, nil
}

func TestRunDoesNotRepeatARefusedCall(t *testing.T) {
	read := `{"tool":"read","args":{"path":".env"}}`
	model := &scripted{replies: []string{read, read, `{"answer":"I could not read it."}`}}
	events := 0
	a := &Agent{Model: model, Tools: WorkspaceTools(testRoot(t)), OnEvent: func(Event) { events++ }}
	if _, err := a.Run(context.Background(), "read", ""); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("tool ran %d times, want 1", events)
	}
	if got := model.last(); !strings.Contains(got, "already made this exact call") {
		t.Fatalf("model was not told to stop repeating: %q", got)
	}
}

func TestUnknownToolStopsWithoutAnotherProviderCall(t *testing.T) {
	model := &scripted{replies: []string{
		`{"tool":"write_file","args":{"path":"README.md","content":"changed"}}`,
		`{"answer":"done"}`,
	}}
	events := 0
	a := &Agent{Model: model, Tools: WorkspaceTools(testRoot(t)), OnEvent: func(Event) { events++ }}
	_, err := a.Run(context.Background(), "change the file", "")
	if !errors.Is(err, ErrUnknownTool) {
		t.Fatalf("err = %v, want ErrUnknownTool", err)
	}
	if events != 1 || len(model.replies) != 1 {
		t.Fatalf("unknown tool triggered another model call: events=%d remaining replies=%d", events, len(model.replies))
	}
	if !strings.Contains(err.Error(), "available tools: list, read, search") {
		t.Fatalf("error does not explain the available tools: %v", err)
	}
}
