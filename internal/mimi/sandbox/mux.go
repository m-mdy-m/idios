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
)

const (
	frameOpen byte = iota // payload: one byte, the target's index
	frameData
	frameClose

	headerBytes = 9
	chunkBytes  = 32 << 10
	// maxStreams bounds what a hostile runtime can make the host open.
	maxStreams = 16
)

// mux carries several connections over one pipe in each direction.
type mux struct {
	out     io.Writer
	writeMu sync.Mutex
	mu      sync.Mutex
	streams map[uint32]net.Conn
	next    uint32
}

func newMux(out io.Writer) *mux { return &mux{out: out, streams: map[uint32]net.Conn{}} }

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
	defer m.mu.Unlock()
	if _, taken := m.streams[id]; taken || len(m.streams) >= maxStreams {
		return false
	}
	m.streams[id] = conn
	return true
}

func (m *mux) get(id uint32) net.Conn {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.streams[id]
}

func (m *mux) drop(id uint32) {
	m.mu.Lock()
	conn := m.streams[id]
	delete(m.streams, id)
	m.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

func (m *mux) closeAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, conn := range m.streams {
		_ = conn.Close()
		delete(m.streams, id)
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
	// Only the side that still holds the stream announces its end.
	if m.get(id) != nil {
		m.drop(id)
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
			if conn := m.get(id); conn != nil {
				if _, err := conn.Write(payload); err != nil {
					m.drop(id)
					_ = m.send(id, frameClose, nil)
				}
			}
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
	m := newMux(out)
	return m.read(in, func(id uint32, target int) {
		if target >= 0 && target < len(targets) {
			// The targets are loopback listeners of this process.
			if conn, err := net.Dial("tcp", targets[target]); err == nil {
				if m.add(id, conn) {
					go m.pump(id, conn)
					return
				}
				_ = conn.Close()
			}
		}
		_ = m.send(id, frameClose, nil)
	})
}

// ServeSandbox is the end inside the sandbox: connections accepted by
// listeners[i] come out of the host connected to targets[i].
func ServeSandbox(in io.Reader, out io.Writer, listeners []net.Listener) error {
	m := newMux(out)
	for index, listener := range listeners {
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
				if !m.add(id, conn) || m.send(id, frameOpen, []byte{byte(index)}) != nil {
					_ = conn.Close()
					continue
				}
				go m.pump(id, conn)
			}
		}()
	}
	return m.read(in, nil)
}
