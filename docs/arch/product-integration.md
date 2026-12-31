# IDIOS Product Integration and Legacy Migration Plan

**Status:** ACCEPTED migration target; source migration and conformance pending  
**Scope:** IDIOS repository  
**Date:** 2026-12-29

## 1. Target product composition

IDIOS, Viraz, and Shelf are three separate products.

- IDIOS owns its personal/work/knowledge domains, workspace identity, application host, APIs, authorization, integrated Web experience, and coordination.
- Shelf owns the Reader product and all canonical Reader records/files.
- Viraz owns the assistant product, sessions/tasks/memory, Nodecode supervision, policy/approval/audit and providers.

IDIOS hosts integrations; it does not absorb either product's source or database. The canonical cross-product protocol is [idios.product-integration 1.0.0](https://github.com/Idios-hub/spec/blob/main/docs/contracts/product-integration.md).

## 2. Selected runtime topology

The IDIOS Go application remains a modular monolith. Shelf and Viraz are optional, lazily supervised local product runtimes:

- Unix domain sockets on Linux/macOS; Windows named pipes on Windows.
- HTTP/1.1 request/response semantics over OS IPC; JSON control messages, streamed binary content, resumable event streams.
- OS peer authentication/ACLs; no TCP product IPC, no shared static bearer token, no direct browser IPC.
- IDIOS serves same-origin integration routes and proxies authorized operations.
- Standalone Shelf/Viraz and IDIOS attach to the same exact owner product profile/runtime. Each product owns multiple independent profiles in v1; the IDIOS workspace ID is its own IDIOS profile ID, while Shelf/Viraz IDs are separately owner-generated. IDIOS stores explicit one-to-one bindings to at most one Shelf and one Viraz profile per workspace; a product profile cannot be actively bound to two IDIOS workspaces. Standalone attachment is still allowed to the same runtime. A per-profile OS lock and generation fence enforce one writer per profile.
- A product failure disables only that product's integrated feature, not IDIOS core functionality.

See spec ADR-0015 and ADR-0020.

## 2.1 Workspace profile catalog and bindings

IDIOS advertises `idios.product-profiles` 1.0.0 in `supported_contracts` and provides the IDIOS workspace catalog/binding APIs. An IDIOS workspace is exactly the IDIOS product profile (`workspace_id = profile_id`) and owns one canonical SQLite workspace store under ADR-0011. The existing database is retained as the initial/default workspace store; each additional workspace receives an independent database store. The IDIOS user-level profile catalog and binding registry live in a separate control store, available before any workspace database is opened. Its monotonically increasing catalog revision changes atomically when workspaces or bindings are created, renamed, detached or deleted; IDIOS revalidates exact owner profiles against the latest Shelf/Viraz catalog revision before attachment. IDIOS owns workspace profile labels and the binding registry, but not Shelf/Viraz profile catalogs. The catalog/binding control store contains metadata only and has no direct SQL or filesystem access to Shelf/Viraz. Shelf/Viraz advertise `idios.product-profiles` 1.0.0 in `supported_contracts` and their signed product-lock entries pin the exact same pair in `additional_contracts`; IDIOS validates both before enabling profile management. The canonical contract is [Product Profile Management](https://github.com/Idios-hub/spec/blob/main/docs/contracts/profile-management.md). The owner APIs create/rename/archive/delete each product profile and mint its UUIDv7. IDIOS records the exact returned owner IDs for Shelf and Viraz. A workspace may remain unbound to either optional product.

The first IDIOS workspace becomes its catalog default. If multiple eligible IDIOS workspaces exist and no workspace ID was supplied, the launcher shows a picker (the default may be highlighted but requires confirmation); a single eligible workspace may open directly. Initial setup may bind the explicitly accepted unique default profile of each enabled product to the first workspace, preserving existing identities. Creating a second workspace requires the user to create a new product profile, choose an eligible unbound profile, or leave that integration unconfigured. Default/last-used/name/path are never fallback selectors. Workspace switching resolves the exact binding, revokes old workspace-scoped grants and detaches old clients; missing/archived/trashed/incompatible profiles remain unavailable. Runtime unavailability alone does not invalidate a verified binding. Archiving an IDIOS workspace keeps its Shelf/Viraz bindings reserved but disables integrated use; moving it to Trash detaches and releases those bindings. Recovering that workspace requires explicit rebinding. No workspace lifecycle action cascade-deletes Shelf/Viraz data.

Normative lifecycle, API routes, and restore ID remapping are in [the Product Profile Management Contract](https://github.com/Idios-hub/spec/blob/main/docs/contracts/profile-management.md) and [spec ADR-0035](https://github.com/Idios-hub/spec/blob/main/docs/decisions/ADR-0035-product-profile-lifecycle-and-workspace-bindings.md) and [Product Integration Contract §§2.1–2.3](https://github.com/Idios-hub/spec/blob/main/docs/contracts/product-integration.md).

## 2.2 Cross-product HTTP error and retry contract

IDIOS host APIs follow [ADR-0036](https://github.com/Idios-hub/spec/blob/main/docs/decisions/ADR-0036-http-error-taxonomy-and-endpoint-retry-guarantees.md), [Operation and Event Semantics](https://github.com/Idios-hub/spec/blob/main/docs/contracts/operation-semantics.md), and the [Endpoint Error and Retry Matrix](https://github.com/Idios-hub/spec/blob/main/docs/contracts/endpoint-error-retry-matrix.md).

All host-capability mutations (grant create/revoke, typed host Operations, and supported cancellation) require Idempotency-Key and return the original owner Operation when a same-key/same-request is replayed. A different request fingerprint under the same key returns 409; no new key is allowed while an effect is partial or outcome_unknown. Grant/challenge/decision bindings remain part of the semantic request fingerprint and cannot be reused for a different operation intent.

Workspace profile binding creation is create-only with If-None-Match: *; exact binding replacement/detach uses If-Match. Shelf/Viraz owner profile IDs are revalidated against their catalog revision before attachment. IDIOS never silently retries with a default/last-used profile. Stale ETags return 412 and require a fresh read/explicit reissue; missing required preconditions return 428.

IDIOS returns RFC 9457 Problem Details with a stable code, exact HTTP status, request ID and retry directive. A 202 is durably admitted and carries Operation/Task Location. A client timeout/504 after dispatch does not become failed/none; the client queries the known Operation or repeats the identical request with the same key to recover its receipt. 429/503 are retryable only when rejected before admission; post-dispatch 500/502/504 preserve effect uncertainty and require owner reconciliation. The shared control-plane response budget is 15 seconds by default/30 seconds maximum for synchronous replies; product stream limits remain CPD-013.

## 2.3 Stream quotas and proxy backpressure (ADR-0037)

The IDIOS host and its integrated product proxies follow the accepted [Stream Resource Limits and Backpressure Policy](https://github.com/Idios-hub/spec/blob/main/docs/contracts/stream-resource-limits.md) and [ADR-0037](https://github.com/Idios-hub/spec/blob/main/docs/decisions/ADR-0037-stream-backpressure-and-resource-quotas.md).

Every owner enforces stream quotas independently for the authenticated OS principal, exact product/profile and runtime generation; IDIOS additionally enforces the same hard ceilings at each same-origin proxy hop. Standalone and integrated clients share a product profile's quota. No per-PID identity quota is claimed. The common per-profile ceilings are eight concurrent egress streams total (up to four SSE, four document-content, two export-artifact/reference-index and two snapshot-page responses), two active import sessions, eight concurrent upload chunk bodies (four per import), two active snapshot sessions, two concurrent snapshot-page reads and 1 MiB per page.

The host and each proxy hop limit egress application buffers to 256 KiB per stream and 2 MiB aggregate per process/profile. Durable event queues are bounded to 128 events/192 KiB per subscription, one event envelope is at most 64 KiB, and ephemeral output queues are 64 KiB within the same 256 KiB per-stream egress budget. High-water backpressure pauses upstream reads at 75% and resumes below 50%. The browser host must not materialize full PDFs, backup archives or unbounded model transcripts in memory.

For SSE, heartbeats are at most 15 seconds apart, a connection lasts at most 30 minutes, and a downstream-stalled connection is closed after 30 seconds. Durable events are preserved at the product owner and replayed from the last successfully processed cursor; ephemeral token/progress samples may be coalesced or dropped. A browser transport's Last-Event-ID alone is not treated as an application processing checkpoint when event work is asynchronous.

PDF and immutable backup artifact proxies propagate byte backpressure and abort upstream reads on downstream disconnect. Range resume uses the same strong ETag and If-Range validator. Binary streams close after 60 seconds without byte progress or at a two-hour absolute limit. Upload chunk requests are bounded to 60 seconds idle/ten minutes absolute and resume only by retrying an unaccepted exact chunk with its original Idempotency-Key. Snapshot sessions keep the 30-minute default TTL, may be explicitly renewed only up to two hours absolute, and are not released by a page/artifact connection drop.

Quota exhaustion before response admission returns 429 `quota_exceeded` with Retry-After and RFC 9457 Problem Details. After response headers have started, the host closes the stalled stream instead of trying to replace the response with an error body. Products advertise `stream-limits-v1` and provide authenticated, read-only `GET /.well-known/stream-limits.json`; IDIOS validates the product/build/profile/runtime-generation-bound response against the canonical schema.

A client disconnect ends only the transport subscription/read. It does not cancel a durable Operation, Shelf import, immutable backup snapshot, Viraz Task or Nodecode turn; explicit cancellation remains an owner API operation. Platform implementation, memory-bound proof, browser and slow-consumer conformance remain pending.

## 2.4 Product runtime identity and discovery integrity (ADR-0038)

The IDIOS host is the verifier and trust-policy consumer for Shelf and Viraz runtime identity. New integrated installs require signed product-lock manifest schema 1.2.0, whose detached Ed25519 signature covers RFC 8785 canonical JSON and is checked against the trusted public-key set embedded in the installed IDIOS release verifier. The manifest includes a monotonic unsigned-64-bit `lock_generation`; the installation control plane rejects lower-generation replay or changed content under the active generation. A rollback to a previously installed binary uses a newly signed higher-generation lock that pins the prior artifact. The active lock state is persisted in private installation metadata conforming to [product-runtime-lock-state.schema.json](https://github.com/Idios-hub/spec/blob/main/schemas/product-runtime-lock-state.schema.json), outside product-profile backups, and is committed atomically only after signature, package/launch, connected peer, runtime identity and readiness checks succeed. The manifest pins each product's package artifact, exact process executable and, for managed-host products, separate application entrypoint by package-relative path, size and SHA-256. It also pins `idios.product-runtime-identity` 1.0.0 in the host and product contract lists.

The existing `GET /.well-known/product.json` descriptor and schema remain unchanged. A product advertises `idios.product-runtime-identity` 1.0.0 in its existing `supported_contracts` and provides private-IPC-only `GET /.well-known/runtime-identity.json`. IDIOS sends a fresh 256-bit `X-IDIOS-Discovery-Challenge`; the response must echo it and conform to the common [runtime-identity schema](https://github.com/Idios-hub/spec/blob/main/schemas/runtime-identity.schema.json). The response contains exact product/build/protocol/profile data, unsigned-decimal runtime generation and a UUIDv7 runtime instance ID. This is freshness and runtime metadata, not a signature.

For each IPC connection, IDIOS derives the actual peer process from the connected OS socket/pipe and independently checks the live image against the signed launch pin. Linux uses SO_PEERCRED plus stable process/procfs executable evidence; macOS uses getpeereid/LOCAL_PEERPID plus Security code-signature validation; Windows uses the named-pipe server/client PID, a retained process handle/image digest and Authenticode validation when a signer is pinned. PID, socket/pipe name, process command line, process registry record and product descriptor are not sufficient evidence. The peer image, `product.json`, runtime-identity response, contract comparison and readiness checks are bound to the same authenticated IPC connection; every reconnect is checked again.

IDIOS binds the accepted runtime to `(product_id, profile_id, runtime_generation, runtime_instance_id)`. A new process instance requires a strictly greater persisted profile generation; a generation rollback or identity reuse fails closed. All sessions and grants bound to the previous runtime are invalidated on a valid new generation/instance.

A standalone Shelf/Viraz runtime may be attached only when its exact build and process image match the current signed lock. For managed-host products, OS-inspected live process launch arguments must also identify the exact locked entrypoint; when that evidence is unavailable or unreliable, IDIOS rejects managed-host attachment on that platform. If a different build already owns the profile, IDIOS neither kills it nor starts a second writer; only the affected integration is shown unavailable until the product owner updates/restarts the runtime. Invalid signatures, key IDs, artifact/image digests, descriptor fields, challenge, profile, protocol or generation disable only that product. No TCP, PATH, floating latest, alternate-build or prior-lock fallback is allowed.

Schema 1.0.0/1.1.0 lock files remain readable for inspection/migration but cannot authorize a new integrated product runtime attachment. This contract does not alter ADR-0025's OS-user trust boundary and does not claim protection against malicious same-user processes with full user privileges. Runtime signing, peer-image verification, standalone attach and Windows/Linux/macOS conformance remain pending implementation work.

## 3. Shelf ownership and migration

Shelf owns library/document identity, imported PDF bytes, external access locators, bookmarks, annotations, quotes, progress, reading sessions, search, Reader migrations and Reader export/import.

Migration from the former IDIOS Reader feature must:

1. Inventory IDIOS Reader tables, managed/external file references, annotations, quotes, progress, notes and active source paths.
2. Export a versioned IDIOS legacy-reader package; preserve the original database and source files until import verification completes.
3. Import records through Shelf's own import/migration API, preserving stable IDs where compatible or producing an explicit old-ID → Shelf-ID map.
4. Copy each managed PDF once into Shelf-managed content. Keep external links external unless the user explicitly imports them.
5. Verify file checksums, annotation anchors, page indexes, quote text, progress and document counts.
6. Replace IDIOS Reader writes with Shelf API calls. Keep only IDIOS cross-domain references and optional display snapshots.
7. Make old IDIOS Reader tables read-only during a compatibility window; remove them only after migration/rollback criteria pass and a separate migration release note is published.

IDIOS must not open Shelf's private database or duplicate Shelf documents for display. See Shelf's spec/09-idios-integration.md.

## 4. Viraz ownership and migration

Viraz owns assistant identity, session/task lifecycle, conversations, durable assistant memory, provider configuration, approvals, audit, Nodecode runtime state and its own export/import.

Migration from the former Mimi/Workbench implementation must:

1. Inventory legacy agent profiles, session IDs, conversations, memory notes, skills, provider references, folder grants, capability ledger and audit metadata.
2. Keep credentials and raw capability tokens out of migration exports; rotate/revoke grants during cutover.
3. Export portable user-owned conversation/memory content with provenance, timestamps, profile identity and a mapping from legacy IDs to Viraz IDs.
4. Import content through Viraz's owner API; do not make Viraz read IDIOS SQLite or browser local storage directly.
5. Recreate workspace access as explicit Viraz-to-IDIOS scoped context grants. Legacy folder grants are not automatically upgraded to Viraz capabilities.
6. Keep former Mimi CLI/API routes disabled or read-only during a transition; do not route new model turns to the old Go-native loop.
7. Remove legacy Mimi write paths only after Viraz import/restore, identity mapping, per-platform security, and rollback tests pass.

The IDIOS browser and CLI become clients of the Viraz public integration API through IDIOS same-origin/local host adapters. There must not be a second production agent loop in IDIOS.

## 5. Legacy source areas

The current repository has historical implementation areas including:

- Go packages under internal/mimi and their Nodecode RPC/sandbox prototypes;
- CLI commands such as idios mimi and their session/context/knowledge subcommands;
- Web Workbench routes and components that use Mimi naming;
- IDIOS-owned Shelf Reader tables, endpoints and front-end components in the former Reader feature.

These source areas are not silently renamed or deleted by this document. They are migration inputs. New target features must not expand them. Preserve compatibility only when needed to export/import user data or provide an explicit deprecation window.

## 6. Cross-product references

IDIOS stores stable references consisting of owner product ID, profile ID, object type, UUIDv7 object ID, optional version, safe display snapshot, and deep link. A reference does not authorize access. Resolution and mutation always go through the owner API.

### 6.1 Shelf deep-link routing

Shelf owns the canonical `shelf://` namespace and resolver; IDIOS never registers a competing OS handler. New Shelf references include the exact Shelf `profile_id`, resource type and UUIDv7 object ID. Supported v1 targets are documents, annotations and quotes.

IDIOS browser links use same-origin routes:
- `/shelf/open/document/{document_id}?profile_id={profile_id}&page={zero_based_page}`
- `/shelf/open/annotation/{annotation_id}?profile_id={profile_id}`
- `/shelf/open/quote/{quote_id}?profile_id={profile_id}`

The IDIOS host authenticates the browser session, validates its same-origin/CSRF rules, and resolves through Shelf's private IPC API. Browser JavaScript never receives the Shelf IPC endpoint. IDIOS builds the route from the stable cross-product reference and must not infer the Shelf profile from the currently selected library.

Legacy profile-less Shelf links are accepted only when one accessible profile exists; otherwise the user chooses explicitly. Unknown/deleted objects, missing external sources, permission renewal, wrong profile and unavailable Shelf runtime are distinct user-visible states. A reference/URI is not a permission grant. See [ADR-0032](https://github.com/Idios-hub/spec/blob/main/docs/decisions/ADR-0032-shelf-deep-link-resolution.md) and the canonical [Product Integration Contract](https://github.com/Idios-hub/spec/blob/main/docs/contracts/product-integration.md).

### 6.2 Integrated UI asset delivery

IDIOS owns the integrated HTML shell, global navigation, same-origin product routes, API proxy, UI session bootstrap, final Content Security Policy, and static asset host. The canonical rules are in [ADR-0033](https://github.com/Idios-hub/spec/blob/main/docs/decisions/ADR-0033-integrated-ui-asset-contract.md) and [Product Integration Contract §8.3](https://github.com/Idios-hub/spec/blob/main/docs/contracts/product-integration.md).

A UI-enabled product release uses product-lock manifest schema 1.1.0 and pins its complete `ui-manifest.json` package-relative path, size, SHA-256, and UI contract ID/version. The product's existing descriptor advertises `idios.integrated-ui` in `supported_contracts`; the optional `GET /.well-known/integrated-ui.json` endpoint returns the matching product/build identity and exact UI manifest hash. IDIOS verifies the lock, artifact, UI manifest, runtime descriptor and all transitive asset hashes before exposing a route. The existing `product.json` schema remains unchanged.

IDIOS serves Shelf assets under `/integrations/shelf/{build_id}/sha256/{digest}/` and optional Viraz assets under `/integrations/viraz/{build_id}/sha256/{digest}/`. Feature routes are `/shelf` and, when Viraz provides the UI contract, `/viraz`. A product without a UI manifest is API-only in the integrated browser. A runtime/UI build mismatch disables that browser surface; the runtime may remain available to CLI/API clients when independently healthy.

## 7. Backup and restore

IDIOS owns the integrated backup coordinator and calls IDIOS, Shelf, and Viraz owner APIs. It never reads another product's private database or copies a live DB file. New `.idiosbackup` writers use format 1.1.0 under [ADR-0034](https://github.com/Idios-hub/spec/blob/main/docs/decisions/ADR-0034-bounded-backup-consistency-and-reference-reconciliation.md).

The coordinator dispatches all three product snapshot requests concurrently. Each owner captures a transactionally consistent local snapshot, event watermark, reference/tombstone index and managed-content inventory at one boundary, pins immutable bytes, then resumes normal writes. The measured capture window from first dispatch until all required products are ready or the 30-second deadline closes the attempt must be at most 30 seconds. A PARTIAL candidate includes only snapshots ready before closure. The manifest explicitly records `global_atomic_snapshot=false`; it is a bounded set of per-product points in time, not a distributed atomic instant.

Every product exports its own `reference-index.json` beside its export artifact. IDIOS creates `coordinator/reference-reconciliation.json` and binds its path/size/SHA-256 plus counts to the top-level manifest. IDIOS validates the indexes and reconciles every cross-product reference against the target owner's captured object/tombstone index from the same barrier; it does not use later live API lookups. Present, version-changed and known-deleted targets are preserved. Missing targets without a retained tombstone or references outside the selected profile set force PARTIAL status. A COMPLETE archive requires all three complete product exports, all managed content, valid checksums, a bounded capture window, valid snapshot reference indexes/report, zero unavailable indexes and zero unresolved/out-of-scope references. If an owner/index is unavailable or invalid, IDIOS records it in the reconciliation report's `unavailable_indexes` and increments `unavailable_index_count`; the archive is PARTIAL. It must not treat an uninspected index as zero references. Explicit external dependencies affect portability, not completeness.

Restore validates the manifest, consistency metadata, product exports, reference indexes and coordinator reconciliation report before activation. Each product restores only its own data into a new staging profile. Known-deleted references remain stale/deleted; unresolved references are reported and not silently dropped. Event epoch/watermark is reused only when the matching event log/sequence continuity is restored and proven; otherwise the owner rotates its epoch under ADR-0030.

## 8. Required integration behavior

- No workspace context is supplied to Viraz by default.
- Viraz policy and IDIOS workspace authorization both evaluate host operations.
- Shelf Reader writes go only through Shelf.
- Runtime lease: heartbeat 10 seconds, expiry 30 seconds; five-minute idle shutdown after the final lease.
- Product mismatch/unavailability is explicit and disables only that integration.
- IDIOS binds to loopback by default. LAN access remains opt-in and terminates at the IDIOS host; product IPC is never LAN-facing.

## 9. Migration release gates

- User-owned data is fully inventoried and exportable before legacy writes are disabled.
- Shelf import verifies managed file checksums and all Reader record relationships.
- Viraz import verifies profile/session/memory provenance and no legacy token/credential reuse.
- Old database and files remain recoverable until migration acceptance.
- Integrated and standalone product entry points attach to the same runtime/profile.
- Tests confirm no duplicate PDF/Reader records and no direct private DB access.
- A failed product runtime does not prevent IDIOS startup or unrelated features.
- Rollback restores the prior compatible binaries and the pre-migration product snapshot; destructive migrations are not silently reversed.

Canonical decisions: spec ADR-0012, ADR-0015, ADR-0016, ADR-0017, ADR-0020, ADR-0023.


## 10. Profile lifecycle acceptance gates

- Create multiple IDIOS workspaces and multiple owner-managed Shelf/Viraz profiles; verify product/profile UUIDv7 namespaces remain independent.
- Verify exactly one optional default per product catalog and no implicit default/last-used workspace binding.
- Verify one active Shelf/Viraz binding per IDIOS workspace and one active IDIOS workspace per external product profile; detach releases the product profile without deleting it.
- Verify profile rename/archive/Trash/recovery/permanent purge are executed only by the owner product, with per-profile OS lock and durable Operation semantics.
- Delete an IDIOS workspace and prove Shelf/Viraz profile data remains intact; delete an external profile and prove IDIOS only marks its binding/references unavailable.
- Restore into newly owner-generated profile IDs, remap references with the complete profile map, and prove no active profile was overwritten.
