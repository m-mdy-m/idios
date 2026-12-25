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
func (p *fakeProcess) Wait() error { return nil }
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
	if l.err != nil { return nil, l.err }
	return l.process, nil
}

func TestRPCEngineRequiresSandboxLauncher(t *testing.T) {
	runtime := &RPCEngine{BinaryPath: "nodecode"}
	_, err := runtime.OpenSession(context.Background(), engineSpec(t))
	if !errors.Is(err, ErrSandboxRequired) {
		t.Fatalf("OpenSession error = %v, want ErrSandboxRequired", err)
	}
}

func TestRPCEnginePassesExplicitFilesystemEnvironmentAndNetworkPolicy(t *testing.T) {
	spec := engineSpec(t)
	process := newFakeProcess()
	launcher := &fakeLauncher{process: process}
	runtime := &RPCEngine{BinaryPath: filepath.Join(spec.DistributionRoot, "nodecode.exe"), DistributionRoot: spec.DistributionRoot, Launcher: launcher}
	session, err := runtime.OpenSession(context.Background(), spec)
	if err != nil { t.Fatalf("OpenSession: %v", err) }
	defer session.Close()

	if !launcher.called { t.Fatal("sandbox launcher was not called") }
	launch := launcher.spec
	if !launch.WorkspaceReadOnly || !launch.NoHostHome || !launch.NoHostCredentials || !launch.NoUnapprovedMounts {
		t.Fatalf("unsafe sandbox contract: %+v", launch)
	}
	if launch.NetworkPolicy != "deny-by-default" || len(launch.AllowedNetworkDestinations) != 0 {
		t.Fatalf("default network policy must deny all destinations: %+v", launch)
	}
	if len(launch.Filesystem) != 3 ||
		!launch.Filesystem[0].ReadOnly || launch.Filesystem[0].ReadWrite ||
		!launch.Filesystem[1].ReadOnly || launch.Filesystem[1].ReadWrite ||
		!launch.Filesystem[2].ReadWrite || launch.Filesystem[2].ReadOnly {
		t.Fatalf("unexpected filesystem grants: %+v", launch.Filesystem)
	}
	if launch.Environment["NODECODE_HOME"] != spec.PrivateHome || launch.Environment["HOME"] != spec.PrivateHome {
		t.Fatalf("private Nodecode home missing from explicit environment: %+v", launch.Environment)
	}
	if _, leaked := launch.Environment["PATH"]; leaked {
		t.Fatalf("host PATH must not be inherited by default: %+v", launch.Environment)
	}
	if launch.WorkingDirectory != launch.WorkspaceRoot || launch.WorkspaceRoot == "" {
		t.Fatalf("unexpected workspace working directory: %+v", launch)
	}
	if len(launch.Arguments) != 4 || launch.Arguments[0] != "rpc" || launch.Arguments[1] != spec.ID || launch.Arguments[2] != "--store" {
		t.Fatalf("Nodecode arguments = %#v", launch.Arguments)
	}

	if err := session.StartTurn(context.Background(), "Inspect the README."); err != nil { t.Fatalf("StartTurn: %v", err) }
	reader := bufio.NewReader(process.stdinReader)
	line, err := reader.ReadString('\n')
	if err != nil { t.Fatalf("read RPC request: %v", err) }
	var command map[string]any
	if err := json.Unmarshal([]byte(line), &command); err != nil { t.Fatalf("decode RPC request: %v", err) }
	request, _ := command["request"].(map[string]any)
	if command["type"] != "start_turn" || request["prompt"] != "Inspect the README." { t.Fatalf("RPC request = %+v", command) }

	frameJSON := []byte("{\"payload\":{\"type\":\"turn.completed\"},\"cursor\":17}\n")
	writeDone := make(chan error, 1)
	go func(){ _, writeErr := process.stdoutWriter.Write(frameJSON); writeDone <- writeErr }()
	select {
	case frame := <-session.Frames():
		if frame.Type != "turn.completed" || frame.SessionID != spec.ID || frame.Cursor != 17 { t.Fatalf("received frame = %+v", frame) }
	case <-time.After(time.Second): t.Fatal("timed out waiting for the streamed RPC frame")
	}
	if err := <-writeDone; err != nil { t.Fatalf("write RPC frame: %v", err) }
	_ = process.stdoutWriter.Close()
	if err := session.Close(); err != nil { t.Fatalf("Close: %v", err) }
}

func TestRPCEngineRejectsRelativeWorkspaceOrDistributionPaths(t *testing.T) {
	spec := engineSpec(t)
	launcher := &fakeLauncher{process: newFakeProcess()}
	runtime := &RPCEngine{BinaryPath: filepath.Join(spec.DistributionRoot, "nodecode.exe"), DistributionRoot: spec.DistributionRoot, Launcher: launcher}
	spec.WorkspaceRoot = "relative/workspace"
	if _, err := runtime.OpenSession(context.Background(), spec); err == nil || !strings.Contains(err.Error(), "must be absolute") {
		t.Fatalf("OpenSession error = %v, want absolute path validation", err)
	}
	if launcher.called { t.Fatal("sandbox was launched for an invalid path") }
	spec.WorkspaceRoot = t.TempDir()
	spec.DistributionRoot = "relative/distribution"
	if _, err := runtime.OpenSession(context.Background(), spec); err == nil || !strings.Contains(err.Error(), "must be absolute") {
		t.Fatalf("OpenSession distribution error = %v, want absolute path validation", err)
	}
	if launcher.called { t.Fatal("sandbox was launched for an invalid distribution path") }
}

func TestRPCEngineRequiresStoreInsidePrivateHome(t *testing.T) {
	spec := engineSpec(t)
	spec.StorePath = filepath.Join(t.TempDir(), "outside.sqlite")
	launcher := &fakeLauncher{process: newFakeProcess()}
	runtime := &RPCEngine{BinaryPath: filepath.Join(spec.DistributionRoot, "nodecode.exe"), DistributionRoot: spec.DistributionRoot, Launcher: launcher}
	if _, err := runtime.OpenSession(context.Background(), spec); err == nil || !strings.Contains(err.Error(), "inside its private home") {
		t.Fatalf("OpenSession store path error = %v", err)
	}
	if launcher.called { t.Fatal("sandbox was launched for an out-of-home store path") }
}

func TestRPCEngineValidatesNetworkDestinationOrigins(t *testing.T) {
	for _, destination := range []string{
		"https://api.example.com",
		"https://api.example.com/v1",
		"https://user:pass@example.com",
		"http://example.com",
		"https://api.example.com?key=secret",
	} {
		if err := validateNetworkDestinations([]string{destination}); err == nil {
			t.Fatalf("validateNetworkDestinations(%q) unexpectedly succeeded", destination)
		}
	}
	for _, destination := range []string{"https://api.example.com", "http://127.0.0.1:11434"} {
		if err := validateNetworkDestinations([]string{destination}); err != nil {
			t.Fatalf("validateNetworkDestinations(%q): %v", destination, err)
		}
	}
}

func engineSpec(t *testing.T) engine.SessionSpec {
	t.Helper()
	root := t.TempDir()
	dist := t.TempDir()
	if err := os.WriteFile(filepath.Join(dist, "nodecode.exe"), []byte("binary"), 0o600); err != nil { t.Fatal(err) }
	privateHome := t.TempDir()
	return engine.SessionSpec{
		ID: "mimi-test-session",
		WorkspaceRoot: root,
		DistributionRoot: dist,
		PrivateHome: privateHome,
		StorePath: filepath.Join(privateHome, "store.sqlite"),
	}
}
