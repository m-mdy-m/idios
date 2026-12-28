package nodecode

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"idios/internal/mimi/engine"
	"idios/internal/mimi/modelproxy"
)

// These tests drive the pinned Nodecode release. They are skipped unless
// IDIOS_NODECODE_BIN names the executable of an extracted, verified archive:
//
//	IDIOS_NODECODE_BIN=/path/nodecode-…/nodecode go test ./internal/mimi/nodecode/ -run Real -v
//
// On Windows the run goes through the real sandbox (sandboxed_windows_test.go).
// Elsewhere the launcher below is NOT a sandbox. It exists only in tests, where
// the model is a local fake that returns plain text and therefore cannot make
// Nodecode evaluate code or run a command.

// testRuntime says how to start the binary under test.
var testRuntime = func(_ *testing.T, binary string) *RPCEngine {
	return &RPCEngine{BinaryPath: binary, DistributionRoot: filepath.Dir(binary), Launcher: unsandboxedTestLauncher{}}
}

type unsandboxedTestLauncher struct{}

func (unsandboxedTestLauncher) Launch(ctx context.Context, spec LaunchSpec) (Process, error) {
	command := exec.CommandContext(ctx, spec.BinaryPath, spec.Arguments...)
	command.Dir = spec.WorkingDirectory
	command.Env = []string{"PATH=/usr/bin:/bin"}
	if runtime.GOOS == "windows" {
		// A Windows process cannot open sockets or load its DLLs without these.
		command.Env = []string{"PATH=" + os.Getenv("PATH"), "SystemRoot=" + os.Getenv("SystemRoot"), "TEMP=" + os.TempDir()}
	}
	for key, value := range spec.Environment {
		command.Env = append(command.Env, key+"="+value)
	}
	stdin, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := command.Start(); err != nil {
		return nil, err
	}
	return &testProcess{command: command, stdin: stdin, stdout: stdout}, nil
}

type testProcess struct {
	command *exec.Cmd
	stdin   io.WriteCloser
	stdout  io.ReadCloser
}

func (p *testProcess) Stdin() io.WriteCloser { return p.stdin }
func (p *testProcess) Stdout() io.ReadCloser { return p.stdout }
func (p *testProcess) Wait() error           { return p.command.Wait() }
func (p *testProcess) Kill() error           { return p.command.Process.Kill() }

func TestRealNodecodeRunsTurnsAndResumesFromTheCursor(t *testing.T) {
	binary := os.Getenv("IDIOS_NODECODE_BIN")
	if binary == "" {
		t.Skip("set IDIOS_NODECODE_BIN to run against the pinned Nodecode release")
	}

	var mu sync.Mutex
	var paths, keys []string
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		keys = append(keys, r.Header.Get("Authorization"))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		for _, choice := range []string{
			`{"index":0,"delta":{"role":"assistant","content":"pong from the fake model"}}`,
			`{"index":0,"delta":{},"finish_reason":"stop"}`,
		} {
			fmt.Fprintf(w, "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[%s]}\n\n", choice)
		}
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer model.Close()
	proxy, err := modelproxy.Start(modelproxy.Upstream{URL: model.URL + "/v1/chat/completions", APIKey: "real-key", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()
	broker := httptest.NewServer(http.NotFoundHandler())
	defer broker.Close()

	home := t.TempDir()
	rpcEngine := testRuntime(t, binary)
	spec := engine.SessionSpec{
		ID: "s-mimi-real", WorkspaceGrantID: "grant", WorkspaceBrokerEndpoint: broker.URL, WorkspaceBrokerToken: "broker-token",
		ModelProxyEndpoint: proxy.Endpoint(), ModelProxyToken: proxy.Token(), ProviderID: "openai-completions", ModelID: "m",
		PrivateHome: home, StorePath: filepath.Join(home, "store.sqlite"),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	manager := NewManager(rpcEngine, nil)
	defer manager.Close()

	session, err := manager.Acquire(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, prompt := range []string{"first", "second"} {
		if err := session.StartTurn(ctx, prompt); err != nil {
			t.Fatal(err)
		}
		if answer := readTurn(t, ctx, session); !strings.Contains(answer, "pong from the fake model") {
			t.Fatalf("turn %q ended without the model's answer:\n%s", prompt, answer)
		}
	}
	mu.Lock()
	t.Logf("model requests: %v", paths)
	for i, key := range keys {
		if key != "Bearer real-key" || paths[i] != "/v1/chat/completions" {
			t.Fatalf("request %d did not come through the proxy: %s", i, paths[i])
		}
	}
	if len(keys) == 0 {
		t.Fatal("the model was never called")
	}
	mu.Unlock()

	resumed, err := manager.Restart(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case frame := <-resumed.Frames():
		var replay struct {
			Payload struct {
				ResumedAfter int64             `json:"resumed_after"`
				Frames       []json.RawMessage `json:"accumulated_frames"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(frame.Raw, &replay); err != nil {
			t.Fatal(err)
		}
		if replay.Payload.ResumedAfter <= 0 || len(replay.Payload.Frames) != 0 {
			t.Fatalf("restart replayed consumed frames: %s", frame.Raw)
		}
	case <-ctx.Done():
		t.Fatal("no replay after restart")
	}
}

// readTurn reads until the running turn ends and returns the frames it saw.
func readTurn(t *testing.T, ctx context.Context, session engine.Session) string {
	t.Helper()
	var seen strings.Builder
	for {
		select {
		case frame, ok := <-session.Frames():
			if !ok {
				t.Fatalf("session closed during a turn:\n%s", seen.String())
			}
			seen.Write(frame.Raw)
			seen.WriteByte('\n')
			switch eventType(frame.Raw) {
			case "turn.completed":
				return seen.String()
			case "turn.failed", "turn.cancelled":
				t.Fatalf("turn did not complete:\n%s", seen.String())
			}
		case <-ctx.Done():
			t.Fatalf("turn timed out:\n%s", seen.String())
		}
	}
}

// eventType names the durable event a frame carries, or the frame's own type.
func eventType(raw []byte) string {
	var frame struct {
		Payload struct {
			Type  string `json:"type"`
			Frame struct {
				Event struct {
					Type string `json:"type"`
				} `json:"event"`
			} `json:"frame"`
		} `json:"payload"`
	}
	_ = json.Unmarshal(raw, &frame)
	if frame.Payload.Frame.Event.Type != "" {
		return frame.Payload.Frame.Event.Type
	}
	return frame.Payload.Type
}
