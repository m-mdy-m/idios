package agent

import (
	"os"
	"strconv"
	"strings"
)

const (
	// DefaultContextTokens is the context window Mimi asks a local runtime for.
	// Runtime defaults are often far smaller, and an overflowing request loses its
	// oldest text, including the system prompt, without any error.
	DefaultContextTokens = 16384
	minContextTokens     = 4096
	maxContextTokens     = 131072
	// ContextTokensEnv overrides DefaultContextTokens for small or large machines.
	ContextTokensEnv = "IDIOS_MIMI_CONTEXT_TOKENS"
)

// ContextTokens is the configured context window.
func ContextTokens() int {
	value, err := strconv.Atoi(strings.TrimSpace(os.Getenv(ContextTokensEnv)))
	if err != nil {
		return DefaultContextTokens
	}
	return min(max(value, minContextTokens), maxContextTokens)
}

// HistoryBytes is the share of a context window left for the calls and results
// of a run, after the system prompt, notes, session context and the reply.
func HistoryBytes(contextTokens int) int {
	return min(max((contextTokens-4096)*2, 6000), maxHistoryBytes)
}
