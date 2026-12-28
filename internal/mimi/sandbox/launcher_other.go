//go:build !windows

package sandbox

import (
	"context"
	"errors"
	"io"

	"idios/internal/mimi/nodecode"
)

// ErrUnsupported is returned where no sandbox has been built and tested.
var ErrUnsupported = errors.New("no Mimi runtime sandbox on this operating system")

// Launcher refuses to start anything.
type Launcher struct {
	BridgePath string
	Stderr     io.Writer
}

// Launch always fails: without isolation the runtime does not run.
func (Launcher) Launch(context.Context, nodecode.LaunchSpec) (nodecode.Process, error) {
	return nil, ErrUnsupported
}

func noInherit(uintptr) {}
