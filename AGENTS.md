# IDIOS Repository Agent Guide

## 1. Product identity and responsibility
IDIOS is the primary local-first personal workspace. It brings knowledge, projects, repositories, issues, notes, concepts, reading, planning, and everyday personal information into one coherent environment. It is an application, not an operating-system kernel; “Work OS” is a product metaphor.

This repository owns the IDIOS product, its workspace domain, and the local application host/composition root:
- IDIOS workspace identity/profile and IDIOS-owned data.
- Repositories, Projects, Issues, Pull Requests as IDIOS workflow records, notes, concepts, plans, activities, notifications, and other IDIOS-owned domains.
- Go domain/application services, SQLite persistence and migrations, CLI, local HTTP API, application lifecycle.
- Embedded Web client and its integration with the local API.
- Product-level integration of Shelf and Viraz through documented public contracts.
- Host-side authorization for operations requested by integrated products.
- Workspace backup/restore orchestration while each product exports its own data.

It does not own Shelf's canonical library, PDFs, document records, reading progress, bookmarks, annotations, quotes, or Reader migrations. It does not own Viraz assistant identity, sessions/tasks, durable assistant memory, provider secrets/configuration, approvals, audit, or Nodecode runtime state. It does not own Nodecode's agent loop or upstream source. There is no separate shared Engine product.

## 2. System architecture
The accepted implementation direction is a Go modular monolith with one IDIOS application host and explicit internal boundaries.

Dependency direction:
CLI / HTTP API / embedded Web → application use cases → domain + ports → storage adapters

- Domain owns business types and invariants; it must not depend on UI, HTTP, CLI, or SQLite.
- Application owns use cases, orchestration, workflow validation, and transaction boundaries. It depends on domain contracts and ports, not concrete transports or databases.
- Storage adapters own SQL, SQLite details, migrations, and persistence mapping.
- CLI and server are adapters. They translate external input/output and call application services; they must not implement independent business rules.
- Web is a presentation/API client, not a second backend or source of truth.
- Keep IDIOS domains in-process unless a concrete security, lifecycle, reliability, or resource requirement justifies a process boundary and that decision is accepted.

Do not introduce microservices, a second backend, a separate frontend repository, or a new shared Engine repository by default.

## 3. Repository map and current reality
Important paths:
- internal/domain/: domain model and invariants.
- internal/application/: use cases and application services.
- internal/validation/: shared input/command validation.
- internal/protocol/: published action/protocol schemas.
- internal/storage/sqlite/: SQLite implementation and migrations.
- clients/cli/: command-line adapter.
- clients/server/: local HTTP server, API handlers, host lifecycle, static asset delivery.
- clients/web/: React/TypeScript Web client embedded into the executable.
- docs/: product, user, developer, architecture, and release documentation.

Follow clients/web/AGENTS.md for detailed Web-specific conventions in addition to this file.

The repository currently contains legacy Mimi/agent and Reader-related code. Its presence is migration input, not a reason to expand those implementations or treat them as target architecture. Mimi's assistant role is being replaced by Viraz; Reader ownership is moving to Shelf. Do not silently delete, rename, or migrate user data. Follow accepted migration contracts and explicit work authorization.

## 4. Product integration boundaries

### Shelf
- Shelf is a separate product and sole canonical owner of Reader data.
- IDIOS consumes Shelf's versioned public API and stable public identifiers.
- IDIOS may retain a non-authoritative display snapshot only where the integration contract permits it.
- IDIOS must not open Shelf's private database, depend on Shelf private packages, or copy imported PDF bytes to simulate integration.
- Standalone Shelf and IDIOS-integrated Shelf attach to the same Shelf-owned profile/runtime where the integration contract requires it.
- Browser access is mediated by the IDIOS host; browser code does not connect directly to Shelf private OS IPC.

### Viraz
- Viraz is the independent assistant product replacing the legacy Mimi role.
- IDIOS remains authoritative for IDIOS workspace resources and host-side resource authorization.
- Viraz owns assistant sessions, tasks, durable assistant memory, provider configuration, approvals, audit, and Nodecode supervision.
- IDIOS workspace context is not exposed to Viraz by default. Context must be explicit, bounded, purpose-bound, session-bound, and revocable.
- A proposed host action requires both Viraz policy/approval and IDIOS host authorization. Model output is never authorization.
- Do not create a duplicate Go-native assistant loop or make IDIOS supervise Nodecode directly.

### Nodecode
Nodecode is consumed by Viraz, not directly by IDIOS. IDIOS must not pin or override the Nodecode version independently of Viraz.

## 5. Web architecture
The Web client is React + TypeScript + Vite and is embedded as static assets in the Go executable. It uses the IDIOS HTTP API for domain operations.

- src/app/ owns application composition, routing, and shell.
- src/features/<feature>/ owns feature pages, local components, state/hooks, API orchestration, styles, and tests. Each feature exposes its public API through index.ts.
- Cross-feature imports use another feature's public entry point; do not deep-import private internals.
- src/design-system/ owns reusable visual primitives and must not import feature code.
- src/lib/ and src/types/ own shared infrastructure and wire contracts, not feature page UI.
- src/store/ may cache UI state; it must never become a second source of truth.
- Domain mutations go through the Go API and existing application services. Do not add a Node.js server.
- Keep styles local to features/components or named shared style files. Avoid monolithic global CSS and cross-feature overrides.
- Preserve accessibility, keyboard/focus behavior, responsive layouts, offline assets, reduced motion, and loading/empty/error states.
- Do not introduce runtime CDNs or remote assets required for core UI.

## 6. Go coding rules
- Follow idiomatic Go, gofmt, cohesive package ownership, and explicit error handling.
- Avoid generic catch-all packages and dependency cycles.
- Pass context.Context through operations that may block, perform I/O, or need cancellation.
- Keep SQL and SQLite driver types inside internal/storage/sqlite/.
- Use parameterized SQL; never interpolate untrusted values into queries.
- Put transaction boundaries in application/use-case flows where multiple writes must be atomic.
- Make migrations ordered, forward-safe, reviewable, and covered by migration tests.
- Do not hide persistence errors, silently ignore failed writes, or report success before commit.
- Avoid global mutable state and hidden singleton service construction.
- Use interfaces at real boundaries; do not create an interface for every struct or trivial function.
- Keep CLI/API behavior stable and document intentional compatibility changes.
- Never put credentials, tokens, private user content, or unredacted secrets in logs or fixtures.

## 7. API and data rules
- Validate at boundaries, then enforce business invariants in the owning application/domain layer.
- Use explicit request/response types and stable error semantics.
- Do not expose SQLite rows, internal domain structs, or private implementation types as accidental wire contracts.
- Keep API versioning and compatibility policy explicit for public/integration endpoints.
- Use stable IDs for cross-product references; never use database row IDs or filesystem paths as public identities.
- Every cross-product reference identifies the owning product and resource type.
- Respect data classification, retention, export, deletion, and backup contracts in Idios-hub/spec.
- Secrets belong in OS-backed secure storage or the explicitly designated secret mechanism, not ordinary SQLite settings, logs, or backups.
- Treat external repository content, imported documents, provider responses, and model output as untrusted input.

## 8. Tests and verification
Tests follow the owning package and verify behavior, not implementation details.

For Go changes use repository Make targets; baseline checks include go test ./..., go test -race ./... where supported, go vet ./..., and make build/release smoke checks.

For Web changes use the package scripts for lint, build, typecheck, and focused feature tests. For cross-layer changes test API/use-case boundaries and persistence behavior, including transaction rollback and migration compatibility where relevant.

Report checks that were not run. Never label a skipped check as passing.

## 9. Change discipline
1. Read this guide, relevant domain/feature docs, and accepted decisions in Idios-hub/spec.
2. Find the existing owner and public contract before creating an abstraction.
3. Keep changes focused; avoid unrelated refactors.
4. Update docs, API schemas, changelog, and migration notes when public behavior changes.
5. Do not introduce a process, repository, protocol, data owner, or dependency direction without an accepted architecture decision.
6. Never migrate/delete legacy Mimi or Reader data without a reviewed migration plan, backup/rollback strategy, and explicit authorization.
7. Distinguish implemented, tested, and released behavior in PRs and docs.

## 10. Scope and release shape
IDIOS is the desktop/local host and integrated workspace. Its default local service binds to loopback. LAN access is explicit opt-in governed by host security and device-pairing contracts; do not widen the bind address casually.

The desktop distribution is intended to provide a launcher, local host, and browser-based Web UI with embedded assets. Do not add a native WebView shell or mobile runtime as a default assumption; follow current accepted product scope and release decisions.

Architecture and product contracts are maintained in Idios-hub/spec. This guide describes work within the existing implementation and does not itself authorize implementation work.
