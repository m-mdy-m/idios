// Package engine defines the stable contract between Mimi sessions and an agent runtime.
package engine

import "context"

type SessionSpec struct {
	ID                      string
	WorkspaceGrantID        string
	WorkspaceBrokerEndpoint string
	WorkspaceBrokerToken    string
	ModelProxyEndpoint      string
	ModelProxyToken         string
	ProviderID              string
	ModelID                 string
	PrivateHome             string
	StorePath               string
}

type Frame struct {
	Type      string
	SessionID string
	Cursor    int64
	Raw       []byte
}

type Session interface {
	ID() string
	StartTurn(ctx context.Context, prompt string) error
	CancelTurn(ctx context.Context, turnID string, retract bool) error
	Frames() <-chan Frame
	Errors() <-chan error
	Close() error
}

type Engine interface {
	OpenSession(ctx context.Context, spec SessionSpec) (Session, error)
}
