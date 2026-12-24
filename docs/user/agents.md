# Agents workspace

Open **Agents** in the main navigation to work with your IDIOS agent roster.

## Built-in workspace agents

The Go AI Runtime includes **Mara · Project Steward** for dependency-aware planning and **Ada · Repository Engineer** for reviewing supplied repository material. Both work only from context attached to a run until an explicit, audited module connector is added.

## Configure an agent

Choose an agent, open **Configure**, edit its name, role, description, instructions, model route, enabled state, and assigned reading skills, then save. Provider and model connections remain in **Settings → AI Runtime**. Agent definitions are stored by the Go AI Runtime.

The built-in **Mara · Project Steward** helps turn supplied project records into dependency-aware plans, while **Ada · Repository Engineer** reviews supplied repository files, diffs, issues, and CI evidence. They are separate role profiles; neither is granted automatic repository or project access in this first Workbench slice.

You can create your own agent from the roster. Custom agents can be edited or deleted; built-in agents remain part of the runtime's standard profiles.

## Start a conversation

Choose an agent and a working scope (whole workspace, books, repositories, notes, knowledge graph, or projects). Paste the exact material you want it to use in **Context to attach**, then send your request. The scope selector is descriptive; it does not silently grant the agent access to the selected module.

The parallel review panel sends the same prompt and attached context to each selected enabled agent. Its outputs are independent perspectives, not an automatic consensus or correctness check. For source-grounded multi-round Shelf discussions, continue to use the Shelf discussion workflow.

## Memory and privacy

Conversation history currently lives in this browser's local storage. Agent memory notes are saved by the local Go AI Runtime in its protected `ai-runtime.json` state file, so they survive browser restarts and are available to other browser sessions attached to the same local IDIOS workspace. Memory supports list/create/update/delete and is bounded by the runtime. Neither conversations nor memory notes are currently stored in the workspace SQLite database or synchronized to remote devices. Do not store credentials, API keys, or other secrets in agent memories.

Model calls follow the selected IDIOS AI Runtime provider and privacy mode. Only the text in the conversation, agent instructions, selected skills, and attached context is sent with a request. No module records are read automatically by this first Workbench slice.
