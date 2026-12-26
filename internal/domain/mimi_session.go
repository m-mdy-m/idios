package domain

import "time"

// MimiSession is one durable conversation about one folder.
type MimiSession struct {
	ID        string    `json:"id"`
	Directory string    `json:"directory"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Kinds of entry in a Mimi session log.
const (
	MimiEntryQuestion = "question"
	MimiEntryTool     = "tool"
	MimiEntryAnswer   = "answer"
	MimiEntryError    = "error"
)

// MimiSessionEntry is one immutable line of a session log. A turn starts with a
// question and holds everything that followed it.
type MimiSessionEntry struct {
	Turn      int       `json:"turn"`
	Kind      string    `json:"kind"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}
