package sandbox

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// RunBridge is the whole of the mimi-bridge program, the first process inside
// the sandbox: UP DOWN ORIGIN... -- PROGRAM ARGS. It listens on loopback once
// per origin, points the environment at those listeners and runs the program.
// UP and DOWN are the inherited pipe handles.
func RunBridge(args []string) (int, error) {
	if len(args) < 3 {
		return 1, errors.New("usage: UP DOWN ORIGIN... -- PROGRAM ARGS")
	}
	up, upErr := strconv.ParseUint(args[0], 10, 64)
	down, downErr := strconv.ParseUint(args[1], 10, 64)
	if err := errors.Join(upErr, downErr); err != nil {
		return 1, err
	}
	rest := args[2:]
	environment := os.Environ()
	var listeners []net.Listener
	for len(rest) > 0 && rest[0] != "--" {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 1, err
		}
		listeners = append(listeners, listener)
		for i, entry := range environment {
			if name, value, _ := strings.Cut(entry, "="); value == rest[0] {
				environment[i] = name + "=http://" + listener.Addr().String()
			}
		}
		rest = rest[1:]
	}
	if len(rest) < 2 {
		return 1, errors.New("no program to run")
	}
	// The program gets the standard handles only, never the bridge pipes.
	noInherit(uintptr(up))
	noInherit(uintptr(down))
	go func() {
		_ = ServeSandbox(os.NewFile(uintptr(down), "down"), os.NewFile(uintptr(up), "up"), listeners)
	}()
	child := exec.Command(rest[1], rest[2:]...)
	child.Env = environment
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := child.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}
