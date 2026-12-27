package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"idios/internal/ai"
	appconfig "idios/internal/config"
	"idios/internal/domain"
	"idios/internal/mimi/action"
	"idios/internal/mimi/agent"
	"idios/internal/mimi/learning"
	mimisession "idios/internal/mimi/session"
	"idios/internal/mimi/workspace"
)

const mimiUsage = `Usage:
  idios mimi ask [--provider ID] [--model NAME] [--allow-cloud] [--session new|last|ID] [--act] DIR QUESTION...
  idios mimi actions [DIR]
  idios mimi undo ID
  idios mimi sessions [DIR]
  idios mimi sessions show|delete ID
  idios mimi learn [--provider ID] [--model NAME] [--allow-cloud] [--rebuild] DIR
  idios mimi map [--rebuild] [--section NAME] DIR
  idios mimi status DIR
  idios mimi knowledge [DIR|ID]
  idios mimi forget DIR|ID

Options must appear before DIR.
learn saves notes about DIR; ask uses them and says when their sources changed.
map builds or refreshes a project map without a model; status says whether it is current.
--session saves the conversation (including what Mimi read) in the IDIOS database,
so a later question can build on it. Without it nothing is saved.
Mimi reads files inside DIR only (credential and hidden files are skipped).
It is read-only unless --act is given. Then it may propose file changes and commands,
and each one runs only after you approve it at a terminal. Commands are not sandboxed.
A local model is required unless --allow-cloud is given, which sends file contents to that provider.
`

type mimiOptions struct {
	provider, model string
	session         string // "", "new", "last" or a session ID
	act             bool
	allowCloud      bool
	rebuild         bool
}

// newMimiModel is replaced in tests. Tests that replace this package-level seam must stay serialized.
var newMimiModel = runtimeModel

func runMimi(ctx context.Context, args []string, stdout, stderr io.Writer, openStore mimiStore) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(stdout, mimiUsage)
		return 0
	}
	switch args[0] {
	case "ask", "learn":
	case "map":
		return runMimiMap(ctx, args[1:], stdout, stderr)
	case "status":
		return runMimiStatus(ctx, args[1:], stdout, stderr)
	case "knowledge":
		return runMimiKnowledge(args[1:], stdout, stderr)
	case "sessions":
		return runMimiSessions(ctx, args[1:], openStore, stdout, stderr)
	case "actions":
		return runMimiActions(ctx, args[1:], openStore, stdout, stderr)
	case "undo":
		return runMimiUndo(ctx, args[1:], openStore, stdout, stderr)
	case "forget":
		return runMimiForget(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown mimi command %q\n\n%s", args[0], mimiUsage)
		return 2
	}
	var opts mimiOptions
	flags := flag.NewFlagSet("mimi "+args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.provider, "provider", "", "AI provider ID")
	flags.StringVar(&opts.model, "model", "", "model name")
	if args[0] == "ask" {
		flags.StringVar(&opts.session, "session", "", "save the conversation: new, last or a session ID")
		flags.BoolVar(&opts.act, "act", false, "let Mimi propose changes and commands, each needing your approval")
	}
	if args[0] == "learn" {
		flags.BoolVar(&opts.rebuild, "rebuild", false, "regenerate the notes even when nothing changed")
	}
	flags.BoolVar(&opts.allowCloud, "allow-cloud", false, "allow sending file contents to a cloud provider")
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}
	if args[0] == "learn" {
		if flags.NArg() != 1 {
			fmt.Fprint(stderr, mimiUsage)
			return 2
		}
		if err := mimiLearn(ctx, opts, flags.Arg(0), stdout, stderr); err != nil {
			fmt.Fprintf(stderr, "mimi: %v\n", terminalSafe(err.Error()))
			return 1
		}
		return 0
	}
	if flags.NArg() < 2 {
		fmt.Fprint(stderr, mimiUsage)
		return 2
	}
	// The standard flag package stops parsing at DIR. Reject option-looking
	// arguments in the question rather than silently treating a misplaced flag
	// (especially --allow-cloud) as ordinary prompt text.
	for _, arg := range flags.Args()[1:] {
		if strings.HasPrefix(arg, "-") {
			fmt.Fprintf(stderr, "mimi: options must appear before DIR; unexpected option %q\n", arg)
			fmt.Fprint(stderr, mimiUsage)
			return 2
		}
	}
	answer, err := mimiAsk(ctx, opts, flags.Arg(0), strings.Join(flags.Args()[1:], " "), openStore, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "mimi: %v\n", terminalSafe(err.Error()))
		return 1
	}
	fmt.Fprintln(stdout, terminalSafe(answer))
	return 0
}

func openMimiDirectory(dir string) (*workspace.Root, error) {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	return workspace.Open(absolute)
}

func mimiAsk(ctx context.Context, opts mimiOptions, dir, question string, openStore mimiStore, progress io.Writer) (string, error) {
	root, err := openMimiDirectory(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	var input *bufio.Reader
	if opts.act {
		// Command output would leave the computer, and approvals need a person.
		if opts.allowCloud {
			return "", errors.New("--act works with local models only; remove --allow-cloud")
		}
		reader, ok := mimiTerminal()
		if !ok {
			return "", errors.New("--act asks before every action, so it needs an interactive terminal")
		}
		input = bufio.NewReader(reader)
	}
	if base, ok := mimiServer(progress); ok {
		request := remoteRequest{Question: question, Root: root.Path(), ConfirmRead: true, ProviderID: opts.provider,
			Model: opts.model, AllowCloud: opts.allowCloud, AllowActions: opts.act,
			// A run that may act is kept, so its changes stay listed and undoable.
			NoSave: opts.session == "" && !opts.act}
		if opts.session != "" && opts.session != "new" {
			store, closeStore, err := openStore()
			if err != nil {
				return "", err
			}
			saved, err := pickSession(ctx, store, opts.session, root.Path())
			closeStore()
			if err != nil {
				return "", err
			}
			request.SessionID = saved.ID
		}
		if input == nil {
			// A learn request from the model still needs a person to approve it.
			if reader, terminal := mimiTerminal(); terminal {
				input = bufio.NewReader(reader)
			}
		}
		return askMimiServer(ctx, base, request, input, progress)
	}
	model, done, err := newMimiModel(opts)
	if err != nil {
		return "", err
	}
	if opts.act && !isLocalModel(model) {
		return "", errors.New("--act works with local models only")
	}
	defer done()
	contextTokens := agent.ContextTokens()
	reference, fresh := savedNotes(root, progress)
	a := &agent.Agent{
		// Current notes may answer on their own; otherwise the files must be read.
		Model: model, Tools: append(agent.WorkspaceTools(root), learning.ProjectTools(learning.Projects(), root, root.Path())...), RequireTool: !fresh,
		HistoryBytes: agent.HistoryBytes(contextTokens), OnEvent: progressPrinter(progress),
	}
	if opts.session == "" && !opts.act {
		return a.Run(ctx, question, reference)
	}

	store, closeStore, err := openStore()
	if err != nil {
		return "", err
	}
	defer closeStore()
	var executor *action.Executor
	if opts.act {
		executor = &action.Executor{Access: rootAccess(root), Store: store, Approve: terminalApprover(input, progress)}
		a.Tools = append(a.Tools, executor.Tools()...)
		a.Guidance = action.Guidance
	}
	if opts.session == "" {
		return a.Run(ctx, question, reference)
	}
	saved, err := pickSession(ctx, store, opts.session, root.Path())
	if err != nil {
		return "", err
	}
	turn, err := mimisession.Begin(ctx, store, saved, root.Path(), question)
	if err != nil {
		return "", err
	}
	if executor != nil {
		executor.SessionID = turn.Session.ID
	}
	fmt.Fprintf(progress, "· session %s\n", turn.Session.ID)
	// As in the chat, a non-local model gets neither earlier turns nor recall.
	if isLocalModel(model) {
		earlier, recall, err := turn.Context(ctx, nil)
		if err != nil {
			turn.Record(domain.MimiEntryError, "could not load the session")
			return "", err
		}
		reference = strings.TrimSpace(reference + "\n\n" + earlier)
		a.Tools = append(a.Tools, recall)
	}
	print := a.OnEvent
	a.OnEvent = func(e agent.Event) { turn.Event(e); print(e) }
	a.Model = loggedModel{model, turn}
	answer, err := a.Run(ctx, question, reference)
	if err != nil {
		turn.Record(domain.MimiEntryError, err.Error())
		return "", err
	}
	turn.Record(domain.MimiEntryAnswer, answer)
	return answer, turn.Err()
}

// loggedModel stops a run whose log cannot be written, so it never has silent gaps.
type loggedModel struct {
	agent.Model
	log *mimisession.Turn
}

func (m loggedModel) Complete(ctx context.Context, messages []agent.Message) (string, error) {
	if err := m.log.Err(); err != nil {
		return "", err
	}
	return m.Model.Complete(ctx, messages)
}

// isLocalModel treats a model that does not say otherwise as local.
func isLocalModel(model agent.Model) bool {
	remote, ok := model.(interface{ Local() bool })
	return !ok || remote.Local()
}

func progressPrinter(w io.Writer) func(agent.Event) {
	return func(e agent.Event) {
		target := mimisession.Target(e)
		switch {
		case errors.Is(e.Err, agent.ErrDeclined):
			fmt.Fprintln(w, "  declined")
		case e.Err != nil:
			fmt.Fprintf(w, "  failed: %s\n", terminalSafe(e.Err.Error()))
		case e.Tool == action.KindRun:
			fmt.Fprintln(w, terminalSafe(e.Result))
		}
		fmt.Fprintf(w, "· %s %s\n", terminalSafe(e.Tool), strconv.Quote(target))
	}
}

// terminalSafe drops control and format characters from model output, which can
// be steered by file contents, so it cannot drive the user's terminal.
func terminalSafe(value string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
			return -1
		}
		return r
	}, value)
}

type managerModel struct {
	manager *ai.Manager
	local   bool
	request ai.GenerateRequest
}

func (m managerModel) Local() bool { return m.local }

func (m managerModel) Complete(ctx context.Context, messages []agent.Message) (string, error) {
	request := m.request
	for _, message := range messages {
		request.Messages = append(request.Messages, ai.Message{Role: message.Role, Content: message.Content})
	}
	response, err := m.manager.Generate(ctx, request)
	return response.Content, err
}

// runtimeModel reads the configured AI Runtime as an in-memory snapshot.
// The read-only manager never writes migrations or task state back to the server's file.
func runtimeModel(opts mimiOptions) (agent.Model, func(), error) {
	statePath := filepath.Join(appconfig.ConfigDir(), "ai-runtime.json")
	manager, err := ai.NewReadOnlyManager(statePath)
	if err != nil {
		return nil, nil, err
	}
	done := manager.Close
	request := ai.GenerateRequest{ProviderID: opts.provider, Model: opts.model, Task: "chat", PrivacySensitive: !opts.allowCloud, ContextTokens: agent.ContextTokens()}
	providerID, model, local, err := manager.ResolveRoute(request)
	if err != nil {
		done()
		return nil, nil, err
	}
	if !local && !opts.allowCloud {
		done()
		return nil, nil, fmt.Errorf("provider %q is not local; use a local model or pass --allow-cloud", providerID)
	}
	// Pin the checked route so later steps cannot move to another provider.
	request.ProviderID, request.Model, request.NoFallback = providerID, model, true
	return managerModel{manager: manager, request: request, local: local}, done, nil
}
