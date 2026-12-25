// Package nodecode adapts Nodecode's documented line-delimited RPC protocol.
// Every process must be started by an OS-backed SandboxLauncher; there is no
// direct exec.Command implementation in this package.
package nodecode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"idios/internal/mimi/engine"
)

var (
	ErrSandboxRequired = errors.New("Nodecode requires an OS-backed sandbox launcher")
	ErrSessionClosed   = errors.New("Nodecode RPC session is closed")
)

const (
	maxPromptRunes = 32000
	maxFrameBytes  = 2 << 20
)

type Process interface {
	Stdin() io.WriteCloser
	Stdout() io.ReadCloser
	Wait() error
	Kill() error
}

// LaunchSpec is a security contract, not a hint. A compliant launcher must
// enforce the filesystem and network restrictions before starting the process.
type LaunchSpec struct {
	BinaryPath         string
	Arguments          []string
	WorkingDirectory   string
	WorkspaceRoot      string
	PrivateHome        string
	StorePath          string
	WorkspaceReadOnly  bool
	NetworkPolicy      string
	NoHostHome         bool
	NoHostCredentials  bool
	NoUnapprovedMounts bool
}

type SandboxLauncher interface {
	Launch(context.Context, LaunchSpec) (Process, error)
}

type RPCEngine struct {
	BinaryPath string
	Launcher   SandboxLauncher
}

func (e *RPCEngine) OpenSession(ctx context.Context, spec engine.SessionSpec) (engine.Session, error) {
	if e == nil || e.Launcher == nil {
		return nil, ErrSandboxRequired
	}
	if strings.TrimSpace(e.BinaryPath) == "" {
		return nil, errors.New("Nodecode executable path is required")
	}
	if !filepath.IsAbs(spec.WorkspaceRoot) || !filepath.IsAbs(spec.PrivateHome) || !filepath.IsAbs(spec.StorePath) {
		return nil, errors.New("workspace root, private home, and Nodecode store paths must be absolute")
	}
	if strings.TrimSpace(spec.ID) == "" {
		return nil, errors.New("a persistent Mimi session ID is required")
	}
	root, err := filepath.EvalSymlinks(spec.WorkspaceRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace root: %w", err)
	}
	privateHome, err := filepath.Abs(filepath.Clean(spec.PrivateHome))
	if err != nil {
		return nil, fmt.Errorf("resolve private Nodecode home: %w", err)
	}
	storePath, err := filepath.Abs(filepath.Clean(spec.StorePath))
	if err != nil {
		return nil, fmt.Errorf("resolve Nodecode store path: %w", err)
	}

	launch := LaunchSpec{
		BinaryPath:         e.BinaryPath,
		Arguments:          []string{"rpc", spec.ID, "--store", storePath},
		WorkingDirectory:   root,
		WorkspaceRoot:      root,
		PrivateHome:        privateHome,
		StorePath:          storePath,
		WorkspaceReadOnly:  true,
		NetworkPolicy:      "model-provider-proxy-only",
		NoHostHome:         true,
		NoHostCredentials:  true,
		NoUnapprovedMounts: true,
	}
	process, err := e.Launcher.Launch(ctx, launch)
	if err != nil {
		return nil, fmt.Errorf("launch Nodecode inside the approved sandbox: %w", err)
	}
	if process == nil || process.Stdin() == nil || process.Stdout() == nil {
		if process != nil {
			_ = process.Kill()
		}
		return nil, errors.New("sandbox launcher returned an incomplete RPC process")
	}
	session := &rpcSession{
		id: spec.ID, process: process, input: bufio.NewWriter(process.Stdin()),
		frames: make(chan engine.Frame, 64), errors: make(chan error, 1),
		done: make(chan struct{}),
	}
	go session.readFrames()
	return session, nil
}

type rpcSession struct {
	id        string
	process   Process
	input     *bufio.Writer
	mu        sync.Mutex
	closed    bool
	frames    chan engine.Frame
	errors    chan error
	done      chan struct{}
	closeOnce sync.Once
}

func (s *rpcSession) ID() string                  { return s.id }
func (s *rpcSession) Frames() <-chan engine.Frame { return s.frames }
func (s *rpcSession) Errors() <-chan error        { return s.errors }

func (s *rpcSession) send(ctx context.Context, command map[string]any) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.done:
		return ErrSessionClosed
	default:
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrSessionClosed
	}
	encoded, err := json.Marshal(command)
	if err != nil {
		return fmt.Errorf("encode Nodecode RPC command: %w", err)
	}
	if len(encoded) > maxFrameBytes {
		return errors.New("Nodecode RPC command exceeds the frame limit")
	}
	if _, err := s.input.Write(encoded); err != nil {
		return fmt.Errorf("write Nodecode RPC command: %w", err)
	}
	if err := s.input.WriteByte('\n'); err != nil {
		return fmt.Errorf("finish Nodecode RPC command: %w", err)
	}
	if err := s.input.Flush(); err != nil {
		return fmt.Errorf("flush Nodecode RPC command: %w", err)
	}
	return nil
}

func (s *rpcSession) StartTurn(ctx context.Context, prompt string) error {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return errors.New("Mimi prompt cannot be empty")
	}
	if len([]rune(prompt)) > maxPromptRunes {
		return fmt.Errorf("Mimi prompt exceeds %d characters", maxPromptRunes)
	}
	return s.send(ctx, map[string]any{
		"type":    "start_turn",
		"request": map[string]any{"prompt": prompt},
	})
}

func (s *rpcSession) CancelTurn(ctx context.Context, turnID string, retract bool) error {
	turnID = strings.TrimSpace(turnID)
	if turnID == "" {
		return errors.New("Nodecode turn ID is required")
	}
	return s.send(ctx, map[string]any{
		"type": "cancel_turn", "turn_id": turnID, "retract": retract,
	})
}

func (s *rpcSession) readFrames() {
	defer close(s.done)
	defer close(s.frames)
	defer close(s.errors)
	scanner := bufio.NewScanner(s.process.Stdout())
	scanner.Buffer(make([]byte, 64*1024), maxFrameBytes)
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		var decoded map[string]json.RawMessage
		if err := json.Unmarshal(line, &decoded); err != nil {
			s.publishError(fmt.Errorf("decode Nodecode RPC frame: %w", err))
			_ = s.process.Kill()
			return
		}
		var frame engine.Frame
		frame.Raw = line
		frame.SessionID = s.id
		frame.Type = frameType(decoded)
		if raw := decoded["cursor"]; len(raw) > 0 {
			_ = json.Unmarshal(raw, &frame.Cursor)
		}
		if frame.Type == "" {
			s.publishError(errors.New("Nodecode RPC frame has no type"))
			continue
		}
		select {
		case s.frames <- frame:
		default:
			s.publishError(errors.New("Nodecode RPC consumer fell behind; bounded frame queue is full"))
			_ = s.process.Kill()
			return
		}
	}
	if err := scanner.Err(); err != nil {
		s.publishError(fmt.Errorf("read Nodecode RPC frames: %w", err))
	}
	if err := s.process.Wait(); err != nil {
		s.publishError(fmt.Errorf("Nodecode RPC process exited: %w", err))
	}
}

func frameType(object map[string]json.RawMessage) string {
	var top string
	_ = json.Unmarshal(object["type"], &top)
	if top != "" {
		return top
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(object["payload"], &payload); err == nil {
		_ = json.Unmarshal(payload["type"], &top)
	}
	return top
}

func (s *rpcSession) publishError(err error) {
	select {
	case s.errors <- err:
	default:
	}
}

func (s *rpcSession) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		if s.input != nil {
			closeErr = s.input.Flush()
		}
		s.mu.Unlock()
		// EOF asks rpc to release a process it started. The caller owns the
		// sandbox lifetime and the process is forcibly stopped if it does not exit.
		_ = s.process.Stdin().Close()
		select {
		case <-s.done:
		case <-time.After(2 * time.Second):
			closeErr = s.process.Kill()
		}
	})
	return closeErr
}
