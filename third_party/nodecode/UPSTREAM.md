# Nodecode core, vendored

Source: <https://github.com/nodecode-ai/nodecode>, release v0.1.23, commit
`4512b74b29585f9d1260edfc60c444ddaa99037e`. MIT; see `LICENSE`, `NOTICE` and `src/term/NOTICE`.

This is the runtime half of Nodecode: store, sessions, turn loop, context, provider lanes, eval/exec,
Cells and the gateway. The terminal UI, the CLI, ACP and the import of other agents are left out.

## Changes to upstream

- `nodecode.asd`: only the product system; removed files are dropped from it and `idios/*` is added.
- `src/term/image.lisp`: the terminal drawing half is cut; the engine uses the image sniffing half.
- `idios/vars.lisp`, `idios/carried.lisp`: definitions copied unchanged from removed files.
- `idios/stubs.lisp`: features that are not vendored refuse or do nothing. Self-update and launch images are off.
- `idios/windows.lisp`: lets directory creation work where the sandbox hides parent folders.
- `idios/host.lisp`: one process that serves the gateway on loopback and speaks `rpc` on stdio.

Every other file under `src/` is byte for byte upstream.

## Build

Needs SBCL 2.6.x (upstream releases on 2.6.8; 2.2.9 cannot compile it), Quicklisp, libsqlite3 and OpenSSL.

    sbcl --dynamic-space-size 4096 --non-interactive --load build.lisp

Test it with the Go adapter (from the repository root):

    IDIOS_NODECODE_BIN=$PWD/third_party/nodecode/nodecode-core go test ./internal/mimi/nodecode/ -run Real -v

## Know before wiring it in

- **No sandbox.** The model's tool is `eval`: arbitrary Lisp and shell with this process's rights.
  It must not run model-driven turns on a user's machine without an OS sandbox (#151).
- `NODECODE_PROVIDER` is a lane name (`openai-completions`, `openai-responses`, `anthropic`, `google`),
  not an IDIOS provider id.
- `NODECODE_ENDPOINT` is used as the full request URL. Point it at `internal/mimi/modelproxy`, which
  ignores the path, holds the provider key and forwards to one fixed URL and model. It covers the
  `openai-completions`, `openai-responses` and `anthropic` lanes, not `google`.
- CI (`.github/workflows/nodecode-core.yml`) builds on Linux and Windows x64; macOS is untried.

## Updating

Copy upstream's `src/` at the new commit, delete the files below, repeat the changes above, then build and test.

- `src/term/terminal.lisp`
- `src/term/input.lisp`
- `src/term/render.lisp`
- `src/term/program.lisp`
- `src/term/raster.lisp`
- `src/term/screen.lisp`
- `src/tui/editor.lisp`
- `src/tui/model.lisp`
- `src/tui/paint.lisp`
- `src/tui/composer.lisp`
- `src/tui/composer-lanes.lisp`
- `src/tui/dialog.lisp`
- `src/tui/models-wizard.lisp`
- `src/tui/mouse.lisp`
- `src/tui/frame.lisp`
- `src/tui/view.lisp`
- `src/tui/worker.lisp`
- `src/tui/setup.lisp`
- `src/tui/sheet.lisp`
- `src/tui/settings-sheet.lisp`
- `src/tui/channel-setup.lisp`
- `src/tui/generations.lisp`
- `src/tui/cells-sheet.lisp`
- `src/tui/status.lisp`
- `src/tui/account-login.lisp`
- `src/tui/connection.lisp`
- `src/tui/timestamps.lisp`
- `src/tui/commands/bare.lisp`
- `src/tui/commands/bare-sheets.lisp`
- `src/tui/commands/models.lisp`
- `src/tui/commands/accounts.lisp`
- `src/tui/commands/cell-control.lisp`
- `src/tui/commands/open-effect.lisp`
- `src/tui/commands/local-command.lisp`
- `src/tui/commands/tree.lisp`
- `src/tui/commands/snapshot.lisp`
- `src/import/errors.lisp`
- `src/import/seams.lisp`
- `src/import/yaml.lisp`
- `src/import/toml.lisp`
- `src/import/catalog.lisp`
- `src/import/shape.lisp`
- `src/import/home.lisp`
- `src/import/transcripts.lisp`
- `src/import/tally.lisp`
- `src/import/takeover.lisp`
- `src/import/plan.lisp`
- `src/import/source.lisp`
- `src/import/api.lisp`
- `src/cli/acp.lisp`
- `src/cli/rpc.lisp`
- `src/cli/entry.lisp`
- `src/client/client.lisp`
- `src/client/client-update.lisp`
- `src/client/client-boot.lisp`
- `src/client/client-session.lisp`
- `src/tui/commands/dispatch.lisp`
- `src/tui/commands/headless.lisp`
- `src/tui/commands/context-view.lisp`
- `src/tui/history.lisp`
- `src/term/message.lisp`
- `src/term/width.lisp`
- `src/tui/transcript/reduce.lisp`
- `src/tui/transcript/ingest.lisp`
- `src/tui/transcript/display.lisp`
- `src/tui/transcript/markdown.lisp`
- `src/tui/transcript/layout.lisp`
- `src/tui/transcript/cards.lisp`
- `src/tui/transcript/groups.lisp`
- `src/tui/theme.lisp`
- `src/tui/fact-block.lisp`
- `src/gateway/rows.lisp`
- `src/gateway/observe.lisp`
- `src/gateway/files.lisp`
