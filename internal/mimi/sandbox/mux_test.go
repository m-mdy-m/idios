package sandbox

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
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
	_ = fastPeer.SetReadDeadline(time.Now().Add(3 * time.Second))
	got := make([]byte, len("fast"))
	if _, err := io.ReadFull(fastPeer, got); err != nil {
		t.Fatalf("read from fast stream while slow stream is blocked: %v", err)
	}
	if string(got) != "fast" {
		t.Fatalf("fast stream received %q", got)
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
		t.Fatalf("slow stream accepted %d queued writes, want at most one in-flight plus %d queued frames", accepted, maxQueuedWritesPerStream)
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

func TestSlowBrokerDialDoesNotBlockTheBridgeReader(t *testing.T) {
	frame := func(id uint32, target byte) []byte {
		header := make([]byte, headerBytes+1)
		binary.BigEndian.PutUint32(header, id)
		header[4] = frameOpen
		binary.BigEndian.PutUint32(header[5:], 1)
		header[headerBytes] = target
		return header
	}
	input := append(frame(1, 0), frame(2, 1)...)
	firstStarted := make(chan struct{})
	secondStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	result := make(chan error, 1)

	go func() {
		result <- serveHostWithDial(bytes.NewReader(input), &bytes.Buffer{},
			[]string{"127.0.0.1:43171", "127.0.0.1:43172"},
			func(address string) (net.Conn, error) {
				switch address {
				case "127.0.0.1:43171":
					close(firstStarted)
					<-releaseFirst
				case "127.0.0.1:43172":
					close(secondStarted)
				default:
					return nil, errors.New("unexpected target")
				}
				return nil, errors.New("test dial failure")
			})
	}()

	select {
	case <-firstStarted:
	case <-time.After(3 * time.Second):
		close(releaseFirst)
		t.Fatal("the first broker dial did not start")
	}

	secondWasStarted := false
	select {
	case <-secondStarted:
		secondWasStarted = true
	case <-time.After(time.Second):
	}
	close(releaseFirst)
	if err := <-result; err != io.EOF {
		t.Fatalf("ServeHost returned %v, want EOF after the two open frames", err)
	}
	if !secondWasStarted {
		t.Fatal("the second broker dial waited for the first dial to finish")
	}
}

func TestHostCancelsPendingBrokerDialsWhenBridgeCloses(t *testing.T) {
	header := make([]byte, headerBytes+1)
	binary.BigEndian.PutUint32(header, 1)
	header[4] = frameOpen
	binary.BigEndian.PutUint32(header[5:], 1)
	header[headerBytes] = 0

	started := make(chan struct{})
	canceled := make(chan struct{})
	start := time.Now()
	err := serveHostWithDialContext(bytes.NewReader(header), &bytes.Buffer{}, []string{"127.0.0.1:43173"},
		func(ctx context.Context, address string) (net.Conn, error) {
			if address != "127.0.0.1:43173" {
				return nil, errors.New("unexpected broker address")
			}
			close(started)
			<-ctx.Done()
			close(canceled)
			return nil, ctx.Err()
		})
	if err != io.EOF {
		t.Fatalf("serveHostWithDialContext returned %v, want EOF", err)
	}
	select {
	case <-started:
	default:
		t.Fatal("broker dial was not started")
	}
	select {
	case <-canceled:
	default:
		t.Fatal("pending broker dial was not canceled")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("bridge shutdown waited %s for a canceled broker dial", elapsed)
	}
}

func TestServeSandboxRejectsTooManyTargetListeners(t *testing.T) {
	if err := ServeSandbox(nil, nil, make([]net.Listener, 257)); err == nil {
		t.Fatal("ServeSandbox accepted more than 256 target listeners")
	}
}

func TestServeHostRejectsTooManyTargetAddresses(t *testing.T) {
	targets := make([]string, 257)
	for index := range targets {
		targets[index] = "127.0.0.1:43170"
	}
	if err := ServeHost(bytes.NewReader(nil), &bytes.Buffer{}, targets); err == nil {
		t.Fatal("ServeHost accepted more than 256 target addresses")
	}
}

func TestStaleBrokerDialCannotAttachToReusedStreamID(t *testing.T) {
	m := newMux(io.Discard)
	oldReservation, ok := m.reserveOpen(7)
	if !ok {
		t.Fatal("could not reserve the original stream ID")
	}

	// A close cancels the original pending dial. The runtime may then reuse
	// the ID before the old dial goroutine returns.
	m.drop(7)
	newReservation, ok := m.reserveOpen(7)
	if !ok {
		t.Fatal("could not reserve the reused stream ID")
	}
	if oldReservation == newReservation {
		t.Fatal("a reused stream ID received the old reservation token")
	}

	oldConn, oldPeer := net.Pipe()
	defer oldPeer.Close()
	if m.addReserved(7, oldReservation, oldConn) {
		t.Fatal("a stale broker dial attached to the reused stream ID")
	}
	_ = oldConn.Close()
	m.failReserved(7, oldReservation)
	if m.pending[7] != newReservation {
		t.Fatal("a stale broker dial removed the new reservation")
	}

	newConn, newPeer := net.Pipe()
	defer newPeer.Close()
	if !m.addReserved(7, newReservation, newConn) {
		t.Fatal("the current broker dial could not attach to its reservation")
	}
	if m.get(7) != newConn {
		t.Fatal("the new reservation did not own the active stream")
	}
	m.closeAll()
}

func TestFramesReceivedDuringBrokerDialAreDeliveredAfterConnect(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()

	hostConn, brokerPeer := net.Pipe()
	defer brokerPeer.Close()
	dialStarted := make(chan struct{})
	releaseDial := make(chan struct{})
	result := make(chan error, 1)
	output := &bytes.Buffer{}

	go func() {
		result <- serveHostWithDial(reader, output, []string{"127.0.0.1:43173"}, func(address string) (net.Conn, error) {
			if address != "127.0.0.1:43173" {
				return nil, errors.New("unexpected broker address")
			}
			close(dialStarted)
			<-releaseDial
			return hostConn, nil
		})
	}()

	open := make([]byte, headerBytes+1)
	binary.BigEndian.PutUint32(open, 11)
	open[4] = frameOpen
	binary.BigEndian.PutUint32(open[5:], 1)
	open[headerBytes] = 0
	if _, err := writer.Write(open); err != nil {
		t.Fatal(err)
	}
	select {
	case <-dialStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("broker dial did not start")
	}

	payload := []byte("request arrived before connect")
	data := make([]byte, headerBytes+len(payload))
	binary.BigEndian.PutUint32(data, 11)
	data[4] = frameData
	binary.BigEndian.PutUint32(data[5:], uint32(len(payload)))
	copy(data[headerBytes:], payload)
	if _, err := writer.Write(data); err != nil {
		t.Fatal(err)
	}

	close(releaseDial)
	_ = brokerPeer.SetReadDeadline(time.Now().Add(3 * time.Second))
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(brokerPeer, got); err != nil {
		t.Fatalf("read buffered request after broker connection: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("broker received %q, want %q", got, payload)
	}

	_ = writer.Close()
	if err := <-result; err != io.EOF {
		t.Fatalf("serveHostWithDial returned %v, want EOF", err)
	}
}

func TestPendingBrokerDialHasBoundedPreConnectBuffer(t *testing.T) {
	m := newMux(io.Discard)
	reservation, ok := m.reserveOpen(3)
	if !ok {
		t.Fatal("could not reserve broker stream")
	}
	for index := 0; index < maxQueuedWritesPerStream; index++ {
		if !m.queueWrite(3, []byte("queued")) {
			t.Fatalf("pre-connect frame %d was unexpectedly rejected", index)
		}
	}
	if m.queueWrite(3, []byte("overflow")) {
		t.Fatal("pending broker accepted more than its bounded pre-connect queue")
	}
	if m.pending[3] != nil {
		t.Fatal("overflow did not cancel the pending broker reservation")
	}
	conn, peer := net.Pipe()
	defer peer.Close()
	if m.addReserved(3, reservation, conn) {
		t.Fatal("a cancelled pending reservation accepted a late connection")
	}
	_ = conn.Close()
}

type failingFrameWriter struct{}

func (failingFrameWriter) Write([]byte) (int, error) {
	return 0, errors.New("simulated bridge pipe failure")
}

func TestServeSandboxDropsStreamWhenOpenFrameCannotBeSent(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	reader, writer := io.Pipe()
	defer writer.Close()
	result := make(chan error, 1)
	go func() {
		result <- ServeSandbox(reader, failingFrameWriter{}, []net.Listener{listener})
	}()

	client, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(3 * time.Second))
	buffer := make([]byte, 1)
	if _, err := client.Read(buffer); err != io.EOF {
		t.Fatalf("client read after frameOpen failure = %v, want EOF", err)
	}

	_ = writer.Close()
	if err := <-result; err != io.EOF {
		t.Fatalf("ServeSandbox returned %v, want EOF", err)
	}
}
