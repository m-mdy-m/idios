package sandbox

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBridgeCarriesConcurrentRequestsToTheirTargets(t *testing.T) {
	echo := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			io.WriteString(w, name+":")
			w.Write(body)
		}))
	}
	first, second := echo("first"), echo("second")
	defer first.Close()
	defer second.Close()

	upRead, upWrite := io.Pipe()
	downRead, downWrite := io.Pipe()
	defer upWrite.Close()
	defer downWrite.Close()
	var listeners []net.Listener
	for range 2 {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		listeners = append(listeners, listener)
	}
	go ServeHost(upRead, downWrite, []string{first.Listener.Addr().String(), second.Listener.Addr().String()})
	go ServeSandbox(downRead, upWrite, listeners)

	large := strings.Repeat("x", 5*chunkBytes+7)
	var wait sync.WaitGroup
	for i := range 8 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			name := []string{"first", "second"}[i%2]
			response, err := http.Post("http://"+listeners[i%2].Addr().String(), "text/plain", strings.NewReader(large))
			if err != nil {
				t.Error(err)
				return
			}
			defer response.Body.Close()
			answer, _ := io.ReadAll(response.Body)
			if string(answer) != name+":"+large {
				t.Errorf("request %d got %d bytes", i, len(answer))
			}
		}()
	}
	wait.Wait()
}

func TestHostRefusesUnknownTargetsAndHugeFrames(t *testing.T) {
	frame := func(kind byte, size uint32, payload ...byte) []byte {
		header := make([]byte, headerBytes)
		binary.BigEndian.PutUint32(header, 7)
		header[4] = kind
		binary.BigEndian.PutUint32(header[5:], size)
		return append(header, payload...)
	}
	var sent bytes.Buffer
	if err := ServeHost(bytes.NewReader(frame(frameOpen, 1, 9)), &sent, nil); err != io.EOF {
		t.Fatal(err)
	}
	if !bytes.Equal(sent.Bytes(), frame(frameClose, 0)) {
		t.Fatalf("an unknown target was not closed: %x", sent.Bytes())
	}
	if err := ServeHost(bytes.NewReader(frame(frameData, 1<<30)), &sent, nil); err == nil || err == io.EOF {
		t.Fatalf("a huge frame was accepted: %v", err)
	}
}

func TestHostRejectsNonLoopbackBrokerTargets(t *testing.T) {
	for _, target := range []string{"8.8.8.8:443", "example.com:443", "localhost.example.com:43170"} {
		if err := ServeHost(bytes.NewReader(nil), &bytes.Buffer{}, []string{target}); err == nil {
			t.Errorf("ServeHost accepted non-loopback target %q", target)
		}
	}
}

func TestSlowDestinationDoesNotBlockOtherStreams(t *testing.T) {
	m := newMux(io.Discard)
	defer m.closeAll()

	slowLocal, slowPeer := net.Pipe()
	defer slowPeer.Close()
	if !m.add(1, slowLocal) {
		t.Fatal("could not add slow stream")
	}
	if !m.queueWrite(1, []byte("blocked")) {
		t.Fatal("could not queue write to the slow stream")
	}

	fastLocal, fastPeer := net.Pipe()
	defer fastPeer.Close()
	if !m.add(2, fastLocal) {
		t.Fatal("could not add fast stream")
	}
	if !m.queueWrite(2, []byte("fast")) {
		t.Fatal("fast stream write was blocked by the slow stream")
	}
	_ = fastPeer.SetReadDeadline(time.Now().Add(time.Second))
	got := make([]byte, len("fast"))
	if _, err := io.ReadFull(fastPeer, got); err != nil {
		t.Fatalf("read from fast stream while slow stream is blocked: %v", err)
	}
	if string(got) != "fast" {
		t.Fatalf("fast stream received %q", got)
	}
}

func TestPendingStreamQueuesDataUntilDialCompletes(t *testing.T) {
	m := newMux(io.Discard)
	defer m.closeAll()

	stream := m.reserve(7)
	if stream == nil {
		t.Fatal("could not reserve stream")
	}
	if !m.queueWrite(7, []byte("early request")) {
		t.Fatal("could not queue data while stream is connecting")
	}

	local, peer := net.Pipe()
	defer peer.Close()
	if !m.connect(7, stream, local) {
		t.Fatal("could not attach the completed dial to its pending stream")
	}
	_ = peer.SetReadDeadline(time.Now().Add(time.Second))
	got := make([]byte, len("early request"))
	if _, err := io.ReadFull(peer, got); err != nil {
		t.Fatalf("read queued data after connection: %v", err)
	}
	if string(got) != "early request" {
		t.Fatalf("received %q", got)
	}
}

func TestSlowDestinationHasABoundedWriteQueue(t *testing.T) {
	m := newMux(io.Discard)
	defer m.closeAll()

	slowLocal, slowPeer := net.Pipe()
	defer slowPeer.Close()
	if !m.add(1, slowLocal) {
		t.Fatal("could not add slow stream")
	}
	accepted := 0
	for i := 0; i < maxQueuedWritesPerStream+4; i++ {
		if m.queueWrite(1, []byte("blocked")) {
			accepted++
		} else {
			break
		}
	}
	if accepted > maxQueuedWritesPerStream+1 {
		t.Fatalf("slow stream accepted %d frames, want at most one in-flight plus %d queued frames", accepted, maxQueuedWritesPerStream)
	}
	if m.get(1) != nil {
		t.Fatal("slow stream was not dropped after its bounded queue filled")
	}
}

func TestStaleStreamWorkerCannotDropReusedID(t *testing.T) {
	m := newMux(io.Discard)
	defer m.closeAll()

	oldConn, oldPeer := net.Pipe()
	defer oldPeer.Close()
	if !m.add(7, oldConn) {
		t.Fatal("could not add original stream")
	}
	oldStream := m.getStream(7)
	m.drop(7)

	newConn, newPeer := net.Pipe()
	defer newPeer.Close()
	if !m.add(7, newConn) {
		t.Fatal("could not reuse the closed stream ID")
	}

	if m.dropStream(7, oldStream) {
		t.Fatal("stale writer removed a newer stream with the same ID")
	}
	if m.dropConn(7, oldConn) {
		t.Fatal("stale reader removed a newer stream with the same ID")
	}
	if m.get(7) != newConn {
		t.Fatal("the newer stream was removed by a stale worker")
	}
}
