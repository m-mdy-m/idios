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
