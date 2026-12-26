package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"idios/internal/ai"
	appconfig "idios/internal/config"
	"idios/internal/mimi/agent"
	"idios/internal/mimi/workspace"
)

const mimiUsage = `Usage:
  idios mimi ask [--provider ID] [--model NAME] [--allow-cloud] DIR QUESTION...

Options must appear before DIR.
Mimi reads files inside DIR only (read-only; credential and hidden files are skipped).
A local model is required unless --allow-cloud is given, which sends file contents to that provider.
`

type mimiOptions struct {
	provider, model string
	allowCloud      bool
}

// newMimiModel is replaced in tests.
var newMimiModel = runtimeModel

func runMimi(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(stdout, mimiUsage)
		return 0
	}
	if args[0] != "ask" {
		fmt.Fprintf(stderr, "unknown mimi command %q\n\n%s", args[0], mimiUsage)
		return 2
	}
	var opts mimiOptions
	flags := flag.NewFlagSet("mimi ask", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.provider, "provider", "", "AI provider ID")
	flags.StringVar(&opts.model, "model", "", "model name")
	flags.BoolVar(&opts.allowCloud, "allow-cloud", false, "allow sending file contents to a cloud provider")
	if err := flags.Parse(args[1:]); err != nil {
		return 2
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
			fmt.Fprintf(stderr, "mimi: options must appear before DIR; unexpected option %q\\n", arg)
			fmt.Fprint(stderr, mimiUsage)
			return 2
		}
	}
	answer, err := mimiAsk(ctx, opts, flags.Arg(0), strings.Join(flags.Args()[1:], " "), stderr)
	if err != nil {
		fmt.Fprintf(stderr, "mimi: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, answer)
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
	a := &agent.Agent{
		Model: model, Tools: agent.WorkspaceTools(root), RequireTool: true,
		OnEvent: func(e agent.Event) {
			target := e.Args["path"] + e.Args["query"]
			fmt.Fprintf(progress, "· %s %s\n", e.Tool, target)
		},
	}
	return a.Run(ctx, question, "")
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

// runtimeModel builds a model from the configured AI Runtime. It works on a private
// copy of the runtime state so a running server's tasks are never rewritten.
func runtimeModel(opts mimiOptions) (agent.Model, func(), error) {
	temp, err := os.MkdirTemp("", "idios-mimi-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = os.RemoveAll(temp) }
	statePath := filepath.Join(temp, "ai-runtime.json")
	data, err := os.ReadFile(filepath.Join(appconfig.ConfigDir(), "ai-runtime.json"))
	if err == nil {
		err = os.WriteFile(statePath, data, 0o600)
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	manager, err := ai.NewManager(statePath)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	done := func() { manager.Close(); cleanup() }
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
	request.ProviderID, request.Model = providerID, model
	return managerModel{manager: manager, request: request}, done, nil
}
