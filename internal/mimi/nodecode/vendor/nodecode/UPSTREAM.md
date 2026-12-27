# Vendored Nodecode engine

This directory vendors the Nodecode engine source used as the basis for Mimi's runtime harness.

## Upstream pins

- Engine: [nodecode-ai/nodecode](https://github.com/nodecode-ai/nodecode)
- Engine commit: `2d344288135382150621d86053d4f5a9492aa3af`
- Upstream system version: `0.1.23`
- Built-in context Cell: [nodecode-ai/cells](https://github.com/nodecode-ai/cells)
- Cell commit: `cf1308b247d34928f4a2ee99f16bc4254307934c`

## What is vendored

- The complete upstream `src/` tree (161 source/resource files), because the RPC entry point depends on the gateway, session/store, organism, engine, and their shared support code.
- The upstream `nodecode.asd` ASDF system definition.
- The upstream built-in `nodecode-context` Cell only; the wider Cells catalog is intentionally not copied.
- Upstream `LICENSE`, `NOTICE`, and `src/term/NOTICE` are retained alongside the source.

This is the engine source, not a downloaded prebuilt Nodecode release and not a copy of the complete upstream repository. Upstream tests, release tooling, website/docs, binary assets, and unrelated Cells are not vendored.

## Build dependencies

The upstream ASDF system requires SBCL, Quicklisp, and the dependencies declared in `nodecode.asd`. The built-in context Cell is included under `cells/tools/nodecode-context` so its ASDF system can be registered locally. See the upstream build instructions and system definition before changing the pinned source.

## Integration and security status

Vendoring source does **not** by itself enable model-driven execution. Mimi must continue to fail closed unless a production `SandboxLauncher` enforces the OS boundary. In particular, never launch the Lisp evaluator with ambient host privileges or expose the raw workspace, host home, credentials, or unrestricted network. The existing Go RPC adapter/manager remains the host-side integration seam; production wiring, the Windows sandbox, broker tools, and model proxy are separate remaining work under issue #151.

Do not edit vendored upstream files as ordinary IDIOS implementation files. Update the pin deliberately, preserve upstream and third-party notices, and keep IDIOS-specific adapters outside this directory.
