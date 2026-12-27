# Vendored Nodecode engine

This directory vendors the Nodecode engine source used as the basis for Mimi's runtime harness.

## Exact upstream pins

- Engine: [nodecode-ai/nodecode](https://github.com/nodecode-ai/nodecode)
- Release: `v0.1.23`
- Release commit: `4512b74b29585f9d1260edfc60c444ddaa99037e`
- Built-in Cells bundle manifest: `cells/bundle.json` from the same engine commit
- Cells repository: [nodecode-ai/cells](https://github.com/nodecode-ai/cells)
- Cells commit: `bbe46ac69bd010a2302272b450a87259d173b382`
- Built-in context Cell: `tools/nodecode-context`

The engine source pin intentionally matches the release inventory in `internal/mimi/nodecode/release.go`. Do not advance one pin without reviewing and updating the other.

## What is vendored

- The complete upstream `src/` tree (161 source/resource files) from the exact release commit.
- The upstream `nodecode.asd` ASDF system definition and `resources/config/themes/default.json`, which the ASDF build reads when constructing the image.
- The upstream `cells/bundle.json` manifest and the built-in `nodecode-context` Cell's ASDF definition, implementation, and README.
- Upstream MIT `LICENSE`, `NOTICE`, and the terminal core's separate `src/term/NOTICE` are retained alongside the source.

This is source code, not a downloaded prebuilt release. The complete upstream repository, unrelated Cells, website/docs, release tooling, tests, and prebuilt binaries are intentionally not copied.

## Build dependencies

The upstream ASDF system requires SBCL, Quicklisp, and the dependencies declared in `nodecode.asd`. The built-in context Cell is registered from `cells/tools/nodecode-context` when building the standalone `nodecode/bin` system.

## Integration and security status

Vendoring source does **not** by itself enable model-driven execution. Mimi must continue to fail closed unless a production `SandboxLauncher` enforces the OS boundary. In particular, never launch the Lisp evaluator with ambient host privileges or expose the raw workspace, host home, credentials, or unrestricted network. The existing Go RPC adapter/manager remains the host-side integration seam; production wiring, the Windows sandbox, broker tools, and model proxy remain separate work under issue #151.

Do not edit vendored upstream files as ordinary IDIOS implementation files. Update both pins deliberately, preserve upstream and third-party notices, and keep IDIOS-specific adapters outside this directory.
