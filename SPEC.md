<!-- generated-by: gsd-doc-writer -->
# Forge Product and Engineering Specification

This is the concise authority for current Forge product scope and implementation decisions. It supersedes historical product requirements where they conflict. Go source remains the authority for behavior already implemented; a mismatch between this specification and source is a defect to resolve, not permission to choose either silently.

## Contract labels

- **Requirement** — behavior or scope an accepted implementation must preserve.
- **Current** — behavior present in this repository.
- **Limitation** — a known gap or guarantee Forge does not make.
- **Release gate** — evidence required before private-preview distribution.
- **Accepted preview risk** — a disclosed limitation tolerated only for private preview.

Related guides distinguish current behavior, hardening contracts, and limitations in `docs/index.md`. Keep requirements and limitations explicit in code review and release notes.

## Prime Directive context

**Requirement/Current:** The interviewer receives a policy-filtered repository summary before inference without navigation tools.
Prime Directive lists role skill IDs and descriptions. Additional bodies require strict gains in both recall metrics and live completion.
The executor receives bounded, cited source cards for its claim.
Eligible executor cards include a claim-specific `span_id` and tree-sitter `node_type`.
Forge resolves only fitted IDs against the current claim, policy and exact file contents.
Repair can refresh only a fitted target with the same location, declaration kind, header and enclosing context.
Resolution identifies one complete declaration. It performs no write.
Each standalone claim permits one executor request and one repair request after a located check failure.
Before repair, Forge blocks the attempt if either quality checks or tests reach three distinct failure hashes.
It counts each hash once per class across the attempt. Only a trusted, active catalog definition can select quality.
Unclassified checks count as tests. If both limits are reached in one run, the block summary names both.
The repair preserves the fitted prefix and adds recent tool pairs and changed or newly relevant source spans.
A workflow receipt prevents a checkpoint replay from resetting this budget.
The verifier receives a check summary and claimed snippets. It has no model tools.
Research and planning packs carry IDs and criteria.
For standalone Prime Directive, only the workflow database owns claims and evidence.
Before settlement, Forge requires a harness pass for every task check and each applicable `produce` or `both` catalog check.
An optional trusted `produce` row binds [coverage](docs/prime-directive.md#claimed-file-coverage) to one task and an explicit file list.
Forge measures once before edits and once after ordinary checks pass. The stock catalog adds no coverage command.
Every listed file needs a positive, unchanged statement total. The sum of covered statements must increase.
Missing or incomparable measurements block the attempt. Changes outside the list cannot supply the gain.
Each pass must match the current attempt and check definition. Submitted text cannot establish a pass.
Only catalog checks support host lists. Settlement validates the same trimmed evidence kind that SQLite stores.
Rejection leaves the task claimed and records no settlement evidence.
See [role context](docs/prime-directive.md#role-context).

## Product purpose and users

**Requirement:** Target the [dedicated Codevium console and worker](docs/codevium-console.md). Forge owns model execution, local tools and interaction. Codevium owns project work, independent acceptance and delivery.

**Current:** The preview still supports standalone conversations and Prime Directive automation. The [local adapter](docs/guides/codevium.md) handles scoped Codevium assignments.

**Requirement:** The primary user is a developer working in a local repository who controls the user-level configuration and decides whether project-provided executable configuration is trusted. Forge is not a security boundary between mutually hostile users on the same host. (`internal/config/loader.go`, `docs/security/policy-model.md`)

## Release scope and status

**Current target:** private preview. **Current disposition:** **NO-GO** until every gate in [Release acceptance gates](#release-acceptance-gates) has current evidence. The last recorded readiness decision is NO-GO; subsequent source fixes do not change release status without a new review. (`docs/release/PRODUCTION-REVIEW.md`)

| Surface | Private-preview scope | Current evidence and limitation |
| --- | --- | --- |
| Headless CLI | macOS and Linux | `cmd/forge` implements `prompt`, named-agent, workflow, resume, and configuration commands. (`cmd/forge/main.go`) |
| macOS GUI | Included; minimum macOS `12.0` | Gio app and bundle metadata exist, but bundle assembly, release plist generation, signing/notarization, and launch smoke are not CI-gated. (`cmd/forge-app/main.go`, `app/macos/Info.plist`, `.github/workflows/ci.yml`) |
| Linux GUI | Included | CI compiles it on Ubuntu 24.04; no Wayland/X11 launch smoke is configured. (`Makefile`, `.github/workflows/ci.yml`) |
| Android | Excluded | A `gogio` recipe exists, but Android is not in private-preview acceptance scope. (`app/android/README.txt`) |
| Windows, web, hosted multi-user service | Excluded | No release packaging or server entry point exists; runtime assembly is an in-process desktop/CLI application. (`cmd/`, `docs/architecture.md`) |

Go `1.26.12` is the declared build language version. (`go.mod`)

## Functional scope

| Capability | Contract |
| --- | --- |
| Conversation | **Requirement/Current:** run a default or named agent in the GUI or through a one-shot headless prompt; persist sessions and allow session selection, rename, pin, search, and deletion. Empty conversations offer explicit setup, saved-task selection and editable prompt starters. The sidebar groups unpinned sessions by local date. (`cmd/forge/main.go`, `internal/runtime/runtime.go`, `docs/user-interface.md`) |
| Agents and tools | **Requirement/Current:** configure named model, prompt, tools, policy, sandbox, limits, and skills; expose only registered and policy-covered tools. (`internal/config/config.go`, `internal/agent/runner.go`) |
| Workflows | **Requirement/Current:** execute and resume YAML graphs containing agent, tool, router, join, parallel, and subgraph nodes. (`internal/graph/node.go`, `docs/workflows/specification.md`) |
| Code intelligence | **Requirement/Current:** maintain a reconstructible tree-sitter/FTS5 repository index and provide bounded repository maps and code tools. Explicit `Catalog.Refresh` verifies contents even when metadata matches. Timed sweeps can skip clean metadata matches. Pack cites call and import sites. It drops ambiguous facts before inferred facts and extracted facts last. (`docs/code-intelligence.md`, `internal/codeintel/`) |
| MCP | **Requirement/Current:** lazily discover and call configured HTTP or stdio MCP servers through two fixed Forge tools; do not inject every remote schema into model context. (`docs/mcp.md`, `internal/tool/mcp/`) |
| Project delivery | **Requirement/Current:** coordinate interview, research, backlog, execution, evidence, and verification from transactional project state, with actor-bound authorization for product writes and verification. (`docs/prime-directive.md`, `internal/planning/`, `internal/runtime/runtime.go`) |
| Customization | **Requirement/Current:** load declarative agents, policies, workflows, packs, providers, themes, layouts, status bars, hooks, setup recipes, and code-intelligence definitions while retaining safety algorithms in Go. (`docs/architecture.md`, `docs/reference/file-locations.md`) |
| Observability | **Requirement/Current:** publish one in-process event stream consumed by the GUI, headless renderer, and sanitized persistence subscriber. (`internal/event/`, `internal/runtime/runtime.go`, `docs/operations/events.md`) |

Representative supported flows:

```bash
forge prompt "Explain this repository"
forge agent coder --prompt "Implement issue #32"
forge run workflows/implement-feature.yaml --input task="Implement login"
forge resume <run-id>
```

(`README.md`, `docs/reference/cli.md`)

## Explicit non-goals

- **Requirement:** no hosted control plane, remote multi-user tenancy, or public HTTP API in this release. Forge remains one local Go process. (`docs/architecture.md`)
- **Requirement:** no claim that `trusted-local` isolates filesystem, network, CPU, or memory; Docker is the only configured isolation backend. (`internal/sandbox/local.go`, `docs/security/policy-model.md`)
- **Requirement:** no arbitrary scheduling, policy algorithms, path-containment logic, checkpoint integrity logic, or event-redaction code in YAML. (`docs/architecture.md`)
- **Requirement:** no exactly-once guarantee for external effects across process crashes. (`docs/operations/persistence.md`)
- **Requirement:** no persistent MCP sessions, MCP OAuth/resources/prompts/sampling, automatic server installation, or per-remote-tool authorization. (`docs/mcp.md`)
- **Requirement:** no Forge-side MTPLX cache, speculative-decoding, quantization, draft-model, or server-capacity tuning. (`docs/operations/mtplx-tuning.md`)
- **Requirement:** no runtime JSON-Schema enforcement for configuration catalogs in version 1; schemas are editor/tooling contracts. (`docs/compatibility.md`, `docs/schemas/README.md`)
- **Requirement:** embeddings and reranking are not release capabilities until a selected model implements the provider-neutral interfaces. (`internal/model/model.go`, `internal/provider/mtplx/mtplx.go`)

## Architecture boundaries

**Requirement/Current:** `cmd/forge` and `cmd/forge-app` load configuration and construct the same `internal/runtime.Runtime`. That composition root owns model, agent, tool, policy, sandbox, graph, event, pack, connection, code-index, session, and project-lifecycle services. (`internal/runtime/runtime.go`)

```text
CLI / Gio GUI -> config.Load -> runtime.Runtime
                                  |-> agent loop -> model provider
                                  |-> graph executor -> agents/tools/subgraphs
                                  |-> policy + lifecycle authorization -> sandbox/tool
                                  `-> event bus -> GUI/CLI + sanitized SQLite persistence
```

**Requirement:** YAML chooses declarative behavior; Go owns execution and safety invariants. Provider HTTP services, HTTP/stdio MCP servers, Docker, and the local filesystem are external boundaries. There is no internal RPC boundary between UI and runtime. (`docs/architecture.md`, `internal/runtime/runtime.go`)

## Data stores and authorities

| Data | Authority | Contract |
| --- | --- | --- |
| Runtime conversations | `store.path`, default `~/.forge/forge.db` | **Current:** SQLite authority for sessions, messages, agent/graph runs, selected events, and checkpoints. (`internal/runtime/runtime.go`, `docs/operations/persistence.md`) |
| Standalone project lifecycle | `<workspace>/.forge/workflow.db` | **Requirement/Current:** sole authority for project definition, work state, claims, evidence, technical verdicts, and validation. Runtime conversation storage is not authoritative for these records. (`docs/prime-directive.md`, `internal/planning/`) |
| Code intelligence | `<user-cache>/forge/codeintel/<workspace-hash>.db` by default | **Current:** reconstructible SQLite cache containing indexed source, symbols, references, and FTS5 data; deletion is safe. (`docs/operations/persistence.md`) |
| Provider connections | `~/.forge/connections.yaml` and `~/.forge/secrets.yaml` | **Current:** metadata and plaintext secrets protected by Unix mode `0600`, not encryption. (`internal/connect/store.go`, `docs/configuration/overview.md`) |
| User/project behavior | layered YAML and installed packs | **Requirement:** configuration is authoritative only after precedence, trust filtering, merge, and validation. File presence alone does not prove activation. (`internal/config/loader.go`, `docs/configuration/precedence.md`) |
| UI preferences | `~/.forge/ui.yaml` | **Current:** selected theme/layout; transient scroll, collapse, and inspector state remain in memory. (`internal/gui/prefs.go`, `docs/user-interface.md`) |

## Configuration precedence and trust

**Requirement/Current:** later accepted values win: compiled defaults; user config; user UI and legacy fallback; project config; explicit `--config`; automatic `OPENAI_*` defaults only if no provider exists; project agent/policy sidecars; CLI workspace/model overrides; missing built-ins; then pack agents/policies only for absent names. Map entries replace complete named structs rather than deep-merging them. (`internal/config/loader.go`, `internal/runtime/runtime.go`, `docs/configuration/precedence.md`)

**Trust invariants:** (`internal/config/loader.go`, especially `sanitizeProjectOverlay`; `internal/config/loader_test.go`)

- **Requirement/Current:** user config and an explicit `--config` file are trusted and environment-expanded.
- **Requirement/Current:** project configuration is untrusted unless `security.trust_project_commands: true` was already set by user config. A project cannot grant trust to itself.
- **Requirement/Current:** untrusted project files are not environment-expanded and cannot define or replace providers, models, sandboxes, MCP servers, protected agents/policies, network policy, runtime workspace, store/log/index destinations, redaction keys, or security flags.
- **Requirement/Current:** untrusted project overlays may contribute safe limits/UI values and non-protected read-only agents/policies; executable tools or skills are rejected with source diagnostics.
- **Requirement/Current:** new configuration fields are denied by default in an untrusted project because the filter rebuilds an explicit safe-field allowlist.
- **Current:** unknown main-config/sidecar fields warn by default and fail in strict mode. Environment expressions support `${NAME}`, `${NAME:-default}`, and `${NAME:?message}`; Forge does not load `.env` files. (`internal/config/loader.go`, `docs/configuration/overview.md`)
- **Current:** `forge config effective` recursively clones and redacts sensitive fields, headers/environment maps, URL user information, and all URL query values. (`cmd/forge/main.go`, `cmd/forge/main_test.go`)

## Provider and model contract

- **Requirement/Current:** the minimum provider-neutral model interface is `ID()` plus `Stream(context.Context, model.Request)`. A stream emits text/reasoning deltas, tool-call phases, usage, completion, or error; ending without completion is an error. (`internal/model/model.go`, `internal/model/events.go`, `internal/agent/runner.go`)
- **Requirement/Current:** optional capability interfaces add exact token counting, capability reporting, embeddings, and reranking. Runtime behavior is selected by implemented interfaces, not inferred from a provider name. (`internal/model/model.go`)
- **Current:** runtime configuration supports OpenAI-compatible transport for empty/`openai` type or the `openai`, `ollama`, `omlx`, and `vllm` dialect names; `mtplx` adds exact token count, structured-output capability, session/request affinity headers, and cache telemetry. (`internal/runtime/runtime.go`, `internal/provider/mtplx/mtplx.go`)
- **Current:** connection-catalog protocols are `openai` and `mtplx`; catalog YAML configures discovery/authentication but does not load arbitrary Go protocol implementations. (`internal/connect/proto.go`, `internal/connect/spec.go`)
- **Requirement/Current:** provider and HTTP MCP endpoints require HTTPS, except credential-free verified loopback HTTP. URL user credentials are rejected. (`internal/config/loader.go`)
- **Current:** OpenAI-compatible requests use streaming `/chat/completions`, function tools, optional strict JSON-schema response format, and usage reporting. HTTP transport errors, HTTP `429`, HTTP `5xx`, and stream-idle errors are retryable. (`internal/provider/openai/openai.go`, `internal/agent/runner.go`)

## Agent, tool, and graph semantics

### Agent turns

- **Requirement/Current:** an agent runs sequential model turns until a response has no tool calls, cancellation/deadline occurs, or `max_turns` is exhausted; the default maximum is 32. (`internal/agent/runner.go`, `internal/config/loader.go`)
- **Requirement/Current:** only tool specifications selected by the agent are advertised, and a model call to an unadvertised tool is rejected before registry dispatch. Every dispatched call is independently policy-checked. (`internal/agent/runner.go`, `internal/runtime/runtime.go`)
- **Requirement/Current:** tool effects are classified as read-only, mutation, command, network, delegation, or lifecycle. Only contiguous read-only calls may execute concurrently, bounded by `runtime.max_tool_parallelism`; all other calls execute serially, and observations are appended in provider response order. Unknown effects default to mutation. (`internal/tool/tool.go`, `internal/tool/registry.go`, `internal/agent/runner.go`)
- **Requirement/Current:** system instructions and frozen repository context are request prefixes, not persisted user-authored system messages. Context compaction preserves tool exchanges atomically and retains recent user intent when possible. (`internal/agent/runner.go`)

### Tools

- **Requirement/Current:** each tool exposes a stable name, description, JSON input schema, and `Execute` method returning content/data/continuation/truncation/error state. (`internal/tool/tool.go`)
- **Requirement/Current:** tool allow/deny policy, operation-specific path/command/network checks, and sandbox selection all apply before an effect. Missing or unknown policy fails closed. (`internal/policy/engine.go`, `internal/runtime/runtime.go`)
- **Requirement/Current:** a `tool.Result` marked `IsError` fails the invocation even if the tool returned no separate Go error. (`internal/runtime/runtime.go`)

### Graphs

- **Requirement/Current:** supported node kinds are `agent`, `tool`, `router`, `join`, `parallel`, and `subgraph`, with reserved `START`/`END`. Ready nodes consume isolated JSON snapshots. (`internal/graph/node.go`, `internal/graph/executor.go`)
- **Requirement/Current:** objects merge recursively; other values replace. Ordinary ready-node results commit in sorted node-ID order; explicit `parallel` children merge in declared order. (`internal/graph/state.go`, `internal/graph/executor.go`)
- **Requirement/Current:** agent nodes may require an exact schema-valid JSON object and zero to two tool-free repair attempts. (`docs/workflows/specification.md`, `internal/graph/executor.go`)
- **Requirement/Current:** persisted graphs reject explicit `parallel` nodes containing agent, tool, or subgraph children because those children are not independently checkpointed. Independent ordinary ready nodes remain parallel and independently committed. (`internal/graph/executor.go`, `internal/graph/executor_test.go`)
- **Limitation:** parsing validates references, node types, timeouts, defaults, and route structure, but does not prove reachability, route exhaustiveness, or absence of cycles. Run-wide timeout and execution-count limits bound failures at runtime. (`docs/workflows/specification.md`, `internal/graph/executor.go`)

## Retry and recovery guarantees

- **Current:** model requests default to 3 total attempts, exponential backoff from `200ms` capped at `4s`, proportional jitter `0.2`, and a `2m` stream-idle timeout. Only errors marked retryable are retried, and the prior attempt is canceled before delay/retry. (`internal/config/config.go`, `internal/agent/runner.go`)
- **Current:** an omitted agent timeout is unbounded except for caller cancellation and per-stream idle handling; configured agent timeouts must be positive. (`internal/config/loader.go`, `internal/agent/runner.go`)
- **Requirement/Current:** graph execution writes pre-dispatch and completion checkpoints. If one ordinary ready node fails, successful siblings are still committed and checkpointed in deterministic order before the run returns; resume does not replay those recorded siblings. (`internal/graph/executor.go`, `internal/graph/executor_test.go`)
- **Requirement/Current:** resume reloads the latest checkpoint under the original run and rejects a workflow whose recorded content hash changed. Corrupt or incomplete checkpoints fail closed. (`internal/runtime/runtime.go`, `internal/graph/executor.go`, `docs/operations/persistence.md`)
- **Requirement/Current:** successful child sessions are removed only after successful graph completion; failed/interrupted children remain for diagnosis and resume. (`docs/operations/persistence.md`, `internal/runtime/runtime.go`)
- **Limitation / accepted preview risk:** checkpoints and external effects are not one transaction. A process crash after an external effect but before its completion checkpoint can repeat that effect. Preview operators must use idempotent operations or stable idempotency keys and reconcile external state before resuming an interrupted effectful workflow. This acceptance expires before public release and must be removed, materially mitigated, or explicitly re-reviewed in the public-release security decision. (`SECURITY.md`, `docs/operations/persistence.md`)

## UI Conversation, Activity, and Details contract

**Conversation — Requirement/Current:** show user input, finalized assistant/reasoning output, meaningful workflow outcomes, and one inline failure notice. Operational model, tool, policy, sandbox, and graph phases belong in Activity, not the transcript. Child-agent draft output must not leak into the parent conversation; only finalized projected turns do. (`internal/gui/transcript.go`, `internal/gui/transcript_test.go`)

**Inspector.** [Work, Activity and Project](docs/user-interface.md#inspector) share the native panel and drawer. Work defaults to the current session and labels project actions separately. Project reads workflow state from the planning service. Session switches and lifecycle updates invalidate prior snapshots. Tool start events include the agent name. Historical tool calls show argument size instead of raw arguments.

**Request context — Current:** Activity groups each model request with its budget and retries. [Request context](docs/user-interface.md#request-context) explains source counts and how the GUI labels token totals.

**Inference details — Current:** The header opens request metrics from budget, start and completion events. The GUI correlates session, run, request and model revision. It samples Forge heap use on demand. See [Inference details](docs/user-interface.md#inference-details).

**Follow-up queue — Current:** During a chat or workflow, the GUI holds one editable plain message in memory. Only the owning completion callback can dispatch it. Failure, cancellation, approval waits or changed session or authorization pause delivery. Replayed events never dispatch a message. See [Queue a follow-up](docs/user-interface.md#queue-a-follow-up).

**Session attention — Current:** The GUI shows observed local activity on root sessions. A child can flag its parent without sharing draft text. Opening [activity details](docs/user-interface.md#check-session-activity) preserves the current session, pins, search and draft. Snooze affects only this window. Silence never marks a run complete.

**Session drafts — Current:** The GUI keeps up to eight drafts per session and 32 per window in memory. Restore swaps the selected draft with unfinished text and references. Only explicit submission can queue a plain follow-up. See [Save a draft](docs/user-interface.md#save-a-draft).

**Side questions — Current:** The GUI sends one scoped excerpt and one separate question to a local model.
The request has no parent goal, session affinity, tools or retry loop.
The user can append a reviewed finding to the original draft after new access and budget checks.
No side action submits a parent turn. See [Ask a side question](docs/user-interface.md#ask-a-side-question).

**Explicit context — Current:** The composer offers bounded graph and task search, exact workspace paths and recent file artifacts. The composer and Ask also accept scoped answer quotes and diagnostic excerpts. A preview shows the source, revision, size, omissions and selected text. Submission rechecks selected revisions and permissions. Only a local model with a direct loopback transport can receive this data. Forge adds selections to a copy of the user message for that turn. See [Attach context](docs/user-interface.md#attach-context).

**Composer modes — Current:** Execute uses the existing agent tool bridge. Ask and Plan send text prompts without an executor. Both reject pack and workspace slash commands before dispatch. Plan proposes steps in chat. The composer resolves the current agent profile and reuses connection and model commands. (`internal/gui/modes.go`, `internal/runtime/run.go`)

**Roadmap review — Current:** Work shows the local roadmap version, phase states and task dependencies. Reviewers can confirm a proposal or revise one phase description. The planning service checks the active milestone and expected version in the write transaction. A revision creates a proposal. Approval never starts execution. (`internal/gui/plan.go`, `internal/planning/roadmap.go`)

**Activity — Requirement/Current:** normalize operational events into one logical item using run, node, request, and call identities. Graph-node, policy, tool, and sandbox phases for one operation must correlate where identifiers permit. Persisted events hydrate historical activity, while persisted messages can restore missing tool output. (`internal/gui/inspector.go`, `internal/gui/commands.go`, `internal/gui/transcript_test.go`)

**Details — Requirement/Current:** selecting Activity opens a drill-down that shows identity/status/timing once, meaningful output once, an event timeline, and remaining normalized structured data without duplicating output or metadata. It must offer Copy, Copy JSON, and Back to activity while restoring the previous list position. (`internal/gui/inspector.go`, `internal/gui/json_view.go`)

**Artifact presentation.** Packs can select [native artifact viewers and card actions](docs/packs/specification.md#artifact-cards). Go validates mappings and keeps ownership of dispatch, status and access checks.

**Artifact cards.** New `artifact.recorded` events from `runtime/artifact` carry kind, status, reference, producer and a workspace digest. File events include the SHA-256 digest of committed bytes. New check events include runner counts and the first failure position when available. The runtime distinguishes failed, partial, skipped, missing, cancelled and verified results. Older receipts retain their recorded status. Decision details can include bounded rationale and evidence references. The inspector links outputs by run and direct child activity. Drafting an investigation has no execution or delivery effect. A `workflow.completed` event with `has_result` identifies a pack result by run ID. Conversation deduplicates by event ID and restores cards from session events. No additional lifecycle store or schema migration is required. See [Artifacts](docs/user-interface.md#artifacts) and [Artifact access](docs/security/policy-model.md#artifact-access).

**Turn changes.** Each `change.recorded` event from `runtime/change` belongs to its session and run. Graph events also name the graph run and node. A committed file receipt identifies the bytes Forge wrote. [Git observations](docs/security/policy-model.md#turn-evidence) describe workspace state and confer no ownership. Resume keeps the original checkpoint owner.

**Turn review.** [Review changes](docs/user-interface.md#review-changes-from-a-turn) groups recorded files by run. Forge joins writes only across matching digests and owners. It rechecks access and the current file before display and clipboard export. Review never changes the workspace or index.

**Review feedback.** [Line feedback](docs/user-interface.md#request-a-revision) adds up to four checked line references to one editable comment. Forge rechecks read access and revision continuity before it submits the prompt. The attachment contains coordinates and digests only.

**Confirmed restore.** [File restore](docs/user-interface.md#restore-a-reviewed-file) requires an owned, live file checkpoint. The inspector previews the scope before confirmation. Forge checks current access and file identity again before replacement. This operation does not rewind graph execution or modify the Git index.

**Artifact previews.** The native inspector or drawer opens one authorized file on demand. It rechecks the digest and discards stale reads. [Preview limits](docs/user-interface.md#preview-a-file) apply before display. Conversation input, selection and scroll remain independent.

**Presentation requirements/current behavior:** completed assistant content uses the Markdown renderer with a bounded per-session cache. Copy parts and the keyboard chooser copy code and file references as inert text. The final answer for a run within a turn links to its expanded Activity group. Long assistant/reasoning sections follow layout collapse thresholds; scrolling away disables follow mode until Jump to latest; transient status/notices stay outside Conversation. Below the compact breakpoint, Sessions and Inspector open as drawers. Sessions can dock from the compact breakpoint and Inspector from the wide breakpoint when their nodes exist. Settings manages theme, layout and panel reset. The GUI stores preferred widths in dp and dock visibility in `~/.forge/ui.yaml` under `ui.panels`. A confirmed folder switch restarts the GUI with a fresh session after clean shutdown. (`internal/gui/chrome.go`, `internal/gui/markdown.go`, `internal/layout/layout.go`, `docs/user-interface.md`)

**Current limitations:** tables, images, and executable HTML are not rich-rendered; collapse state is not persisted; compact mode hides panes instead of opening drawers; desktop shortcuts are macOS-oriented. (`docs/user-interface.md`)

## Security invariants

- **Requirement/Current:** model output is untrusted. A model can invoke only advertised tools, and every call must pass deny-first/allow-list policy and operation-specific checks. (`internal/agent/runner.go`, `internal/policy/engine.go`)
- **Requirement/Current:** filesystem operations reject paths outside the workspace, parent traversal, symlink traversal, and non-directory ancestors before policy pattern matching. (`internal/fsx/fsx.go`, `internal/policy/engine.go`)
- **Requirement/Current:** command execution performs a final command-policy check before sandbox selection. Command-capable agents must name a sandbox. (`internal/runtime/runtime.go`, `internal/config/loader.go`)
- **Requirement/Current:** untrusted project configuration cannot expand process secrets or select provider/model/network/executable/host-write authorities; trust is user-granted only. (`internal/config/loader.go`, `internal/config/loader_test.go`)
- **Requirement/Current:** project-lifecycle side effects require both security policy and actor-bound lifecycle authorization; product writes require the caller's current unsettled claim, and verifier authority does not grant product writes. (`internal/runtime/runtime.go`, `docs/security/policy-model.md`)
- **Requirement/Current:** persisted operational events are recursively sanitized, bounded, terminal-control stripped, and fail closed on oversized/malformed payloads. Tool and sandbox start events store argument/command size and SHA-256, not raw arguments. (`internal/event/sanitize.go`, `internal/runtime/runtime.go`)
- **Requirement/Current:** source-file writes and patches stage synced same-directory files, rename atomically, and report parent-directory sync failures as possibly already committed. (`internal/fsx/atomic.go`, `internal/codeintel/patch.go`)
- **Limitation / accepted preview risk:** `trusted-local` executes with the Forge user's host privileges. Command deny matching is token-based defense in depth, and path check/open retains a TOCTOU window. (`internal/sandbox/local.go`, `internal/policy/engine.go`, `docs/security/policy-model.md`)
- **Limitation / accepted preview risk:** live event subscribers see pre-persistence data, and session messages, runtime databases, lifecycle database, connection secrets, and code-index source are plaintext. File modes reduce accidental access but are not encryption. (`internal/runtime/runtime.go`, `docs/operations/events.md`, `docs/operations/persistence.md`)
- **Limitation / accepted preview risk:** `mcp.call` authorizes a configured server as a whole, not individual remote tools. (`docs/mcp.md`)

## Performance and resource defaults

These are defaults, not platform capacity promises. (`internal/config/config.go`, `internal/config/loader.go`)

| Setting | Default |
| --- | --- |
| Tool-call read concurrency | `4` |
| Tool timeout / captured output | `5m` / `1 MiB` per stream limit |
| Graph parallel nodes / nesting | `8` / depth `5` |
| Graph run bounds | `256` node executions / `1h` |
| Context | `64,000` maximum, `8,000` reserve, proactive compaction target at 90% of input budget |
| Model retry | 3 attempts; exponential `200ms`–`4s`; `0.2` jitter; `2m` idle timeout |
| Default agent | 32 turns; no whole-run timeout unless configured |
| Default developer policy | 300 seconds, 4096 MiB, 4 CPU; local sandbox enforces only timeout/output, Docker applies resource/network flags |
| File tools | 1 MiB read; 50 search matches; 1 MiB searched file |
| Code index | enabled; 2 MiB maximum indexed file; 4,000-token frozen child context |
| MCP | 8 discovery results; `30s` operation timeout |
| Session retention/history | 30 root conversations / 30 input entries |

**Limitation:** no supported repository-size, index-latency, memory, database-size, or throughput SLO exists yet; representative scale and concurrency evaluation remains backlog work. (`BACKLOG.md`)

## Compatibility policy

- **Requirement/Current:** supported declarative files use version 1 documented key spelling and meaning. Main config has a top-level integer `version`; schema document versions are separate metadata. (`docs/compatibility.md`, `docs/schemas/`)
- **Requirement/Current:** unknown config/sidecar fields warn during the compatibility window and fail only in `config.validation: strict`; unknown fields may be ignored and have no implied effect. (`internal/config/loader.go`, `docs/compatibility.md`)
- **Requirement:** changes that alter accepted YAML meaning require a declared format boundary, migration guidance, preserved old schemas while persisted/distributed files depend on them, and semantic validation where JSON Schema is insufficient. (`docs/compatibility.md`)
- **Current internal surfaces:** Go package APIs, SQLite table layouts, event payload details, bundled-pack content, and map iteration order are not public compatibility guarantees unless separately documented. (`docs/compatibility.md`)
- **Limitation:** several non-main catalogs still have weaker diagnostics, and runtime does not execute the supplied JSON Schemas. (`docs/compatibility.md`)

## Definition of done

A product or engineering change is **done** only when all applicable items hold:

1. **Requirement:** behavior matches this specification and updates the nearest authoritative docs/schemas in the same change.
2. **Requirement:** safety, trust, retry/recovery, persistence, and UI-contract changes have focused regression tests at the owning package boundary.
3. **Requirement:** `make check`, `make test`, `make race`, `make build`, and `make smoke` pass from a clean tracked checkout. `make test` includes deterministic deployment fault injection and rollback-state comparisons. (`Makefile`, `scripts/test-deploy.sh`)
4. **Requirement:** configuration changes cover precedence, untrusted-project filtering, unknown-field behavior, and redacted effective output where relevant. (`internal/config/loader_test.go`, `cmd/forge/main_test.go`)
5. **Requirement:** workflow changes test validation, deterministic merge/checkpoint behavior, partial failure, and resume where relevant. (`internal/graph/executor_test.go`)
6. **Requirement:** GUI behavior changes preserve Conversation/Activity/Details tests and keyboard/focus behavior. (`internal/gui/transcript_test.go`, `internal/gui/json_view_test.go`, `internal/gui/commands_test.go`)
7. **Requirement:** completion of local checks does not imply release acceptance; the separate gates below still apply.

## Release acceptance gates

Private preview remains NO-GO until a release review records evidence for all of these:

1. **Release gate:** all definition-of-done commands pass from a clean, committed checkout, with CLI and GUI artifacts produced from the same source revision. The CLI must report linker-injected version, commit, and build date from `internal/buildinfo`; the macOS GUI has no version command and takes its marketing/build versions from the staged app bundle's `Info.plist`. (`Makefile`, `cmd/forge/main.go`, `cmd/forge-app/main.go`, `internal/buildinfo/`, `app/macos/Info.plist`)
2. **Release gate:** hosted Ubuntu CI passes for the exact release commit, including the blocking `govulncheck` security job. Blocking workflow configuration is necessary but is not evidence that the job ran successfully. (`.github/workflows/ci.yml`)
3. **Release gate:** a real macOS app bundle has approved `CFBundleShortVersionString` and `CFBundleVersion` plist values and launch-smokes on macOS 12.0 or the declared replacement minimum. Signing/notarization policy must be recorded for the distributed artifact. Do not infer a GUI binary version from the CLI-only build-info mechanism. (`cmd/forge-app/main.go`, `app/macos/Info.plist`, `docs/release/process.md`)
4. **Release gate:** the Linux GUI artifact launch-smokes under at least one supported Wayland or X11 environment; compile-only CI is insufficient. (`.github/workflows/ci.yml`, `docs/release/PRODUCTION-REVIEW.md`)
5. **Release gate:** the automated deployment regression passes for the exact release revision and proves that deterministic failures during archive, after archive, during install, and after inventory replacement restore packs and managed inventory. It also injects failures while removing installed packs, restoring archived packs, restoring the prior inventory, and removing a replacement inventory; these cases prove explicit diagnostics and retention of recovery archive/staging material, not successful automatic restoration. Signal delivery and concurrent installers remain untested. Because neither `deploy.sh` nor runtime stock-pack installation has an inter-process lock, every Forge process and every other deployment targeting the same Forge home must be stopped before deployment. (`deploy.sh`, `scripts/test-deploy.sh`, `internal/pack/install.go`, `internal/runtime/runtime.go`)
6. **Release gate:** security re-review confirms untrusted project allowlisting, environment non-expansion, endpoint validation, effective-config redaction, event persistence sanitization, and atomic-write durability using adversarial tests. (`internal/config/loader_test.go`, `cmd/forge/main_test.go`, `internal/event/sanitize_test.go`, `internal/fsx/fsx_test.go`)
7. **Release gate:** recovery review confirms successful sibling checkpoints on partial ready-batch failure and rejection of unsafe persisted explicit-parallel children. (`internal/graph/executor.go`, `internal/graph/executor_test.go`)
8. **Release gate:** release notes disclose every accepted preview risk below and do not claim unsupported isolation, encryption, exactly-once effects, mobile support, or performance SLOs.

## Known accepted preview risks

The following are accepted only for a small, invited private preview and must remain visible to participants:

1. Host-local execution is trusted, not isolated; Docker is required when isolation is needed. (`internal/sandbox/local.go`, `docs/security/policy-model.md`)
2. Conversations, project state, source index, and connection secrets are plaintext local data without built-in backup, encryption, size limits, or integrity maintenance. (`docs/operations/persistence.md`)
3. External effects have an at-least-once crash window between effect completion and checkpoint persistence. Operators must use idempotency and reconcile external state before resume; private-preview acceptance expires before public release as recorded in `SECURITY.md`. (`internal/graph/executor.go`, `docs/operations/persistence.md`)
4. Live UI/CLI event consumers can observe data before persistence redaction; no redactor can guarantee removal of arbitrary secrets from model/tool text. (`internal/runtime/runtime.go`, `docs/operations/events.md`)
5. Filesystem authorization has check/open TOCTOU exposure, and command deny tokens are defense in depth rather than shell-semantic confinement. (`internal/fsx/fsx.go`, `internal/policy/engine.go`)
6. MCP authorization is server-wide, and persistent/stateful MCP sessions are unsupported. (`docs/mcp.md`)
7. Catalog validation and diagnostics are not yet uniform, and version 1 schemas are not runtime-enforced. (`docs/compatibility.md`)
8. GUI rich rendering and compact-mode ergonomics have the limitations listed in the UI contract. (`docs/user-interface.md`)

These risks are not permission to weaken the corresponding hardening contracts. Expanding audience, data sensitivity, or autonomy requires explicit reconsideration.

## Change control

- **Requirement:** changes to product scope, supported platforms, non-goals, authorities, trust boundaries, security invariants, accepted risks, compatibility, or release gates must update this file and the nearest implementation tests/docs in the same reviewed change.
- **Requirement:** safety algorithms and concurrency/recovery rules change only through reviewed Go code plus regression tests; YAML may expose validated choices and limits but cannot replace those algorithms. (`docs/architecture.md`, `docs/concurrency.md`)
- **Requirement:** a compatibility-breaking declarative change requires a new format boundary and migration plan; silently reinterpreting version 1 is prohibited. (`docs/compatibility.md`)
- **Requirement:** a release-status change requires a dated readiness review with artifact and platform evidence. Source fixes alone cannot change NO-GO to GO. (`docs/release/PRODUCTION-REVIEW.md`)
- **Requirement:** when source, this specification, and a specialized guide disagree, stop and resolve all three; do not implement from a historical requirement by default.

## Named check integrity

Executor errors block the attempt. Cancellation stops the loop without settlement.
A failed repair cannot use an earlier check result to settle.
Produce and verify reject conflicting definitions for the same check name.
Only identical command arguments and host lists can share a name.
Trusted catalog layer selection precedes this rule.

## Tool discovery and setup

`forge [--workspace DIR] tools`, GUI `/tools` and `/setup` share an offline
inventory. A detected stack matches project markers, file types or keywords.
A tool can be missing from PATH, untrusted (including workspace binaries and
unverifiable Go builds), incompatible with a required version, or available.
Enabled identifies an available Go command selected for formatting or diagnostics.
Installing gopls alone does not start a language server.

Forge reads Go build metadata without executing the tools. Go and gofmt require
Go 1.26.12 or newer. The embedded Go recipe pins gopls v0.21.1, staticcheck
v0.8.1, gosec v2.29.0 and govulncheck v1.1.4. The last pin matches CI and
release checks. Other versions require manual review. Bundled Go diagnostics
disable module downloads and toolchain switching. Node checks use installed
commands directly.

Only missing pinned Go tools can offer an install. Setup ranks available
managers by preference, platform and project markers, then by ID. A marker
alone cannot select a manager. Installation requires a compatible Go binary
under a supported system prefix and is unavailable with `GOPROXY=off`.
Other stacks support discovery only.

GUI `/setup` defaults to cancel. After approval Forge checks the plan again,
runs the displayed arguments without a shell or elevation, then checks PATH
and the approved version. It adds missing language entries to
`.forge/codeintel.yaml` only after verification. Configuration failure is
reported separately. Existing project command trust rules still apply.

## Codevium local adapter

The [CLI commands](docs/guides/codevium.md) run before workspace configuration or session startup.
The CLI `codevium prepare` command and native `/codevium` form share one checkout procedure.
An explicit agent profile, project, server incarnation, work file and Git import commit select the baseline.
Forge verifies the assignment before and after checkout. It hashes the files and modes against the immutable tree.
Only a successful check returns a fresh workspace. The current session stays separate.
Preparation creates no claim and sends no context to inference.

The CLI `codevium submit` command and GUI `/codevium-submit` form share the same local worker.
Each fresh assignment permits one to four existing functions in distinct Go files.
Forge checks all targets before inference and tests the combined proposal on an isolated copy.
The first target permits one local retry at its own path.
An explicit repair ID selects a Codevium repair under the same project and agent profile.
Forge checks the claim and resumes publication with the latest verified checkpoint receipt.
The `codevium lookup` command verifies a publication receipt without a new submission.

The opt-in CLI [worker pools](docs/guides/codevium.md#use-worker-model-pools) mode accepts one target and a private task profile.
It requires current assignment authority and explicit local disclosure at zero spend.
Each role uses one approved loopback route and one bounded request. No desktop or cross-role fallback applies.
The implementation has no repair retry. Only a successful isolated check permits test and review advice.
The advisers return fixed categories. They cannot edit files, supply acceptance or authorize release.
Pool failure stops the run before the claim. Existing publication fences and receipt recovery still apply.

The single-function `propose` command uses the installed local state.
For `codevium.local-go-work/v1`, only agent A can propose against the original task.
Verification requires one exact member and the controller check `TestCodeviumContract`.
The controller must verify the proposed tree with the independent Codevium Go suite.
Only explicit local agent identities can inspect, propose and recover.
Proposal scope intersects the current grant with the operator-selected Go function.
Forge checks the work tree identity before inference. Only the function body can change.
The worker names the selected function and requests its complete replacement statements.
One complete triple-backtick block with the exact language tag `go` can wrap the statements.
The worker accepts only whitespace outside the block. The same size and source checks apply.
An empty reply or a single outer block stops the edit before isolated checks.
Optional attempt metrics record only a fixed body rejection category.
A failed or unavailable isolated check blocks submission. The client enforces the final ownership fence.
The default worker uses the pinned Alpine image. A dedicated build can bind a [local image ID](docs/testing/offline-worker.md).
The same offline command, limits and evidence rules apply to either image.
Forge claims once after checks. A missing or invalid claim reply stops publication and leaves ownership uncertain.
An unresolved claim can identify its original request. Forge shows only a validated request ID from the recognized client diagnostic.
An unknown receipt never permits an automatic retry.
Only a matching, live claim reply permits publication through `--resume-claim`.
Once publication starts, an ambiguous result stays unresolved until the original publication receipt verifies.
A proposal never constitutes acceptance.

The optional `--metrics` flag on `submit` and `propose` emits one [versioned report](docs/schemas/codevium-metrics-v1.schema.json) on stderr.
Each local attempt reports elapsed times and token counts with their sources. Unavailable counters remain null.
Metrics exclude model content, tool arguments, credentials and raw provider statistics.
Proposal time excludes independent acceptance. No metrics write changes the publication result.

The CLI `codevium verify` command and native `/codevium-verify` form require the installed local verifier.
The client checks the signed acceptance, artifact, source and exact proposal set.
Forge checks the project, revision, receipt and returned identities before showing the result.
A failed check yields no acceptance record. This read needs no Forge lifecycle database.

A local proposal requires at least one passing named Go test and complete output.
A failed build or named test permits one local repair only with a single unambiguous location.
Before the isolated run Forge checks that every edited file parses and formats.
A single fresh pinned `go test -json -count=1 -timeout=45s ./...` run supplies
required evidence on a copy of the exact candidate. Cached output cannot pass.
Optional [check metrics](docs/guides/codevium.md#interpret-go-checks) separate
advisory observations from that gate. No test result carries over to another edit.
Forge matches compiler output to the failed build and test output to the failed test and package.
Distinct packages may cite one exact failed build. They share its single repair location.
Incomplete checks can report a fixed reason without compiler text or package names.
Location failures distinguish build and test events. Missing, malformed or conflicting locations block repair.
Optional failure summaries count events across the bounded capture. Each count stops at 32.
For complete, matched test events the optional test tree separates failed leaves
from failed ancestors by package and slash-delimited name. It cannot identify causes.
Slashes inside passing or skipped labels do not require intermediate tests.
If named failures lack a tree, Forge reports a fixed omission reason without test names.
These diagnostics cannot authorize repair, claim or publication.
The path must exist in the candidate, fall within the grant and identify a valid line.
Incomplete or conflicting results block repair and publication.
Proposal metrics refine an otherwise unconfirmed outcome to `stopped_before_claim`
if the final attempt has an incomplete required check or an incomplete model stream
with no check record. Success and interruption retain precedence.
Worker metrics sum context preparation, client calls, first-token wait, generation
and sandbox time separately across serial attempts. Each of the last three totals
is null if any attempt lacks that measurement. A measured zero remains zero.
All five totals describe time already included in the proposal duration.
CLI `submit` and `propose` offer `--timings` on stderr as an alternative to
`--metrics`. The Gio `/codevium-submit` result uses the same rows on
success or failure. Both show microseconds and preserve unknown readings.
Reported model queue wait is summed only across fully observed attempts.
It can overlap first-token wait. Verification remains unknown during submission.
CLI `verify --timings` and Gio `/codevium-verify` show elapsed time for a successful
local signed acceptance check. A failed check leaves that duration unknown.
Both also show input, cached input and output token counts and reported peak
memory in bytes for each attempt. Missing readings stay unknown independently.
The worker records the highest valid provider peak per attempt and never sums peaks.
By default Forge follows up to two same-file call edges within 16 KiB.
For a single verified submit target, `--context-files` opts into
[scoped Go context](docs/guides/codevium.md#select-cross-file-go-context).
Only approved files in the grant may contribute. The worker cites baseline
declarations and sends the sorted unique union of additional cited paths and
explicit reads to the client. The 16 KiB limit includes citations.
The original intent and snippet stay fixed. Only the previous answer and failure location follow.
Additional declared reads must remain inside the current task grant.

Remote advice requires the operator flag, a private unexpired task approval and a credential.
One task can reserve one remote request per local home. The output budget is at most 512 tokens.
After the local repair fails with a location, Forge can send only an approved topic and a fixed prompt.
A remote answer permits one final local candidate with the same checks and scope.
