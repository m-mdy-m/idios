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
