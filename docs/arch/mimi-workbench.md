> **Historical implementation document — superseded as target architecture:** Mimi is replaced by the independent Viraz product. This page remains only as evidence of the existing IDIOS folder-grant, Workbench, and Nodecode prototype work to guide migration. Do not treat its Mimi ownership model, API shape, or implementation roadmap as the target. See [ADR-0012](https://github.com/Idios-hub/spec/blob/main/docs/decisions/ADR-0012-three-product-composition.md) and [Viraz architecture](https://github.com/Idios-hub/viraz/blob/main/spec/ARCHITECTURE.md).

# Mimi Workbench architecture

Status: first workspace milestone implemented as an explicit, read-only local folder grant, bounded explorer, preview, and recursive text search. The Nodecode RPC contract has been evaluated and prototyped behind a mandatory sandbox interface, but no real sandbox launcher is shipped and model-driven Nodecode sessions are not enabled. In the Workbench page, agent execution, file mutation, terminal commands, and Git mutations remain disabled; the separate Folder chat and CLI agent are described below.

## Product intent

Mimi is the primary persistent personal/coding agent inside IDIOS. A workspace can be a software repository, a learning folder, personal notes, or a mixture of those. A Mimi session should eventually be able to inspect the workspace, plan work, use skills and MCP tools, propose changes, run approved commands, show diffs, and resume after IDIOS restarts.

This is not only a vector-search or passive-RAG folder. Files remain user-owned and human-readable; structured facts and decisions continue to use IDIOS's SQLite memory store.

## Current workspace boundary

The current milestone provides:

- An explicit folder grant stored in the local IDIOS configuration.
- A read-only filesystem API and a Mimi Workbench file explorer with path filtering, bounded recursive text search, file previews, and an explicit `Ask Mimi about this file` action.
- A server-owned `os.Root` handle is pinned for the lifetime of the grant. On first grant, the opened handle is checked against the canonical path; before each operation, the canonical path and OS file identity must still match the granted directory.
- Every requested path component is walked through its own directory handle. Internal symlinks are refused, each opened directory/file is compared with its prior `Lstat` result, and traversal outside the authorized root is rejected.
- Rejection of absolute/relative traversal, hidden paths (except a small allowlist of project metadata), common credential directories/files, unsupported file types, binary or invalid UTF-8 data, and files over 1 MiB. RTF files are extracted to readable plain text for preview, search, learning and project maps, but remain read-only and cannot be changed by write actions.
- Directory listings are capped at 500 returned entries and 2,000 scanned entries.
- Recursive search is capped at depth 8, 200 directories, 500 files, 256 KiB per file, 32 MiB total scanned content, and 50 results; each result includes a source path and line number.
- Explicit user action before file content is attached to Mimi chat. Attached file contents are untrusted reference data.
- Revocation/replacement takes an exclusive workspace lock, waits for current reads, then closes the previous handle. Generic settings saves preserve the Mimi grant; only the dedicated consent/revocation endpoints can change it.
- The post-restart lazy-open path releases its exclusive initialization lock before running long read/search operations, then reacquires a shared lock and revalidates the root/grant pair. This allows concurrent readers without racing revocation.
- Client-cancelled search is treated as cancellation rather than an internal server error; deadline expiry maps to a gateway timeout.
- A per-session Workspace Broker can issue a cryptographically random bearer token (stored server-side as a SHA-256 hash, 12-hour TTL) bound to the current `GrantID`. The token grants only read/list/search on the pinned root; each session can be revoked independently.
- Replacing or revoking the folder grant invalidates every token from the previous grant. Broker requests hold the workspace read lock for the entire operation, so revoke waits for active reads.

The Workbench uses an explicit path entry plus a separate read-consent checkbox for regular browsers. In the native Wails desktop shell, the system tray menu provides “Choose Mimi workspace folder…” and opens the operating system's native directory picker; the selected folder is then sent directly to the local IDIOS service and the Workbench refreshes. The path alone never creates a grant; selecting the folder and the explicit read-consent confirmation create a read-only grant.

No workspace writes, shell execution, Git mutations, network tools, or unrestricted filesystem access are granted by this milestone. The Workbench shows those capabilities as disabled rather than implying they work.

## CLI agent

`idios mimi ask` is a separate, Go-native, read-only tool loop (`internal/mimi/agent`). It exposes only `list`, `read` and `search` over the `os.Root` boundary above, copies and runs no Nodecode code, and grants no write, shell, Git or network tools. `learn` stores its notes through `internal/mimi/knowledge`; they are untrusted reference data when `ask` reuses them. The Web Workbench does not use it yet. The statement above that agent execution is disabled applies to the Workbench.

## Nodecode core evaluation

Candidate upstream: [nodecode-ai/nodecode](https://github.com/nodecode-ai/nodecode)

- Exact upstream pin: release tag `v0.1.23`, commit `4512b74b29585f9d1260edfc60c444ddaa99037e` (published December 9, 2026). The release's `nodecode.asd` declares `0.1.23`. Do not substitute the moving `main` branch.
- Pinned release assets and GitHub's SHA-256 digests (the Windows zip and the Linux/macOS archives are recorded in `internal/mimi/nodecode/release.go`):
  - `nodecode-4512b74b2-x86_64-windows.zip`: `725e86bbd2e29c8d2f3ff62bac2d1596905d40d0dc1cb24f4e29118607651a3e`. The release also publishes `nodecode-4512b74b2-x86_64-windows.tar.zst`: `6d2ee8fa55978f955cce02fce6dd4ddd6221d54f96c99f9e11e30d5736dd0ab6`.
  - `nodecode-4512b74b2-x86_64-linux.tar.gz`: `68777dc33e811353afdc667fd7c0fe95d3678704437db77636db594037720ea0`.
  - `nodecode-4512b74b2-x86_64-darwin.tar.gz`: `f121895f6c6d75a4dda633043ceec917a549e38198508ae019c21f01c2a6c0b6`.
  - `nodecode-4512b74b2-arm64-darwin.tar.gz`: `f0ab43f3cb5d821a351eaa214004a1161208832fbb8def9a28ee73c91ff081d4`.
  - The release also publishes matching `.sha256` sidecars. `nodecode.VerifyArchive` and `nodecode.VerifySidecar` check downloaded files against the pinned size, archive digest, sidecar digest and archive filename before extraction; neither function extracts or executes the archive.
- Programmatic interface at that pinned release: `nodecode rpc [SESSION-ID] [--cursor N] [--store PATH | --ephemeral]`. It reads one JSON command per stdin line and emits protocol frames on stdout. The schema includes `start_turn`, `steer_turn`, `cancel_turn`, `withdraw_prompt`, `get_state`, and related session commands.
- License: MIT. Any distribution of the release must preserve upstream `LICENSE` and `NOTICE`, including third-party attributions.
- Runtime: one SBCL/Common Lisp process with a persistent store, sessions, provider routing, cells/skills, and a loopback gateway.
- Windows packaging: the published bundle includes the executable, launcher, DLLs, source tree and shipped cells. SBCL and Quicklisp are build-time requirements, not prerequisites for a user installing the published bundle. The upstream Windows installer verifies the SHA-256 sidecar and documents Git for Windows as a runtime dependency for Git-backed persistence and shell support.

The install directory and Nodecode data home are separate concepts: `NODECODE_HOME` is read by the binary and contains its config/store/cells, whereas `NODECODE_INSTALL_DIR` is read by the Windows installer and controls where release versions are laid out. IDIOS must create a private `NODECODE_HOME` per local profile/session and keep it separate from the user workspace.

Do not run the upstream installer as an unrestricted shell script during IDIOS setup. Pin the release and commit, verify the exact asset digest, preserve upstream `LICENSE`/`NOTICE`, install the self-contained release beside IDIOS-managed data, and check for Git for Windows. Missing Git must be reported rather than silently presenting a partially working agent.

The RPC interface is a plausible adapter seam: IDIOS can own the desktop UX, workspace grants, permission prompts, and persistent product data while one long-lived Nodecode RPC session backs each Mimi session. The Go host now has a session-scoped, read-only broker endpoint for tree/list, file preview and bounded search, plus a separate-token revoke endpoint. Broker tokens are bound to a workspace `GrantID`, expire, and are invalidated on grant replacement/revocation. However, the raw user workspace must **never** be mounted into Nodecode's process: its unrestricted Lisp `eval` could bypass Go path filters and read files such as `.env`. Instead, Nodecode can reach only a per-session loopback Workspace Broker and a local model-provider proxy. The broker enforces the same filtered file APIs and grant revocation that IDIOS uses in its own UI. The token-issuance function, session manager and adapter contract exist, but the HTTP/CLI Mimi paths do not call them yet and no production sandbox or model proxy is shipped.

### Blocking security condition

Nodecode v0.1.23's security documentation says it ships **no sandbox**. Its `eval` tool can evaluate Lisp in the running process; its shell helper runs commands with the host user's authority. Its guard is explicitly not a security boundary. A child process by itself does not restrict filesystem, key, or network access.

The Go RPC adapter prototype therefore requires an injected `SandboxLauncher` and refuses to start a session when no launcher is supplied. Its launch contract grants read-only access only to the pinned Nodecode distribution, read/write access only to the private Nodecode home, and exposes the selected workspace only by a scoped loopback broker token. The process receives an explicit minimal environment; host `PATH`, provider keys, home directories, and the raw workspace are not inherited or mounted. Network access is deny-by-default except for the separate loopback Workspace Broker and model proxy. This is a fail-closed interface and test contract, not an implemented OS sandbox. The loopback read-only Workspace Broker server is implemented with random session-scoped bearer tokens, grant binding, expiry, individual revocation, and grant-wide invalidation. The Nodecode-side broker client/tool integration and a production OS sandbox launcher are not shipped yet.

`internal/mimi/nodecode.Manager` owns one persistent RPC session per durable Mimi session ID. It reuses a live process when the launch spec is unchanged, closes and reopens it with `--cursor` from the last consumed cursor when the spec changes or the process exits, serializes concurrent opens for the same ID, and stops all sessions on `Close`. Prompt queueing stays in Nodecode (`start_turn` queues behind a running turn); `CancelTurn` forwards `cancel_turn`. Cursors are kept in memory and can be persisted through an optional `CursorStore`. The manager still needs an `RPCEngine` with a `SandboxLauncher`; it is not wired into the HTTP/CLI Mimi paths yet and does not enable tools or model-driven execution.

Therefore IDIOS must not start a model-driven Nodecode turn directly on the host. Before the RPC adapter is enabled, one of these must be proven:

1. Run the entire Nodecode process inside an OS/container sandbox that exposes only the selected workspace and a private Nodecode home, denies unrelated user files and secrets, and applies an explicit network policy for the selected model provider; or
2. Maintain an IDIOS fork that removes unrestricted `eval`/shell authority and replaces them with discrete Go-brokered tools whose every invocation checks exact workspace grants and asks for approval where required.

A wrapper that merely scans prompt text or refuses a few command spellings is not sufficient. The security boundary must be enforced by the host OS or by an engine architecture that cannot bypass the broker.

### Verified against the pinned release (Linux x64)

`internal/mimi/nodecode/real_test.go` drives the real `v0.1.23` executable when `IDIOS_NODECODE_BIN` is set: two turns in one RPC process, then a restart that resumes past the last cursor without replaying consumed frames. The model is a local fake and the test launcher is **not** a sandbox. Findings for the remaining work:

- `NODECODE_ENDPOINT` is the full endpoint URL. The adapter passes an origin, so Nodecode posts to `/`; the model proxy must serve completions there.
- The durable event type is at `payload.frame.event.type`; streamed text is an `item_delta` payload without a cursor.
- The Linux archive has no top-level `LICENSE` or `NOTICE` (only per-component files under `src/`). A distribution must add the upstream files from the pinned commit.

### Adapter acceptance tests

- Pin the upstream commit and preserve MIT/NOTICE/third-party license material.
- Build/launch on Windows x64, Linux x64 and macOS, with a packaged SBCL/runtime strategy that does not require the user to install a Lisp toolchain manually.
- Keep one RPC process/session alive; verify replay, cursor resume, streamed output, queueing, cancellation, failure recovery and persistence.
- Prove workspace-only file access and deny path traversal, symlink/junction escape, access to home folders, credentials, and unapproved network destinations.
- Test prompt injection and malicious cell/skill code; the sandbox must hold even when the model asks to inspect secrets or execute a destructive command.
- Verify that a revoked workspace cannot be read or written by an existing session.
- Do not expose a “Run” or “Edit” control until the relevant sandbox and approval tests pass.

## Folder mode in the chat

`POST /api/mimi/agent/stream` takes `question`, `root`, `provider_id`, `model`, `allow_cloud` and `session_id`, and answers with server-sent events: `start`, one `tool` per call, then `answer` and `done`, or `error`. It runs the same loop as `idios mimi ask` on the folder granted through `/api/mimi/workspace`; there is no second grant. Local Folder mode exposes `edit` and `write` proposals when a local model is selected; every file change requires approval of its exact diff. The Workbench and cloud-model paths remain read-only. `allow_actions` is required only for command execution (see Actions).

- `root` must equal the granted folder, so a switch made elsewhere is not used silently.
- The grant is rechecked before every tool call and every model call. After a revoke or switch nothing more is sent.
- A local model is required unless `allow_cloud` is set. The checked provider is pinned for the whole run.
- A saved note for the same folder is added. While its sources are unchanged Mimi may answer from it without reading; `start` reports `notes` as `current` or `stale`.
- A run is limited to the agent step limit, and to ten minutes on a cloud model or thirty on a local one.

## Learning, notes and skills

- On a local model the agent also gets `learn` and `note`. `learn` reads a folder with the read-only tools and saves a note (`internal/mimi/learning`); a folder other than the granted one is read only after an approval naming its path. `note` returns one saved note.
- The names, paths and dates of learned folders are in context on every local run; note text is loaded on demand, except the note of the current folder.
- `learn: true` in the request learns the granted folder directly (the **Learn this folder** button and `idios mimi learn`).
- `GET /api/mimi/knowledge` lists the notes with `current`, `stale` or `missing`; `DELETE /api/mimi/knowledge/{id}` removes one.
- `skills` carries the skills enabled in the chat (at most 14,000 characters in total). The model sees their names and loads the text with the `skill` tool. A skill is instructions only: it adds no tool and no permission.
- `confirm_read: true` grants `root` for that run alone and leaves the connected folder unchanged; `no_save` removes the run's session afterwards unless actions were allowed. The CLI uses both. Any local process that can call the API can also connect a folder, so this adds no access.

## Sessions and context

Folder mode conversations are saved in the Engine database. `mimi_sessions` names the folder; `mimi_session_entries` is its log of questions, tool calls with their results, answers and errors. Entries cannot be updated or deleted one by one. Deleting a session (`DELETE /api/mimi/sessions/{id}`) removes its log; `GET /api/mimi/sessions` lists the sessions of the granted folder and `GET /api/mimi/sessions/{id}` returns one as turns (questions, answers, errors and the call names, never tool results), which the chat shows again when a session is resumed. One run per session at a time; a second request gets 409.

- A session stays bound to its folder and is listed again after a restart. Session listing and deletion rely on IDIOS's local single-user server boundary; session IDs are not per-user authorization tokens, so do not expose an unauthenticated server to untrusted clients.
- The model sees the last four turns (questions and answers, bounded) and one line for each of up to twenty older ones. Tool results of earlier turns are not in context. The current turn loads the log once and keeps a run-local snapshot for recall, while still rechecking the folder grant before returning it.
- The `recall` tool reads a turn back word for word, in pages, or searches the log. A logged tool result is cut at 64 KiB.
- When calls of the current turn are dropped to save space, the model is told so.
- Mimi asks Ollama for a 16,384-token context window (`num_ctx`); the runtime default is often much smaller and truncates silently. `IDIOS_MIMI_CONTEXT_TOKENS` changes it (4,096 to 131,072). Other providers size their context themselves. Asking for a different size than your other Ollama requests use makes Ollama reload the model.
- `idios mimi ask --session new|last|ID` uses the same log from the CLI, and `idios mimi sessions` lists, shows and deletes. Without `--session` no conversation is kept.
- A non-local model gets no earlier turns and no `recall`.
- The log holds file contents, stays after the folder is revoked, and is part of a workspace backup.

## Actions

Local Folder mode exposes `edit` and `write` (`internal/mimi/action`) by default for local models, but each proposal waits for explicit user approval. The `allow_actions` chat option adds `run`; the CLI still requires `--act` for all three action tools. The Workbench page itself cannot write or run.

- Every file change and command is approved on its own. There is no standing grant and no "always allow".
- Local models only. The CLI needs an interactive terminal; a pipe cannot approve.
- `edit` and `write` follow the same path rules as reading: no hidden or credential files, no symlinks, text files up to 1 MiB, existing directory. The user sees a diff with control and bidirectional characters spelled out. A diff over 32 KiB is refused. The file must still be what the diff was made from, is replaced atomically and keeps its permissions. A file with mixed line endings must be matched exactly.
- Undo data (`mimi_changes`) is saved before the write. `idios mimi undo ID` or the chat restores the file, only if nothing changed it since. It is kept when a session is deleted, holds file contents and is part of a workspace backup.
- `run` starts one program without a shell, in the folder, with a small environment (no API keys), no input, a timeout (2 minutes, at most 10) and bounded output. On Linux and macOS the whole process group is killed on timeout or stop; on Windows only the started process. **It is not sandboxed and cannot be undone**: see [the sandbox decision](mimi-sandbox.md).
- Requests, decisions and results are appended to the capability audit under agent `mimi`, secrets redacted. If a request or approval cannot be audited, nothing runs.
- The chat receives an `approval` event and answers with `POST /api/mimi/agent/approvals/{id}`. No answer in five minutes, a closed stream or a revoked folder mean no. `GET /api/mimi/actions` and `POST /api/mimi/actions/{id}/undo` list and undo changes.

## Planned Workbench layers

1. **Workspace host (Go):** folder grants, canonical roots, safe file operations, process lifecycle, policy checks and audit.
2. **Agent engine adapter:** start with the pinned Nodecode RPC protocol behind a mandatory sandbox launcher. Keep the interface replaceable if upstream integration proves too costly.
3. **Session service:** persistent sessions, streamed events, cancellation, recovery, task history and subagent coordination.
4. **Tool broker:** file read/search/edit/write, terminal, Git, network, MCP and browser tools. Each operation is scoped to an exact resource and checked against the SQLite capability broker.
5. **Workbench UI:** file tree, editor, diff review, terminal output, sessions, tool activity, approvals, skills, MCP and audit history.

The existing IDIOS agent memory and conversation tables remain the durable home for structured memory and chat history. The selected folder remains the source of truth for project/personal files.

## Architecture decision: Nodecode is the primary Mimi runtime

**Decision (2026-12-27):** Mimi will use the upstream Nodecode engine as its primary agent runtime. This supersedes the earlier evaluation-only framing above and the older master-issue wording that treated Nodecode as an architectural reference rather than a runtime dependency. The existing Go-native Mimi loop is a migration bridge and test/reference implementation; it must not become a second production agent engine.

Mimi remains the product and harness layer: identity, UX, workspace/project integration, user-owned product memory, task presentation, policy integration and OS-facing adapters. The boundary must be designed so the harness can later be extracted from IDIOS into an independently distributable package/repository. IDIOS is the first host, not a permanent architectural requirement.

### Runtime contract

- Use Nodecode's documented line-delimited RPC interface and keep a persistent process/session; do not launch one process per user prompt.
- Pin a reviewed upstream release and commit, verify the release asset digest, and preserve the upstream MIT license, NOTICE and third-party attributions.
- Give Mimi a dedicated private Nodecode home/store. Never reuse the user's personal Nodecode home, credentials, cells or conversation store.
- Treat Nodecode's Cells, Lisp runtime, context management, recall, provider routing and self-evolution as the actual engine capabilities. Mimi should extend these through first-party Cells and adapters, not recreate them in Go.
- Keep a narrow runtime interface for tests and future replacement, while making the Nodecode adapter the production path after integration acceptance tests pass.
- Bridge project intelligence and user-approved knowledge with provenance, source freshness and explicit user controls. Do not describe project learning as model-weight training.
- Keep the harness API independent of IDIOS-specific database, HTTP and UI types. Implement IDIOS as a host adapter for the first distribution.

### Security boundary — release blocker

Upstream Nodecode does not ship an OS security sandbox. Its Lisp `eval` and shell helpers can act with the process user's authority. Therefore **the Nodecode process must never run directly with ambient host-user privileges** and must never receive the raw user workspace or host credentials.

Before model-driven Nodecode execution is enabled, provide a production OS-enforced isolated runtime (or a proven architecture that removes ambient eval/shell authority). The isolated runtime must have a private Nodecode home, no host home/credential mounts, no inherited host environment, deny-by-default network access, and only scoped loopback access to the model proxy and IDIOS capability broker. Workspace access must pass through brokered operations that revalidate scope and revocation. Unsupported isolation fails closed. Prompt filters, command deny-lists, containers without verified policy, and a child process alone are not security boundaries.

The current `internal/mimi/nodecode` RPC adapter and `internal/mimi/engine` interface are prototypes/contracts, not proof that Nodecode is active or safely runnable. Do not enable the adapter until the sandbox, broker, persistence, cancellation, recovery and adversarial escape tests pass.

### Delivery sequence

1. Pin and audit the upstream release; freeze the RPC contract and license inventory.
2. Build the runtime manager and persistent RPC lifecycle without privileged tools.
3. Implement and adversarially test the OS isolation and capability-broker bridge.
4. Integrate first-party Mimi Cells, project learning, practice/exercises and durable context.
5. Consolidate Global Mimi, Folder chat and Workbench behind a stable harness API and redesign the chat UX.
6. Extract the harness package/repository when its API and tests no longer depend on IDIOS internals.

See [#151](https://github.com/m-mdy-m/idios/issues/151) for the implementation plan and [#152](https://github.com/m-mdy-m/idios/issues/152) for the unified chat/workspace UX.
