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
