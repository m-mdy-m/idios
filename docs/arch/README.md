# Architecture documentation

These pages explain how IDIOS is built. They are for developers who need to understand where a behavior belongs before changing it.

## Read in this order

1. [Architecture overview](overview.md) — the executable, CLI, server, Web client, and storage.
2. [Service boundaries](service-boundaries.md) — what each Go and Web module owns.
3. [Storage](storage.md) — SQLite, migrations, and data ownership.
4. [AI and Shelf](ai-and-shelf.md) — model providers, reading context, and annotations.
5. [Viraz integration boundary](agent-platform.md) — target ownership and integration responsibilities. The legacy Workbench section is migration evidence only.
   - [Product integration and migration plan](product-integration.md) — selected runtime, IPC, data ownership, and source migration path.
   - [Legacy Mimi sandbox research](mimi-sandbox.md) — historical security analysis; Viraz's own security specification is authoritative for the standalone assistant.
6. [Legacy Mimi Workbench](mimi-workbench.md) — current/previous implementation evidence and migration input, not the target product architecture.
7. [HTTP API](http-api.md) — how the browser talks to the Go application.

The [product feature map](../product/features.md) describes what each user-facing area does. The implementation is authoritative when a page and the source disagree.
