<!-- refreshed: 2026-08-30 -->
# Architecture

**Analysis Date:** 2026-08-30

## System Overview

```text
┌──────────────────────────────────────────────────────────────────────────┐
│  Entry points                                                            │
│  `cmd/forge` (CLI + GUI)     `cmd/forge-app` (desktop-only Gio)          │
├──────────────────────────────┬───────────────────────────────────────────┤
│  `config.Load`               │  `logging.Configure`                      │
│  `internal/config`           │  `internal/logging`                       │
└──────────────┬───────────────┴──────────────────┬────────────────────────┘
               │                                  │
               ▼                                  ▼
┌──────────────────────────────────────────────────────────────────────────┐
│  Composition root — `runtime.Runtime`  (`internal/runtime`)              │
├────────────┬────────────┬────────────┬────────────┬──────────────────────┤
│  agent.Run │ graph.Exec │ policy +   │ tool.Reg + │ planning.Service     │
│  `agent/`  │ `graph/`   │ authz      │ sandboxes  │ `.forge/workflow.db` │
└─────┬──────┴─────┬──────┴─────┬──────┴─────┬──────┴──────────┬───────────┘
      │            │            │            │                 │
      ▼            ▼            ▼            ▼                 ▼
┌──────────────────────────────────────────────────────────────────────────┐
│  `model.Model` / `connect` / providers     `event.Bus` (`internal/event`)│
└──────────────────────────────┬───────────────────────────────────────────┘
                               │
         ┌─────────────────────┼─────────────────────┐
         ▼                     ▼                     ▼
┌─────────────────┐  ┌─────────────────┐  ┌───────────────────────────────┐
│ Gio GUI         │  │ CLI printer     │  │ SQLite runtime store          │
│ `internal/gui`  │  │ `internal/cli`  │  │ `~/.forge/forge.db`           │
└─────────────────┘  └─────────────────┘  │ + reconstructible code index  │
                                          └───────────────────────────────┘
```

Forge is a single in-process Go application. YAML selects models, agents,
policies, packs, workflows, themes, and layouts. Go owns streaming, tool
invocation, path containment, sandbox construction, graph scheduling,
checkpoint integrity, event redaction, SQLite transactions, and Prime
Directive lifecycle transitions.

## Component Responsibilities

| Component | Responsibility | File |
|-----------|----------------|------|
| CLI/GUI entry | Parse flags, load config, assemble runtime, dispatch chat/prompt/run/resume | `cmd/forge/main.go` |
| App-bundle entry | Desktop-only Gio launch with default workspace/session | `cmd/forge-app/main.go` |
| Config loader | Merge defaults, user/project YAML, sidecars, env, CLI overrides; trust-filter project config | `internal/config/loader.go` |
| Runtime | Composition root: registries, stores, tool bridge, agent/graph façade, event persistence | `internal/runtime/runtime.go` |
| Agent runner | Bounded model/tool turn loop, retries, context budgeting, session updates | `internal/agent/runner.go` |
| Graph executor | Workflow validation, readiness, bounded parallel dispatch, state merge, checkpoints | `internal/graph/executor.go` |
| Policy engine | Tool allow/deny plus workspace filesystem, command, and network checks | `internal/policy/engine.go` |
| Authz | Carry human/agent principals and operation-scoped approvals in `context.Context` | `internal/authz/authz.go` |
| Tool registry | Resolve advertised tools, classify effects, dispatch through restricted `tool.Runtime` | `internal/tool/registry.go` |
| Sandboxes | Local process runner and Docker-backed isolation | `internal/sandbox/local.go`, `internal/sandbox/container.go` |
| Model contract | Provider-neutral streaming plus optional token/embed/rerank capabilities | `internal/model/model.go` |
| Connect | Provider-plugin catalog, auth, secrets, model discovery, protocol registry | `internal/connect/manager.go` |
| Event bus | Process-local sequenced events; best-effort UI vs reliable persistence | `internal/event/bus.go` |
| Runtime store | Sessions, messages, runs, sanitized events, graph checkpoints | `internal/store/store.go` |
| Planning | Transactional Prime Directive authority and next-action derivation | `internal/planning/service.go` |
| Code intel | Tree-sitter index, FTS5 search, ranked repository maps, patch/diagnose tools | `internal/codeintel/index.go` |
| GUI | Gio presentation, command catalog, pack views, transcript, overlays | `internal/gui/app.go` |
| CLI printer | Headless rendering of the same event stream | `internal/cli/print.go` |
| Packs | Install/load packs; merge agents/policies/skills/commands/views/workflows | `internal/pack/load.go` |

## Pattern Overview

**Overall:** In-process composition root with interface-driven execution and an event bus for presentation and persistence.

**Key Characteristics:**
- One process, no backend service split. `cmd/*` assemble `runtime.Runtime`; GUI and CLI observe the same `event.Bus`.
- Declarative YAML configures choices. Trusted algorithms (policy evaluation, path containment, scheduling, checkpoints, redaction) stay in Go.
- Abstractions (`model.Model`, `tool.Tool`, `sandbox.Sandbox`, `store.Store`, `planning.API`, `connect.Protocol`) do not import implementations. Registration happens in `runtime.New`, never in `init()`.
- Two independent authorization planes: security policy (`policy.Engine`) and Prime Directive lifecycle (`planning.DirectiveEngine`). Both must pass when an agent is lifecycle-gated.
- Persistence is split by authority: runtime history, project lifecycle, reconstructible code index, and YAML connection/secret files.

## Layers

**Entry / composition:**
- Purpose: Parse CLI, load layered config, construct the runtime, map errors to exit codes, shut down in order (stop work → drain event persistence → close logging).
- Location: `cmd/forge/main.go`, `cmd/forge-app/main.go`, `internal/runtime/runtime.go`
- Contains: Flag parsing, `config.Load`, `runtime.New`, command dispatch, `finishApplication`
- Depends on: `internal/config`, `internal/runtime`, `internal/gui`, `internal/cli`, `internal/ferr`
- Used by: Operators and the Gio app bundle

**Presentation:**
- Purpose: Render the shared event stream and issue prompts, slash commands, and pack workflows.
- Location: `internal/gui/`, `internal/cli/print.go`
- Contains: Gio window loop, command catalog, transcript, overlays, headless event printer
- Depends on: `runtime.Runtime` (GUI is the only `internal/` package allowed to import it), `event.Bus`, catalogs
- Used by: `cmd/forge` interactive/chat and `cmd/forge-app`

**Orchestration:**
- Purpose: Run agents and graphs, freeze repository context, authorize and execute tools, persist runs.
- Location: `internal/runtime/run.go`, `internal/agent/runner.go`, `internal/graph/executor.go`
- Contains: Turn loop, graph scheduler, `toolBridge`, session locks, repository-context freeze
- Depends on: model, tool, policy, authz, store, session, planning, codeintel
- Used by: CLI commands and GUI session actions

**Authorization:**
- Purpose: Decide whether a tool call, path, command, network host, or lifecycle mutation is legal.
- Location: `internal/policy/`, `internal/authz/`, `internal/planning/directive.go`
- Contains: Allow/deny evaluation, workspace containment, principal/approval tokens, next-action gates
- Depends on: `internal/config` policy structs, `internal/ferr`, planning SQLite
- Used by: `runtime.executeToolWithPrincipal` (`internal/runtime/runtime.go`)

**Execution adapters:**
- Purpose: Talk to models, tools, sandboxes, MCP, and host commands.
- Location: `internal/model/`, `internal/provider/`, `internal/connect/`, `internal/tool/`, `internal/sandbox/`, `internal/execution/`, `internal/httpsecure/`
- Contains: Streaming HTTP clients, tool families, local/container runners, redirect pinning
- Depends on: contracts in `model`, `tool`, `sandbox`, `execution`
- Used by: agent runner and graph callbacks supplied by runtime

**Persistence and catalogs:**
- Purpose: Durable history, lifecycle authority, reconstructible indexes, declarative overlays.
- Location: `internal/store/`, `internal/planning/`, `internal/codeintel/`, `internal/pack/`, `internal/theme/`, `internal/layout/`, `internal/help/`, `internal/hooks/`, `internal/setup/`
- Contains: SQLite implementations, YAML loaders, bundled defaults
- Depends on: `store.Store` / `planning.API` interfaces; must not import `runtime`
- Used by: runtime construction and GUI reload

## Data Flow

### Primary Request Path

1. `cmd/forge` parses flags and calls `config.Load` (`cmd/forge/main.go:70`), then `runtime.New` (`cmd/forge/main.go:99`).
2. `runtime.New` opens SQLite, installs stock packs, registers models/agents/tools/sandboxes, opens the code index, builds `graph.Executor`, and starts the reliable event-persistence subscriber (`internal/runtime/runtime.go:80`).
3. Headless `forge prompt` resolves or creates a session and calls `Runtime.Prompt` (`cmd/forge/main.go:496`, `internal/runtime/run.go:145`).
4. `Prompt` appends the user message, saves the session, and enters `runResolvedAgent` (`internal/runtime/run.go:150`, `internal/runtime/run.go:218`).
5. `agent.Run` budgets context, streams `model.Model.Stream`, publishes model events, and executes advertised tool calls through `toolBridge` (`internal/agent/runner.go:60`, `internal/runtime/runtime.go:416`).
6. Each tool call is policy-checked, then lifecycle-gated when `Agent.LifecycleGated` is set, then dispatched via `tool.Registry.Execute` on a restricted `toolRuntime` (`internal/runtime/runtime.go:447`).
7. Events fan out on `event.Bus`: CLI `PrintEvents` (`internal/cli/print.go:13`), GUI transcript, and `persistEvents` which drops text/reasoning deltas, sanitizes the rest, and writes SQLite (`internal/runtime/runtime.go:399`).

### Interactive GUI Path

1. Empty command or `forge chat` calls `cmdInteractive` → `gui.Run` (`cmd/forge/main.go:481`). `cmd/forge-app` always takes this path (`cmd/forge-app/main.go:56`).
2. `gui.Run` starts a window goroutine and blocks in `app.Main` (`internal/gui/run.go:36`). On desktop, `app.Main` does not return; `onExit` must close runtime/logging and `os.Exit`.
3. Slash commands and pack commands dispatch through `internal/gui/commands.go` and `internal/gui/packs.go` back into `runtime.Prompt`, `runtime.RunGraphFile`, or `planning.API`.

### Workflow Path

1. `forge run <workflow.yaml>` parses `--input k=v` into `graph.State` and calls `cmdRun` (`cmd/forge/main.go:519`).
2. `Runtime.RunGraphFile` loads YAML, records a graph run, and calls `graph.Executor.Run` (`internal/runtime/run.go:322`, `internal/graph/executor.go:82`).
3. The executor validates the graph (including the persisted-`parallel` child restriction), finds ready nodes, runs independent nodes up to `MaxParallel` via `errgroup`, merges output deterministically, and writes pre/post-node checkpoints through `store.Store`.
4. Agent/tool/subgraph nodes invoke runtime callbacks (`graph.AgentRunner`, `ToolRunner`, `GraphLoader` in `internal/graph/executor.go:21`). Graph child sessions get a frozen repository snapshot reused as a stable model prefix.
5. `forge resume <run-id>` reloads the stored run and checkpoint only after confirming workflow identity (`graph.Identity` in `internal/graph/executor.go:74`) has not changed.

### Prime Directive Path

1. Pack commands (`/project`, `/go`, `/plan`, `/execute`, `/verify`, …) live in `packs/prime-directive/` and dispatch via `internal/gui/packs.go`.
2. Lifecycle tools in `internal/tool/lifecycle/lifecycle.go` adapt JSON to `planning.API`.
3. `Runtime.planningService` lazily opens `<workspace>/.forge/workflow.db` after `project.RequireWrite` (`internal/runtime/runtime.go:333`).
4. `planning.Service.NextAction` derives the single legal next action for an actor (`internal/planning/directive.go:8`). Security policy and lifecycle authorization are independent; both are required for gated mutations/commands (`internal/runtime/runtime.go:525`).

**State Management:**
- Conversation state is `session.Session` persisted through `session.Manager` → `store.Store` (`internal/session/session.go`, `internal/session/manager.go`).
- Root-session mutations are serialized by `Runtime.sessionLocks` (`internal/runtime/runtime.go:66`). Graph agent nodes get private child sessions.
- Graph state is a JSON-derived map merged under a mutex; object values merge recursively, other values replace (`internal/graph/state.go`).
- Planning state is transactional SQLite owned solely by `planning.Service`. Do not mirror it into pack YAML or the runtime store.
- UI prefs (`theme`, `layout`) live in `~/.forge/ui.yaml`, loaded by `config.Load` (`internal/config/loader.go:36`).

## Key Abstractions

**`runtime.Runtime`:**
- Purpose: Composition root and façade for sessions, prompts, agents, tools, graphs, events, stores, packs, code intelligence, hooks, connections, and planning.
- Examples: `internal/runtime/runtime.go`, `internal/runtime/run.go`, `internal/runtime/connect.go`, `internal/runtime/repository_context.go`
- Pattern: Construct once per process in `runtime.New`. Lower-level packages must not import this package.

**`model.Model`:**
- Purpose: Minimal provider-neutral streaming contract (`ID`, `Stream`). Optional `CapabilityReporter`, `TokenCounter`, `Embedder`, `Reranker` report executable behavior, not provider-name switches.
- Examples: `internal/model/model.go`, `internal/provider/openai/openai.go`, `internal/provider/mtplx/mtplx.go`
- Pattern: Implement the interface in `internal/provider/<name>/`; register from `runtime.loadModels` or `connect.Protocol.Open`.

**`tool.Tool` / `tool.Runtime` / `tool.Registry`:**
- Purpose: Named tools with JSON schemas and effect classes; execution goes through a policy-aware runtime, not raw OS APIs.
- Examples: `internal/tool/tool.go`, `internal/tool/registry.go`, `internal/tool/files/files.go`, `internal/tool/shell/exec.go`
- Pattern: Implement `Tool`, add `Register(*tool.Registry)`, call it from `runtime.New` with an explicit `tool.Effect`.

**`agent.Executor` / `toolBridge`:**
- Purpose: Expose only resolved, advertised, policy-allowed tools to the turn loop.
- Examples: `internal/agent/runner.go:22`, `internal/runtime/runtime.go:416`
- Pattern: Runtime supplies the bridge; agents never call the registry directly.

**`graph.Executor` callbacks:**
- Purpose: Decouple scheduling from agents, tools, and workflow lookup.
- Examples: `AgentRunner`, `ToolRunner`, `GraphLoader` in `internal/graph/executor.go:21`
- Pattern: Runtime assigns `rt.runNamedAgent`, `rt.runNamedTool`, `rt.loadGraph` at construction (`internal/runtime/runtime.go:177`).

**`policy.Engine`:**
- Purpose: Evaluate tool allow/deny and workspace path/command/network restrictions.
- Examples: `internal/policy/policy.go`, `internal/policy/engine.go`
- Pattern: Fail closed. Missing policy, empty write/read lists, and unmatched tools deny.

**`sandbox.Sandbox` / `execution.Runner`:**
- Purpose: Run commands with timeout, output bounds, and cancellation. `trusted-local` is a process runner, not an isolation boundary; `container` delegates to Docker.
- Examples: `internal/sandbox/sandbox.go`, `internal/execution/execution.go`
- Pattern: `sandbox.FromConfig` in `runtime.New`; tools call `tool.Runtime.Run`/`Start`, not `os/exec` directly.

**`store.Store`:**
- Purpose: Session/run/event/checkpoint persistence with Memory and SQLite implementations.
- Examples: `internal/store/store.go`, `internal/store/sqlite.go`, `internal/store/memory.go`
- Pattern: Depend on the interface. Append-only migrations in `internal/store/migrations.go`.

**`planning.API` / `DirectiveEngine`:**
- Purpose: Sole project lifecycle authority and next-legal-action derivation.
- Examples: `internal/planning/models.go:432`, `internal/planning/models.go:475`, `internal/planning/service.go`
- Pattern: GUI views and `lifecycle.*` tools share this API. Open via `Runtime.PlanningService`.

**`event.Bus`:**
- Purpose: Process-local sequenced envelope for presentation and persistence.
- Examples: `internal/event/event.go`, `internal/event/bus.go`, `internal/event/sanitize.go`
- Pattern: `Subscribe` (best-effort, 256 buffer) for UI/CLI; `SubscribeReliable` for persistence. Payloads are operational data, not a versioned API.

**`connect.Protocol`:**
- Purpose: List and open models for a provider plugin without baking protocol names into call sites.
- Examples: `internal/connect/proto.go`, `internal/connect/openai.go`, `internal/connect/mtplx.go`
- Pattern: Register in `connect.NewRegistry`. Catalog YAML lives in `internal/connect/bundled/` and `~/.forge/providers/`.

**`config.Config`:**
- Purpose: Typed effective configuration after layered merge and validation.
- Examples: `internal/config/config.go`, `internal/config/loader.go`
- Pattern: Later accepted layers override earlier ones. Project config cannot grant itself trust or introduce host paths/credentials/execution unless `security.trust_project_commands` was already enabled by user config.

## Entry Points

**`cmd/forge`:**
- Location: `cmd/forge/main.go`
- Triggers: `forge`, `forge prompt`, `forge agent`, `forge run`, `forge resume`, `forge config`, `forge version`
- Responsibilities: Global flags (`--config`, `--model`, `--agent`, `--workspace`, `--session`, `--debug`, `--verbose`), layered config, runtime assembly, GUI vs headless, typed-error exit codes via `ferr.ExitCode`, redacted `config effective`

**`cmd/forge-app`:**
- Location: `cmd/forge-app/main.go`
- Triggers: App-bundle launch
- Responsibilities: Default workspace (cwd, or `~/Documents` when cwd is `/`), `runtime.New`, new `default` session, `gui.Run`, coordinated shutdown

**`runtime.New`:**
- Location: `internal/runtime/runtime.go:80`
- Triggers: Both binaries after successful `config.Load`
- Responsibilities: Open store, install/load packs, register models/agents/tools/sandboxes, open code index, construct graph executor, start `persistEvents`

**`gui.Run`:**
- Location: `internal/gui/run.go:36`
- Triggers: Interactive CLI and `forge-app`
- Responsibilities: Gio main loop, window lifecycle, `onExit` process teardown (desktop `app.Main` does not return)

## Architectural Constraints

- **Threading:** One OS process. Agent turns are sequential; tool calls inside a turn run concurrently up to `runtime.max_tool_parallelism` with results appended in provider order (`docs/concurrency.md`, `internal/agent/runner.go`). Graph ready nodes run through `errgroup` limited by `runtime.graph.max_parallel_nodes` (default 8) and a whole-run `max_node_executions` budget (default 256). GUI runs on a dedicated window goroutine plus Gio `app.Main`. Event persistence is a background goroutine drained in `Runtime.Close` (`internal/runtime/runtime.go:307`).
- **Global state:** No package-level runtime singleton. `slog` default logger is process-wide after `logging.Configure`. Event sequence numbers are process-local atomics on `event.Bus`. `Runtime` holds `sessionLocks`, `tokenCounts`, and a lazily opened `Planning` service.
- **Circular imports:** None. `internal/gui` imports `internal/runtime`; `runtime` does not import `gui`. `store` does not import `runtime`. Lower packages depend on interfaces, not the composition root.
- **Registration:** Explicit in `runtime.New` / `connect.NewRegistry`. There are no `init()` registrars.
- **YAML vs Go:** YAML may configure choices and declarative data. It must not redefine policy algorithms, path containment, process isolation, checkpoint integrity, event redaction, or concurrency controls.
- **Trust zones:** User config and installed user packs are trusted local input. Project config is untrusted and allowlist-filtered unless user config enabled `security.trust_project_commands`. Model output is untrusted. `trusted-local` sandbox is not an isolation boundary. Provider-plugin auth commands, hooks, and setup installers run with the Forge process user's privileges (`docs/architecture.md`).
- **Shutdown order:** Stop work, `Runtime.Close` (unsubscribe + drain persistence + close planning/index/store), then close logging (`cmd/forge/main.go:276`).
- **Platform:** Private-preview target is macOS/Linux CLI plus native Gio GUIs. Android `gogio`, Windows, web, and hosted multi-user are outside scope (`README.md`).

## Anti-Patterns

### Lower packages importing `runtime`

**What happens:** A tool, store, agent, or provider package imports `forge/internal/runtime`.
**Why it's wrong:** The composition root becomes a cycle magnet and hides dependencies. Only `cmd/*` and `internal/gui` may import runtime (`docs/development/package-map.md`).
**Do this instead:** Accept interfaces (`tool.Runtime`, `store.Store`, `model.Model`, graph callbacks) and let `runtime.New` wire implementations.

### Registering implementations in `init()`

**What happens:** A provider or tool self-registers via `init()`.
**Why it's wrong:** Import side effects make tests and binary composition non-explicit; the repo currently has no `init()` registrars.
**Do this instead:** Export `Register(*tool.Registry)` or implement `connect.Protocol` and register from `runtime.New` / `connect.NewRegistry` (`internal/runtime/runtime.go:153`, `internal/connect/proto.go:20`).

### Treating YAML as a safety invariant

**What happens:** A pack policy, workflow, or agent YAML is expected to enforce path containment, scheduling, or lifecycle transitions by itself.
**Why it's wrong:** Untrusted model output and project YAML cannot be the last line of defense. Algorithms live in Go (`docs/architecture.md` hardening contract).
**Do this instead:** Keep YAML as selection/data. Put evaluation in `policy.Engine`, `graph.Executor`, `planning.Service`, and `event.Sanitize`.

### Mirroring Prime Directive state into pack views or `forge.db`

**What happens:** Backlog/milestone/task rows are copied into `ListDoc` YAML or runtime-store tables.
**Why it's wrong:** `.forge/workflow.db` is the sole lifecycle authority. Divergent copies desync claims, evidence, and next-action gates.
**Do this instead:** Read/write through `planning.API` (`internal/planning/models.go:475`). Pack views may display; they must not author.

### Tools calling host filesystem, network, or `os/exec` directly

**What happens:** A new tool uses `os.WriteFile`, raw HTTP, or `exec.Command` instead of `tool.Runtime`.
**Why it's wrong:** Policy path/command/network checks, sandboxing, hooks, and output limits are skipped.
**Do this instead:** Call `runtime.AllowPath` / `AllowNetwork` / `AllowCommand` / `Run` / `Start` (`internal/tool/tool.go:41`). Use `internal/httpsecure` for credentialed HTTP redirects.

### Provider-name behavior switches

**What happens:** Call sites branch on `"openai"` vs `"mtplx"` instead of optional interfaces.
**Why it's wrong:** Capabilities become lies when a new dialect is added; the model contract is provider-neutral (`internal/model/model.go:40`).
**Do this instead:** Type-assert `CapabilityReporter`, `TokenCounter`, `Embedder`, `Reranker`. Report only executable behavior.

### Effectful children inside a persisted `parallel` node

**What happens:** A workflow `parallel` node lists `agent`, `tool`, or `subgraph` children.
**Why it's wrong:** Inner children are not independently checkpointed; resume cannot recover them (`internal/graph/executor.go:86`, `docs/concurrency.md`).
**Do this instead:** Use ordinary concurrently ready nodes for effectful work. `parallel` may contain structural `router`/`join` children only.

### Editing applied SQLite migrations

**What happens:** An existing `sqliteMigration` version is rewritten or reordered.
**Why it's wrong:** User databases fail closed or silently corrupt. Runtime store and planning store have separate, append-only lists (`internal/store/migrations.go`, `internal/planning/migrations.go`).
**Do this instead:** Append a new version. Never put lifecycle tables in the runtime store. Code index uses `PRAGMA user_version` and is reconstructible — do not migrate it through either list.

## Error Handling

**Strategy:** Typed `ferr.Error` values with `Kind`, `Code`, optional `Retryable`, and CLI exit-code mapping. Join shutdown errors. Fail closed on policy, config, and lifecycle authorization.

**Patterns:**
- Construct with `ferr.Config`, `ferr.Policy`, `ferr.Tool`, `ferr.Provider`, `ferr.Graph`, `ferr.Lifecycle` (`internal/ferr/ferr.go`).
- CLI maps kinds to exit codes: config=2, policy=3, provider=4, graph=5, lifecycle=6, default=1 (`internal/ferr/ferr.go:41`, `cmd/forge/main.go:289`).
- Policy denial publishes `policy.denied` + `tool.failed` and returns `tool.Result{IsError: true}` rather than crashing the process (`internal/runtime/runtime.go:477`).
- Agent/graph finalization uses a detached context so cancellation cannot skip run-status persistence (`internal/runtime/run.go:299`).
- Graph sibling failures still merge and checkpoint successful nodes in sorted node-ID order; execution and checkpoint errors are joined (`docs/concurrency.md`).

## Cross-Cutting Concerns

**Logging:** `log/slog` configured by `logging.Configure` (`internal/logging/logging.go`). Levels override via `--verbose`/`--debug`. Destinations: stderr (default), stdout, or file (`0600`). Operational events also flow through `event.Bus`; persistence sanitizes secrets before SQLite.

**Validation:** `config.Validate` after load and after pack merge (`internal/runtime/runtime.go:108`). Graph `Validate` / `ValidateState` before execution (`internal/graph/executor.go:83`). YAML catalogs have versioned schemas under `docs/schemas/`. Theme/layout/status-bar loaders retain bundled defaults and surface source-aware diagnostics (`internal/theme/`, `internal/layout/`, `internal/uiyaml/`).

**Authentication:** No end-user identity system. `authz.Principal` carries agent/session/run/human/approval in context (`internal/authz/authz.go`). Direct CLI workflows stamp `local-user` human principal (`cmd/forge/main.go:586`); runtime replaces it for agent and role-bound tool execution so they cannot inherit approval. Provider credentials live in config env interpolation and `~/.forge/secrets.yaml` (`internal/connect/store.go`).

**Code intelligence:** Reconstructible tree-sitter + FTS5 index (`internal/codeintel/index.go`). Ranked repository maps freeze into graph child sessions (`internal/runtime/repository_context.go`). Index deletion/rebuild is valid; it is not business state.

---

*Architecture analysis: 2026-08-30*
