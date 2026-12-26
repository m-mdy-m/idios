package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"idios/internal/ai"
	appconfig "idios/internal/config"
	"idios/internal/mimi/agent"
	"idios/internal/mimi/workspace"
)

const mimiUsage = `Usage:
  idios mimi ask [--provider ID] [--model NAME] [--allow-cloud] DIR QUESTION...
  idios mimi learn [--provider ID] [--model NAME] [--allow-cloud] DIR
  idios mimi knowledge [DIR|ID]
  idios mimi forget DIR|ID

Options must appear before DIR.
learn saves notes about DIR; ask uses them and says when their sources changed.
Mimi reads files inside DIR only (read-only; credential and hidden files are skipped).
A local model is required unless --allow-cloud is given, which sends file contents to that provider.
`

type mimiOptions struct {
	provider, model string
	allowCloud      bool
}

// newMimiModel is replaced in tests. Tests that replace this package-level seam must stay serialized.
var newMimiModel = runtimeModel

func runMimi(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(stdout, mimiUsage)
		return 0
	}
	switch args[0] {
	case "ask", "learn":
	case "knowledge":
		return runMimiKnowledge(args[1:], stdout, stderr)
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
	answer, err := mimiAsk(ctx, opts, flags.Arg(0), strings.Join(flags.Args()[1:], " "), stderr)
	if err != nil {
		fmt.Fprintf(stderr, "mimi: %v\n", err)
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

func mimiAsk(ctx context.Context, opts mimiOptions, dir, question string, progress io.Writer) (string, error) {
	root, err := openMimiDirectory(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	model, done, err := newMimiModel(opts)
	if err != nil {
		return "", err
	}
	defer done()
	reference, fresh := savedNotes(root, progress)
	a := &agent.Agent{
		// Current notes may answer on their own; otherwise the files must be read.
		Model: model, Tools: agent.WorkspaceTools(root), RequireTool: !fresh,
		OnEvent: progressPrinter(progress),
	}
	return a.Run(ctx, question, reference)
}

func progressPrinter(w io.Writer) func(agent.Event) {
	return func(e agent.Event) {
		target := e.Args["path"] + e.Args["query"]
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
	request ai.GenerateRequest
}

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
	request := ai.GenerateRequest{ProviderID: opts.provider, Model: opts.model, Task: "chat", PrivacySensitive: !opts.allowCloud}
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
	return managerModel{manager: manager, request: request}, done, nil
}
