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
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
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
	maxPromptRunes  = 32000
	maxCommandBytes = 2 << 20
	// A replay carries a whole session in one line. This is Nodecode's own
	// +max-sync-frame-bytes+; a lower limit would end long sessions on reopen.
	maxFrameBytes = 16 << 20
)

type Process interface {
	Stdin() io.WriteCloser
	Stdout() io.ReadCloser
	Wait() error
	Kill() error
}

type PathAccess struct {
	Path      string
	ReadOnly  bool
	ReadWrite bool
}

// LaunchSpec is a security contract, not a hint. Paths are host paths.
// The raw user workspace is deliberately NOT mounted into Nodecode: the only
// way to access it is through the per-session Go broker, which applies IDIOS
// path filtering, grant-level read-only authorization, and revocation.
// A compliant launcher must enforce exactly these filesystem grants, use
// Environment as an allowlist (never inherit the parent environment), and
// permit network access only to the loopback broker and model proxy.
type LaunchSpec struct {
	BinaryPath                 string
	Arguments                  []string
	WorkingDirectory           string
	DistributionRoot           string
	PrivateHome                string
	StorePath                  string
	Filesystem                 []PathAccess
	Environment                map[string]string
	AllowedNetworkDestinations []string
	WorkspaceGrantID           string
	WorkspaceBrokerEndpoint    string
	WorkspaceBrokerToken       string
	ModelProxyEndpoint         string
	NetworkPolicy              string
	NoHostHome                 bool
	NoHostCredentials          bool
	NoUnapprovedMounts         bool
	RawWorkspaceMounted        bool
}

type SandboxLauncher interface {
	Launch(context.Context, LaunchSpec) (Process, error)
}

type RPCEngine struct {
	BinaryPath       string
	DistributionRoot string
	Launcher         SandboxLauncher
}

func (e *RPCEngine) OpenSession(ctx context.Context, spec engine.SessionSpec) (engine.Session, error) {
	if e == nil || e.Launcher == nil {
		return nil, ErrSandboxRequired
	}
	if strings.TrimSpace(e.BinaryPath) == "" {
		return nil, errors.New("Nodecode executable path is required")
	}
	if !filepath.IsAbs(e.BinaryPath) || !filepath.IsAbs(e.DistributionRoot) ||
		!filepath.IsAbs(spec.PrivateHome) || !filepath.IsAbs(spec.StorePath) {
		return nil, errors.New("Nodecode binary, distribution, private home, and store paths must be absolute")
	}
	if strings.TrimSpace(spec.ID) == "" || strings.TrimSpace(spec.WorkspaceGrantID) == "" {
		return nil, errors.New("a persistent Mimi session ID and workspace grant ID are required")
	}
	if strings.TrimSpace(spec.ModelProxyToken) == "" {
		return nil, errors.New("a per-session model proxy token is required")
	}
	if spec.ResumeCursor < 0 {
		return nil, errors.New("Nodecode resume cursor cannot be negative")
	}
	if strings.TrimSpace(spec.ProviderID) == "" || strings.TrimSpace(spec.ModelID) == "" {
		return nil, errors.New("an explicit provider and model route are required")
	}
	if strings.ContainsAny(spec.ProviderID+spec.ModelID, "\r\n\x00") {
		return nil, errors.New("provider and model identifiers cannot contain control characters")
	}
	if strings.TrimSpace(spec.WorkspaceBrokerToken) == "" {
		return nil, errors.New("a scoped workspace broker token is required")
	}
	if strings.TrimSpace(spec.WorkspaceBrokerEndpoint) == "" || strings.TrimSpace(spec.ModelProxyEndpoint) == "" {
		return nil, errors.New("loopback workspace broker and model proxy endpoints are required")
	}

	binaryPath, err := canonicalExistingPath(e.BinaryPath, false)
	if err != nil {
		return nil, fmt.Errorf("resolve Nodecode executable: %w", err)
	}
	distributionRoot, err := canonicalExistingPath(e.DistributionRoot, true)
	if err != nil {
		return nil, fmt.Errorf("resolve Nodecode distribution: %w", err)
	}
	privateHome, err := canonicalExistingPath(spec.PrivateHome, true)
	if err != nil {
		return nil, fmt.Errorf("resolve private Nodecode home: %w", err)
	}
	storePath, err := filepath.Abs(filepath.Clean(spec.StorePath))
	if err != nil {
		return nil, fmt.Errorf("resolve Nodecode store path: %w", err)
	}
	// Temp roots on macOS may be exposed through /var while their canonical
	// path is under /private/var. Resolve the parent before enforcing the
	// private-home boundary; otherwise a legitimate store is rejected.
	storeParent, err := filepath.EvalSymlinks(filepath.Dir(storePath))
	if err != nil {
		return nil, fmt.Errorf("resolve Nodecode store directory: %w", err)
	}
	storePath = filepath.Join(storeParent, filepath.Base(storePath))
	if resolvedStore, resolveErr := filepath.EvalSymlinks(storePath); resolveErr == nil {
		storePath = resolvedStore
	}
	if !withinRoot(privateHome, storePath) {
		return nil, errors.New("Nodecode store must be inside its private home")
	}
	if !withinRoot(distributionRoot, binaryPath) {
		return nil, errors.New("Nodecode executable must be inside the pinned release distribution")
	}
	if pathsOverlap(privateHome, distributionRoot) {
		return nil, errors.New("Nodecode private home must be separate from its read-only release distribution")
	}

	brokerOrigin, err := validateLoopbackEndpoint(spec.WorkspaceBrokerEndpoint)
	if err != nil {
		return nil, fmt.Errorf("workspace broker endpoint: %w", err)
	}
	proxyOrigin, err := validateLoopbackEndpoint(spec.ModelProxyEndpoint)
	if err != nil {
		return nil, fmt.Errorf("model proxy endpoint: %w", err)
	}
	if brokerOrigin == proxyOrigin {
		return nil, errors.New("workspace broker and model proxy must use separate loopback origins")
	}

	tempDir := filepath.Join(privateHome, "tmp")
	if err := os.MkdirAll(tempDir, 0o700); err != nil {
		return nil, fmt.Errorf("create private Nodecode temporary directory: %w", err)
	}
	arguments := []string{"rpc", spec.ID}
	if spec.ResumeCursor > 0 {
		arguments = append(arguments, "--cursor", strconv.FormatInt(spec.ResumeCursor, 10))
	}
	// The store is opened only by Nodecode inside the OS sandbox. The host
	// validates its initial location but must never dereference this path after
	// launch; AppContainer filesystem grants keep the child confined to home.
	arguments = append(arguments, "--store", storePath)
	launch := LaunchSpec{
		BinaryPath:       binaryPath,
		Arguments:        arguments,
		WorkingDirectory: privateHome,
		DistributionRoot: distributionRoot,
		PrivateHome:      privateHome,
		StorePath:        storePath,
		Filesystem: []PathAccess{
			{Path: distributionRoot, ReadOnly: true},
			{Path: privateHome, ReadWrite: true},
		},
		Environment: map[string]string{
			"HOME":                        privateHome,
			"NODECODE_HOME":               privateHome,
			"TMPDIR":                      tempDir,
			"TEMP":                        tempDir,
			"TMP":                         tempDir,
			"MIMI_WORKSPACE_BROKER":       brokerOrigin,
			"MIMI_WORKSPACE_SESSION_ID":   spec.ID,
			"MIMI_WORKSPACE_GRANT_ID":     spec.WorkspaceGrantID,
			"MIMI_WORKSPACE_BROKER_TOKEN": spec.WorkspaceBrokerToken,
			"NODECODE_ENDPOINT":           proxyOrigin,
			"NODECODE_PROVIDER":           strings.TrimSpace(spec.ProviderID),
			"NODECODE_MODEL":              strings.TrimSpace(spec.ModelID),
			"NODECODE_API_KEY":            spec.ModelProxyToken,
		},
		AllowedNetworkDestinations: []string{brokerOrigin, proxyOrigin},
		WorkspaceGrantID:           spec.WorkspaceGrantID,
		WorkspaceBrokerEndpoint:    brokerOrigin,
		WorkspaceBrokerToken:       spec.WorkspaceBrokerToken,
		ModelProxyEndpoint:         proxyOrigin,
		NetworkPolicy:              "loopback-brokers-only",
		NoHostHome:                 true,
		NoHostCredentials:          true,
		NoUnapprovedMounts:         true,
		RawWorkspaceMounted:        false,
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

func canonicalExistingPath(path string, directory bool) (string, error) {
	absolute, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return "", err
	}
	if directory && !info.IsDir() {
		return "", errors.New("path is not a directory")
	}
	if !directory && !info.Mode().IsRegular() {
		return "", errors.New("path is not a regular file")
	}
	return canonical, nil
}

func withinRoot(root, candidate string) bool {
	relative, err := filepath.Rel(root, candidate)
	if err != nil || relative == "." || filepath.IsAbs(relative) {
		return false
	}
	return filepath.IsLocal(relative) && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func pathsOverlap(left, right string) bool {
	return samePath(left, right) || withinRoot(left, right) || withinRoot(right, left)
}

func samePath(left, right string) bool {
	left = filepath.Clean(left)
	right = filepath.Clean(right)
	if os.PathSeparator == '\\' {
		return strings.EqualFold(left, right)
	}
	return left == right
}

func validateLoopbackEndpoint(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("must be an origin without credentials, query, or fragment")
	}
	if parsed.Scheme != "http" || parsed.Path != "" && parsed.Path != "/" || !isLoopbackHost(parsed.Hostname()) {
		return "", errors.New("must be an HTTP loopback origin")
	}
	return strings.ToLower(parsed.Scheme + "://" + parsed.Host), nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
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
	if len(encoded) > maxCommandBytes {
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
