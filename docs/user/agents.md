# Agents workspace

Open **Agents** in the main navigation to work with your IDIOS agent roster.

## Built-in workspace agents

The Go AI Runtime includes **Mara · Project Steward** for dependency-aware planning and **Ada · Repository Engineer** for repository architecture and code review. Their roles do not grant write or shell permissions.

## Configure an agent

Choose an agent, open **Configure**, edit its name, role, description, instructions, model route, enabled state, and assigned reading skills, then save. Provider and model connections remain in **Settings → AI Runtime**. Agent definitions are stored by the Go AI Runtime.

The built-in **Mara · Project Steward** helps turn selected project records into dependency-aware plans, while **Ada · Repository Engineer** reviews selected repository files, issues, and CI evidence. They are separate role profiles; the same read-only context browser is available to every enabled agent.

You can create your own agent from the roster. Custom agents can be edited or deleted; built-in agents remain part of the runtime's standard profiles.

## Start a conversation

Choose an agent and a working scope (whole workspace, books, repositories, notes, knowledge graph, or projects). Select **Browse records**, check the exact records you want, then choose **Attach selected**. The browser loads read-only snapshots: Shelf books include metadata, optional README, saved highlights, notes, and questions; local repositories include metadata and at most 12 stored files (each truncated); notes include their saved content; the knowledge graph includes nodes and relationships; projects include linked issues and repositories; workspace scope provides a bounded overview. You can also paste additional text in the context field. Nothing is sent to the model until you explicitly attach it and submit a request. Raw PDF page extraction and deep remote repository traversal are not included. Connected remote repository context includes a root-tree preview and at most eight small root-level files, each truncated to 2,400 characters; binary/base64 content is skipped.

The parallel review panel sends the same prompt and selected context snapshot to each selected enabled agent. Each direct run is submitted to the Go AI Runtime queue, has a persistent task ID, status, model/provider result, and can be cancelled. The **Recent runs** panel lists the latest 20 runs for the selected agent, including results after the browser is reopened. Closing the browser does not stop a run while the local IDIOS server remains running; if the server itself restarts during a run, that task is marked interrupted and must be started again. Outputs are independent perspectives, not an automatic consensus or correctness check. Context is capped at 32,000 characters per request. For source-grounded multi-round page discussions, continue to use the Shelf discussion workflow.

## Agent lifecycle and run history

Agent profiles run as bounded tasks inside the shared local Go AI Runtime. They are not separate operating-system processes. The profile controls expose **Start**, **Stop**, and **Restart**:

- Stop disables the profile, cancels queued runs, and requests cancellation of active runs.
- Restart re-enables the profile after requesting cancellation of its active runs; it does not resume or replay a partial model response.
- Disabling a profile in its configuration has the same stop behavior as the lifecycle control.

Each run keeps an explicit status. When the runtime starts after an unclean stop, pending and running tasks are changed to **interrupted**, with a persistent `task.interrupted` event. Interrupted runs are not automatically replayed; submit a new run to continue. The event timeline records queue/start/finish/failure/cancellation and agent profile lifecycle changes. It stores operational metadata, not prompt bodies, provider credentials or model output. The runtime keeps a bounded history of the latest 2,000 events in its protected `ai-runtime.json` state.

## Capability permissions

The capability panel starts with a **deny-by-default** policy. A permission request names a capability and one exact resource (for example, one specific file path or endpoint URL); wildcard resources are rejected. An approval must be explicitly confirmed, can be denied, and can later be revoked. Access checks, decisions and revocations are recorded in the local SQLite audit ledger.

Important limitation: the current Workbench does not provide shell execution, arbitrary filesystem writes, browser control or unrestricted network tools. The capability broker stores and checks authorization records, but a grant does not create or activate a tool that the runtime does not implement. Existing agents continue to use explicitly selected, read-only workspace context. This panel is the permission foundation for future tools, not a way to bypass the current read-only boundary.

## Memory and privacy

Conversation history currently lives in this browser's local storage. Agent memory notes are saved by the local Go AI Runtime in its protected `ai-runtime.json` state file, so they survive browser restarts and are available to other browser sessions attached to the same local IDIOS workspace. Memory supports list/create/update/delete and is bounded by the runtime. Neither conversations nor memory notes are currently stored in the workspace SQLite database or synchronized to remote devices. Do not store credentials, API keys, or other secrets in agent memories.

Model calls follow the selected IDIOS AI Runtime provider and privacy mode. Only the text in the conversation, agent instructions, selected skills, and records you explicitly attach is sent with a request. Context browsing uses read-only GET APIs; no agent write tools are exposed in this slice. Selecting a source does not publish, edit, or mutate the source record.
