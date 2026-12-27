package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"idios/internal/domain"
	mimisession "idios/internal/mimi/session"
	"idios/internal/ports"
)

// mimiStore opens the database only for the commands that need it.
type mimiStore func() (ports.MimiStore, func(), error)

func mimiStoreOpener(factory AppFactory, dbPath string) mimiStore {
	return func() (ports.MimiStore, func(), error) {
		if factory == nil {
			return nil, nil, errors.New("the IDIOS database is not available")
		}
		service, closer, err := factory(dbPath)
		if err != nil {
			return nil, nil, err
		}
		closeStore := func() { _ = closer.Close() }
		store, ok := service.MimiStore()
		if !ok {
			closeStore()
			return nil, nil, errors.New("this database cannot store Mimi sessions")
		}
		return store, closeStore, nil
	}
}

// pickSession resolves --session. A zero result starts a new session.
func pickSession(ctx context.Context, store ports.MimiStore, choice, directory string) (domain.MimiSession, error) {
	switch choice {
	case "new":
		return domain.MimiSession{}, nil
	case "last":
		list, err := store.MimiSessions(ctx, directory)
		if err != nil || len(list) == 0 {
			return domain.MimiSession{}, err
		}
		return list[0], nil
	}
	saved, err := store.MimiSession(ctx, choice)
	if err != nil {
		return domain.MimiSession{}, err
	}
	if saved.Directory != directory {
		return domain.MimiSession{}, fmt.Errorf("session %s belongs to %s", saved.ID, saved.Directory)
	}
	return saved, nil
}

func runMimiSessions(ctx context.Context, args []string, open mimiStore, stdout, stderr io.Writer) int {
	action, value := "list", "."
	switch {
	case len(args) == 2 && (args[0] == "show" || args[0] == "delete"):
		action, value = args[0], args[1]
	case len(args) == 1 && args[0] != "show" && args[0] != "delete":
		value = args[0]
	case len(args) != 0:
		fmt.Fprint(stderr, mimiUsage)
		return 2
	}
	if err := mimiSessions(ctx, action, value, open, stdout); err != nil {
		fmt.Fprintf(stderr, "mimi: %s\n", terminalSafe(err.Error()))
		return 1
	}
	return 0
}

func mimiSessions(ctx context.Context, action, value string, open mimiStore, stdout io.Writer) error {
	store, done, err := open()
	if err != nil {
		return err
	}
	defer done()
	switch action {
	case "delete":
		if err := store.DeleteMimiSession(ctx, value); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Deleted session %s\n", terminalSafe(value))
	case "show":
		saved, err := store.MimiSession(ctx, value)
		if err != nil {
			return err
		}
		entries, err := store.MimiEntries(ctx, saved.ID)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s\n%s\n", terminalSafe(saved.Directory), terminalSafe(saved.Title))
		for _, turn := range mimisession.Transcript(entries) {
			fmt.Fprintf(stdout, "\n[%d] %s\n", turn.Turn, terminalSafe(turn.Question))
			for _, call := range turn.Tools {
				fmt.Fprintf(stdout, "  · %s\n", terminalSafe(call))
			}
			if turn.Answer != "" {
				fmt.Fprintln(stdout, terminalSafe(turn.Answer))
			}
			if turn.Error != "" {
				fmt.Fprintf(stdout, "  stopped: %s\n", terminalSafe(turn.Error))
			}
		}
	default:
		root, err := openMimiDirectory(value)
		if err != nil {
			return err
		}
		defer root.Close()
		list, err := store.MimiSessions(ctx, root.Path())
		if err != nil {
			return err
		}
		for _, item := range list {
			fmt.Fprintf(stdout, "%s  %s  %s\n", item.ID, item.UpdatedAt.Local().Format(time.DateTime), terminalSafe(item.Title))
		}
		if len(list) == 0 {
			fmt.Fprintln(stdout, "No saved sessions for this directory.")
		}
	}
	return nil
}
