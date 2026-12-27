package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"idios/internal/mimi/action"
	"idios/internal/mimi/workspace"
)

// mimiTerminal returns the input approvals are read from. A pipe is refused so
// that `yes | idios mimi ask --act` cannot approve on the user's behalf.
// It is replaced in tests, which must then stay serialized.
var mimiTerminal = func() (io.Reader, bool) {
	info, err := os.Stdin.Stat()
	return os.Stdin, err == nil && info.Mode()&os.ModeCharDevice != 0
}

// terminalApprover shows each action and waits for an explicit yes. The request
// text already spells out control characters.
func terminalApprover(input *bufio.Reader, w io.Writer) action.Approver {
	return func(_ context.Context, request action.Request) (bool, error) {
		verb := "Apply"
		if request.Kind == action.KindRun {
			verb = "Run"
		}
		if request.Kind == "learn" {
			verb = "Read"
		}
		fmt.Fprintf(w, "\n%s\n%s\n%s? [y/N] ", terminalSafe(request.Title), terminalSafe(request.Detail), verb)
		line, err := input.ReadString('\n')
		if err != nil {
			fmt.Fprintln(w)
			return false, nil // end of input is not a yes
		}
		answer := strings.ToLower(strings.TrimSpace(line))
		return answer == "y" || answer == "yes", nil
	}
}

func rootAccess(root *workspace.Root) action.Access {
	return func(operation func(*workspace.Root) error) error {
		if err := root.ValidateCanonical(); err != nil {
			return err
		}
		return operation(root)
	}
}

func runMimiActions(ctx context.Context, args []string, open mimiStore, stdout, stderr io.Writer) int {
	if len(args) > 1 {
		fmt.Fprint(stderr, mimiUsage)
		return 2
	}
	directory := "."
	if len(args) == 1 {
		directory = args[0]
	}
	err := func() error {
		root, err := openMimiDirectory(directory)
		if err != nil {
			return err
		}
		defer root.Close()
		store, done, err := open()
		if err != nil {
			return err
		}
		defer done()
		changes, err := store.MimiChanges(ctx, root.Path())
		if err != nil {
			return err
		}
		for _, c := range changes {
			what := "changed"
			if !c.Existed {
				what = "created"
			}
			fmt.Fprintf(stdout, "%s  %s  %-7s  %s %s\n", c.ID, c.CreatedAt.Local().Format(time.DateTime), c.Status, what, terminalSafe(c.Path))
		}
		if len(changes) == 0 {
			fmt.Fprintln(stdout, "Mimi has not changed any file in this directory.")
		}
		return nil
	}()
	if err != nil {
		fmt.Fprintf(stderr, "mimi: %s\n", terminalSafe(err.Error()))
		return 1
	}
	return 0
}

func runMimiUndo(ctx context.Context, args []string, open mimiStore, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprint(stderr, mimiUsage)
		return 2
	}
	err := func() error {
		store, done, err := open()
		if err != nil {
			return err
		}
		defer done()
		change, err := store.MimiChange(ctx, args[0])
		if err != nil {
			return err
		}
		root, err := openMimiDirectory(change.Directory)
		if err != nil {
			return err
		}
		defer root.Close()
		if _, err := action.Undo(ctx, rootAccess(root), store, change.ID); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Restored %s\n", terminalSafe(change.Path))
		return nil
	}()
	if err != nil {
		fmt.Fprintf(stderr, "mimi: %s\n", terminalSafe(err.Error()))
		return 1
	}
	return 0
}
