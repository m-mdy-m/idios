package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"idios/internal/mimi/agent"
	"idios/internal/mimi/knowledge"
	"idios/internal/mimi/learning"
	"idios/internal/mimi/workspace"
)

// mimiKnowledge is resolved on each call so tests can point the config directory elsewhere.
func mimiKnowledge() knowledge.Store { return learning.Store() }

func mimiLearn(ctx context.Context, opts mimiOptions, dir string, stdout, progress io.Writer) error {
	root, err := openMimiDirectory(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if base, ok := mimiServer(progress); ok {
		answer, err := askMimiServer(ctx, base, remoteRequest{Question: "Learn this folder", Root: root.Path(), ConfirmRead: true,
			ProviderID: opts.provider, Model: opts.model, AllowCloud: opts.allowCloud, Learn: true}, nil, progress)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, terminalSafe(answer))
		return nil
	}
	model, done, err := newMimiModel(opts)
	if err != nil {
		return err
	}
	defer done()
	result, err := learning.Learner{
		Model: model, Store: mimiKnowledge(), OnEvent: progressPrinter(progress),
		HistoryBytes: agent.HistoryBytes(agent.ContextTokens()),
	}.Learn(ctx, root, root.Path())
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Learned %s from %d sources.\nSaved %s\n", terminalSafe(root.Path()), len(result.Note.Sources), terminalSafe(result.Path))
	return nil
}

// savedNotes returns the notes for root as reference text, and whether all
// their sources are unchanged. A missing or damaged note never blocks ask.
func savedNotes(root *workspace.Root, progress io.Writer) (string, bool) {
	note, err := mimiKnowledge().Find(root.Path())
	if err != nil || note.Directory != root.Path() {
		return "", false
	}
	changed := note.Changed(root)
	date := note.Learned.Format(time.DateOnly)
	if len(changed) == 0 {
		fmt.Fprintf(progress, "· using notes from %s\n", date)
		return note.Reference(nil), len(note.Sources) > 0
	}
	fmt.Fprintf(progress, "· notes from %s are stale, changed: %s\n", date, terminalSafe(knowledge.Summarize(changed)))
	return note.Reference(changed), false
}

func noteStatus(note knowledge.Note) string {
	root, err := workspace.Open(note.Directory)
	if err != nil {
		return "directory missing"
	}
	defer root.Close()
	if changed := note.Changed(root); len(changed) > 0 {
		return fmt.Sprintf("stale (%d changed)", len(changed))
	}
	return "current"
}

func runMimiKnowledge(args []string, stdout, stderr io.Writer) int {
	if len(args) > 1 {
		fmt.Fprint(stderr, mimiUsage)
		return 2
	}
	store := mimiKnowledge()
	if len(args) == 1 {
		note, err := store.Find(args[0])
		if err != nil {
			fmt.Fprintf(stderr, "mimi: %s\n", terminalSafe(err.Error()))
			return 1
		}
		fmt.Fprintf(stdout, "%s\nLearned %s, %s\n\n%s\n\nSources:\n", terminalSafe(note.Directory),
			note.Learned.Format(time.DateOnly), noteStatus(note), terminalSafe(note.Body))
		for _, source := range note.Sources {
			suffix := ""
			if source.Dir {
				suffix = "/"
			}
			fmt.Fprintf(stdout, "  %s%s\n", terminalSafe(source.Path), suffix)
		}
		return 0
	}
	notes, err := store.List()
	for _, note := range notes {
		fmt.Fprintf(stdout, "%s  %s  %s  %s\n", terminalSafe(note.ID), note.Learned.Format(time.DateOnly), noteStatus(note), terminalSafe(note.Directory))
	}
	if err != nil {
		fmt.Fprintf(stderr, "mimi: %s\n", terminalSafe(err.Error()))
		return 1
	}
	if len(notes) == 0 {
		fmt.Fprintln(stdout, "Mimi has not learned any directory yet.")
	}
	return 0
}

func runMimiForget(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprint(stderr, mimiUsage)
		return 2
	}
	id, err := mimiKnowledge().Forget(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "mimi: %s\n", terminalSafe(err.Error()))
		return 1
	}
	fmt.Fprintf(stdout, "Forgot %s\n", terminalSafe(id))
	return 0
}
