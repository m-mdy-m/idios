package nodecode

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"sync"
	"sync/atomic"

	"idios/internal/mimi/engine"
)

var ErrManagerClosed = errors.New("Nodecode runtime manager is closed")

// CursorStore persists the newest durable RPC log position a host consumed for
// a session so a restarted host can resume without replaying the whole log.
type CursorStore interface {
	LoadCursor(ctx context.Context, sessionID string) (int64, error)
	SaveCursor(ctx context.Context, sessionID string, cursor int64) error
}

// Manager owns one persistent engine session per durable Mimi session ID. It
// reuses live RPC processes, restarts them when their launch spec changes,
// resumes reopened sessions from the last consumed cursor, and replaces crashed
// sessions on the next Acquire. Process launches still go through the injected
// Engine, which must enforce the sandbox and broker contract.
type Manager struct {
	engine      engine.Engine
	cursorStore CursorStore

	mu         sync.Mutex
	closed     bool
	sessions   map[string]*managedSession
	lastCursor map[string]int64
	locks      sync.Map // session ID -> *sync.Mutex
}

func NewManager(runtimeEngine engine.Engine, cursors CursorStore) *Manager {
	return &Manager{
		engine:      runtimeEngine,
		cursorStore: cursors,
		sessions:    map[string]*managedSession{},
		lastCursor:  map[string]int64{},
	}
}

// Acquire returns the live persistent session for spec.ID, opening one when
// absent, crashed, or launched with a different spec. Callers share the returned
// session; only one turn stream consumer should read its Frames channel at once.
func (m *Manager) Acquire(ctx context.Context, spec engine.SessionSpec) (engine.Session, error) {
	if m == nil || m.engine == nil {
		return nil, errors.New("Nodecode runtime manager requires an engine")
	}
	if strings.TrimSpace(spec.ID) == "" {
		return nil, errors.New("a durable Mimi session ID is required")
	}
	if spec.ResumeCursor < 0 {
		return nil, errors.New("Nodecode resume cursor cannot be negative")
	}

	lock := m.sessionLock(spec.ID)
	lock.Lock()
	defer lock.Unlock()

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, ErrManagerClosed
	}
	existing := m.sessions[spec.ID]
	cursor := max(spec.ResumeCursor, m.lastCursor[spec.ID])
	m.mu.Unlock()

	if existing != nil {
		if !existing.isDone() && sameSessionSpec(existing.spec, spec) {
			return existing, nil
		}
		m.mu.Lock()
		if m.sessions[spec.ID] == existing {
			delete(m.sessions, spec.ID)
		}
		m.mu.Unlock()
		closeErr := existing.Close()
		cursor = max(cursor, existing.Cursor())
		m.mu.Lock()
		m.lastCursor[spec.ID] = cursor
		m.mu.Unlock()
		if closeErr != nil {
			return nil, fmt.Errorf("close replaced Nodecode session: %w", closeErr)
		}
	}

	if m.cursorStore != nil {
		stored, err := m.cursorStore.LoadCursor(ctx, spec.ID)
		if err != nil {
			return nil, fmt.Errorf("load Nodecode session cursor: %w", err)
		}
		cursor = max(cursor, stored)
	}
	spec.ResumeCursor = cursor
	inner, err := m.engine.OpenSession(ctx, spec)
	if err != nil {
		return nil, err
	}
	managed := newManagedSession(spec, inner, m.cursorStore)

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		_ = managed.Close()
		return nil, ErrManagerClosed
	}
	m.sessions[spec.ID] = managed
	m.lastCursor[spec.ID] = cursor
	m.mu.Unlock()
	go managed.pump()
	return managed, nil
}

// CloseSession stops one persistent session and remembers its cursor for the
// next Acquire.
func (m *Manager) CloseSession(id string) error {
	if m == nil {
		return nil
	}
	lock := m.sessionLock(id)
	lock.Lock()
	defer lock.Unlock()

	m.mu.Lock()
	existing := m.sessions[id]
	if existing != nil {
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	if existing == nil {
		return nil
	}
	closeErr := existing.Close()
	cursor := existing.Cursor()
	m.mu.Lock()
	m.lastCursor[id] = max(m.lastCursor[id], cursor)
	m.mu.Unlock()
	return closeErr
}

// Restart stops spec.ID and opens a fresh session from the last consumed cursor.
func (m *Manager) Restart(ctx context.Context, spec engine.SessionSpec) (engine.Session, error) {
	if err := m.CloseSession(spec.ID); err != nil {
		return nil, err
	}
	return m.Acquire(ctx, spec)
}

// Close stops every persistent session and rejects future Acquire calls. A
// closed manager is not reusable; construct a new one after shutdown.
func (m *Manager) Close() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	sessions := make([]*managedSession, 0, len(m.sessions))
	for id, session := range m.sessions {
		sessions = append(sessions, session)
		delete(m.sessions, id)
	}
	m.mu.Unlock()

	errs := make(chan error, len(sessions))
	var wg sync.WaitGroup
	for _, session := range sessions {
		wg.Add(1)
		go func(session *managedSession) {
			defer wg.Done()
			if err := session.Close(); err != nil {
				errs <- err
			}
		}(session)
	}
	wg.Wait()
	close(errs)
	var joined error
	for err := range errs {
		joined = errors.Join(joined, err)
	}
	return joined
}

func (m *Manager) sessionLock(id string) *sync.Mutex {
	lock, _ := m.locks.LoadOrStore(id, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

func sameSessionSpec(left, right engine.SessionSpec) bool {
	left.ResumeCursor = 0
	right.ResumeCursor = 0
	return left == right
}

type managedSession struct {
	id        string
	spec      engine.SessionSpec
	inner     engine.Session
	cursors   CursorStore
	frames    chan engine.Frame
	errors    chan error
	stopping  chan struct{}
	done      chan struct{}
	cursor    atomic.Int64
	lastSaved int64

	closeOnce sync.Once
	closeErr  error
}

func newManagedSession(spec engine.SessionSpec, inner engine.Session, cursors CursorStore) *managedSession {
	session := &managedSession{
		id:       spec.ID,
		spec:     spec,
		inner:    inner,
		cursors:  cursors,
		frames:   make(chan engine.Frame),
		errors:   make(chan error, 8),
		stopping: make(chan struct{}),
		done:     make(chan struct{}),
	}
	session.cursor.Store(spec.ResumeCursor)
	session.lastSaved = spec.ResumeCursor
	return session
}

func (s *managedSession) ID() string                  { return s.id }
func (s *managedSession) Frames() <-chan engine.Frame { return s.frames }
func (s *managedSession) Errors() <-chan error        { return s.errors }

// Cursor is the newest durable log position observed from this session.
func (s *managedSession) Cursor() int64 { return s.cursor.Load() }

func (s *managedSession) isDone() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

func (s *managedSession) StartTurn(ctx context.Context, prompt string) error {
	if s.isDone() {
		return ErrSessionClosed
	}
	return s.inner.StartTurn(ctx, prompt)
}

func (s *managedSession) CancelTurn(ctx context.Context, turnID string, retract bool) error {
	if s.isDone() {
		return ErrSessionClosed
	}
	return s.inner.CancelTurn(ctx, turnID, retract)
}

func (s *managedSession) pump() {
	defer close(s.done)
	defer close(s.frames)
	defer close(s.errors)
	frames := s.inner.Frames()
	errs := s.inner.Errors()
	for frames != nil || errs != nil {
		select {
		case <-s.stopping:
			return
		case frame, ok := <-frames:
			if !ok {
				frames = nil
				continue
			}
			select {
			case s.frames <- frame:
				s.observeCursor(frame.Cursor)
			case <-s.stopping:
				return
			}
		case err, ok := <-errs:
			if !ok {
				errs = nil
				continue
			}
			if err != nil {
				s.publishError(err)
			}
		}
	}
}

func (s *managedSession) observeCursor(cursor int64) {
	if cursor <= 0 {
		return
	}
	for {
		previous := s.cursor.Load()
		if cursor <= previous {
			return
		}
		if !s.cursor.CompareAndSwap(previous, cursor) {
			continue
		}
		s.persistCursor(cursor)
		return
	}
}

const cursorSaveTimeout = 2 * time.Second

func (s *managedSession) persistCursor(cursor int64) {
	if err := s.saveCursor(cursor); err != nil {
		s.publishError(err)
	}
}

// saveCursor bounds storage latency so a stalled persistence backend cannot
// hold the RPC frame pump (and therefore session shutdown) indefinitely.
func (s *managedSession) saveCursor(cursor int64) error {
	if s.cursors == nil || cursor <= s.lastSaved {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), cursorSaveTimeout)
	defer cancel()
	if err := s.cursors.SaveCursor(ctx, s.id, cursor); err != nil {
		return fmt.Errorf("save Nodecode session cursor: %w", err)
	}
	s.lastSaved = cursor
	return nil
}

func (s *managedSession) publishError(err error) {
	select {
	case s.errors <- err:
	default:
	}
}

func (s *managedSession) Close() error {
	s.closeOnce.Do(func() {
		close(s.stopping)
		s.closeErr = s.inner.Close()
		<-s.done
		if cursor := s.cursor.Load(); cursor > 0 {
			if err := s.saveCursor(cursor); err != nil {
				s.closeErr = errors.Join(s.closeErr, err)
			}
		}
	})
	return s.closeErr
}
