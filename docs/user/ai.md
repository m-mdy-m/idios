# AI providers and reading assistants

IDIOS can use local model servers and configured remote providers. You choose the provider, model, and privacy policy from **Settings → AI**.

## 1. Understand the parts

- A **provider** describes where models are discovered and how requests are sent.
- A **model** is a selectable model exposed by a provider.
- An **agent** is a named role with instructions, a provider/model selection, and optional skills.
- A **skill** is a reusable instruction package that helps an agent perform one kind of task.

A model being visible in the catalogue does not mean it is currently reachable or permitted for inference.

## 2. Add or configure a provider

Open **Settings → AI → Providers** and configure the provider's endpoint and authentication fields. Keep API keys private. Do not paste secrets into issue reports, screenshots, or source files.

IDIOS includes an Ollama Local provider and supports configured OpenAI-compatible endpoints such as local routers or hosted gateways. Extensions can register additional Go provider adapters; adding an adapter requires rebuilding the IDIOS executable.

## 3. Refresh one model catalogue

1. Open **Settings → AI → Models**.
2. Press **Refresh catalogue**.
3. Choose exactly one configured provider in the provider picker.
4. Confirm the refresh.
5. Review the result for that provider.

IDIOS does not refresh every provider when you open the picker. A refresh request must include a `provider_id`; the server queries only that provider. Cached models from unselected providers remain unchanged.

If Ollama Local is selected, IDIOS may also check the availability of models returned by that Ollama instance. It does not run Ollama probes for models from unrelated providers.

## 4. Choose a privacy policy

- **Offline-only:** remote providers are not contacted for discovery or inference. The server enforces this rule even if a client sends a request directly.
- **Local-first:** local inference is preferred. Remote catalogue metadata may be discovered only when you explicitly select a remote provider; remote inference remains blocked unless the cloud fallback setting is enabled.
- **Cloud-first:** remote providers may be used according to the provider and model configuration.

Read the exact labels and warnings shown in your current Settings page before changing a privacy option. Do not assume that a remote model shown in the catalogue is allowed to run under the current policy.

## 5. Use AI in Shelf

Shelf uses MIMI as its primary reading companion for page-margin notes and conversational tutoring. It also includes contextual translation, selected reading skills, and optional evidence-led agent discussions. The context may include the book title, summary, subject tags, current page, saved highlights, and notes. The selected passage remains the primary source for passage-specific operations.

A generated response is only a suggestion. For notes and highlights, use the explicit save action and wait for the saved or failed result from IDIOS. Never treat model text alone as proof that a database write happened.

For multi-agent discussions, every non-opening turn must identify an actual peer and add a distinct point; verbatim echoes and anonymous consensus are rejected. MIMI · Chair must compare the available named positions and preserve unresolved disagreement. Each response receives one focused repair attempt. A second failure remains visible as a failed contribution and is excluded from later peer evidence. Check the per-turn warnings and source markers before relying on the conclusion.

## 6. Structured output and custom adapters

The runtime defines `text`, `json_object`, and `json_schema` response formats. An adapter must translate a format only when its backend supports it; callers must still validate returned JSON before trusting it.

For implementation details, see [AI and Shelf architecture](../arch/ai-and-shelf.md), [provider refresh contract](../reference/provider-refresh.md), and [backend development](../develop/backend.md).


## 7. Use Global Mimi

Open the floating Mimi companion and use the settings button in its header.

### Choose a provider and model

- **Automatic** follows the AI Runtime chat route.
- An explicit provider lets you choose one configured endpoint and then one model from that provider's catalogue.
- Provider/model preferences and generation controls are stored in this browser separately from the general AI Runtime defaults.
- Use **Refresh models** to query the selected provider only, or **Test connection** to check that provider's health. These actions do not provide public-web browsing.

Global Mimi marks its chat requests as privacy-sensitive. As a result, cloud inference is available only when the runtime policy is explicitly **Cloud-first**. In Local-first mode, enabling the general cloud-fallback setting does not override this privacy-sensitive request rule. Offline-only blocks remote providers entirely. The server remains authoritative even if a browser sends a direct request.

Temperature, maximum output tokens, and reasoning effort are per-Mimi preferences. A model or provider may ignore or not support an optional generation parameter.

### Understand connectivity and internet access

Global Mimi can contact its selected AI provider to generate a response. That is not the same as general internet access: the Global Mimi chat currently has no web-search or browser tool. A remote/cloud model endpoint does not mean Mimi can search arbitrary websites.

The status panel distinguishes the runtime privacy mode, whether the selected provider is local or cloud-hosted, provider health, endpoint, and whether an API key is configured. Stored API keys are never displayed.

### Inspect skills

The **Skills** section lists the bundled skills registered by IDIOS. Search by name, ID, or description, read each instruction, and enable or disable optional skills for Global Mimi. The core reliability skill stays enabled. Selected skill instructions are included in Mimi's system prompt with a 14,000-character budget.

These skills are instruction packages, not plugins or executable tools. They do not grant shell, filesystem-write, browser, or network access. The Global Mimi panel currently manages bundled skills; creating or installing custom skills is not supported there.

### Attach knowledge

The **Knowledge** section lets you browse either the current module or a bounded inventory across Shelf, repositories, issues, pull requests, projects, notes, and the knowledge graph.

The inventory lists source metadata first. Mimi does not receive source contents until you explicitly select records and attach them. Up to six sources and 32,000 characters can be attached at once. Attachments are read-only; the current chat cannot write to those records.

### Thinking and final answers

When a provider exposes a separate reasoning channel, Mimi shows it in a collapsible **Thinking** section and renders the final answer separately. The section collapses after generation. Not every provider or model exposes reasoning through its API; an absent Thinking section does not imply that the model did not perform internal computation.

Use **Stop** to cancel an active stream. Any partial text already received remains visible; it is not represented as a completed answer.
