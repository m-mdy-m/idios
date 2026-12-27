package nodecode

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"idios/internal/mimi/engine"
)

type testSession struct {
	id           string
	frames       chan engine.Frame
	errors       chan error
	closeChannel sync.Once

	mu      sync.Mutex
	closed  bool
	prompts []string
	cancels []string
}

func newTestSession(id string) *testSession {
	return &testSession{
		id:     id,
		frames: make(chan engine.Frame, 16),
		errors: make(chan error, 4),
	}
}

func (s *testSession) ID() string                  { return s.id }
func (s *testSession) Frames() <-chan engine.Frame { return s.frames }
func (s *testSession) Errors() <-chan error        { return s.errors }

func (s *testSession) StartTurn(_ context.Context, prompt string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrSessionClosed
	}
	s.prompts = append(s.prompts, prompt)
	return nil
}

func (s *testSession) CancelTurn(_ context.Context, turnID string, _ bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrSessionClosed
	}
	s.cancels = append(s.cancels, turnID)
	return nil
}

func (s *testSession) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.closeChannel.Do(func() {
		close(s.frames)
		close(s.errors)
	})
	return nil
}

func (s *testSession) crash(err error) {
	if err != nil {
		s.errors <- err
	}
	s.closeChannel.Do(func() {
		close(s.frames)
		close(s.errors)
	})
}

func (s *testSession) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *testSession) recordedPrompts() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.prompts...)
}

type testEngine struct {
	gate    <-chan struct{}
	entered chan struct{}
	calls   atomic.Int32

	mu       sync.Mutex
	opens    []engine.SessionSpec
	sessions []*testSession
}

func (e *testEngine) OpenSession(_ context.Context, spec engine.SessionSpec) (engine.Session, error) {
	e.calls.Add(1)
	if e.entered != nil {
		select {
		case e.entered <- struct{}{}:
		default:
		}
	}
	if e.gate != nil {
		<-e.gate
	}
	session := newTestSession(spec.ID)
	e.mu.Lock()
	e.opens = append(e.opens, spec)
	e.sessions = append(e.sessions, session)
	e.mu.Unlock()
	return session, nil
}

func (e *testEngine) snapshot() ([]engine.SessionSpec, []*testSession) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]engine.SessionSpec(nil), e.opens...), append([]*testSession(nil), e.sessions...)
}

type blockingCursorStore struct{}

func (blockingCursorStore) LoadCursor(context.Context, string) (int64, error) {
	return 0, nil
}

func (blockingCursorStore) SaveCursor(ctx context.Context, _ string, _ int64) error {
	<-ctx.Done()
	return ctx.Err()
}

type memoryCursors struct {
	mu      sync.Mutex
	values  map[string]int64
	saves   int
	loadErr error
	saveErr error
}

func newMemoryCursors() *memoryCursors {
	return &memoryCursors{values: map[string]int64{}}
}

func (c *memoryCursors) LoadCursor(_ context.Context, sessionID string) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.loadErr != nil {
		return 0, c.loadErr
	}
	return c.values[sessionID], nil
}

func (c *memoryCursors) SaveCursor(_ context.Context, sessionID string, cursor int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.saves++
	if c.saveErr != nil {
		return c.saveErr
	}
	if cursor > c.values[sessionID] {
		c.values[sessionID] = cursor
	}
	return nil
}

func (c *memoryCursors) value(sessionID string) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.values[sessionID]
}

func TestManagerReusesPersistentSession(t *testing.T) {
	eng := &testEngine{}
	manager := NewManager(eng, nil)
	defer func() {
		if err := manager.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()
	spec := engine.SessionSpec{ID: "mimi-session-1", WorkspaceGrantID: "grant-1"}

	first, err := manager.Acquire(context.Background(), spec)
	if err != nil {
		t.Fatalf("first Acquire: %v", err)
	}
	second, err := manager.Acquire(context.Background(), spec)
	if err != nil {
		t.Fatalf("second Acquire: %v", err)
	}
	if first != second {
		t.Fatal("Acquire did not reuse the live persistent session")
	}
	if len(eng.opens) != 1 {
		t.Fatalf("engine open count = %d, want 1", len(eng.opens))
	}
	if err := first.StartTurn(context.Background(), "hello"); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	if err := first.CancelTurn(context.Background(), "turn-1", true); err != nil {
		t.Fatalf("CancelTurn: %v", err)
	}
	_, sessions := eng.snapshot()
	prompts := sessions[0].recordedPrompts()
	if len(prompts) != 1 || prompts[0] != "hello" {
		t.Fatalf("recorded prompts = %v", prompts)
	}
	sessions[0].mu.Lock()
	cancels := append([]string(nil), sessions[0].cancels...)
	sessions[0].mu.Unlock()
	if len(cancels) != 1 || cancels[0] != "turn-1" {
		t.Fatalf("recorded cancels = %v", cancels)
	}
}

func TestManagerResumesCursorOnSpecChange(t *testing.T) {
	eng := &testEngine{}
	store := newMemoryCursors()
	manager := NewManager(eng, store)
	defer manager.Close()
	spec := engine.SessionSpec{
		ID: "mimi-session-1", WorkspaceGrantID: "grant-1",
		ProviderID: "local-provider", ModelID: "model-1",
	}

	first, err := manager.Acquire(context.Background(), spec)
	if err != nil {
		t.Fatalf("first Acquire: %v", err)
	}
	_, sessions := eng.snapshot()
	sessions[0].frames <- engine.Frame{Type: "session_stream_event", SessionID: spec.ID, Cursor: 7}
	select {
	case frame := <-first.Frames():
		if frame.Cursor != 7 {
			t.Fatalf("forwarded cursor = %d, want 7", frame.Cursor)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for forwarded frame")
	}

	changed := spec
	changed.WorkspaceGrantID = "grant-2"
	second, err := manager.Acquire(context.Background(), changed)
	if err != nil {
		t.Fatalf("Acquire after spec change: %v", err)
	}
	if second == first {
		t.Fatal("spec change reused the old session")
	}
	opens, sessions := eng.snapshot()
	if len(opens) != 2 {
		t.Fatalf("engine open count = %d, want 2", len(opens))
	}
	if opens[1].ResumeCursor != 7 {
		t.Fatalf("reopened ResumeCursor = %d, want 7", opens[1].ResumeCursor)
	}
	if opens[1].WorkspaceGrantID != "grant-2" {
		t.Fatalf("reopened grant = %q, want grant-2", opens[1].WorkspaceGrantID)
	}
	if !sessions[0].isClosed() {
		t.Fatal("replaced session was not closed")
	}
	if got := store.value(spec.ID); got != 7 {
		t.Fatalf("persisted cursor = %d, want 7", got)
	}
	if reopened, ok := second.(*managedSession); !ok || reopened.Cursor() != 7 {
		t.Fatalf("new session cursor = %v", second)
	}
}

func TestManagerRecoversCrashedSessionFromCursor(t *testing.T) {
	eng := &testEngine{}
	store := newMemoryCursors()
	manager := NewManager(eng, store)
	defer manager.Close()
	spec := engine.SessionSpec{ID: "mimi-session-1", WorkspaceGrantID: "grant-1"}

	first, err := manager.Acquire(context.Background(), spec)
	if err != nil {
		t.Fatalf("first Acquire: %v", err)
	}
	_, sessions := eng.snapshot()
	sessions[0].frames <- engine.Frame{Type: "session_stream_event", SessionID: spec.ID, Cursor: 12}
	select {
	case <-first.Frames():
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for forwarded frame")
	}

	sessions[0].crash(errors.New("Nodecode RPC process exited: boom"))
	managed, ok := first.(*managedSession)
	if !ok {
		t.Fatal("Acquire did not return a managed session")
	}
	select {
	case <-managed.done:
	case <-time.After(time.Second):
		t.Fatal("pump did not stop after process crash")
	}
	select {
	case err := <-first.Errors():
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("forwarded crash error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("process crash error was not forwarded")
	}
	if err := first.StartTurn(context.Background(), "after crash"); !errors.Is(err, ErrSessionClosed) {
		t.Fatalf("StartTurn on crashed session = %v, want ErrSessionClosed", err)
	}

	recovered, err := manager.Acquire(context.Background(), spec)
	if err != nil {
		t.Fatalf("recovery Acquire: %v", err)
	}
	if recovered == first {
		t.Fatal("crashed session was reused")
	}
	opens, sessions := eng.snapshot()
	if len(opens) != 2 || opens[1].ResumeCursor != 12 {
		t.Fatalf("recovered opens = %+v, want cursor 12", opens)
	}
	if !sessions[0].isClosed() {
		t.Fatal("crashed session was not retired")
	}
	if got := store.value(spec.ID); got != 12 {
		t.Fatalf("persisted cursor = %d, want 12", got)
	}
}

func TestManagerLoadsStoredCursorAndRestarts(t *testing.T) {
	eng := &testEngine{}
	store := newMemoryCursors()
	store.values["mimi-session-1"] = 21
	manager := NewManager(eng, store)
	spec := engine.SessionSpec{ID: "mimi-session-1", WorkspaceGrantID: "grant-1"}

	session, err := manager.Acquire(context.Background(), spec)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	opens, sessions := eng.snapshot()
	if len(opens) != 1 || opens[0].ResumeCursor != 21 {
		t.Fatalf("initial opens = %+v, want ResumeCursor 21", opens)
	}
	sessions[0].frames <- engine.Frame{Type: "session_stream_event", SessionID: spec.ID, Cursor: 25}
	select {
	case <-session.Frames():
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for forwarded frame")
	}

	restarted, err := manager.Restart(context.Background(), spec)
	if err != nil {
		t.Fatalf("Restart: %v", err)
	}
	opens, sessions = eng.snapshot()
	if len(opens) != 2 || opens[1].ResumeCursor != 25 {
		t.Fatalf("restarted opens = %+v, want ResumeCursor 25", opens)
	}
	if !sessions[0].isClosed() {
		t.Fatal("Restart did not close the old session")
	}
	if restarted == session {
		t.Fatal("Restart returned the old session")
	}

	if err := manager.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !sessions[1].isClosed() {
		t.Fatal("Close did not stop the active session")
	}
	if _, err := manager.Acquire(context.Background(), spec); !errors.Is(err, ErrManagerClosed) {
		t.Fatalf("Acquire after Close = %v, want ErrManagerClosed", err)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestManagerCloseSessionKeepsCursor(t *testing.T) {
	eng := &testEngine{}
	manager := NewManager(eng, nil)
	defer manager.Close()
	spec := engine.SessionSpec{ID: "mimi-session-1"}
	session, err := manager.Acquire(context.Background(), spec)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	_, sessions := eng.snapshot()
	sessions[0].frames <- engine.Frame{Type: "session_stream_event", SessionID: spec.ID, Cursor: 4}
	select {
	case <-session.Frames():
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for forwarded frame")
	}
	if err := manager.CloseSession(spec.ID); err != nil {
		t.Fatalf("CloseSession: %v", err)
	}
	if !sessions[0].isClosed() {
		t.Fatal("CloseSession did not stop the session")
	}
	reopened, err := manager.Acquire(context.Background(), spec)
	if err != nil {
		t.Fatalf("re-Acquire: %v", err)
	}
	opens, _ := eng.snapshot()
	if len(opens) != 2 || opens[1].ResumeCursor != 4 {
		t.Fatalf("reopened opens = %+v, want ResumeCursor 4", opens)
	}
	if reopened == session {
		t.Fatal("re-Acquire returned the closed session")
	}
}

func TestManagerSerializesConcurrentAcquire(t *testing.T) {
	gate := make(chan struct{})
	entered := make(chan struct{}, 8)
	eng := &testEngine{gate: gate, entered: entered}
	manager := NewManager(eng, nil)
	defer manager.Close()
	spec := engine.SessionSpec{ID: "mimi-session-1"}

	start := make(chan struct{})
	sessions := make([]engine.Session, 8)
	errs := make([]error, 8)
	var wg sync.WaitGroup
	for i := range sessions {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			sessions[i], errs[i] = manager.Acquire(context.Background(), spec)
		}(i)
	}
	close(start)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for first engine open")
	}
	time.Sleep(25 * time.Millisecond)
	if extra := len(entered); extra != 0 {
		close(gate)
		wg.Wait()
		t.Fatalf("%d concurrent opens entered the engine, want 1", extra+1)
	}
	close(gate)
	wg.Wait()
	for i := range sessions {
		if errs[i] != nil {
			t.Fatalf("goroutine %d Acquire: %v", i, errs[i])
		}
		if sessions[i] != sessions[0] {
			t.Fatalf("goroutine %d did not share the live session", i)
		}
	}
	if calls := eng.calls.Load(); calls != 1 {
		t.Fatalf("engine OpenSession calls = %d, want 1", calls)
	}
}

func TestManagerRejectsInvalidRequestsAndStoreErrors(t *testing.T) {
	if _, err := (*Manager)(nil).Acquire(context.Background(), engine.SessionSpec{ID: "s"}); err == nil {
		t.Fatal("nil Manager accepted Acquire")
	}
	if err := (*Manager)(nil).Close(); err != nil {
		t.Fatalf("nil Manager Close: %v", err)
	}
	if err := (*Manager)(nil).CloseSession("s"); err != nil {
		t.Fatalf("nil Manager CloseSession: %v", err)
	}
	manager := NewManager(nil, nil)
	if _, err := manager.Acquire(context.Background(), engine.SessionSpec{ID: "s"}); err == nil {
		t.Fatal("Manager without an engine accepted Acquire")
	}

	eng := &testEngine{}
	manager = NewManager(eng, nil)
	defer manager.Close()
	if _, err := manager.Acquire(context.Background(), engine.SessionSpec{}); err == nil {
		t.Fatal("Manager accepted an empty session ID")
	}
	if _, err := manager.Acquire(context.Background(), engine.SessionSpec{ID: "s", ResumeCursor: -1}); err == nil {
		t.Fatal("Manager accepted a negative resume cursor")
	}

	store := newMemoryCursors()
	store.loadErr = errors.New("cursor database unavailable")
	manager = NewManager(&testEngine{}, store)
	defer manager.Close()
	if _, err := manager.Acquire(context.Background(), engine.SessionSpec{ID: "s"}); err == nil || !strings.Contains(err.Error(), "cursor database unavailable") {
		t.Fatalf("Acquire with cursor load failure = %v", err)
	}
}

func TestManagerReportsCursorSaveFailure(t *testing.T) {
	eng := &testEngine{}
	store := newMemoryCursors()
	store.saveErr = errors.New("disk full")
	manager := NewManager(eng, store)
	defer manager.Close()
	spec := engine.SessionSpec{ID: "mimi-session-1"}
	session, err := manager.Acquire(context.Background(), spec)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	_, sessions := eng.snapshot()
	sessions[0].frames <- engine.Frame{Type: "session_stream_event", SessionID: spec.ID, Cursor: 3}
	select {
	case <-session.Frames():
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for forwarded frame")
	}
	select {
	case err := <-session.Errors():
		if err == nil || !strings.Contains(err.Error(), "disk full") {
			t.Fatalf("cursor save error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cursor save failure was not surfaced")
	}
	if err := session.StartTurn(context.Background(), "still works"); err != nil {
		t.Fatalf("StartTurn after cursor save failure: %v", err)
	}
	if err := manager.CloseSession(spec.ID); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("CloseSession with cursor save failure = %v", err)
	}
}


func TestManagedSessionCloseBoundsCursorPersistence(t *testing.T) {
	inner := newTestSession("mimi-session-timeout")
	spec := engine.SessionSpec{ID: inner.ID()}
	managed := newManagedSession(spec, inner, blockingCursorStore{})
	managed.cursor.Store(1)
	go managed.pump()

	started := time.Now()
	err := managed.Close()
	elapsed := time.Since(started)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Close error = %v, want a bounded cursor persistence deadline", err)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("Close took %s; cursor persistence must not hang shutdown", elapsed)
	}
}
