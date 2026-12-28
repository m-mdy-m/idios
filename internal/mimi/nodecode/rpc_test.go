package nodecode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"idios/internal/mimi/engine"
)

type fakeProcess struct {
	stdinReader  *io.PipeReader
	stdinWriter  *io.PipeWriter
	stdoutReader *io.PipeReader
	stdoutWriter *io.PipeWriter
}

func newFakeProcess() *fakeProcess {
	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	return &fakeProcess{
		stdinReader: stdinReader, stdinWriter: stdinWriter,
		stdoutReader: stdoutReader, stdoutWriter: stdoutWriter,
	}
}
func (p *fakeProcess) Stdin() io.WriteCloser { return p.stdinWriter }
func (p *fakeProcess) Stdout() io.ReadCloser { return p.stdoutReader }
func (p *fakeProcess) Wait() error           { return nil }
func (p *fakeProcess) Kill() error {
	_ = p.stdinWriter.Close()
	_ = p.stdoutWriter.Close()
	return nil
}

type fakeLauncher struct {
	spec    LaunchSpec
	process *fakeProcess
	err     error
	called  bool
}

func (l *fakeLauncher) Launch(_ context.Context, spec LaunchSpec) (Process, error) {
	l.called = true
	l.spec = spec
	if l.err != nil {
		return nil, l.err
	}
	return l.process, nil
}

func TestRPCEngineRequiresSandboxLauncher(t *testing.T) {
	spec, _ := engineSpec(t)
	runtime := &RPCEngine{BinaryPath: "nodecode"}
	_, err := runtime.OpenSession(context.Background(), spec)
	if !errors.Is(err, ErrSandboxRequired) {
		t.Fatalf("OpenSession error = %v, want ErrSandboxRequired", err)
	}
}

func TestRPCEnginePassesOnlyPrivateAndDistributionFilesystems(t *testing.T) {
	spec, runtime := engineSpec(t)
	process := newFakeProcess()
	launcher := &fakeLauncher{process: process}
	runtime.Launcher = launcher
	session, err := runtime.OpenSession(context.Background(), spec)
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	defer session.Close()

	if !launcher.called {
		t.Fatal("sandbox launcher was not called")
	}
	launch := launcher.spec
	if !launch.NoHostHome || !launch.NoHostCredentials || !launch.NoUnapprovedMounts || launch.RawWorkspaceMounted {
		t.Fatalf("unsafe sandbox contract: %+v", launch)
	}
	if launch.NetworkPolicy != "loopback-brokers-only" || len(launch.AllowedNetworkDestinations) != 2 {
		t.Fatalf("expected only two loopback services to be reachable: %+v", launch)
	}
	if len(launch.Filesystem) != 2 ||
		!launch.Filesystem[0].ReadOnly || launch.Filesystem[0].ReadWrite ||
		!launch.Filesystem[1].ReadWrite || launch.Filesystem[1].ReadOnly {
		t.Fatalf("unexpected filesystem grants: %+v", launch.Filesystem)
	}
	expectedDistribution, err := filepath.EvalSymlinks(runtime.DistributionRoot)
	if err != nil {
		t.Fatal(err)
	}
	expectedPrivateHome, err := filepath.EvalSymlinks(spec.PrivateHome)
	if err != nil {
		t.Fatal(err)
	}
	if launch.Filesystem[0].Path != expectedDistribution || launch.Filesystem[1].Path != expectedPrivateHome {
		t.Fatalf("unexpected filesystem roots: %+v", launch.Filesystem)
	}
	if launch.WorkingDirectory != expectedPrivateHome {
		t.Fatalf("Nodecode working directory = %q, want private home %q", launch.WorkingDirectory, expectedPrivateHome)
	}
	if launch.Environment["NODECODE_HOME"] != expectedPrivateHome || launch.Environment["HOME"] != expectedPrivateHome {
		t.Fatalf("private Nodecode home missing from explicit environment: %+v", launch.Environment)
	}
	if launch.Environment["MIMI_WORKSPACE_GRANT_ID"] != spec.WorkspaceGrantID ||
		launch.Environment["MIMI_WORKSPACE_BROKER_TOKEN"] != spec.WorkspaceBrokerToken ||
		launch.Environment["MIMI_WORKSPACE_BROKER"] != spec.WorkspaceBrokerEndpoint ||
		launch.Environment["MIMI_WORKSPACE_SESSION_ID"] != spec.ID ||
		launch.Environment["NODECODE_ENDPOINT"] != spec.ModelProxyEndpoint ||
		launch.Environment["NODECODE_API_KEY"] != spec.ModelProxyToken ||
		launch.Environment["NODECODE_PROVIDER"] != spec.ProviderID ||
		launch.Environment["NODECODE_MODEL"] != spec.ModelID {
		t.Fatalf("scoped broker/model proxy environment missing: %+v", launch.Environment)
	}
	if _, leaked := launch.Environment["PATH"]; leaked {
		t.Fatalf("host PATH must not be inherited by default: %+v", launch.Environment)
	}
	if launch.RawWorkspaceMounted {
		t.Fatal("the raw user workspace must never be mounted into Nodecode eval")
	}
	if len(launch.Arguments) != 4 || launch.Arguments[0] != "rpc" || launch.Arguments[1] != spec.ID || launch.Arguments[2] != "--store" {
		t.Fatalf("Nodecode arguments = %#v", launch.Arguments)
	}
	expectedStoreParent, err := filepath.EvalSymlinks(filepath.Dir(spec.StorePath))
	if err != nil {
		t.Fatal(err)
	}
	expectedStore := filepath.Join(expectedStoreParent, filepath.Base(spec.StorePath))
	if launch.Arguments[3] != expectedStore {
		t.Fatalf("Nodecode store argument = %q, want %q", launch.Arguments[3], expectedStore)
	}

	// io.Pipe is synchronous: send the command concurrently with the read,
	// otherwise the writer blocks forever before the test starts consuming stdin.
	startTurnDone := make(chan error, 1)
	go func() {
		startTurnDone <- session.StartTurn(context.Background(), "Inspect the README.")
	}()
	reader := bufio.NewReader(process.stdinReader)
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read RPC request: %v", err)
	}
	var command map[string]any
	if err := <-startTurnDone; err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	if err := json.Unmarshal([]byte(line), &command); err != nil {
		t.Fatalf("decode RPC request: %v", err)
	}
	request, _ := command["request"].(map[string]any)
	if command["type"] != "start_turn" || request["prompt"] != "Inspect the README." {
		t.Fatalf("RPC request = %+v", command)
	}

	frameJSON := []byte("{\"payload\":{\"type\":\"turn.completed\"},\"cursor\":17}\n")
	writeDone := make(chan error, 1)
	go func() { _, writeErr := process.stdoutWriter.Write(frameJSON); writeDone <- writeErr }()
	select {
	case frame := <-session.Frames():
		if frame.Type != "turn.completed" || frame.SessionID != spec.ID || frame.Cursor != 17 {
			t.Fatalf("received frame = %+v", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the streamed RPC frame")
	}
	if err := <-writeDone; err != nil {
		t.Fatalf("write RPC frame: %v", err)
	}
	_ = process.stdoutWriter.Close()
	if err := session.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestRPCEnginePassesResumeCursorAndRejectsNegative(t *testing.T) {
	spec, runtime := engineSpec(t)
	spec.ResumeCursor = 17
	process := newFakeProcess()
	launcher := &fakeLauncher{process: process}
	runtime.Launcher = launcher
	session, err := runtime.OpenSession(context.Background(), spec)
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	if !launcher.called {
		t.Fatal("sandbox launcher was not called")
	}
	args := launcher.spec.Arguments
	if len(args) != 6 || args[0] != "rpc" || args[1] != spec.ID || args[2] != "--cursor" || args[3] != "17" || args[4] != "--store" {
		t.Fatalf("Nodecode arguments = %#v", args)
	}
	_ = process.stdoutWriter.Close()
	if err := session.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	negative, negativeRuntime := engineSpec(t)
	negative.ResumeCursor = -1
	negativeLauncher := &fakeLauncher{process: newFakeProcess()}
	negativeRuntime.Launcher = negativeLauncher
	if _, err := negativeRuntime.OpenSession(context.Background(), negative); err == nil || !strings.Contains(err.Error(), "cursor") {
		t.Fatalf("negative resume cursor error = %v", err)
	}
	if negativeLauncher.called {
		t.Fatal("sandbox was launched for a negative resume cursor")
	}
}

func TestRPCEngineRejectsRelativeDistributionPaths(t *testing.T) {
	spec, runtime := engineSpec(t)
	launcher := &fakeLauncher{process: newFakeProcess()}
	runtime.Launcher = launcher
	runtime.DistributionRoot = "relative/distribution"
	if _, err := runtime.OpenSession(context.Background(), spec); err == nil || !strings.Contains(err.Error(), "must be absolute") {
		t.Fatalf("OpenSession error = %v, want absolute path validation", err)
	}
	if launcher.called {
		t.Fatal("sandbox was launched for an invalid distribution path")
	}
}

func TestRPCEngineRequiresStoreInsidePrivateHome(t *testing.T) {
	spec, runtime := engineSpec(t)
	spec.StorePath = filepath.Join(t.TempDir(), "outside.sqlite")
	launcher := &fakeLauncher{process: newFakeProcess()}
	runtime.Launcher = launcher
	if _, err := runtime.OpenSession(context.Background(), spec); err == nil || !strings.Contains(err.Error(), "inside its private home") {
		t.Fatalf("OpenSession store path error = %v", err)
	}
	if launcher.called {
		t.Fatal("sandbox was launched for an out-of-home store path")
	}
}

func TestRPCEngineRejectsControlCharactersInProviderAndModelIDs(t *testing.T) {
	for _, value := range []string{"provider\rname", "model\nname", "model\x00name"} {
		spec, runtime := engineSpec(t)
		launcher := &fakeLauncher{process: newFakeProcess()}
		runtime.Launcher = launcher
		spec.ProviderID = value
		if _, err := runtime.OpenSession(context.Background(), spec); err == nil {
			t.Fatalf("OpenSession accepted control characters in provider/model identifier %q", value)
		}
		if launcher.called {
			t.Fatalf("sandbox was launched for invalid provider/model identifier %q", value)
		}
	}
}

func TestRPCEngineRequiresBrokerAndProxyEndpointsToBeLoopback(t *testing.T) {
	spec, runtime := engineSpec(t)
	for _, bad := range []string{"https://api.example.com", "http://192.0.2.10:43170", "http://localhost:43170/path", "http://user:pass@127.0.0.1:43170"} {
		spec.WorkspaceBrokerEndpoint = bad
		launcher := &fakeLauncher{process: newFakeProcess()}
		runtime.Launcher = launcher
		if _, err := runtime.OpenSession(context.Background(), spec); err == nil {
			t.Fatalf("OpenSession with untrusted broker %q unexpectedly succeeded", bad)
		}
		if launcher.called {
			t.Fatalf("sandbox was launched with untrusted broker %q", bad)
		}
	}
}

func engineSpec(t *testing.T) (engine.SessionSpec, *RPCEngine) {
	t.Helper()
	dist := t.TempDir()
	binary := filepath.Join(dist, "nodecode.exe")
	if err := os.WriteFile(binary, []byte("binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	privateHome := t.TempDir()
	spec := engine.SessionSpec{
		ID:                      "mimi-test-session",
		WorkspaceGrantID:        "workspace-grant-1",
		WorkspaceBrokerEndpoint: "http://127.0.0.1:43171",
		WorkspaceBrokerToken:    "scoped-session-token",
		ModelProxyEndpoint:      "http://127.0.0.1:43172",
		ModelProxyToken:         "scoped-model-proxy-token",
		ProviderID:              "openai-completions",
		ModelID:                 "test-model",
		PrivateHome:             privateHome,
		StorePath:               filepath.Join(privateHome, "store.sqlite"),
	}
	return spec, &RPCEngine{BinaryPath: binary, DistributionRoot: dist}
}

func TestRPCSessionAcceptsAReplayAsLargeAsNodecodeSends(t *testing.T) {
	spec, runtime := engineSpec(t)
	process := newFakeProcess()
	runtime.Launcher = &fakeLauncher{process: process}
	session, err := runtime.OpenSession(context.Background(), spec)
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	replay := `{"cursor":9,"payload":{"type":"session_stream_resumed","text":"` + strings.Repeat("x", 3<<20) + `"}}` + "\n"
	go func() {
		_, _ = io.WriteString(process.stdoutWriter, replay)
		_ = process.stdoutWriter.Close()
	}()
	frame, ok := <-session.Frames()
	if !ok || frame.Cursor != 9 || frame.Type != "session_stream_resumed" {
		t.Fatalf("frame = %q cursor %d ok %v: %v", frame.Type, frame.Cursor, ok, <-session.Errors())
	}
	if err := session.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
