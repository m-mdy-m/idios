package nodecode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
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
	runtime := &RPCEngine{BinaryPath: "nodecode"}
	_, err := runtime.OpenSession(context.Background(), engineSpec(t))
	if !errors.Is(err, ErrSandboxRequired) {
		t.Fatalf("OpenSession error = %v, want ErrSandboxRequired", err)
	}
}

func TestRPCEnginePassesRestrictiveSandboxContractAndStreamsRPC(t *testing.T) {
	process := newFakeProcess()
	launcher := &fakeLauncher{process: process}
	runtime := &RPCEngine{BinaryPath: "nodecode", Launcher: launcher}
	spec := engineSpec(t)

	session, err := runtime.OpenSession(context.Background(), spec)
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	defer session.Close()

	if !launcher.called {
		t.Fatal("sandbox launcher was not called")
	}
	launch := launcher.spec
	if !launch.WorkspaceReadOnly || !launch.NoHostHome || !launch.NoHostCredentials || !launch.NoUnapprovedMounts {
		t.Fatalf("unsafe sandbox contract: %+v", launch)
	}
	if launch.NetworkPolicy != "model-provider-proxy-only" {
		t.Fatalf("network policy = %q", launch.NetworkPolicy)
	}
	if launch.WorkingDirectory != launch.WorkspaceRoot || launch.WorkspaceRoot == "" {
		t.Fatalf("unexpected workspace working directory: %+v", launch)
	}
	if len(launch.Arguments) != 4 || launch.Arguments[0] != "rpc" || launch.Arguments[1] != spec.ID || launch.Arguments[2] != "--store" {
		t.Fatalf("Nodecode arguments = %#v", launch.Arguments)
	}

	if err := session.StartTurn(context.Background(), "Inspect the README."); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	reader := bufio.NewReader(process.stdinReader)
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read RPC request: %v", err)
	}
	var command map[string]any
	if err := json.Unmarshal([]byte(line), &command); err != nil {
		t.Fatalf("decode RPC request: %v", err)
	}
	request, _ := command["request"].(map[string]any)
	if command["type"] != "start_turn" || request["prompt"] != "Inspect the README." {
		t.Fatalf("RPC request = %+v", command)
	}

	frameJSON := []byte("{\"payload\":{\"type\":\"turn.completed\"},\"cursor\":17}\n")
	writeDone := make(chan error, 1)
	go func() {
		_, writeErr := process.stdoutWriter.Write(frameJSON)
		writeDone <- writeErr
	}()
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

func TestRPCEngineRejectsRelativeWorkspacePaths(t *testing.T) {
	launcher := &fakeLauncher{process: newFakeProcess()}
	runtime := &RPCEngine{BinaryPath: "nodecode", Launcher: launcher}
	spec := engineSpec(t)
	spec.WorkspaceRoot = "relative/workspace"

	_, err := runtime.OpenSession(context.Background(), spec)
	if err == nil || !strings.Contains(err.Error(), "must be absolute") {
		t.Fatalf("OpenSession error = %v, want absolute path validation", err)
	}
	if launcher.called {
		t.Fatal("sandbox was launched for an invalid path")
	}
}

func engineSpec(t *testing.T) engine.SessionSpec {
	t.Helper()
	root := t.TempDir()
	return engine.SessionSpec{
		ID:            "mimi-test-session",
		WorkspaceRoot: root,
		PrivateHome:   filepath.Join(t.TempDir(), "nodecode-home"),
		StorePath:     filepath.Join(t.TempDir(), "nodecode.sqlite"),
	}
}
