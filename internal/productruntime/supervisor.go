// Package productruntime manages IDIOS connections to the independently
// owned Shelf and Viraz runtimes.
//
// This package deliberately contains no OS IPC implementation. A platform
// Connector must authenticate the OS peer and atomically attach to or start
// exactly one writable runtime for a product/profile pair. The supervisor
// validates the product handshake and owns one expiring host lease while any
// local IDIOS operation holds a Handle.
package productruntime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type ProductID string

const (
	ProductShelf ProductID = "shelf"
	ProductViraz ProductID = "viraz"

	// IntegrationContractVersion is the minimum product contract this IDIOS
	// host understands. A compatible runtime may advertise a newer minor or
	// patch version within the same major version.
	IntegrationContractVersion = "1.0.0"

	// LeaseHeartbeatInterval is the cadence at which the IDIOS host should
	// call Supervisor.Heartbeat for active product runtimes.
	LeaseHeartbeatInterval = 10 * time.Second

	// LeaseTTL is the fail-safe expiry if the host stops heartbeating.
	LeaseTTL = 30 * time.Second
)

var (
	ErrClosed         = errors.New("product runtime supervisor is closed")
	ErrInvalidRequest = errors.New("invalid product runtime request")
	ErrUnknownProduct = errors.New("unknown first-party product")
	ErrIncompatible   = errors.New("product runtime is incompatible")
	ErrUnavailable    = errors.New("product runtime is unavailable")
	ErrHandleReleased = errors.New("product runtime handle has been released")
)

type State string

const (
	StateStopped      State = "stopped"
	StateStarting     State = "starting"
	StateReady        State = "ready"
	StateUnavailable  State = "unavailable"
	StateIncompatible State = "incompatible"
	StateStopping     State = "stopping"
)

// Request describes the exact product/profile connection requested by IDIOS.
// Profile IDs are opaque stable identifiers; they are never interpreted as
// filesystem paths or IPC endpoints.
type Request struct {
	Product              ProductID
	ProfileID            string
	RequiredCapabilities []string
}

// ClientHello is sent during the product-owned version/capability handshake.
type ClientHello struct {
	Product              ProductID
	ProfileID            string
	ContractVersion      string
	RequiredCapabilities []string
}

// Descriptor is returned by the owning product. It is metadata only and grants
// no access to the product's private database or files.
type Descriptor struct {
	Product         ProductID
	ProfileID       string
	Version         string
	BuildID         string
	ContractVersion string
	Capabilities    []string
}

// Runtime is one authenticated IPC connection to an independently owned
// product runtime. Close MUST close only this connection; it must never kill
// the product process, which may also be used by its standalone entry point.
type Runtime interface {
	Handshake(context.Context, ClientHello) (Descriptor, error)
	Health(context.Context) error
	AcquireLease(context.Context, string, time.Duration) error
	Heartbeat(context.Context, string, time.Duration) error
	ReleaseLease(context.Context, string) error
	Close() error
}

// Connector discovers an already-running product runtime or starts it when
// absent. Implementations must authenticate the OS peer and make attach/start
// atomic for the exact product/profile pair. They must not fall back to TCP,
// launch a second writer, or interpret permission/authentication failures as
// "not found".
type Connector interface {
	ConnectOrStart(context.Context, ProductID, string) (Runtime, error)
}

type Snapshot struct {
	Product    ProductID
	ProfileID  string
	State      State
	Descriptor Descriptor
	References int
	ErrorCode  string
}

// Supervisor owns at most one authenticated connection and one remote lease
// for each product/profile pair. Local Handle references share that lease.
type Supervisor struct {
	mu        sync.Mutex
	connector Connector
	entries   map[runtimeKey]*runtimeEntry
	closed    bool
}

type runtimeKey struct {
	product   ProductID
	profileID string
}

type runtimeEntry struct {
	key        runtimeKey
	opMu       sync.Mutex
	ready      chan struct{}
	state      State
	runtime    Runtime
	descriptor Descriptor
	leaseID    string
	references int
	err        error
}

func NewSupervisor(connector Connector) (*Supervisor, error) {
	if connector == nil {
		return nil, fmt.Errorf("%w: connector is required", ErrInvalidRequest)
	}
	return &Supervisor{
		connector: connector,
		entries:   make(map[runtimeKey]*runtimeEntry),
	}, nil
}

// Acquire connects to or starts the requested product runtime, performs its
// identity/contract/capability handshake, verifies readiness, and obtains one
// host lease. Concurrent requests for the same product/profile share a single
// startup and connection. Different products and profiles remain independent.
func (s *Supervisor) Acquire(ctx context.Context, request Request) (*Handle, error) {
	if ctx == nil {
		return nil, fmt.Errorf("%w: context is required", ErrInvalidRequest)
	}

	hello, key, err := normalizeRequest(request)
	if err != nil {
		return nil, err
	}

	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return nil, ErrClosed
		}

		if current := s.entries[key]; current != nil {
			switch current.state {
			case StateStarting:
				ready := current.ready
				s.mu.Unlock()
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-ready:
				}
				s.mu.Lock()
				startErr := current.err
				s.mu.Unlock()
				if startErr != nil {
					return nil, startErr
				}
				continue
			case StateReady:
				current.references++
				s.mu.Unlock()
				return &Handle{supervisor: s, key: key, entry: current}, nil
			default:
				// A later request may retry an unavailable or incompatible
				// runtime after the owner has been updated.
				delete(s.entries, key)
			}
		}

		entry := &runtimeEntry{
			key:   key,
			ready: make(chan struct{}),
			state: StateStarting,
		}
		s.entries[key] = entry
		s.mu.Unlock()

		return s.start(ctx, hello, key, entry)
	}
}

func (s *Supervisor) start(
	ctx context.Context,
	hello ClientHello,
	key runtimeKey,
	entry *runtimeEntry,
) (*Handle, error) {
	runtime, err := s.connector.ConnectOrStart(ctx, key.product, key.profileID)
	if err != nil {
		return nil, s.failStart(key, entry, StateUnavailable,
			fmt.Errorf("%w: connect to %s runtime: %v", ErrUnavailable, key.product, err), nil)
	}
	if runtime == nil {
		return nil, s.failStart(key, entry, StateUnavailable,
			fmt.Errorf("%w: connector returned no %s runtime", ErrUnavailable, key.product), nil)
	}

	descriptor, err := runtime.Handshake(ctx, hello)
	if err != nil {
		return nil, s.failStart(key, entry, StateUnavailable,
			fmt.Errorf("%w: %s handshake failed: %v", ErrUnavailable, key.product, err), runtime)
	}
	if err := validateDescriptor(hello, descriptor); err != nil {
		return nil, s.failStart(key, entry, StateIncompatible, err, runtime)
	}
	if err := runtime.Health(ctx); err != nil {
		return nil, s.failStart(key, entry, StateUnavailable,
			fmt.Errorf("%w: %s readiness check failed: %v", ErrUnavailable, key.product, err), runtime)
	}

	leaseID, err := newLeaseID()
	if err != nil {
		return nil, s.failStart(key, entry, StateUnavailable,
			fmt.Errorf("%w: create host lease: %v", ErrUnavailable, err), runtime)
	}
	if err := runtime.AcquireLease(ctx, leaseID, LeaseTTL); err != nil {
		return nil, s.failStart(key, entry, StateUnavailable,
			fmt.Errorf("%w: acquire %s host lease: %v", ErrUnavailable, key.product, err), runtime)
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = runtime.ReleaseLease(cleanupCtx, leaseID)
		cancel()
		return nil, s.failStart(key, entry, StateUnavailable, ErrClosed, runtime)
	}

	entry.runtime = runtime
	entry.descriptor = cloneDescriptor(descriptor)
	entry.leaseID = leaseID
	entry.references = 1
	entry.state = StateReady
	close(entry.ready)
	s.mu.Unlock()

	return &Handle{supervisor: s, key: key, entry: entry}, nil
}

func (s *Supervisor) failStart(
	key runtimeKey,
	entry *runtimeEntry,
	state State,
	err error,
	runtime Runtime,
) error {
	if runtime != nil {
		_ = runtime.Close()
	}

	s.mu.Lock()
	entry.state = state
	entry.err = err
	entry.runtime = nil
	entry.references = 0
	if s.entries[key] != entry {
		s.entries[key] = entry
	}
	close(entry.ready)
	s.mu.Unlock()
	return err
}

// Heartbeat renews the host lease for every product/profile that still has at
// least one active local Handle. Call it on LeaseHeartbeatInterval. A failed
// heartbeat marks only that product/profile unavailable; its lease then expires
// remotely within LeaseTTL if the connection cannot be recovered.
func (s *Supervisor) Heartbeat(ctx context.Context) error {
	if ctx == nil {
		return fmt.Errorf("%w: context is required", ErrInvalidRequest)
	}

	s.mu.Lock()
	entries := make([]*runtimeEntry, 0, len(s.entries))
	for _, entry := range s.entries {
		if entry.state == StateReady && entry.references > 0 {
			entries = append(entries, entry)
		}
	}
	s.mu.Unlock()

	var failures []error
	for _, entry := range entries {
		entry.opMu.Lock()
		s.mu.Lock()
		if entry.state != StateReady || entry.references == 0 || entry.runtime == nil {
			s.mu.Unlock()
			entry.opMu.Unlock()
			continue
		}
		runtime := entry.runtime
		leaseID := entry.leaseID
		s.mu.Unlock()

		if err := runtime.Heartbeat(ctx, leaseID, LeaseTTL); err != nil {
			if ctx.Err() != nil {
				entry.opMu.Unlock()
				return ctx.Err()
			}
			s.invalidate(entry, fmt.Errorf("%w: product lease heartbeat failed: %v", ErrUnavailable, err))
			failures = append(failures, fmt.Errorf("%s: %w", entry.key.product, ErrUnavailable))
		}
		entry.opMu.Unlock()
	}

	return errors.Join(failures...)
}

func (s *Supervisor) invalidate(entry *runtimeEntry, cause error) {
	s.mu.Lock()
	if entry.state != StateReady {
		s.mu.Unlock()
		return
	}
	runtime := entry.runtime
	entry.runtime = nil
	entry.state = StateUnavailable
	entry.err = cause
	entry.references = 0
	s.mu.Unlock()

	if runtime != nil {
		_ = runtime.Close()
	}
}

// Status returns a safe diagnostic snapshot. It intentionally omits IPC
// endpoint paths, process arguments, raw transport errors and private data.
func (s *Supervisor) Status(product ProductID, profileID string) Snapshot {
	key := runtimeKey{product: product, profileID: strings.TrimSpace(profileID)}

	s.mu.Lock()
	defer s.mu.Unlock()

	entry := s.entries[key]
	if entry == nil {
		return Snapshot{
			Product:   product,
			ProfileID: key.profileID,
			State:     StateStopped,
		}
	}

	snapshot := Snapshot{
		Product:    product,
		ProfileID:  key.profileID,
		State:      entry.state,
		References: entry.references,
	}
	if entry.state == StateReady || entry.state == StateStopping {
		snapshot.Descriptor = cloneDescriptor(entry.descriptor)
	}
	switch {
	case errors.Is(entry.err, ErrIncompatible):
		snapshot.ErrorCode = "incompatible"
	case errors.Is(entry.err, ErrUnavailable):
		snapshot.ErrorCode = "unavailable"
	case errors.Is(entry.err, ErrClosed):
		snapshot.ErrorCode = "closed"
	}
	return snapshot
}

// Close prevents future acquisitions, waits for in-flight startup to settle,
// releases active host leases, and closes authenticated IPC connections. It
// never terminates the independently owned product processes.
func (s *Supervisor) Close(ctx context.Context) error {
	if ctx == nil {
		return fmt.Errorf("%w: context is required", ErrInvalidRequest)
	}

	s.mu.Lock()
	s.closed = true
	entries := make([]*runtimeEntry, 0, len(s.entries))
	for _, entry := range s.entries {
		entries = append(entries, entry)
	}
	s.mu.Unlock()

	for _, entry := range entries {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-entry.ready:
		}
	}

	var failures []error
	for _, entry := range entries {
		entry.opMu.Lock()
		s.mu.Lock()
		runtime := entry.runtime
		leaseID := entry.leaseID
		active := entry.references > 0 && entry.state == StateReady
		if entry.state == StateReady {
			entry.state = StateStopping
		}
		entry.references = 0
		entry.runtime = nil
		s.mu.Unlock()

		if runtime != nil {
			if active {
				if err := runtime.ReleaseLease(ctx, leaseID); err != nil {
					failures = append(failures, fmt.Errorf("%s lease release: %w", entry.key.product, err))
				}
			}
			if err := runtime.Close(); err != nil {
				failures = append(failures, fmt.Errorf("%s connection close: %w", entry.key.product, err))
			}
		}

		s.mu.Lock()
		entry.state = StateStopped
		delete(s.entries, entry.key)
		s.mu.Unlock()
		entry.opMu.Unlock()
	}

	return errors.Join(failures...)
}

// Handle is one local IDIOS reference to a supervised product runtime.
// Multiple handles for the same product/profile share one remote host lease.
type Handle struct {
	supervisor *Supervisor
	key        runtimeKey
	entry      *runtimeEntry
	once       sync.Once
	releaseErr error
}

func (h *Handle) Descriptor() Descriptor {
	if h == nil || h.supervisor == nil || h.entry == nil {
		return Descriptor{}
	}
	h.supervisor.mu.Lock()
	defer h.supervisor.mu.Unlock()
	return cloneDescriptor(h.entry.descriptor)
}

// Check performs a readiness check on the current authenticated connection.
// A failure disables this connection without affecting other products.
func (h *Handle) Check(ctx context.Context) error {
	if h == nil || h.supervisor == nil || h.entry == nil {
		return ErrHandleReleased
	}
	if ctx == nil {
		return fmt.Errorf("%w: context is required", ErrInvalidRequest)
	}

	entry := h.entry
	entry.opMu.Lock()
	defer entry.opMu.Unlock()

	h.supervisor.mu.Lock()
	if entry.state != StateReady || entry.runtime == nil {
		err := entry.err
		h.supervisor.mu.Unlock()
		if err != nil {
			return err
		}
		return ErrHandleReleased
	}
	runtime := entry.runtime
	h.supervisor.mu.Unlock()

	if err := runtime.Health(ctx); err != nil {
		unavailable := fmt.Errorf("%w: product health check failed: %v", ErrUnavailable, err)
		h.supervisor.invalidate(entry, unavailable)
		return unavailable
	}
	return nil
}

// Release drops this local reference. The final reference releases the single
// remote lease and closes only the IPC connection; the product runtime then
// owns its five-minute idle shutdown policy.
func (h *Handle) Release(ctx context.Context) error {
	if h == nil || h.supervisor == nil || h.entry == nil {
		return nil
	}
	if ctx == nil {
		return fmt.Errorf("%w: context is required", ErrInvalidRequest)
	}

	h.once.Do(func() {
		entry := h.entry
		entry.opMu.Lock()
		defer entry.opMu.Unlock()

		h.supervisor.mu.Lock()
		if entry.state != StateReady || entry.references == 0 {
			h.supervisor.mu.Unlock()
			return
		}
		entry.references--
		last := entry.references == 0
		runtime := entry.runtime
		leaseID := entry.leaseID
		if last {
			entry.state = StateStopping
			entry.runtime = nil
		}
		h.supervisor.mu.Unlock()

		if !last || runtime == nil {
			return
		}

		releaseErr := runtime.ReleaseLease(ctx, leaseID)
		closeErr := runtime.Close()
		h.releaseErr = errors.Join(releaseErr, closeErr)

		h.supervisor.mu.Lock()
		entry.state = StateStopped
		delete(h.supervisor.entries, h.key)
		h.supervisor.mu.Unlock()
	})
	return h.releaseErr
}

func normalizeRequest(request Request) (ClientHello, runtimeKey, error) {
	if request.Product != ProductShelf && request.Product != ProductViraz {
		return ClientHello{}, runtimeKey{}, fmt.Errorf("%w: %q", ErrUnknownProduct, request.Product)
	}
	profileID := strings.TrimSpace(request.ProfileID)
	if profileID == "" || len(profileID) > 256 || strings.ContainsAny(profileID, "\r\n\x00") {
		return ClientHello{}, runtimeKey{}, fmt.Errorf("%w: profile ID is required and must be a safe opaque identifier", ErrInvalidRequest)
	}
	if len(request.RequiredCapabilities) > 64 {
		return ClientHello{}, runtimeKey{}, fmt.Errorf("%w: at most 64 capabilities may be requested", ErrInvalidRequest)
	}

	required := make([]string, 0, len(request.RequiredCapabilities))
	seen := make(map[string]struct{}, len(request.RequiredCapabilities))
	for _, capability := range request.RequiredCapabilities {
		capability = strings.TrimSpace(capability)
		if capability == "" || len(capability) > 128 || strings.ContainsAny(capability, "\r\n\x00") {
			return ClientHello{}, runtimeKey{}, fmt.Errorf("%w: capability names must be 1-128 characters and contain no control characters", ErrInvalidRequest)
		}
		if _, exists := seen[capability]; !exists {
			seen[capability] = struct{}{}
			required = append(required, capability)
		}
	}
	sort.Strings(required)

	hello := ClientHello{
		Product:              request.Product,
		ProfileID:            profileID,
		ContractVersion:      IntegrationContractVersion,
		RequiredCapabilities: required,
	}
	return hello, runtimeKey{product: request.Product, profileID: profileID}, nil
}

func validateDescriptor(hello ClientHello, descriptor Descriptor) error {
	if descriptor.Product != hello.Product {
		return fmt.Errorf("%w: expected product %q, received %q", ErrIncompatible, hello.Product, descriptor.Product)
	}
	if descriptor.ProfileID != hello.ProfileID {
		return fmt.Errorf("%w: runtime profile identity does not match the requested profile", ErrIncompatible)
	}
	if strings.TrimSpace(descriptor.Version) == "" || strings.TrimSpace(descriptor.BuildID) == "" {
		return fmt.Errorf("%w: runtime version and build ID are required", ErrIncompatible)
	}
	if err := compatibleContract(descriptor.ContractVersion, hello.ContractVersion); err != nil {
		return fmt.Errorf("%w: %v", ErrIncompatible, err)
	}
	if len(descriptor.Capabilities) > 128 {
		return fmt.Errorf("%w: runtime advertised too many capabilities", ErrIncompatible)
	}

	available := make(map[string]struct{}, len(descriptor.Capabilities))
	for _, capability := range descriptor.Capabilities {
		capability = strings.TrimSpace(capability)
		if capability == "" || len(capability) > 128 || strings.ContainsAny(capability, "\r\n\x00") {
			return fmt.Errorf("%w: runtime advertised an invalid capability", ErrIncompatible)
		}
		available[capability] = struct{}{}
	}
	for _, required := range hello.RequiredCapabilities {
		if _, ok := available[required]; !ok {
			return fmt.Errorf("%w: required capability %q is unavailable", ErrIncompatible, required)
		}
	}
	return nil
}

type semanticVersion struct {
	major int
	minor int
	patch int
}

func compatibleContract(offered, required string) error {
	providerVersion, err := parseSemanticVersion(offered)
	if err != nil {
		return fmt.Errorf("runtime contract version is invalid: %w", err)
	}
	hostVersion, err := parseSemanticVersion(required)
	if err != nil {
		return fmt.Errorf("host contract version is invalid: %w", err)
	}
	if providerVersion.major != hostVersion.major {
		return fmt.Errorf("contract major version %d is not supported (host requires major %d)", providerVersion.major, hostVersion.major)
	}
	if lessVersion(providerVersion, hostVersion) {
		return fmt.Errorf("runtime contract %s is older than required %s", offered, required)
	}
	return nil
}

func parseSemanticVersion(value string) (semanticVersion, error) {
	parts := strings.Split(value, ".")
	if len(parts) != 3 {
		return semanticVersion{}, fmt.Errorf("expected major.minor.patch, got %q", value)
	}
	values := [3]int{}
	for i, part := range parts {
		if part == "" || (len(part) > 1 && part[0] == '0') {
			return semanticVersion{}, fmt.Errorf("invalid semantic version %q", value)
		}
		parsed, err := strconv.Atoi(part)
		if err != nil || parsed < 0 {
			return semanticVersion{}, fmt.Errorf("invalid semantic version %q", value)
		}
		values[i] = parsed
	}
	return semanticVersion{major: values[0], minor: values[1], patch: values[2]}, nil
}

func lessVersion(left, right semanticVersion) bool {
	if left.major != right.major {
		return left.major < right.major
	}
	if left.minor != right.minor {
		return left.minor < right.minor
	}
	return left.patch < right.patch
}

func newLeaseID() (string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return "idios_" + hex.EncodeToString(random[:]), nil
}

func cloneDescriptor(descriptor Descriptor) Descriptor {
	descriptor.Capabilities = append([]string(nil), descriptor.Capabilities...)
	return descriptor
}
