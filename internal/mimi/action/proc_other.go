//go:build !unix

package action

import "os/exec"

// Without process groups only the started process is stopped on timeout.
func isolate(*exec.Cmd) {}

func reap(*exec.Cmd) {}
