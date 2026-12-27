package cli

import (
	"bytes"
	"io"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"idios/internal/application"

	"idios/internal/storage/sqlite"
	"idios/internal/mimi/agent"
)

type replies struct{ next []string }

func (r *replies) Complete(context.Context, []agent.Message) (string, error) {
	out := r.next[0]
	r.next = r.next[1:]
	return out, nil
}

func TestMimiAsk(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	previous := newMimiModel
	t.Cleanup(func() { newMimiModel = previous })
	newMimiModel = func(mimiOptions) (agent.Model, func(), error) {
		return &replies{[]string{`{"tool":"read","args":{"path":"README.md"}}`, `{"answer":"It says hello."}`}}, func() {}, nil
	}
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"mimi", "ask", dir, "what", "is", "this?"}, &stdout, &stderr, nil)
	if code != 0 || stdout.String() != "It says hello.\n" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestMimiRejectsFlagsAfterDirectory(t *testing.T) {
	previous := newMimiModel
	called := false
	newMimiModel = func(mimiOptions) (agent.Model, func(), error) {
		called = true
		return nil, func() {}, nil
	}
	defer func() { newMimiModel = previous }()
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"mimi", "ask", t.TempDir(), "question", "--allow-cloud"}, &stdout, &stderr, nil)
	if code != 2 || called {
		t.Fatalf("code=%d model_called=%v stdout=%q stderr=%q", code, called, stdout.String(), stderr.String())
	}
	if !bytes.Contains(stderr.Bytes(), []byte("options must appear before DIR")) {
		t.Fatalf("missing flag-order explanation: %q", stderr.String())
	}
}

func TestTerminalSafe(t *testing.T) {
	got := terminalSafe("a\x1b]52;c;eA==\x07\r\u202eb\n\tسلام\u200cدنیا")
	want := "a]52;c;eA==b\n\tسلام\u200cدنیا"
	if got != want {
		t.Fatalf("terminalSafe = %q, want %q", got, want)
	}
}

type recorder struct {
	replies
	seen []string
}

func (r *recorder) Complete(ctx context.Context, messages []agent.Message) (string, error) {
	var all strings.Builder
	for _, m := range messages {
		all.WriteString(m.Content + "\n")
	}
	r.seen = append(r.seen, all.String())
	return r.replies.Complete(ctx, messages)
}

func TestMimiLearnAskStaleForget(t *testing.T) {
	config := t.TempDir()
	t.Setenv("IDIOS_CONFIG", filepath.Join(config, "config.toml"))
	dir := t.TempDir()
	readme := filepath.Join(dir, "README.md")
	if err := os.WriteFile(readme, []byte("Talken is a phone."), 0o600); err != nil {
		t.Fatal(err)
	}
	previous := newMimiModel
	t.Cleanup(func() { newMimiModel = previous })
	var model *recorder
	newMimiModel = func(mimiOptions) (agent.Model, func(), error) { return model, func() {}, nil }
	run := func(script []string, args ...string) (string, string) {
		t.Helper()
		model = &recorder{replies: replies{script}}
		var stdout, stderr bytes.Buffer
		if code := Run(context.Background(), append([]string{"mimi"}, args...), &stdout, &stderr, nil); code != 0 {
			t.Fatalf("%v: code=%d stderr=%q", args, code, stderr.String())
		}
		return stdout.String(), stderr.String()
	}

	out, _ := run([]string{`{"tool":"read","args":{"path":"README.md"}}`, `{"answer":"NOTE: a phone (README.md)"}`}, "learn", dir)
	if !strings.Contains(out, "from 1 sources") {
		t.Fatalf("learn output = %q", out)
	}
	if out, _ = run(nil, "knowledge"); !strings.Contains(out, "current") {
		t.Fatalf("knowledge = %q", out)
	}
	// Current notes are in context and can answer without a tool call.
	out, _ = run([]string{`{"answer":"A phone."}`}, "ask", dir, "what?")
	if out != "A phone.\n" || !strings.Contains(model.seen[0], "NOTE: a phone") {
		t.Fatalf("ask = %q, context = %q", out, model.seen[0])
	}
	if err := os.WriteFile(readme, []byte("Talken is a radio."), 0o600); err != nil {
		t.Fatal(err)
	}
	// Stale notes require reading the files again.
	out, progress := run([]string{`{"answer":"A phone."}`, `{"tool":"read","args":{"path":"README.md"}}`, `{"answer":"A radio."}`}, "ask", dir, "what?")
	if out != "A radio.\n" || !strings.Contains(progress, "stale, changed: README.md") {
		t.Fatalf("stale ask = %q, progress = %q", out, progress)
	}
	if out, _ = run(nil, "knowledge", dir); !strings.Contains(out, "stale (1 changed)") {
		t.Fatalf("knowledge DIR = %q", out)
	}
	run(nil, "forget", dir)
	if out, _ = run(nil, "knowledge"); !strings.Contains(out, "not learned") {
		t.Fatalf("after forget = %q", out)
	}

func TestMimiSessionsOnTheCommandLine(t *testing.T) {
	t.Setenv("IDIOS_CONFIG", filepath.Join(t.TempDir(), "config.toml"))
	db := filepath.Join(t.TempDir(), "engine.sqlite3")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("Falcon"), 0o600); err != nil {
		t.Fatal(err)
	}
	previous := newMimiModel
	t.Cleanup(func() { newMimiModel = previous })
	var model *recorder
	newMimiModel = func(mimiOptions) (agent.Model, func(), error) { return model, func() {}, nil }
	factory := func(path string) (*application.Service, io.Closer, error) {
		store, err := sqlite.OpenStore(path)
		if err != nil {
			return nil, nil, err
		}
		return application.New(store), store, nil
	}
	run := func(script []string, args ...string) (string, string) {
		t.Helper()
		model = &recorder{replies: replies{script}}
		var stdout, stderr bytes.Buffer
		if code := Run(context.Background(), append([]string{"--db", db, "mimi"}, args...), &stdout, &stderr, factory); code != 0 {
			t.Fatalf("%v: code=%d stderr=%q", args, code, stderr.String())
		}
		return stdout.String(), stderr.String()
	}
	read := `{"tool":"read","args":{"path":"README.md"}}`
	run([]string{read, `{"answer":"first-answer"}`}, "ask", "--session", "new", dir, "first-question")
	run([]string{read, `{"answer":"second-answer"}`}, "ask", "--session", "last", dir, "second-question")
	if !strings.Contains(model.seen[0], "first-answer") {
		t.Fatalf("the earlier turn is missing from context: %s", model.seen[0])
	}
	list, _ := run(nil, "sessions", dir)
	id, _, ok := strings.Cut(list, "  ")
	if !ok || strings.Count(list, "\n") != 1 {
		t.Fatalf("sessions = %q", list)
	}
	shown, _ := run(nil, "sessions", "show", id)
	for _, want := range []string{"first-question", "first-answer", "second-answer", "· read README.md"} {
		if !strings.Contains(shown, want) {
			t.Fatalf("show lacks %q: %s", want, shown)
		}
	}
	run(nil, "sessions", "delete", id)
	if list, _ = run(nil, "sessions", dir); !strings.Contains(list, "No saved sessions") {
		t.Fatalf("after delete = %q", list)
	}
}

func TestMimiActAsksOnTheTerminal(t *testing.T) {
	t.Setenv("IDIOS_CONFIG", filepath.Join(t.TempDir(), "config.toml"))
	db := filepath.Join(t.TempDir(), "engine.sqlite3")
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	previousModel, previousTerminal := newMimiModel, mimiTerminal
	t.Cleanup(func() { newMimiModel, mimiTerminal = previousModel, previousTerminal })
	newMimiModel = func(mimiOptions) (agent.Model, func(), error) {
		return &replies{[]string{`{"tool":"edit","args":{"path":"a.txt","old":"old","new":"new"}}`, `{"answer":"ok"}`}}, func() {}, nil
	}
	factory := func(path string) (*application.Service, io.Closer, error) {
		store, err := sqlite.OpenStore(path)
		if err != nil {
			return nil, nil, err
		}
		return application.New(store), store, nil
	}
	run := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := Run(context.Background(), append([]string{"--db", db, "mimi"}, args...), &stdout, &stderr, factory)
		return code, stdout.String(), stderr.String()
	}
	content := func() string { data, _ := os.ReadFile(file); return string(data) }

	mimiTerminal = func() (io.Reader, bool) { return strings.NewReader("y\n"), false }
	if code, _, errOut := run("ask", "--act", dir, "q"); code != 1 || content() != "old" || !strings.Contains(errOut, "interactive terminal") {
		t.Fatalf("piped approval: %d %q", code, errOut)
	}
	for _, input := range []string{"\n", ""} {
		mimiTerminal = func() (io.Reader, bool) { return strings.NewReader(input), true }
		if code, _, errOut := run("ask", "--act", dir, "q"); code != 0 || content() != "old" || !strings.Contains(errOut, "declined") {
			t.Fatalf("input %q: %d %q", input, code, errOut)
		}
	}
	mimiTerminal = func() (io.Reader, bool) { return strings.NewReader("y\n"), true }
	if code, _, errOut := run("ask", "--act", dir, "q"); code != 0 || content() != "new" || !strings.Contains(errOut, "+new") {
		t.Fatalf("approved: %d %q", code, errOut)
	}
	_, list, _ := run("actions", dir)
	id, _, _ := strings.Cut(list, "  ")
	if code, _, errOut := run("undo", id); code != 0 || content() != "old" {
		t.Fatalf("undo: %d %q", code, errOut)
	}
}
}
