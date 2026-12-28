// Package sandbox runs the agent runtime with no network and no view of the
// user's files. Its only way out is a pair of inherited pipes, over which the
// host forwards connections to a fixed list of loopback services.
package sandbox

import (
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
	// A stalled destination can retain at most this many complete frames
	// beyond the one currently being written to its socket.
	maxQueuedWritesPerStream = 8
	maxDialWait              = 2 * time.Second
)

type muxStream struct {
	conn      net.Conn
	writes    chan []byte
	connected chan struct{}
	done      chan struct{}
	once      sync.Once
}

// mux carries several connections over one pipe in each direction. Every
// destination has its own bounded write queue and worker: a slow socket cannot
// block frame dispatch for another stream.
type mux struct {
	out     io.Writer
	writeMu sync.Mutex
	mu      sync.Mutex
	streams map[uint32]*muxStream
	next    uint32
}

func newMux(out io.Writer) *mux {
	return &mux{out: out, streams: map[uint32]*muxStream{}}
}

func (m *mux) send(id uint32, kind byte, payload []byte) error {
	frame := make([]byte, headerBytes+len(payload))
	binary.BigEndian.PutUint32(frame, id)
	frame[4] = kind
	binary.BigEndian.PutUint32(frame[5:], uint32(len(payload)))
	copy(frame[headerBytes:], payload)

	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	for len(frame) > 0 {
		n, err := m.out.Write(frame)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		frame = frame[n:]
	}
	return nil
}

func newMuxStream(conn net.Conn) *muxStream {
	stream := &muxStream{
		conn:      conn,
		writes:    make(chan []byte, maxQueuedWritesPerStream),
		connected: make(chan struct{}),
		done:      make(chan struct{}),
	}
	if conn != nil {
		close(stream.connected)
	}
	return stream
}

// reserve creates a stream before a host dial starts. Incoming data can be
// queued while the connection is being established, so moving dial off the
// shared reader never loses the first request bytes.
func (m *mux) reserve(id uint32) *muxStream {
	m.mu.Lock()
	if _, exists := m.streams[id]; exists || len(m.streams) >= maxStreams {
		m.mu.Unlock()
		return nil
	}
	stream := newMuxStream(nil)
	m.streams[id] = stream
	m.mu.Unlock()
	go m.writePump(id, stream)
	return stream
}

func (m *mux) connect(id uint32, expected *muxStream, conn net.Conn) bool {
	m.mu.Lock()
	if m.streams[id] != expected {
		m.mu.Unlock()
		return false
	}
	expected.conn = conn
	close(expected.connected)
	m.mu.Unlock()
	return true
}

func (m *mux) add(id uint32, conn net.Conn) bool {
	stream := m.reserve(id)
	if stream == nil {
		return false
	}
	if !m.connect(id, stream, conn) {
		_ = conn.Close()
		return false
	}
	return true
}

func (m *mux) getStream(id uint32) *muxStream {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.streams[id]
}

func (m *mux) get(id uint32) net.Conn {
	m.mu.Lock()
	defer m.mu.Unlock()
	if stream := m.streams[id]; stream != nil {
		return stream.conn
	}
	return nil
}

func (m *mux) removeStream(id uint32, expected *muxStream, expectedConn net.Conn) bool {
	m.mu.Lock()
	stream := m.streams[id]
	if stream == nil || expected != nil && stream != expected ||
		expectedConn != nil && stream.conn != expectedConn {
		m.mu.Unlock()
		return false
	}
	delete(m.streams, id)
	conn := stream.conn
	m.mu.Unlock()

	stream.once.Do(func() { close(stream.done) })
	if conn != nil {
		_ = conn.Close()
	}
	return true
}

func (m *mux) drop(id uint32) {
	m.removeStream(id, nil, nil)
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
	m.mu.Unlock()
	for _, stream := range streams {
		stream.once.Do(func() { close(stream.done) })
		if stream.conn != nil {
			_ = stream.conn.Close()
		}
	}
}

// queueWrite copies one payload into the destination's bounded queue. It never
// waits for the destination socket to become writable.
func (m *mux) queueWrite(id uint32, payload []byte) bool {
	stream := m.getStream(id)
	if stream == nil {
		return false
	}
	copyOfPayload := append([]byte(nil), payload...)
	select {
	case <-stream.done:
		return false
	case stream.writes <- copyOfPayload:
		return true
	default:
		if m.dropStream(id, stream) {
			_ = m.send(id, frameClose, nil)
		}
		return false
	}
}

func (m *mux) writePump(id uint32, stream *muxStream) {
	select {
	case <-stream.done:
		return
	case <-stream.connected:
	}
	conn := stream.conn
	if conn == nil {
		return
	}
	for {
		select {
		case <-stream.done:
			return
		case payload := <-stream.writes:
			for len(payload) > 0 {
				n, err := conn.Write(payload)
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
	// A late reader cannot close a new stream that has reused this ID.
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
// only numeric loopback addresses from targets; the sandbox chooses an index,
// never an address. Each dial runs independently so it cannot stall frame
// dispatch for the remaining streams.
func ServeHost(in io.Reader, out io.Writer, targets []string) error {
	if len(targets) > 256 {
		return errors.New("sandbox bridge supports at most 256 target addresses")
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

	m := newMux(out)
	return m.read(in, func(id uint32, target int) {
		if target < 0 || target >= len(normalized) {
			_ = m.send(id, frameClose, nil)
			return
		}
		stream := m.reserve(id)
		if stream == nil {
			_ = m.send(id, frameClose, nil)
			return
		}
		address := normalized[target]
		go func() {
			conn, err := net.DialTimeout("tcp", address, maxDialWait)
			if err != nil {
				if m.dropStream(id, stream) {
					_ = m.send(id, frameClose, nil)
				}
				return
			}
			if !m.connect(id, stream, conn) {
				_ = conn.Close()
				return
			}
			go m.pump(id, conn)
		}()
	})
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
				if !m.add(id, conn) || m.send(id, frameOpen, []byte{byte(targetIndex)}) != nil {
					m.drop(id)
					_ = conn.Close()
					continue
				}
				go m.pump(id, conn)
			}
		}()
	}
	return m.read(in, nil)
}
