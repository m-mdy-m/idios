# IDIOS Agent Platform

Status: first global Workbench slice and implementation contract. Durable session/memory stores, module context adapters, capability broker, and daemon-owned supervision remain follow-up work.

## Product model

IDIOS should behave like one personal agent workspace, not a collection of unrelated AI buttons. A user can ask an agent to help with a book, note, graph, repository, issue, project, plan, or the whole workspace. The same agent identity, instructions, skill assignments, provider policy, and memory model should follow that agent across every module.

The agent is a reusable profile; a conversation is a session; a skill is a versioned method; memory is a durable, inspectable user-owned record; a run is an execution with status, context, events, and cancellation.

## Runtime boundaries

Keep the existing Go Engine / Application / SQLite boundaries. The browser is a client only. The AI Runtime owns provider selection, request limits, task lifecycle, agent definitions, and policy enforcement. A future resident runtime/daemon owns scheduler and agent supervision independently of the desktop window, in line with issue #86.

Proposed boundaries:

- **Agent registry** — agent identity, role, instructions, model preference, assigned skills, enabled state, and allowed tasks.
- **Session store** — conversation metadata and ordered messages, keyed by agent and workspace scope. Persist in SQLite, not browser-only storage.
- **Memory store** — explicit facts, decisions, preferences, open questions, and references. Memory must be inspectable, editable, deletable, scoped, and linked to provenance.
- **Skill registry** — local SKILL.md packages with metadata, version, trust state, content hash, and declared tools/capabilities. A skill is instruction/method, not executable authority.
- **Orchestrator** — direct, parallel-panel, sequential-review, and hierarchical/delegation strategies. Keep strategy separate from provider/model adapters.
- **Context assembler** — fetch only user-authorized objects from Books, Notes, Graph, Repositories, Projects, and Plans. Show the context manifest before sending it to a model.
- **Capability broker** — deny by default; grant read/write capabilities per agent and per resource. Require explicit confirmation for writes, shell/process execution, publishing, or external network access.
- **Audit log** — record run, selected model/provider, context object IDs, skill versions, tool invocation, approvals, output, and failures without recording secrets.

## Orchestration patterns

1. **Direct agent**: one chosen agent handles a task. Good for questions, note drafting, translation, and repository explanation.
2. **Parallel panel**: several independent agents receive the same bounded context. Each returns a distinct perspective; the user compares them. Do not label their agreement as verification.
3. **Sequential council**: specialists see completed peers' claims in controlled rounds; a chair reconciles disagreement and asks for missing evidence. The existing Shelf round-table is a specialised implementation of this pattern.
4. **Router / supervisor**: classify the task, select an agent or workflow, prepare the minimal context, and request approval before any write.
5. **Delegated project workflow**: a supervisor decomposes a goal into scoped tasks, assigns specialists, checks dependencies, and returns a plan. Tasks must be cancellable, bounded, and recoverable.

The first Workbench slice adds a global roster, direct conversations, a parallel review panel, a persistent Go AI Runtime task lifecycle for direct agent runs (agent-scoped IDs, status, result, cancellation and restart-interruption marking), the built-in **Mara · Project Steward** and **Ada · Repository Engineer** profiles, and explicit read-only context adapters for workspace overview, Shelf metadata/README/highlights/notes/questions, local and connected GitHub/GitLab/SourceForge repository metadata, root-tree preview, and a bounded sample of root-level remote files, notes, the knowledge graph, and projects with linked issues/repositories. The user checks and attaches each source before the model request; the browser builds a bounded context snapshot and does not expose write tools. Raw PDF page extraction and remote-provider repository file content are not included yet. Existing Shelf discussions retain their sequential, source-grounded flow. A generalized supervisor and write-capable module tools should be layered on after the session/memory stores and permission broker exist.

## Read-only module context

The Workbench reads module records through the existing feature API client. A user first chooses a module scope, browses available records, checks selected sources, and attaches their snapshots. The initial adapters include: Shelf book metadata plus optional README, annotations, book notes and questions; local repositories plus at most 12 bounded stored files; connected GitHub/GitLab/SourceForge repositories with a root-tree preview and at most eight small root-level text files; note content; the current knowledge graph; project records plus linked issues and repositories; and a bounded workspace overview. Context attachment is capped at 32,000 characters per request. All adapters use read-only API calls. The connected-repository adapter reads the root tree and at most eight small root-level files (each excerpt capped at 2,400 characters), skips base64/binary content, and does not recursively traverse folders. The Workbench does not read raw PDF page text, execute shell commands, or modify workspace records.

This explicit context manifest is the first safety boundary; a later server-side context assembler should record the selected object IDs and versions in the run audit trail.

## Memory lifecycle

Do not treat the whole transcript as an unbounded prompt. Keep a complete append-only event history and construct a bounded working context from recent turns, explicit user memories, and referenced objects. Any compression must preserve a pointer to the original event range and be reversible. Never silently rewrite source notes or books into agent memory.

The current Workbench stores conversation history in browser local storage and manually curated agent memory notes in the protected `ai-runtime.json` state file owned by the Go AI Runtime. Memory notes are available across browser sessions attached to the same local workspace, have list/create/update/delete APIs, and are bounded by note count and character limits. They are not yet stored in SQLite, synchronized to remote devices, or linked to source-record provenance. Conversation history remains browser-local. The next persistence slice should move both stores to versioned SQLite tables and expose export, retention, and provenance.

## Nodecode inspiration and deliberate differences

The design takes inspiration from Nodecode's shared organism/gateway, persistent context, modular cells/skills, and one runtime shared by its clients. IDIOS should adapt these ideas to its Go application and modular feature architecture rather than copy a self-modifying Lisp evaluator. Skills remain reviewable files; they do not get arbitrary host execution. All model calls remain behind provider privacy modes and bounded runtime APIs. No agent receives unrestricted filesystem, shell, or network access by default.

## Delivery sequence

- **A — Workbench**: global agent entry point, direct chat, parallel panel, agent profile editing, reusable skill assignment, local conversation/memory prototype.
- **B — Persistent memory**: migrate conversation and memory records to SQLite with bounded recall, provenance, deletion, and export.
- **C — Context adapters**: read-only connectors for Shelf, Notes, Graph, Repository Hub, Projects, and Plans; context manifest and source links.
- **D — Tool permissions**: typed tool registry, capability grants, approvals, execution audit, and cancellation.
- **E — Resident supervisor**: daemon-owned agent lifecycle, durable jobs, recovery after restart, resource limits, and desktop/tray integration.
- **F — Orchestration**: sequential councils, router/supervisor, hand-offs, scheduled agents, and evaluation benchmarks.

Acceptance means an agent cannot claim it viewed unshared module data, skills cannot bypass privacy/capability rules, memory has user-visible provenance, and a model response is never confused with a persisted IDIOS mutation.
