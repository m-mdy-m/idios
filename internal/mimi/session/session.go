// Package session decides what part of a Mimi session log the model sees. Recent
// turns stay in context; older ones leave it and are read back with recall.
package session

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"idios/internal/domain"
	"idios/internal/mimi/agent"
)

const (
	RecallTool = "recall"

	recentTurns   = 4
	recentBytes   = 6000
	answerPreview = 2000
	indexedTurns  = 20
	indexPreview  = 80
	// pageBytes stays below the agent's tool output limit, header included.
	pageBytes  = 7000
	maxMatches = 20
)

type turn struct {
	number           int
	question, answer string
}

func turns(entries []domain.MimiSessionEntry, before int) []turn {
	var out []turn
	for _, e := range entries {
		if e.Turn >= before {
			continue
		}
		if len(out) == 0 || out[len(out)-1].number != e.Turn {
			out = append(out, turn{number: e.Turn})
		}
		switch e.Kind {
		case domain.MimiEntryQuestion:
			out[len(out)-1].question = e.Content
		case domain.MimiEntryAnswer:
			out[len(out)-1].answer = e.Content
		}
	}
	return out
}

// Context renders the turns before current: the newest ones in full, and one
// short line for each older one.
func Context(entries []domain.MimiSessionEntry, current int) string {
	all := turns(entries, current)
	if len(all) == 0 {
		return ""
	}
	first, size := len(all), 0
	var recent []string
	for i := len(all) - 1; i >= 0 && len(recent) < recentTurns; i-- {
		answer := all[i].answer
		switch {
		case answer == "":
			answer = "(no answer)"
		case len(answer) > answerPreview:
			answer = cut(answer, answerPreview) + fmt.Sprintf(" [truncated; recall turn %d]", all[i].number)
		}
		text := fmt.Sprintf("[turn %d]\nuser: %s\nassistant: %s", all[i].number, cut(all[i].question, answerPreview), answer)
		if size+len(text) > recentBytes {
			break
		}
		size += len(text)
		first = i
		recent = append([]string{text}, recent...)
	}
	var b strings.Builder
	if first > 0 {
		if hidden := first - indexedTurns; hidden > 0 {
			fmt.Fprintf(&b, "(%d earlier turns are not listed; find them with a recall query)\n", hidden)
		}
		b.WriteString("Older turns are not shown. Use recall to read one:\n")
		for _, t := range all[max(0, first-indexedTurns):first] {
			fmt.Fprintf(&b, "turn %d: %s\n", t.number, cut(strings.Join(strings.Fields(t.question), " "), indexPreview))
		}
	}
	if len(recent) > 0 {
		b.WriteString("Recent turns of this session:\n" + strings.Join(recent, "\n"))
	}
	return strings.TrimSpace(b.String())
}

// Tool lets the model read the session log back word for word. load is called on
// every use, so entries written during the current turn are included.
func Tool(current int, load func(context.Context) ([]domain.MimiSessionEntry, error)) agent.Tool {
	return agent.Tool{
		Name: RecallTool,
		Description: fmt.Sprintf(`read this session's log, including results dropped from context. The current turn is %d. `+
			`args: {"turn": 1, "offset": 0} or {"query": "text"}`, current),
		Run: func(ctx context.Context, args map[string]string) (string, error) {
			entries, err := load(ctx)
			if err != nil {
				return "", err
			}
			if query := strings.TrimSpace(args["query"]); query != "" {
				return search(entries, query), nil
			}
			number, err := strconv.Atoi(args["turn"])
			if err != nil {
				return "", errors.New("give a turn number or a query")
			}
			offset, _ := strconv.Atoi(args["offset"])
			return read(entries, number, offset)
		},
	}
}

func read(entries []domain.MimiSessionEntry, number, offset int) (string, error) {
	var b strings.Builder
	for _, e := range entries {
		if e.Turn == number {
			fmt.Fprintf(&b, "%s: %s\n", e.Kind, e.Content)
		}
	}
	text := b.String()
	if text == "" {
		return "", fmt.Errorf("this session has no turn %d", number)
	}
	offset = max(offset, 0)
	if offset >= len(text) {
		return "", fmt.Errorf("turn %d has only %d bytes", number, len(text))
	}
	for offset < len(text) && !utf8.RuneStart(text[offset]) {
		offset++
	}
	page := cut(text[offset:], pageBytes)
	if next := offset + len(page); next < len(text) {
		return page + fmt.Sprintf("\n[more: recall turn %d with offset %d]", number, next), nil
	}
	return page, nil
}

func search(entries []domain.MimiSessionEntry, query string) string {
	needle := strings.ToLower(query)
	var b strings.Builder
	matches := 0
	// Newest first: recent matches are the likelier ones.
	for i := len(entries) - 1; i >= 0 && matches < maxMatches; i-- {
		e := entries[i]
		for _, line := range strings.Split(e.Content, "\n") {
			if strings.Contains(strings.ToLower(line), needle) {
				fmt.Fprintf(&b, "turn %d %s: %s\n", e.Turn, e.Kind, cut(strings.TrimSpace(line), 200))
				matches++
				break
			}
		}
	}
	if matches == 0 {
		return "no matches"
	}
	return b.String()
}

// cut shortens a string to at most limit bytes without splitting a rune.
func cut(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	for limit > 0 && !utf8.RuneStart(value[limit]) {
		limit--
	}
	return value[:limit]
}
