// Package sandbox runs the agent runtime with no network and no view of the
// user's files. Its only way out is a pair of inherited pipes, over which the
// host forwards connections to a fixed list of loopback services.
package sandbox

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

const (
	frameOpen byte = iota // payload: one byte, the target's index
	frameData
	frameClose

	headerBytes = 9
	chunkBytes  = 32 << 10
	// maxStreams bounds what a hostile runtime can make the host open.
	maxStreams = 16
	// Each stream may buffer at most 8 frames while its destination is slow.
	maxQueuedWritesPerStream = 8
	maxDialWait              = 2 * time.Second
)

// mux carries several connections over one pipe in each direction.
type muxStream struct {
	conn   net.Conn
	writes chan []byte
	done   chan struct{}
	once   sync.Once
}

type muxPending struct {
	writes chan []byte
	done   chan struct{}
	once   sync.Once
}

// mux carries several connections over one pipe in each direction. Writes to
// each destination are queued separately so a slow reader cannot block frame
// dispatch for every other stream.
type mux struct {
	out     io.Writer
	writeMu sync.Mutex
	mu      sync.Mutex
	streams map[uint32]*muxStream
	pending map[uint32]*muxPending
	next    uint32
}

func newMux(out io.Writer) *mux {
	return &mux{out: out, streams: map[uint32]*muxStream{}, pending: map[uint32]*muxPending{}}
}

func (m *mux) send(id uint32, kind byte, payload []byte) error {
	frame := make([]byte, headerBytes+len(payload))
	binary.BigEndian.PutUint32(frame, id)
	frame[4] = kind
	binary.BigEndian.PutUint32(frame[5:], uint32(len(payload)))
	copy(frame[headerBytes:], payload)
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	_, err := m.out.Write(frame)
	return err
}

func (m *mux) add(id uint32, conn net.Conn) bool {
	m.mu.Lock()
	if _, taken := m.streams[id]; taken || m.pending[id] != nil || len(m.streams)+len(m.pending) >= maxStreams {
		m.mu.Unlock()
		return false
	}
	stream := &muxStream{conn: conn, writes: make(chan []byte, maxQueuedWritesPerStream), done: make(chan struct{})}
	m.streams[id] = stream
	m.mu.Unlock()
	go m.writePump(id, stream)
	return true
}

// reserveOpen bounds concurrent dials before any network operation starts.
func (m *mux) reserveOpen(id uint32) (*muxPending, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, taken := m.streams[id]; taken || m.pending[id] != nil || len(m.streams)+len(m.pending) >= maxStreams {
		return nil, false
	}
	reservation := &muxPending{writes: make(chan []byte, maxQueuedWritesPerStream), done: make(chan struct{})}
	m.pending[id] = reservation
	return reservation, true
}

func (m *mux) addReserved(id uint32, reservation *muxPending, conn net.Conn) bool {
	m.mu.Lock()
	if reservation == nil || m.pending[id] != reservation || m.streams[id] != nil {
		m.mu.Unlock()
		return false
	}
	delete(m.pending, id)
	stream := &muxStream{conn: conn, writes: reservation.writes, done: make(chan struct{})}
	m.streams[id] = stream
	m.mu.Unlock()
	go m.writePump(id, stream)
	return true
}

func (m *mux) failReserved(id uint32, reservation *muxPending) {
	m.mu.Lock()
	owned := reservation != nil && m.pending[id] == reservation
	if owned {
		delete(m.pending, id)
		reservation.once.Do(func() { close(reservation.done) })
	}
	m.mu.Unlock()
	if owned {
		_ = m.send(id, frameClose, nil)
	}
}

func (m *mux) getStream(id uint32) *muxStream {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.streams[id]
}

func (m *mux) get(id uint32) net.Conn {
	stream := m.getStream(id)
	if stream == nil {
		return nil
	}
	return stream.conn
}

func (m *mux) removeStream(id uint32, expected *muxStream, expectedConn net.Conn) bool {
	m.mu.Lock()
	stream := m.streams[id]
	if stream == nil || expected != nil && stream != expected || expectedConn != nil && stream.conn != expectedConn {
		m.mu.Unlock()
		return false
	}
	delete(m.streams, id)
	m.mu.Unlock()
	stream.once.Do(func() { close(stream.done) })
	_ = stream.conn.Close()
	return true
}

func (m *mux) drop(id uint32) {
	m.mu.Lock()
	pending := m.pending[id]
	delete(m.pending, id)
	stream := m.streams[id]
	if stream != nil {
		delete(m.streams, id)
	}
	m.mu.Unlock()
	if pending != nil {
		pending.once.Do(func() { close(pending.done) })
	}
	if stream != nil {
		stream.once.Do(func() { close(stream.done) })
		_ = stream.conn.Close()
	}
}

func (m *mux) dropStream(id uint32, expected *muxStream) bool {
	return m.removeStream(id, expected, nil)
}

func (m *mux) dropConn(id uint32, expected net.Conn) bool {
	return m.removeStream(id, nil, expected)
}

func (m *mux) closeAll() {
	m.mu.Lock()
	streams := make([]*muxStream, 0, len(m.streams))
	for id, stream := range m.streams {
		streams = append(streams, stream)
		delete(m.streams, id)
	}
	pending := make([]*muxPending, 0, len(m.pending))
	for id, reservation := range m.pending {
		pending = append(pending, reservation)
		delete(m.pending, id)
	}
	m.mu.Unlock()
	for _, reservation := range pending {
		reservation.once.Do(func() { close(reservation.done) })
	}
	for _, stream := range streams {
		stream.once.Do(func() { close(stream.done) })
		_ = stream.conn.Close()
	}
}

// queueWrite copies one payload into the active or pending stream's bounded
// queue. Frames received while a broker dial is in flight are preserved and
// transferred when that dial succeeds; unknown stream IDs are discarded
// without allocating another frame buffer.
func (m *mux) queueWrite(id uint32, payload []byte) bool {
	m.mu.Lock()
	if stream := m.streams[id]; stream != nil {
		copyOfPayload := append([]byte(nil), payload...)
		select {
		case <-stream.done:
			m.mu.Unlock()
			return false
		case stream.writes <- copyOfPayload:
			m.mu.Unlock()
			return true
		default:
			delete(m.streams, id)
			m.mu.Unlock()
			stream.once.Do(func() { close(stream.done) })
			_ = stream.conn.Close()
			_ = m.send(id, frameClose, nil)
			return false
		}
	}
	if reservation := m.pending[id]; reservation != nil {
		copyOfPayload := append([]byte(nil), payload...)
		select {
		case <-reservation.done:
			m.mu.Unlock()
			return false
		case reservation.writes <- copyOfPayload:
			m.mu.Unlock()
			return true
		default:
			delete(m.pending, id)
			m.mu.Unlock()
			reservation.once.Do(func() { close(reservation.done) })
			_ = m.send(id, frameClose, nil)
			return false
		}
	}
	m.mu.Unlock()
	return false
}

func (m *mux) writePump(id uint32, stream *muxStream) {
	for {
		select {
		case <-stream.done:
			return
		case payload := <-stream.writes:
			for len(payload) > 0 {
				n, err := stream.conn.Write(payload)
				if err != nil || n == 0 {
					if m.dropStream(id, stream) {
						_ = m.send(id, frameClose, nil)
					}
					return
				}
				payload = payload[n:]
			}
		}
	}
}

// pump copies one connection into frames until it ends.
func (m *mux) pump(id uint32, conn net.Conn) {
	buffer := make([]byte, chunkBytes)
	for {
		n, err := conn.Read(buffer)
		if n > 0 && m.send(id, frameData, buffer[:n]) != nil {
			break
		}
		if err != nil {
			break
		}
	}
	// A stale reader must not close a newer stream that reused this ID.
	if m.dropConn(id, conn) {
		_ = m.send(id, frameClose, nil)
	}
}

// read dispatches incoming frames. open is nil on the side that only dials out.
func (m *mux) read(in io.Reader, open func(id uint32, target int)) error {
	defer m.closeAll()
	header := make([]byte, headerBytes)
	for {
		if _, err := io.ReadFull(in, header); err != nil {
			return err
		}
		id, size := binary.BigEndian.Uint32(header), binary.BigEndian.Uint32(header[5:])
		if size > chunkBytes {
			return errors.New("sandbox bridge frame is too large")
		}
		payload := make([]byte, size)
		if _, err := io.ReadFull(in, payload); err != nil {
			return err
		}
		switch header[4] {
		case frameOpen:
			if open == nil || len(payload) != 1 {
				return errors.New("unexpected sandbox bridge open")
			}
			open(id, int(payload[0]))
		case frameData:
			m.queueWrite(id, payload)
		case frameClose:
			m.drop(id)
		default:
			return errors.New("unknown sandbox bridge frame")
		}
	}
}

// ServeHost is the trusted end. It reads what the sandbox sends on in and dials
// only the addresses in targets; the sandbox chooses an index, never an address.
func ServeHost(in io.Reader, out io.Writer, targets []string) error {
	return serveHostWithDialContext(in, out, targets, func(ctx context.Context, address string) (net.Conn, error) {
		dialer := net.Dialer{Timeout: maxDialWait}
		return dialer.DialContext(ctx, "tcp", address)
	})
}

// serveHostWithDial keeps the shared reader independent from potentially slow
// broker connection attempts. The dialer is injectable for deterministic tests.
func serveHostWithDial(in io.Reader, out io.Writer, targets []string, dial func(string) (net.Conn, error)) error {
	if dial == nil {
		return errors.New("sandbox bridge dialer is required")
	}
	return serveHostWithDialContext(in, out, targets, func(_ context.Context, address string) (net.Conn, error) {
		return dial(address)
	})
}

// serveHostWithDialContext cancels in-flight broker dials as soon as the bridge
// reader exits, so malformed or closed pipes do not hold shutdown for the
// remaining dial timeout.
func serveHostWithDialContext(in io.Reader, out io.Writer, targets []string, dial func(context.Context, string) (net.Conn, error)) error {
	if len(targets) > 256 {
		return errors.New("sandbox bridge supports at most 256 target addresses")
	}
	if dial == nil {
		return errors.New("sandbox bridge dialer is required")
	}
	normalized := make([]string, len(targets))
	for index, target := range targets {
		host, port, err := net.SplitHostPort(target)
		if err != nil {
			return errors.New("sandbox bridge target must be a host:port pair")
		}
		normalized[index], err = loopbackAddress(host, port)
		if err != nil {
			return errors.New("sandbox bridge target must be a numeric loopback address")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := newMux(out)
	var dials sync.WaitGroup
	err := m.read(in, func(id uint32, target int) {
		if target < 0 || target >= len(normalized) {
			_ = m.send(id, frameClose, nil)
			return
		}
		reservation, reserved := m.reserveOpen(id)
		if !reserved {
			_ = m.send(id, frameClose, nil)
			return
		}
		dials.Add(1)
		go func() {
			defer dials.Done()
			conn, err := dial(ctx, normalized[target])
			if err != nil {
				m.failReserved(id, reservation)
				return
			}
			if !m.addReserved(id, reservation, conn) {
				_ = conn.Close()
				m.failReserved(id, reservation)
				return
			}
			go m.pump(id, conn)
		}()
	})
	cancel()
	dials.Wait()
	return err
}

// ServeSandbox is the end inside the sandbox: connections accepted by
// listeners[i] come out of the host connected to targets[i].
func ServeSandbox(in io.Reader, out io.Writer, listeners []net.Listener) error {
	if len(listeners) > 256 {
		return errors.New("sandbox bridge supports at most 256 target listeners")
	}
	m := newMux(out)
	for index, listener := range listeners {
		targetIndex := index
		go func() {
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				m.mu.Lock()
				m.next++
				id := m.next
				m.mu.Unlock()
				if !m.add(id, conn) {
					_ = conn.Close()
					continue
				}
				if err := m.send(id, frameOpen, []byte{byte(targetIndex)}); err != nil {
					m.dropConn(id, conn)
					return
				}
				go m.pump(id, conn)
			}
		}()
	}
	return m.read(in, nil)
}
