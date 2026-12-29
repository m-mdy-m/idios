> **Historical IDIOS/Mimi sandbox research — not a Viraz security approval.** This document describes the former IDIOS/Mimi sandbox prototype and its observed limits. It does not establish that Viraz/Nodecode is safely isolated on any platform. Viraz owns the current Nodecode threat model and release gates; model-driven host automation remains disabled on an OS until Viraz proves direct-access denial there. See [Viraz Security](https://github.com/Idios-hub/viraz/blob/main/spec/SECURITY.md), [Viraz Issue #22](https://github.com/Idios-hub/viraz/issues/22), and [ADR-0022](https://github.com/Idios-hub/spec/blob/main/docs/decisions/ADR-0022-nodecode-upstream-and-fork-policy.md).

# Mimi and the operating-system sandbox

Status: decided for issue #140, M5. Revisit before adding any action that runs without a person's approval.

## Decision

1. IDIOS ships no operating-system sandbox for Mimi's commands now.
2. Therefore nothing runs or changes without approval of that exact action. There is no automatic mode, no "always allow", no allowlist of "safe" commands, and no standing capability grant is consulted to skip the question.
3. Before any unapproved execution is added, commands must run inside an OS-enforced sandbox on every supported platform, and the feature stays unavailable on a platform without one.

## Why

An approved command has the user's full authority. Checks on the command text cannot bound what a program does: `go test`, `make` or a package script run whatever the folder contains, and Mimi may just have edited it. An allowlist would look like protection without being one. A real boundary differs per platform (Landlock or bubblewrap on Linux, a sandbox profile on macOS, AppContainer or a restricted token with a Job object on Windows) and each needs its own escape tests.

## What the user must know at approval time

The approval shows the program that will start, its arguments, folder and timeout, and says that it has no sandbox and cannot be undone. A test or build command executes project code, including changes approved earlier.

## Requirements for a future sandbox

- File access limited to the granted folder plus what the toolchain needs read-only; never the IDIOS database or configuration, or credential directories.
- Network denied unless the approval says otherwise.
- The whole process tree is contained and killed with the run.
- Fail closed: if the sandbox cannot start, the command does not run.
- Tests that prove escapes fail, per platform.

## Nodecode runtime sandbox (#151)

The decision above is about commands Mimi asks to run. The Nodecode runtime is different: its one tool evaluates arbitrary code, so it only starts inside `internal/mimi/sandbox`.

| Operating system | Runtime |
| --- | --- |
| Windows | AppContainer with no capability, inside a job object |
| Linux, macOS, mobile | Does not start |

- Files: the pinned distribution read-only and one private home read-write are granted to a fresh, random AppContainer identity for each launch. The launcher canonicalizes both paths and refuses extra, overlapping, or incorrectly-modeled grants before changing ACLs. Before granting access it rejects reparse points, junctions and files with multiple hard links anywhere in either grant tree; `icacls` also uses `/L` during recursive grant/removal. A durable lease records the SID and grant roots while a kernel-held exclusive lock identifies a live launch. After normal exit, ACLs and profile are removed; after a host crash, the next launch reclaims unlocked stale leases before granting access to another sandbox. Live concurrent leases are skipped.
- Network: none inside AppContainer. `mimi-bridge`, the first process inside, listens on the container's loopback and forwards over two inherited pipes. The host accepts only numeric loopback destinations (with `localhost` pinned to `127.0.0.1`); DNS names and external IPs are rejected by both the launcher and host multiplexer.
- Bridge flow control: at most 16 streams, an 8-frame write queue per stream, and a two-second host dial limit. A stream whose destination stops accepting data is closed when its bounded queue fills; it does not hold the shared frame reader while `Write` blocks. Pending broker dials are canceled when the bridge pipe closes.
- Processes: all are in the job from their first instruction, limited in number and memory, and die with it.
- The environment is the launch specification plus `SystemRoot`, `PATH` and profile folders pointed at the private home.

`go test ./internal/mimi/sandbox/` on Windows runs a hostile program that tries to read and write outside, reach a host listener and the internet, and do the same from a child process. The `Nodecode core` workflow also runs the real core inside the sandbox against a fake model.

Known limits:

- Verified on the `windows-2025` CI runner only, not on a desktop Windows 10 or 11 with a standard user account.
- An AppContainer can still read what Windows grants every app package, such as `C:\Windows` and `C:\Program Files`.
- The Nodecode runtime is still not wired into the product's normal Mimi request path.
- `PrivateHome` must be provisioned as an existing directory before `RPCEngine.OpenSession`; it is canonicalized before it is granted to AppContainer. The store path is validated as inside that home and opened only by Nodecode inside the sandbox; the host must not dereference it after launch.
