# Mimi Workbench architecture

Status: first workspace milestone implemented as an explicit, read-only local folder grant and bounded file explorer. Agent execution, file mutation, terminal commands, and Nodecode RPC are intentionally not enabled yet.

## Product intent

Mimi is the primary persistent personal/coding agent inside IDIOS. A workspace can be a software repository, a learning folder, personal notes, or a mixture of those. A Mimi session should eventually be able to inspect the workspace, plan work, use skills and MCP tools, propose changes, run approved commands, show diffs, and resume after IDIOS restarts.

This is not only a vector-search or passive-RAG folder. Files remain user-owned and human-readable; structured facts and decisions continue to use IDIOS's SQLite memory store.

## Current workspace boundary

The current milestone provides:

- An explicit folder grant stored in the local IDIOS configuration.
- A read-only filesystem API and a Mimi Workbench file explorer.
- Per-request opening of the canonical root through Go's `os.Root`, so operations stay inside the selected directory even when path components are symlinks.
- Rejection of absolute/relative traversal, hidden paths, common credential directories/files, unsupported file types, binary or invalid UTF-8 data, and files over 1 MiB.
- Directory listings capped at 500 visible entries.
- Explicit user action before file content is attached to Mimi chat. Attached file contents are untrusted reference data.
- Immediate revocation of the configured root.
- A server-owned `os.Root` handle is pinned for the lifetime of the grant. Before each operation, the canonical path and OS file identity must still match the granted directory.
- Replacing the directory with a symlink/junction or a different directory object invalidates the grant. Revocation/replacement takes an exclusive workspace lock, waits for current reads, then closes the previous handle.
- Generic settings saves preserve the Mimi grant; only the dedicated consent/revocation endpoints can change it.

The first version uses an explicit path entry plus a separate read-consent checkbox. The path alone never creates a grant. A native desktop folder picker can replace this input once the Wails/WebView bridge is established.

No workspace writes, shell execution, Git mutations, network tools, or unrestricted filesystem access are granted by this milestone. The Workbench shows those capabilities as disabled rather than implying they work.

## Nodecode core evaluation

Candidate upstream: [nodecode-ai/nodecode](https://github.com/nodecode-ai/nodecode)

- Evaluated upstream revision: `8dccba2e3d13988c2c07b1de7c4864232fd9c4dc` (main branch at the time of this spike).
- Upstream system version observed in `nodecode.asd`: `0.1.23`.
- License: MIT. Any distribution of copied or linked source must preserve upstream `LICENSE` and `NOTICE`, including third-party notices. Review the current upstream notices again when pinning a release.
- Runtime: one SBCL/Common Lisp process with a persistent store, sessions, provider routing, an evolving cell/skill mechanism, and a loopback gateway.
- Programmatic interface: `nodecode rpc [SESSION-ID] [--cursor N] [--store PATH | --ephemeral]`. It accepts one JSON command per stdin line and emits protocol frames on stdout. The documented `start_turn` command starts a model turn; `cancel_turn` cancels one; `get_state` reads session state.
- Windows packaging finding: the upstream tree includes `tools/release/build-windows.ps1`, a patched SBCL runtime, and a PowerShell installer that consumes a checksummed release archive containing the executable, launcher, DLLs, source tree and cells. SBCL and Quicklisp are build-time requirements for producing the upstream release, not user-install requirements when using that release archive. The upstream installer/docs state that Git for Windows is required at runtime for Git-backed persistence and shell support.

The integration should therefore pin an upstream release/commit, verify the published SHA-256 sidecar, install the complete release beside IDIOS's own data, preserve upstream `LICENSE`/`NOTICE`, and run it with a private `NODECODE_HOME`. Do not run the upstream installer as an unrestricted shell script during IDIOS setup. Check for Git for Windows and explain the missing dependency instead of silently running a partial agent.

The RPC interface is a plausible adapter seam: IDIOS can own the desktop UX, workspace grants, permission prompts, and persistent product data while one long-lived Nodecode RPC session backs each Mimi session.

### Blocking security condition

Nodecode's own security documentation says it ships **no sandbox**. Its `eval` tool can evaluate Lisp in the running process; the supplied `sh` helper runs commands with the host user's authority. Its guard is explicitly not a security boundary. A child process by itself does not restrict filesystem, key, or network access.

Therefore IDIOS must not start a model-driven Nodecode turn directly on the host. Before the RPC adapter is enabled, one of these must be proven:

1. Run the entire Nodecode process inside an OS/container sandbox that exposes only the selected workspace and a private Nodecode home, denies unrelated user files and secrets, and applies an explicit network policy for the selected model provider; or
2. Maintain an IDIOS fork that removes unrestricted `eval`/shell authority and replaces them with discrete Go-brokered tools whose every invocation checks exact workspace grants and asks for approval where required.

A wrapper that merely scans prompt text or refuses a few command spellings is not sufficient. The security boundary must be enforced by the host OS or by an engine architecture that cannot bypass the broker.

### Adapter acceptance tests

- Pin the upstream commit and preserve MIT/NOTICE/third-party license material.
- Build/launch on Windows x64, Linux x64 and macOS, with a packaged SBCL/runtime strategy that does not require the user to install a Lisp toolchain manually.
- Keep one RPC process/session alive; verify replay, cursor resume, streamed output, queueing, cancellation, failure recovery and persistence.
- Prove workspace-only file access and deny path traversal, symlink/junction escape, access to home folders, credentials, and unapproved network destinations.
- Test prompt injection and malicious cell/skill code; the sandbox must hold even when the model asks to inspect secrets or execute a destructive command.
- Verify that a revoked workspace cannot be read or written by an existing session.
- Do not expose a “Run” or “Edit” control until the relevant sandbox and approval tests pass.

## Planned Workbench layers

1. **Workspace host (Go):** folder grants, canonical roots, safe file operations, process lifecycle, policy checks and audit.
2. **Agent engine adapter:** start with the pinned Nodecode RPC protocol behind a mandatory sandbox launcher. Keep the interface replaceable if upstream integration proves too costly.
3. **Session service:** persistent sessions, streamed events, cancellation, recovery, task history and subagent coordination.
4. **Tool broker:** file read/search/edit/write, terminal, Git, network, MCP and browser tools. Each operation is scoped to an exact resource and checked against the SQLite capability broker.
5. **Workbench UI:** file tree, editor, diff review, terminal output, sessions, tool activity, approvals, skills, MCP and audit history.

The existing IDIOS agent memory and conversation tables remain the durable home for structured memory and chat history. The selected folder remains the source of truth for project/personal files.
