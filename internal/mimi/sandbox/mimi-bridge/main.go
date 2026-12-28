// Command mimi-bridge runs inside the sandbox; see sandbox.RunBridge.
package main

import (
	"fmt"
	"os"

	"idios/internal/mimi/sandbox"
)

func main() {
	code, err := sandbox.RunBridge(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "mimi-bridge:", err)
	}
	os.Exit(code)
}
