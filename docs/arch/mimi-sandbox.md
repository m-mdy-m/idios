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

- Files: the pinned distribution read-only and one private home read-write are granted to the container identity. The launcher canonicalizes both locations and accepts exactly those two grants; the user workspace remains broker-only.
- ACL lifecycle: grants are applied only after all paths, flags and network targets pass validation. Concurrent runtimes sharing the same AppContainer SID share a reference-counted ACL lease; the temporary ACEs are removed after the final process exits, and partial startup rolls back.
- Network: none inside AppContainer. `mimi-bridge`, the first process inside, listens on the container's loopback and forwards over two inherited pipes. The host accepts only numeric loopback destinations (with `localhost` pinned to `127.0.0.1`); DNS names and external IPs are rejected.
- Bridge flow control: at most 16 streams and an 8-frame write queue per destination. Host dialing runs independently with a two-second timeout; data arriving during connection setup is buffered in that bounded queue. A slow destination is closed when its queue fills and cannot block the shared frame reader.
- Processes: all are in the job from their first instruction, limited in number and memory, and die with it.
- The environment is the launch specification plus `SystemRoot`, `PATH` and profile folders pointed at the private home.

`go test ./internal/mimi/sandbox/` on Windows runs a hostile program that tries to read and write outside, reach a host listener and the internet, and do the same from a child process. The `Nodecode core` workflow also runs the real core inside the sandbox against a fake model.

Known limits:

- Verified on the `windows-2025` CI runner only, not on a desktop Windows 10 or 11 with a standard user account.
- An AppContainer can still read what Windows grants every app package, such as `C:\Windows` and `C:\Program Files`.
- The launcher now reference-counts temporary ACL grants and removes them after the final runtime exits. A failed cleanup is surfaced as a process wait error and may require manual ACL inspection.
- Nothing in the product starts the runtime yet.
