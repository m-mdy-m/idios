package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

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
