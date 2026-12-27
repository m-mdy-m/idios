//go:build unix

package action

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"idios/internal/domain"
	"idios/internal/mimi/agent"
	"idios/internal/mimi/workspace"
	"idios/internal/ports"
	"idios/internal/storage/sqlite"
)

type fixture struct {
	dir      string
	store    *sqlite.Store
	executor *Executor
	access   Access
	asked    []Request
	answer   func(Request) bool
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	store, err := sqlite.OpenStore(filepath.Join(t.TempDir(), "db.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	dir := t.TempDir()
	root, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	f := &fixture{dir: root.Path(), store: store, answer: func(Request) bool { return true }}
	f.access = func(op func(*workspace.Root) error) error { return op(root) }
	f.executor = &Executor{Access: f.access, Store: store, Approve: func(_ context.Context, r Request) (bool, error) {
		f.asked = append(f.asked, r)
		return f.answer(r), nil
	}}
	return f
}

func (f *fixture) call(t *testing.T, name string, args map[string]string) (string, error) {
	t.Helper()
	for _, tool := range f.executor.Tools() {
		if tool.Name == name {
			return tool.Run(context.Background(), args)
		}
	}
	t.Fatalf("no tool %s", name)
	return "", nil
}

func (f *fixture) put(t *testing.T, name, content string, mode os.FileMode) {
	t.Helper()
	path := filepath.Join(f.dir, name)
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) content(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (f *fixture) events(t *testing.T) string {
	t.Helper()
	audit, err := f.store.ListAIAgentCapabilityAudit(context.Background(), "mimi", 100)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for i := len(audit) - 1; i >= 0; i-- {
		out = append(out, audit[i].Event)
	}
	return strings.Join(out, " ")
}

func TestEditIsReviewedAuditedAndUndone(t *testing.T) {
	f := newFixture(t)
	f.put(t, "run.sh", "one\r\ntwo\r\nthree\r\n", 0o755)
	out, err := f.call(t, "edit", map[string]string{"path": "run.sh", "old": "one\ntwo", "new": "one\n2"})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.content(t, "run.sh"); got != "one\r\n2\r\nthree\r\n" {
		t.Fatalf("content = %q", got)
	}
	if info, _ := os.Stat(filepath.Join(f.dir, "run.sh")); info.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %v", info.Mode())
	}
	if diff := f.asked[0].Detail; !strings.Contains(diff, "-two\n+2\n") {
		t.Fatalf("diff = %q", diff)
	}
	changes, err := f.store.MimiChanges(context.Background(), f.dir)
	if err != nil || len(changes) != 1 || changes[0].Status != domain.MimiChangeApplied || !strings.Contains(out, changes[0].ID) {
		t.Fatalf("changes = %+v, %v", changes, err)
	}
	if _, err := Undo(context.Background(), f.access, f.store, changes[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := f.content(t, "run.sh"); got != "one\r\ntwo\r\nthree\r\n" {
		t.Fatalf("after undo = %q", got)
	}
	if _, err := Undo(context.Background(), f.access, f.store, changes[0].ID); !errors.Is(err, ErrCannotUndo) {
		t.Fatalf("second undo = %v", err)
	}
	want := "action.requested action.approved action.executed action.undo_requested action.undone"
	if got := f.events(t); got != want {
		t.Fatalf("audit = %s", got)
	}
}

func TestUndoRemovesACreatedFileButNeverLaterWork(t *testing.T) {
	f := newFixture(t)
	if _, err := f.call(t, "write", map[string]string{"path": "new.md", "content": "hello\n"}); err != nil {
		t.Fatal(err)
	}
	changes, _ := f.store.MimiChanges(context.Background(), f.dir)
	f.put(t, "new.md", "my own edit\n", 0o644)
	if _, err := Undo(context.Background(), f.access, f.store, changes[0].ID); !errors.Is(err, ErrCannotUndo) || f.content(t, "new.md") != "my own edit\n" {
		t.Fatalf("undo over later work = %v", err)
	}
	f.put(t, "new.md", "hello\n", 0o644)
	if _, err := Undo(context.Background(), f.access, f.store, changes[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "new.md")); !os.IsNotExist(err) {
		t.Fatalf("created file still exists: %v", err)
	}
}

func TestNothingChangesWithoutAYes(t *testing.T) {
	f := newFixture(t)
	f.put(t, "a.txt", "a", 0o644)
	f.answer = func(Request) bool { return false }
	args := map[string]string{"path": "a.txt", "old": "a", "new": "b"}
	for range 2 {
		if _, err := f.call(t, "edit", args); !errors.Is(err, agent.ErrDeclined) {
			t.Fatalf("err = %v", err)
		}
	}
	if _, err := f.call(t, "run", map[string]string{"command": "touch ran"}); !errors.Is(err, agent.ErrDeclined) {
		t.Fatalf("run err = %v", err)
	}
	f.executor.Approve = nil // no one to ask means no
	if _, err := f.call(t, "write", map[string]string{"path": "b.txt", "content": "b"}); !errors.Is(err, agent.ErrDeclined) {
		t.Fatalf("write err = %v", err)
	}
	if len(f.asked) != 2 {
		t.Fatalf("a declined action must not be asked again: %d requests", len(f.asked))
	}
	entries, _ := os.ReadDir(f.dir)
	if f.content(t, "a.txt") != "a" || len(entries) != 1 {
		t.Fatal("something changed without approval")
	}
}

func TestEditRefusesAFileChangedDuringReview(t *testing.T) {
	f := newFixture(t)
	f.put(t, "a.txt", "before", 0o644)
	f.answer = func(Request) bool { f.put(t, "a.txt", "changed by someone", 0o644); return true }
	_, err := f.call(t, "edit", map[string]string{"path": "a.txt", "old": "before", "new": "after"})
	if !errors.Is(err, workspace.ErrChanged) || f.content(t, "a.txt") != "changed by someone" {
		t.Fatalf("err = %v", err)
	}
	changes, _ := f.store.MimiChanges(context.Background(), f.dir)
	if len(changes) != 1 || changes[0].Status != domain.MimiChangeFailed {
		t.Fatalf("changes = %+v", changes)
	}
	entries, _ := os.ReadDir(f.dir)
	if len(entries) != 1 {
		t.Fatalf("a temporary file was left: %v", entries)
	}
}

func TestWritesStayInsideTheAllowedFiles(t *testing.T) {
	f := newFixture(t)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("safe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(f.dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(f.dir, "linkdir")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../x.txt", outside, ".env", ".git/config", "secrets/a.txt", "key.pem", "tool.exe", "notes.rtf", "link.txt", "linkdir/outside.txt", "missing/a.txt"} {
		if _, err := f.call(t, "write", map[string]string{"path": path, "content": "owned"}); err == nil {
			t.Fatalf("write %q was allowed", path)
		}
	}
	if data, _ := os.ReadFile(outside); string(data) != "safe" || len(f.asked) != 0 {
		t.Fatalf("outside = %q, asked %d", data, len(f.asked))
	}
}

func TestReviewShowsHiddenCharactersAndRefusesHugeChanges(t *testing.T) {
	f := newFixture(t)
	if _, err := f.call(t, "write", map[string]string{"path": "a.txt", "content": "x\u202e\x1b[2Jy می\u200cشود"}); err != nil {
		t.Fatal(err)
	}
	detail := f.asked[0].Detail
	if !strings.Contains(detail, `x\u{202E}\u{001B}[2Jy`) || !strings.Contains(detail, "می\u200cشود") {
		t.Fatalf("detail = %q", detail)
	}
	_, err := f.call(t, "write", map[string]string{"path": "big.txt", "content": strings.Repeat("line\n", 20000)})
	if err == nil || len(f.asked) != 1 {
		t.Fatalf("a change too large to review was offered: %v", err)
	}
}

func TestSplitCommandHasNoShell(t *testing.T) {
	got, err := splitCommand(`git commit -m "a \"b\" | c" 'd e' C:\tmp ""`)
	want := []string{"git", "commit", "-m", `a "b" | c`, "d e", `C:\tmp`, ""}
	if err != nil || strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("got %q, %v", got, err)
	}
	for _, bad := range []string{"", "a && b", "a; b", "a | b", "a > f", "echo $HOME", "echo `id`", "a\nb", "a\u202eb", `a "open`} {
		if _, err := splitCommand(bad); err == nil {
			t.Fatalf("%q was accepted", bad)
		}
	}
}

func TestRunReportsOutputWithoutSecrets(t *testing.T) {
	f := newFixture(t)
	t.Setenv("MIMI_TEST_TOKEN", "do-not-pass")
	f.put(t, "s.sh", "#!/bin/sh\npwd\necho token=$MIMI_TEST_TOKEN.\nexit 3\n", 0o755)
	out, err := f.call(t, "run", map[string]string{"command": "./s.sh"})
	if err != nil || !strings.HasPrefix(out, "exit status 3\n") || !strings.Contains(out, f.dir) || !strings.Contains(out, "token=.") {
		t.Fatalf("out = %q, %v", out, err)
	}
	if got := f.events(t); got != "action.requested action.approved action.executed" {
		t.Fatalf("audit = %s", got)
	}
}

func TestRunStopsTheWholeProcessTreeOnTimeout(t *testing.T) {
	f := newFixture(t)
	f.put(t, "s.sh", "#!/bin/sh\n(sleep 3; touch late) &\nsleep 30\n", 0o755)
	start := time.Now()
	out, err := f.call(t, "run", map[string]string{"command": "./s.sh", "timeout": "1"})
	if err != nil || !strings.Contains(out, "timeout") || time.Since(start) > 10*time.Second {
		t.Fatalf("out = %q, %v after %s", out, err, time.Since(start))
	}
	time.Sleep(3 * time.Second)
	if _, err := os.Stat(filepath.Join(f.dir, "late")); !os.IsNotExist(err) {
		t.Fatal("a child outlived the timeout")
	}
}

func TestRunOutputKeepsTheEnd(t *testing.T) {
	var b bounded
	_, _ = b.Write([]byte("start" + strings.Repeat("x", 50000)))
	_, _ = b.Write([]byte("the-failure"))
	if out := b.String(); !strings.HasPrefix(out, "start") || !strings.HasSuffix(out, "the-failure") || len(out) > 7000 {
		t.Fatalf("len = %d", len(out))
	}
}

func TestNoAuditNoAction(t *testing.T) {
	f := newFixture(t)
	_ = f.store.Close()
	if _, err := f.call(t, "run", map[string]string{"command": "touch ran"}); err == nil {
		t.Fatal("ran without an audit")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "ran")); !os.IsNotExist(err) || len(f.asked) != 0 {
		t.Fatal("something happened without an audit")
	}
}

type failOutcomeAudit struct {
	ports.MimiStore
	calls int
}

func (s *failOutcomeAudit) AuditMimiAction(ctx context.Context, capability, resource, event, decision, reason string) error {
	s.calls++
	if s.calls == 3 {
		return errors.New("simulated outcome audit failure")
	}
	return s.MimiStore.AuditMimiAction(ctx, capability, resource, event, decision, reason)
}

func TestRunReportsAnOutcomeAuditFailure(t *testing.T) {
	f := newFixture(t)
	f.executor.Store = &failOutcomeAudit{MimiStore: f.store}
	out, err := f.call(t, "run", map[string]string{"command": "touch ran"})
	if err == nil || !strings.Contains(err.Error(), "record command outcome") {
		t.Fatalf("outcome audit error was hidden: output=%q err=%v", out, err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "ran")); err != nil {
		t.Fatalf("approved command did not run: %v", err)
	}
}
