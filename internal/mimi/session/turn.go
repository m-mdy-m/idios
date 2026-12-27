package session

import (
	"context"
	"strings"
	"sync"

	"idios/internal/domain"
	"idios/internal/mimi/agent"
	"idios/internal/ports"
)

const (
	maxLogBytes   = 64 * 1024
	maxTitleRunes = 72
)

// Turn writes one question and everything that followed it to a session log.
// Both the CLI and the server run their turns through it.
type Turn struct {
	Session domain.MimiSession
	Number  int
	store   ports.MimiStore
	// ctx outlives the caller's cancellation: the log must record how a run ended.
	ctx     context.Context
	err     error
	mu      sync.RWMutex
	entries []domain.MimiSessionEntry
	loaded  bool
}

// Begin records the question. A zero session starts a new one about directory.
func Begin(ctx context.Context, store ports.MimiStore, s domain.MimiSession, directory, question string) (*Turn, error) {
	var err error
	if s.ID == "" {
		if s, err = store.CreateMimiSession(ctx, directory, Title(question)); err != nil {
			return nil, err
		}
	}
	number, err := store.AppendMimiEntry(ctx, s.ID, domain.MimiEntryQuestion, 0, question)
	if err != nil {
		return nil, err
	}
	return &Turn{Session: s, Number: number, store: store, ctx: context.WithoutCancel(ctx)}, nil
}

// Record appends one entry. The first failure is kept and returned by Err.
func (t *Turn) Record(kind, content string) {
	if len(content) > maxLogBytes {
		content = strings.ToValidUTF8(content[:maxLogBytes], "") + "\n[truncated]"
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, err := t.store.AppendMimiEntry(t.ctx, t.Session.ID, kind, t.Number, content); err != nil {
		if t.err == nil {
			t.err = err
		}
		return
	}
	if t.loaded {
		t.entries = append(t.entries, domain.MimiSessionEntry{
			Turn: t.Number, Kind: kind, Content: content, CreatedAt: domain.Now(),
		})
	}
}

// Err reports that the log has a gap, so the run must stop.
func (t *Turn) Err() error {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.err
}

// Event records a tool call.
func (t *Turn) Event(e agent.Event) {
	content := e.Result
	if e.Err != nil {
		content = "failed: " + e.Err.Error()
	}
	if e.Tool == RecallTool {
		content = "" // recalled text is already in the log; record only the call
	}
	t.Record(domain.MimiEntryTool, strings.TrimSpace(e.Tool+" "+Target(e)+"\n"+content))
}

// Context returns the earlier turns the model should see and the recall tool.
// guard is checked before every read of the log; it may be nil.
func (t *Turn) Context(ctx context.Context, guard func() error) (string, agent.Tool, error) {
	if guard != nil {
		if err := guard(); err != nil {
			return "", agent.Tool{}, err
		}
	}
	entries, err := t.store.MimiEntries(ctx, t.Session.ID)
	if err != nil {
		return "", agent.Tool{}, err
	}
	t.mu.Lock()
	t.entries = append([]domain.MimiSessionEntry(nil), entries...)
	t.loaded = true
	t.mu.Unlock()
	load := func(context.Context) ([]domain.MimiSessionEntry, error) {
		if guard != nil {
			if err := guard(); err != nil {
				return nil, err
			}
		}
		t.mu.RLock()
		defer t.mu.RUnlock()
		return append([]domain.MimiSessionEntry(nil), t.entries...), nil
	}
	return Context(entries, t.Number), Tool(t.Number, load), nil
}

// Target names what a tool call acted on, for logs and activity lists.
func Target(e agent.Event) string {
	switch {
	case e.Tool == RecallTool:
		return strings.TrimSpace(e.Args["turn"] + " " + e.Args["query"])
	case e.Args["command"] != "":
		return e.Args["command"]
	default:
		return e.Args["path"] + e.Args["query"]
	}
}

// Title names a session after its first question.
func Title(question string) string {
	title := []rune(strings.Join(strings.Fields(question), " "))
	if len(title) > maxTitleRunes {
		title = append(title[:maxTitleRunes-1], '…')
	}
	return string(title)
}

// TranscriptTurn is one turn as a person reads it back.
type TranscriptTurn struct {
	Turn     int      `json:"turn"`
	Question string   `json:"question"`
	Answer   string   `json:"answer,omitempty"`
	Error    string   `json:"error,omitempty"`
	Tools    []string `json:"tools,omitempty"`
}

// Transcript groups a log by turn. Tool results are left out: only the call is kept.
func Transcript(entries []domain.MimiSessionEntry) []TranscriptTurn {
	out := []TranscriptTurn{}
	for _, e := range entries {
		if len(out) == 0 || out[len(out)-1].Turn != e.Turn {
			out = append(out, TranscriptTurn{Turn: e.Turn})
		}
		t := &out[len(out)-1]
		switch e.Kind {
		case domain.MimiEntryQuestion:
			t.Question = e.Content
		case domain.MimiEntryAnswer:
			t.Answer = e.Content
		case domain.MimiEntryError:
			t.Error = e.Content
		case domain.MimiEntryTool:
			call, _, _ := strings.Cut(e.Content, "\n")
			t.Tools = append(t.Tools, call)
		}
	}
	return out
}
