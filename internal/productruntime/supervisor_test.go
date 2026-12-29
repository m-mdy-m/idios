package productruntime

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestAcquirePerformsHandshakeAndObtainsLease(t *testing.T) {
	request := testRequest(ProductShelf, "profile-a")
	runtime := newFakeRuntime(ProductShelf, "profile-a")
	connector := newFakeConnector(func(ProductID, string) Runtime { return runtime })
	supervisor, err := NewSupervisor(connector)
	if err != nil {
		t.Fatal(err)
	}

	handle, err := supervisor.Acquire(context.Background(), request)
	if err != nil {
		t.Fatalf("Acquire() error = %v", err)
	}
	if got := handle.Descriptor().Product; got != ProductShelf {
		t.Fatalf("descriptor product = %q, want %q", got, ProductShelf)
	}

	calls := runtime.snapshot()
	if calls.handshakes != 1 || calls.healthChecks != 1 || calls.leaseAcquires != 1 {
		t.Fatalf("unexpected startup calls: %+v", calls)
	}
	if calls.lastLeaseTTL != LeaseTTL {
		t.Fatalf("lease TTL = %s, want %s", calls.lastLeaseTTL, LeaseTTL)
	}
	if got := supervisor.Status(ProductShelf, "profile-a"); got.State != StateReady || got.References != 1 {
		t.Fatalf("unexpected status: %+v", got)
	}

	if err := handle.Check(context.Background()); err != nil {
		t.Fatalf("Handle.Check() error = %v", err)
	}
	if err := handle.Release(context.Background()); err != nil {
		t.Fatalf("Handle.Release() error = %v", err)
	}

	calls = runtime.snapshot()
	if calls.leaseReleases != 1 || calls.closes != 1 {
		t.Fatalf("final handle did not release and close the connection: %+v", calls)
	}
	if got := supervisor.Status(ProductShelf, "profile-a").State; got != StateStopped {
		t.Fatalf("state after final release = %q, want %q", got, StateStopped)
	}
}

func TestHandlesShareOneConnectionAndOneRemoteLease(t *testing.T) {
	runtime := newFakeRuntime(ProductViraz, "profile-a")
	connector := newFakeConnector(func(ProductID, string) Runtime { return runtime })
	supervisor, _ := NewSupervisor(connector)

	first, err := supervisor.Acquire(context.Background(), testRequest(ProductViraz, "profile-a"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := supervisor.Acquire(context.Background(), testRequest(ProductViraz, "profile-a"))
	if err != nil {
		t.Fatal(err)
	}

	if got := connector.callCount(); got != 1 {
		t.Fatalf("connect calls = %d, want 1", got)
	}
	if got := runtime.snapshot().leaseAcquires; got != 1 {
		t.Fatalf("remote lease acquisitions = %d, want 1", got)
	}
	if got := supervisor.Status(ProductViraz, "profile-a").References; got != 2 {
		t.Fatalf("local references = %d, want 2", got)
	}

	if err := first.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := runtime.snapshot().leaseReleases; got != 0 {
		t.Fatalf("lease released with another live handle: count = %d", got)
	}
	if err := second.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := runtime.snapshot().leaseReleases; got != 1 {
		t.Fatalf("final lease releases = %d, want 1", got)
	}
}

func TestConcurrentAcquireSharesOneStartup(t *testing.T) {
	runtime := newFakeRuntime(ProductShelf, "profile-a")
	runtime.handshakeStarted = make(chan struct{})
	runtime.handshakeContinue = make(chan struct{})
	connector := newFakeConnector(func(ProductID, string) Runtime { return runtime })
	supervisor, _ := NewSupervisor(connector)

	type result struct {
		handle *Handle
		err    error
	}
	results := make(chan result, 2)

	go func() {
		handle, err := supervisor.Acquire(context.Background(), testRequest(ProductShelf, "profile-a"))
		results <- result{handle: handle, err: err}
	}()

	select {
	case <-runtime.handshakeStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("first acquisition did not reach handshake")
	}

	go func() {
		handle, err := supervisor.Acquire(context.Background(), testRequest(ProductShelf, "profile-a"))
		results <- result{handle: handle, err: err}
	}()

	close(runtime.handshakeContinue)

	first := <-results
	second := <-results
	if first.err != nil || second.err != nil {
		t.Fatalf("Acquire errors = (%v, %v)", first.err, second.err)
	}
	if got := connector.callCount(); got != 1 {
		t.Fatalf("concurrent connect calls = %d, want 1", got)
	}
	if got := runtime.snapshot().leaseAcquires; got != 1 {
		t.Fatalf("concurrent lease acquisitions = %d, want 1", got)
	}

	_ = first.handle.Release(context.Background())
	_ = second.handle.Release(context.Background())
}

func TestContractAndCapabilityMismatchAreRejected(t *testing.T) {
	tests := []struct {
		name      string
		mutate    func(*Descriptor)
		wantError error
	}{
		{
			name: "unsupported major",
			mutate: func(descriptor *Descriptor) {
				descriptor.ContractVersion = "2.0.0"
			},
			wantError: ErrIncompatible,
		},
		{
			name: "older minor",
			mutate: func(descriptor *Descriptor) {
				descriptor.ContractVersion = "0.9.9"
			},
			wantError: ErrIncompatible,
		},
		{
			name: "missing capability",
			mutate: func(descriptor *Descriptor) {
				descriptor.Capabilities = []string{"assistant.chat"}
			},
			wantError: ErrIncompatible,
		},
		{
			name: "wrong profile",
			mutate: func(descriptor *Descriptor) {
				descriptor.ProfileID = "another-profile"
			},
			wantError: ErrIncompatible,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runtime := newFakeRuntime(ProductShelf, "profile-a")
			test.mutate(&runtime.descriptor)
			supervisor, _ := NewSupervisor(newFakeConnector(func(ProductID, string) Runtime {
				return runtime
			}))

			_, err := supervisor.Acquire(context.Background(), testRequest(ProductShelf, "profile-a"))
			if !errors.Is(err, test.wantError) {
				t.Fatalf("Acquire() error = %v, want %v", err, test.wantError)
			}
			if got := runtime.snapshot().closes; got != 1 {
				t.Fatalf("incompatible runtime close count = %d, want 1", got)
			}
			status := supervisor.Status(ProductShelf, "profile-a")
			if status.State != StateIncompatible || status.ErrorCode != "incompatible" {
				t.Fatalf("unexpected status after mismatch: %+v", status)
			}
		})
	}
}

func TestNewerMinorContractIsAccepted(t *testing.T) {
	runtime := newFakeRuntime(ProductShelf, "profile-a")
	runtime.descriptor.ContractVersion = "1.4.2"
	supervisor, _ := NewSupervisor(newFakeConnector(func(ProductID, string) Runtime {
		return runtime
	}))

	handle, err := supervisor.Acquire(context.Background(), testRequest(ProductShelf, "profile-a"))
	if err != nil {
		t.Fatalf("compatible minor contract rejected: %v", err)
	}
	_ = handle.Release(context.Background())
}

func TestRuntimeFailureIsUnavailableAndRetryable(t *testing.T) {
	first := newFakeRuntime(ProductShelf, "profile-a")
	first.healthErr = errors.New("not ready")
	second := newFakeRuntime(ProductShelf, "profile-a")
	var mu sync.Mutex
	sequence := []Runtime{first, second}

	connector := newFakeConnector(func(ProductID, string) Runtime {
		mu.Lock()
		defer mu.Unlock()
		runtime := sequence[0]
		sequence = sequence[1:]
		return runtime
	})
	supervisor, _ := NewSupervisor(connector)

	_, err := supervisor.Acquire(context.Background(), testRequest(ProductShelf, "profile-a"))
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Acquire() error = %v, want unavailable", err)
	}
	if status := supervisor.Status(ProductShelf, "profile-a"); status.State != StateUnavailable {
		t.Fatalf("failure status = %+v", status)
	}

	handle, err := supervisor.Acquire(context.Background(), testRequest(ProductShelf, "profile-a"))
	if err != nil {
		t.Fatalf("retry after unavailable runtime failed: %v", err)
	}
	_ = handle.Release(context.Background())
	if got := connector.callCount(); got != 2 {
		t.Fatalf("connect calls after retry = %d, want 2", got)
	}
}

func TestLeaseAcquireFailureClosesTheConnection(t *testing.T) {
	runtime := newFakeRuntime(ProductShelf, "profile-a")
	runtime.acquireErr = errors.New("lease refused")
	supervisor, _ := NewSupervisor(newFakeConnector(func(ProductID, string) Runtime {
		return runtime
	}))

	_, err := supervisor.Acquire(context.Background(), testRequest(ProductShelf, "profile-a"))
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Acquire() error = %v, want unavailable", err)
	}
	calls := runtime.snapshot()
	if calls.closes != 1 {
		t.Fatalf("connection close count = %d, want 1", calls.closes)
	}
}

func TestHeartbeatRenewsOnlyActiveLeases(t *testing.T) {
	runtime := newFakeRuntime(ProductViraz, "profile-a")
	supervisor, _ := NewSupervisor(newFakeConnector(func(ProductID, string) Runtime {
		return runtime
	}))

	handle, err := supervisor.Acquire(context.Background(), testRequest(ProductViraz, "profile-a"))
	if err != nil {
		t.Fatal(err)
	}
	if err := supervisor.Heartbeat(context.Background()); err != nil {
		t.Fatalf("Heartbeat() error = %v", err)
	}
	if got := runtime.snapshot().heartbeats; got != 1 {
		t.Fatalf("heartbeat calls = %d, want 1", got)
	}

	_ = handle.Release(context.Background())
	if err := supervisor.Heartbeat(context.Background()); err != nil {
		t.Fatalf("Heartbeat() after release error = %v", err)
	}
	if got := runtime.snapshot().heartbeats; got != 1 {
		t.Fatalf("heartbeat called for released lease; count = %d", got)
	}
}

func TestHeartbeatFailureInvalidatesOnlyThatRuntime(t *testing.T) {
	shelf := newFakeRuntime(ProductShelf, "profile-a")
	shelf.heartbeatErr = errors.New("pipe disconnected")
	viraz := newFakeRuntime(ProductViraz, "profile-a")
	connector := newFakeConnector(func(product ProductID, _ string) Runtime {
		if product == ProductShelf {
			return shelf
		}
		return viraz
	})
	supervisor, _ := NewSupervisor(connector)

	shelfHandle, err := supervisor.Acquire(context.Background(), testRequest(ProductShelf, "profile-a"))
	if err != nil {
		t.Fatal(err)
	}
	virazHandle, err := supervisor.Acquire(context.Background(), testRequest(ProductViraz, "profile-a"))
	if err != nil {
		t.Fatal(err)
	}

	if err := supervisor.Heartbeat(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Heartbeat() error = %v, want unavailable", err)
	}
	if got := supervisor.Status(ProductShelf, "profile-a").State; got != StateUnavailable {
		t.Fatalf("Shelf state = %q, want unavailable", got)
	}
	if got := supervisor.Status(ProductViraz, "profile-a").State; got != StateReady {
		t.Fatalf("Viraz state = %q, want ready", got)
	}
	if got := shelf.snapshot().closes; got != 1 {
		t.Fatalf("failed Shelf connection close count = %d, want 1", got)
	}
	if err := virazHandle.Check(context.Background()); err != nil {
		t.Fatalf("unrelated Viraz runtime was affected: %v", err)
	}

	_ = shelfHandle.Release(context.Background())
	_ = virazHandle.Release(context.Background())
}

func TestSupervisorCloseReleasesLeasesAndRejectsNewAcquisitions(t *testing.T) {
	runtime := newFakeRuntime(ProductShelf, "profile-a")
	supervisor, _ := NewSupervisor(newFakeConnector(func(ProductID, string) Runtime {
		return runtime
	}))
	handle, err := supervisor.Acquire(context.Background(), testRequest(ProductShelf, "profile-a"))
	if err != nil {
		t.Fatal(err)
	}

	if err := supervisor.Close(context.Background()); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	calls := runtime.snapshot()
	if calls.leaseReleases != 1 || calls.closes != 1 {
		t.Fatalf("Close() did not release active runtime: %+v", calls)
	}
	if _, err := supervisor.Acquire(context.Background(), testRequest(ProductShelf, "profile-a")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Acquire() after Close error = %v, want closed", err)
	}
	if err := handle.Release(context.Background()); err != nil {
		t.Fatalf("release of handle after supervisor close = %v", err)
	}
}

func TestDifferentProfilesUseIndependentConnections(t *testing.T) {
	connector := newFakeConnector(func(product ProductID, profile string) Runtime {
		return newFakeRuntime(product, profile)
	})
	supervisor, _ := NewSupervisor(connector)

	first, err := supervisor.Acquire(context.Background(), testRequest(ProductShelf, "profile-a"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := supervisor.Acquire(context.Background(), testRequest(ProductShelf, "profile-b"))
	if err != nil {
		t.Fatal(err)
	}
	if got := connector.callCount(); got != 2 {
		t.Fatalf("connect calls = %d, want 2", got)
	}
	_ = first.Release(context.Background())
	_ = second.Release(context.Background())
}

func TestRejectsUnknownProductAndControlCharacters(t *testing.T) {
	supervisor, _ := NewSupervisor(newFakeConnector(nil))

	if _, err := supervisor.Acquire(context.Background(), Request{
		Product: "mimi", ProfileID: "profile-a",
	}); !errors.Is(err, ErrUnknownProduct) {
		t.Fatalf("unknown product error = %v", err)
	}
	if _, err := supervisor.Acquire(context.Background(), Request{
		Product: ProductShelf, ProfileID: "bad\nprofile",
	}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("unsafe profile error = %v", err)
	}
}

func testRequest(product ProductID, profile string) Request {
	return Request{
		Product:              product,
		ProfileID:            profile,
		RequiredCapabilities: []string{"reader.open"},
	}
}

type fakeConnector struct {
	mu      sync.Mutex
	factory func(ProductID, string) Runtime
	err     error
	calls   int
}

func newFakeConnector(factory func(ProductID, string) Runtime) *fakeConnector {
	return &fakeConnector{factory: factory}
}

func (c *fakeConnector) ConnectOrStart(_ context.Context, product ProductID, profile string) (Runtime, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	if c.err != nil {
		return nil, c.err
	}
	if c.factory == nil {
		return nil, fmt.Errorf("no fake runtime configured")
	}
	return c.factory(product, profile), nil
}

func (c *fakeConnector) callCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

type fakeRuntime struct {
	mu sync.Mutex

	descriptor   Descriptor
	handshakeErr error
	healthErr    error
	acquireErr   error
	heartbeatErr error
	releaseErr   error

	handshakeStarted  chan struct{}
	handshakeContinue chan struct{}

	handshakes    int
	healthChecks  int
	leaseAcquires int
	heartbeats    int
	leaseReleases int
	closes        int
	lastLeaseTTL  time.Duration
}

type fakeRuntimeCalls struct {
	handshakes    int
	healthChecks  int
	leaseAcquires int
	heartbeats    int
	leaseReleases int
	closes        int
	lastLeaseTTL  time.Duration
}

func newFakeRuntime(product ProductID, profile string) *fakeRuntime {
	return &fakeRuntime{
		descriptor: Descriptor{
			Product:         product,
			ProfileID:       profile,
			Version:         "0.1.0",
			BuildID:         "test-build",
			ContractVersion: IntegrationContractVersion,
			Capabilities:    []string{"reader.open", "assistant.chat"},
		},
	}
}

func (r *fakeRuntime) Handshake(_ context.Context, _ ClientHello) (Descriptor, error) {
	r.mu.Lock()
	r.handshakes++
	started := r.handshakeStarted
	continueHandshake := r.handshakeContinue
	err := r.handshakeErr
	descriptor := cloneDescriptor(r.descriptor)
	if started != nil {
		close(started)
	}
	r.mu.Unlock()

	if continueHandshake != nil {
		<-continueHandshake
	}
	return descriptor, err
}

func (r *fakeRuntime) Health(context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.healthChecks++
	return r.healthErr
}

func (r *fakeRuntime) AcquireLease(_ context.Context, _ string, ttl time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.leaseAcquires++
	r.lastLeaseTTL = ttl
	return r.acquireErr
}

func (r *fakeRuntime) Heartbeat(_ context.Context, _ string, ttl time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.heartbeats++
	r.lastLeaseTTL = ttl
	return r.heartbeatErr
}

func (r *fakeRuntime) ReleaseLease(context.Context, string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.leaseReleases++
	return r.releaseErr
}

func (r *fakeRuntime) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closes++
	return nil
}

func (r *fakeRuntime) snapshot() fakeRuntimeCalls {
	r.mu.Lock()
	defer r.mu.Unlock()
	return fakeRuntimeCalls{
		handshakes:    r.handshakes,
		healthChecks:  r.healthChecks,
		leaseAcquires: r.leaseAcquires,
		heartbeats:    r.heartbeats,
		leaseReleases: r.leaseReleases,
		closes:        r.closes,
		lastLeaseTTL:  r.lastLeaseTTL,
	}
}
