package domain

import "time"

// States of a file change Mimi made after the user approved it.
const (
	// MimiChangePending is saved before the file is written, so a crash in
	// between still leaves the undo data.
	MimiChangePending = "pending"
	MimiChangeApplied = "applied"
	MimiChangeFailed  = "failed"
	MimiChangeUndone  = "undone"
)

// MimiChange is what is needed to undo one approved file change.
type MimiChange struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id,omitempty"`
	Directory string `json:"directory"`
	Path      string `json:"path"`
	// Existed is false when the change created the file.
	Existed   bool      `json:"existed"`
	Before    string    `json:"-"`
	AfterHash string    `json:"-"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
