# CLI reference

The CLI is an adapter over the same Go application used by the Web server.

## Global usage

```text
idios [--db PATH] [--json] [--verbose] COMMAND [FLAGS]
idios help COMMAND...
```

Global options:

- `--db PATH`: select the SQLite workspace database.
- `--json`: output JSON for scripts.
- `--verbose`: enable verbose logs.

## Common commands

```sh
idios version
idios protocol
idios repo create --name "Example"
idios repo list
idios issue create --repo Example --title "First task"
idios issue list --repo Example
idios issue start --id Example#1
idios pr create --issue Example#1 --description "Work completed"
idios pr accept --id Example!1 --summary "Task finished"
idios project create --name "Learning project"
idios project add-issue --project "Learning project" --issue Example#1
```

## Mimi

```sh
idios mimi ask [--provider ID] [--model NAME] [--allow-cloud] [--session new|last|ID] [--act] DIR QUESTION...
idios mimi actions [DIR]
idios mimi undo ID
idios mimi sessions [DIR]
idios mimi sessions show|delete ID
idios mimi learn [--provider ID] [--model NAME] [--allow-cloud] DIR
idios mimi knowledge [DIR|ID]
idios mimi forget DIR|ID
```

Mimi lists, searches and reads files inside `DIR`, then answers. Without `--act` it cannot write files or run commands. Hidden files, common credential files, binary files and files over 1 MiB are refused.

Options must come before `DIR`. The command uses the providers configured in Settings and does not change that configuration. A local provider is required unless `--allow-cloud` is given, which sends the question and the file contents Mimi reads to the selected provider. The request stays on that provider and does not fall back to another one. The policy chosen in Settings still applies.

An Ollama endpoint is local only when it is on loopback (`localhost`, `127.0.0.1` or `::1`). A remote Ollama host is treated as remote and needs explicit cloud consent for folder contents.
`ask` and `learn` send their work to the running `idios serve` (starting it in the background when needed) and run in their own process only if it cannot start. Without `--session` no conversation is kept, except for an `--act` run, so its changes stay listed.

With `--act` Mimi may also propose file changes and commands. Each is shown to you as a diff or command line and happens only if you type `y`. It needs an interactive terminal and a local model. `actions` lists the changed files and `undo` restores one, unless it changed again since. Commands run with your own authority, without a sandbox, and cannot be undone.

With `--session` the question, the tool calls with their results, and the answer are saved in the IDIOS database, the same log the chat uses. `new` starts a session, `last` continues the newest one for `DIR`, and an ID continues that one. Recent turns are given to the model; older ones are read back with the `recall` tool. A non-local model gets neither.

`learn` reads the directory and saves one Markdown note to `mimi/knowledge/` in the IDIOS configuration directory, with the date and a hash of every source. Learning the same directory again replaces the note. `ask` on that exact directory adds the note to the request, so with `--allow-cloud` the note is sent too. If a source changed, `ask` says so and reads the files again. `knowledge` lists notes and their state, and `forget` deletes one.

Change detection covers the files Mimi was shown and the entry names of directories it listed. It does not notice changes elsewhere. Notes are model output and can be wrong; you can read and edit them.

## Reference syntax

- Issue: `Repository#number` (example `Example#1`).
- IDIOS Pull Request: `Repository!number` (example `Example!1`).

## Command groups

Use `idios help` for the list supported by the current executable. Current groups include repository, project, issue, pull request, concept, relation, graph, branch, completion, label, milestone, activity, color, seed, version, and protocol operations.

Use `idios help issue create` to see the exact flags for one operation. Notes, Shelf, scheduled jobs, and other visual workflows are managed through the Web UI.

## Web service commands

```sh
idios web [--no-open]
idios serve [--addr 127.0.0.1:43170] [--db PATH] [--open] [--no-open]
idios server start|stop|status|install|uninstall
```

The server binds to loopback by default. See [Settings and data](../user/settings-and-data.md).
