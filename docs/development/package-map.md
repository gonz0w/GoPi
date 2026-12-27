<!-- generated-by: gsd-doc-writer -->
# Go Package Responsibility Map

This map identifies the authoritative Go files and coupling points to use when changing Forge. Paths are module-relative; every Go package is private under `internal/` except the executable packages under `cmd/`.

## Overview and dependency direction

```text
cmd/forge --------> config -----> runtime <----- gui <----- cmd/forge-app
     |                              |
     +--------> cli/event           +--> agent --> model --> provider/*
                                    +--> graph --> callbacks to agents/tools
                                    +--> tool.Registry --> tool/*
                                    +--> policy/authz --> execution --> sandbox
                                    +--> session/store --> SQLite
                                     +--> pack/connect/codeintel/hooks catalogs
                                     +--> planning --> project SQLite
                                     +--> knowledge --> derived project graph

event <----- agent, graph, runtime/tool bridge, sandbox bridge
store <----- runtime and graph; store does not import runtime
```

Dependency rules:

- `cmd/*` are composition entrypoints. Business behavior belongs in `internal/*`, not `main.go`.
- `internal/runtime` is the composition root and integration façade. Lower-level packages must not import it. `internal/gui` is the deliberate presentation-layer exception that calls the runtime façade.
- `agent`, `graph`, `tool`, `model`, `sandbox`, and `store` expose interfaces or callback types. Implementations depend on those abstractions; the abstractions do not depend on implementations.
- Providers implement `model.Model`; tools implement `tool.Tool`; graph nodes dispatch through `graph.Executor` callbacks. Registration happens in a composition root, never in `init()`.
- Declarative YAML may select behavior, but authorization, path containment, process limits, lifecycle transitions, event redaction, and checkpoint behavior remain Go-owned invariants.

## Entrypoints

| Entrypoint | Responsibility | Authoritative files | Tests |
| --- | --- | --- | --- |
| `cmd/forge` | Parses global flags and CLI commands, loads config/logging/runtime, selects GUI versus headless prompt/workflow execution, maps typed errors to exit codes, and prints help/effective config. | `cmd/forge/main.go` | `cmd/forge/main_test.go` |
| `cmd/forge-app` | Starts the desktop-only Gio application with a default workspace/session and coordinated shutdown. | `cmd/forge-app/main.go` | No package-local test; covered by builds and GUI/runtime tests. |

Both entrypoints call `config.Load`, `logging.Configure`, and `runtime.New`. Keep their cleanup order: stop work, close the runtime so reliable event persistence drains, then close logging.

## Package map

### Composition, execution, and presentation

| Package | Responsibility | Authoritative files | Test home |
| --- | --- | --- | --- |
| `internal/runtime` | Builds all registries/catalogs, opens persistence, registers providers/tools/sandboxes, bridges policy-authorized tool calls, runs agents/graphs, freezes repository context, and persists sanitized events. Lazy-opens the derived project graph. | `runtime.go`, `run.go`, `connect.go`, `repository_context.go`, `knowledge.go` | `runtime_test.go`, `idempotency_test.go`, `knowledge_test.go` |
| `internal/agent` | Agent definitions/registry, context budgeting, streamed model/tool turn loop, retries, observations, and session updates. | `agent.go`, `registry.go`, `runner.go`, `observation.go` | `runner_test.go`, `observation_test.go` |
| `internal/graph` | Workflow YAML model/parser, validation, readiness/routing, bounded parallel dispatch, deterministic state merge, nested graphs, events, and checkpoints. | `node.go`, `graph.go`, `yaml.go`, `validate.go`, `executor.go`, `state.go`, `edge.go`, `expr.go`, `output.go` | `executor_test.go`, `state_test.go`, `output_test.go` |
| `internal/gui` | Gio application state/rendering, sessions, event transcript, command catalog, pack views/workflows, provider connection UI, themes/layouts/status bar, and UI reload. | `app.go`, `run.go`, `commands.go`, `command_catalog.go`, `packs.go`, `session.go`, `transcript.go`, `reload_ui.go` | Co-located `*_test.go` files, especially `commands_test.go`, `command_catalog_test.go`, `packlogic_test.go`, `packs_planning_test.go`, `session_management_test.go`, and `transcript_test.go` |
| `internal/cli` | Renders runtime events for headless commands. | `print.go` | `print_test.go` |
| `internal/model` | Provider-neutral request/message/event types, minimal streaming model contract, optional capability interfaces, token estimates, fake model, and model registry. | `model.go`, `events.go`, `registry.go`, `fake.go` | `model_test.go` |
| `internal/event` | Event envelope/constants, process-local sequenced bus, filters, best-effort/reliable delivery, and persistence sanitization. | `event.go`, `bus.go`, `sanitize.go` | `bus_test.go`, `sanitize_test.go` |
| `internal/authz` | Carries and verifies human/agent principals in `context.Context`. | `authz.go` | `authz_test.go` |
| `internal/policy` | Evaluates tool allow/deny rules and workspace filesystem, command, network, and resource policy. | `policy.go`, `engine.go` | `engine_test.go` |
| `internal/execution` | Common host/sandbox runner API and conversion of runtime limits into sandbox execution specs. | `execution.go` | `execution_test.go` |
| `internal/sandbox` | Local and Docker-backed process execution, streaming process lifecycle, output bounds, cancellation, and sandbox registry/config factory. | `sandbox.go`, `local.go`, `container.go`, `process.go`, `output.go` | `local_test.go`, `container_test.go`, `output_test.go`, `registry_test.go` |

### Tools and providers

| Package | Responsibility | Authoritative files | Test home |
| --- | --- | --- | --- |
| `internal/tool` | `Tool` and restricted `Runtime` contracts, effect classification, JSON-schema helpers, wildcard resolution, execution, and registry. | `tool.go`, `registry.go` | `registry_test.go` |
| `internal/tool/files` | Workspace read/write/list/search tools, pagination/limits, atomic writes, hooks, and code-index invalidation. | `files.go` | `files_test.go` |
| `internal/tool/shell` | Policy/sandbox-mediated shell execution tool. | `exec.go` | `exec_test.go` |
| `internal/tool/git` | Git status and diff tools through the restricted tool runtime. | `git.go` | No package-local test. |
| `internal/tool/web` | Network-policy-aware search/fetch, redirects, destination validation, and text extraction. | `web.go`, `client.go`, `text.go` | `web_test.go` |
| `internal/tool/mcp` | Lazy MCP discovery/calls over HTTP or stdio with endpoint, DNS, redirect, size, and timeout controls. | `mcp.go` | `mcp_test.go` |
| `internal/tool/compose` | Delegation tools `agent.run` and `graph.run`, parameterized by runtime callbacks. | `compose.go` | Covered by runtime tests. |
| `internal/tool/lifecycle` | `lifecycle.*` adapters from tool JSON to the transactional `planning.API`; requires an authorized principal. | `lifecycle.go` | `lifecycle_test.go` |
| `internal/provider/openai` | OpenAI-compatible chat-completions transport, SSE decoding, tool calls, usage, structured output, and token-count request support. | `openai.go` | `openai_test.go` |
| `internal/provider/mtplx` | OpenAI-compatible wrapper adding MTPLX session/request headers, exact token counting, and truthful capability reporting. | `mtplx.go` | `mtplx_test.go` |
| `internal/connect` | Provider-plugin YAML catalog, authentication, endpoint validation, connection/secrets files, model discovery, and protocol registry that opens `model.Model` implementations. | `spec.go`, `catalog.go`, `auth.go`, `manager.go`, `proto.go`, `openai.go`, `mtplx.go`, `store.go` | `catalog_test.go`, `auth_test.go`, `discovery_test.go`, `openai_test.go` |

### Configuration, catalogs, project state, and support

| Package | Responsibility | Authoritative files | Test home |
| --- | --- | --- | --- |
| `internal/config` | Typed configuration, defaults, layered YAML/env loading, merge semantics, project trust filtering, unknown-field diagnostics, built-ins, and cross-reference/security validation. | `config.go`, `loader.go` | `loader_test.go`, `docs_test.go` |
| `internal/pack` | Pack install/load/conflict rules; agent/policy/skill/command/view/workflow registries; skill application; and atomic YAML list storage for file-backed views. | `spec.go`, `load.go`, `install.go`, `store.go` | `load_test.go`, `install_test.go`, `store_test.go` |
| `internal/planning` | Transactional project lifecycle authority: project interview, research, backlog, milestones, roadmap, phases/tasks, claims, evidence, verification, validation, transitions, reports, and next-action derivation. | `models.go`, `service.go`, `directive.go`, domain files, `migrations.go` | `service_test.go`, `lifecycle_test.go`, `milestone_control_test.go`, `project_reads_test.go` |
| `internal/knowledge` | Reconstructible derived project graph: nodes/triples, Path/Neighborhood observation, Rebuild from code and lifecycle adapters. Must not import runtime. Must not write claims or evidence. | `store.go`, `rebuild.go`, `query.go`, `extract_code.go`, `extract_life.go` | `store_test.go`, `extract_test.go`, `path_test.go`, `rebuild_test.go` |
| `internal/project` | `.forge` project marker creation, validation, and project path/write preconditions. | `project.go` | `project_test.go` |
| `internal/session` | Conversation/message/usage/history model plus a persistence-backed session manager. | `session.go`, `manager.go` | `session_test.go` |
| `internal/store` | Runtime `Store` boundary and in-memory/SQLite implementations for sessions, messages, runs, events, and graph checkpoints. | `store.go`, `memory.go`, `sqlite.go`, `migrations.go` | `store_test.go` |
| `internal/codeintel` | Language catalog, tree-sitter parsing, reconstructible SQLite source index, search/symbol/outline/map/context ranking, patch/diagnose/format tools, and tool registration. | `load.go`, `spec.go`, `parser.go`, `index.go`, `search.go`, `outline.go`, `rank.go`, `patch.go`, `diagnose.go`, `tools.go` | Co-located `index_test.go`, `outline_test.go`, `patch_test.go`, `runner_test.go`, `tools_test.go` |
| `internal/hooks` | Loads hook rules and runs format/diagnose/dirty/secrets hooks through an injected runner. | `hooks.go` | `hooks_test.go` |
| `internal/theme` | Embedded and overlay theme catalog with validation and source diagnostics. | `theme.go`, `load.go`, `validate.go` | `load_test.go` |
| `internal/layout` | Package name `uilayout`; embedded and overlay Gio layout trees with validation and diagnostics. | `layout.go`, `load.go`, `validate.go` | `load_test.go` |
| `internal/help` | Embedded, user, workspace, and pack help-topic catalog. | `help.go` | No package-local test. |
| `internal/setup` | Setup manager/recipe YAML catalog, workspace scanning, and installation commands through an injected runner. | `spec.go`, `load.go`, `scan.go`, `inventory.go`, `install.go` | `scan_test.go`, `install_test.go` |
| `internal/uiyaml` | Shared YAML diagnostics and layered status-bar model/validation. | `diagnostic.go`, `statusbar.go` | `statusbar_test.go` |
| `internal/logging` | Configures structured text/JSON logging, destinations, source/timestamps, and key redaction. | `logging.go` | `logging_test.go` |
| `internal/eval` | Provider-neutral evaluation result, comparison, and workflow scoring helpers. | `eval.go`, `workflow.go`, `compare.go` | `eval_test.go`, `workflow_test.go`, `compare_test.go`; corpus/fixtures live under `eval/` |
| `internal/fsx` | Atomic file writes, path/file validation, and bounded text clipping helpers. | `fsx.go`, `atomic.go` | `fsx_test.go` |
| `internal/ferr` | Typed Forge errors, wrapping/classification, retry metadata, and CLI exit-code mapping. | `ferr.go` | `ferr_test.go` |
| `internal/tpl` | Small `{{...}}` template expansion utility used by declarative UI/pack content. | `tpl.go` | `tpl_test.go` |
| `internal/need` | Detects required executables and supplies platform-specific install hints. | `need.go` | No package-local test. |
| `internal/id` | Cryptographically random short and long identifiers. | `id.go` | No package-local test. |
| `internal/buildinfo` | Linker-injected version, commit, and build-date formatting. | `buildinfo.go` | No package-local test. |

## Key interfaces and extension points

| Contract | File | Implementations/assembly |
| --- | --- | --- |
| `model.Model` plus optional `CapabilityReporter`, `TokenCounter`, `Embedder`, `Reranker` | `internal/model/model.go` | Provider packages implement them; `runtime.loadModels` and `connect.Protocol.Open` register selected models. Optional capabilities must report executable behavior, not provider-name assumptions. |
| `connect.Protocol` | `internal/connect/proto.go` | `connect.OpenAI` and `connect.MTPLX`; `connect.NewRegistry` is the registration point. |
| `tool.Tool`, `tool.Runtime`, `tool.ProcessRuntime` | `internal/tool/tool.go` | Tool families implement `Tool`; `runtime.New` registers them; `runtime.toolRuntime` supplies policy-checked path/network/command/sandbox operations. |
| `agent.Executor` | `internal/agent/runner.go` | `runtime.toolBridge` exposes only resolved/advertised tools and routes every execution through policy and lifecycle checks. |
| `graph.AgentRunner`, `ToolRunner`, `GraphLoader` | `internal/graph/executor.go` | Runtime callbacks decouple graph scheduling from agents, tools, and workflow lookup. |
| `sandbox.Sandbox` | `internal/sandbox/sandbox.go` | `Local` and `Container`; `sandbox.FromConfig` selects and runtime registers them. |
| `execution.Runner`/`Starter` | `internal/execution/execution.go` | Host and bounded sandbox runners; catalogs accept these interfaces for tests and command mediation. |
| `store.Store` | `internal/store/store.go` | `Memory` and `SQLite`; graph/session/runtime code depends on the interface. |
| `planning.API` and `DirectiveEngine` | `internal/planning/models.go` | `planning.Service`; lifecycle tools and GUI planning views share this authority. |

## Persistence boundaries

Do not move data between these stores casually; they have different ownership and recovery rules.

| Boundary | Data and authority | Authoritative files | Rule |
| --- | --- | --- | --- |
| Runtime store (`store.path`, default `~/.forge/forge.db`) | Sessions/messages, agent and graph runs, sanitized non-delta events, checkpoints. | `internal/store/store.go`, `sqlite.go`, `migrations.go`; opened by `internal/runtime/runtime.go` | Durable user/runtime history. Both `Memory` and `SQLite` must satisfy `Store`. |
| Project lifecycle store (`<workspace>/.forge/workflow.db`) | Project definition, backlog, milestone/roadmap/phase/task state, claims, evidence, verification, validation, transition journal, UAT. | `internal/planning/*.go`, especially `service.go` and `migrations.go`; opened lazily by `Runtime.planningService` | Sole lifecycle authority. Do not mirror authoritative lifecycle state into pack/list YAML or the runtime store. |
| Code-intelligence index (`<user-cache>/forge/codeintel/<hash>.db` by default) | Source text, hashes, definitions, references, FTS data, generation state. | `internal/codeintel/index.go` | Reconstructible cache, not business state. Deletion/rebuild is valid; its `PRAGMA user_version` scheme is separate from store migrations. |
| Project graph store (`<workspace>/.forge/knowledge.db`) | Derived nodes and triples for code definitions plus lifecycle relationships. Labels and ids only. | `internal/knowledge/store.go`, `rebuild.go`; opened lazily by `Runtime.knowledgeStore` | Derived index. Runtime opens knowledge; knowledge reads adapters and never imports runtime. Must not write claims or evidence. Deletion is safe because Rebuild is legal. |
| Connection files (`~/.forge/connections.yaml`, `~/.forge/secrets.yaml`) | Active provider/model metadata and plaintext secret values. | `internal/connect/store.go` | Atomic mode-`0600` YAML files, not either SQLite database. |
| Workspace/user catalogs | Config, agents, policies, providers, themes, layouts, help, hooks, setup, packs, and file-backed pack views. | Respective loaders plus `docs/reference/file-locations.md` | Declarative inputs. Pack `ListDoc` files are UI data, not lifecycle authority. |

Runtime event persistence is asynchronous but reliable within process shutdown: `runtime.New` subscribes with backpressure, `persistEvents` drops model text/reasoning deltas, sanitizes every other event, and `Runtime.Close` drains before closing the store.

## Catalog extension points

| Catalog | Add data at | Loader/shape | Coupled validation/docs |
| --- | --- | --- | --- |
| Provider connection plugin | `internal/connect/bundled/*.yaml`, `~/.forge/providers/`, `providers/`, or `.forge/providers/` | `internal/connect/spec.go`, `catalog.go`; protocol names resolve through `connect.Registry` | `docs/schemas/provider-v1.schema.yaml`, `internal/connect/catalog_test.go` |
| Pack | Installed `~/.forge/packs/<id>/`; repository `packs/<id>/` is stock source | `internal/pack/spec.go`, `load.go`, `install.go` | `docs/packs/specification.md`, `docs/schemas/pack-v1.schema.yaml`, `internal/pack/*_test.go` |
| Theme/layout/help/status bar | Embedded `bundled/` plus user/workspace paths documented in file locations | `internal/theme`, `internal/layout`, `internal/help`, `internal/uiyaml` | Matching schema under `docs/schemas/`; loader/GUI reload tests |
| Code-intelligence language/hook | `internal/codeintel/bundled/default.yaml`, `~/.forge/codeintel.yaml`, trusted `.forge/codeintel.yaml`, and hooks files | `internal/codeintel/load.go`, `internal/hooks/hooks.go` | `docs/schemas/codeintel-v1.schema.yaml`, `hooks-v1.schema.yaml`, `docs/code-intelligence.md` |
| Setup manager/recipe | Embedded `packs/setup` plus discovery hints in `~/.forge/setup/recipes` and `.forge/setup/recipes` | `internal/setup/spec.go`, `load.go` | `docs/schemas/setup-recipe-v1.schema.yaml`, setup tests |

Workspace provider plugins cannot override an existing provider or use command authentication; user-level provider overlays can. Project code-intelligence command configuration is ignored unless `security.trust_project_commands` was enabled by user config.

## Tracing common flows

### Prompt

`cmd/forge.cmdPrompt` -> `runtime.Prompt` -> `runtime.runResolvedAgent` -> `agent.Run` -> `model.Model.Stream`. Requested tool calls return through `runtime.toolBridge`, then policy/lifecycle authorization, `tool.Registry`, and a restricted `tool.Runtime`. Events fan out to CLI/GUI and the runtime persistence subscriber.

### Workflow

`cmd/forge.cmdRun` or a pack workflow command -> `runtime.RunGraphFile` -> `graph.LoadFile` -> `graph.Executor.Run`. The executor calls runtime-supplied agent/tool/subgraph callbacks, merges completed-node output deterministically, and writes pre/post-node checkpoints through `store.Store`.

## Tests and verification

- Unit and package integration tests live beside implementation as `*_test.go`.
- Cross-package composition tests concentrate in `internal/runtime/runtime_test.go` and `internal/gui/*_test.go`.
- Persistence compatibility fixtures are embedded in `internal/store/store_test.go` and `internal/planning/*_test.go`.
- Pack fixtures are created in `internal/pack/load_test.go`; stock pack behavior is also checked there.
- The default full gate is `make all`: formatting/module/vet checks, deployment checks, all Go tests, both builds, and CLI smoke tests. Use `make race` for race-sensitive concurrency changes.

## Change recipes

Each recipe lists the minimum authoritative edit set. Add narrower tests where the behavior is implemented, then run the stated command from the repository root.

### Add a provider

Choose the smallest path:

1. **OpenAI-compatible catalog entry only:** add `internal/connect/bundled/<id>.yaml` for a shipped choice, or `providers/<id>.yaml` for a workspace plugin. Follow `connect.Spec` in `internal/connect/spec.go`; use an already registered `protocol` (`openai` or `mtplx`). Add catalog behavior to `internal/connect/catalog_test.go` and update `docs/schemas/provider-v1.schema.yaml` if the shape changes.
2. **New wire protocol/model implementation:** create `internal/provider/<name>/` implementing `model.Model` and only the optional interfaces it actually supports. Add a `connect.Protocol` adapter, register it in `connect.NewRegistry` (`internal/connect/proto.go`), and test both transport and connection/model discovery.
3. If main config must select the implementation directly, extend `runtime.loadModels` in `internal/runtime/runtime.go`, provider validation/default behavior in `internal/config`, and the `runtimeProvider` definition in `docs/schemas/forge-config-v1.schema.yaml`. Update `config/example.yaml` and `docs/configuration/overview.md` when user-visible.

**Invariants:** validate credentialed endpoints before network use; credentials require HTTPS; stream termination/errors must become model events/errors; preserve request/session IDs and cancellation; optional capability flags must be truthful; registration remains explicit.

**Verify:**

```bash
go test ./internal/provider/... ./internal/connect ./internal/runtime ./internal/config
```

### Add a tool

1. Implement `tool.Tool` in the appropriate `internal/tool/<family>/` package. Define a stable dotted name, description, object schema, typed decode, and execution through `tool.Runtime`; do not call host filesystem/network/process APIs when a policy-aware runtime method exists.
2. Add a `Register(*tool.Registry)` function and register the tool in `runtime.New` (`internal/runtime/runtime.go`) with an explicit `tool.Effect`. `Registry.Register` defaults to mutation, so use `RegisterEffect` for read-only, command, network, delegation, or lifecycle behavior.
3. Add package tests with a fake runtime. Add runtime tests when authorization, principals, events, hooks, or sandbox execution are involved.
4. If agents should expose it by default, update `ensureBuiltins` and `commandCapable` in `internal/config/loader.go`, relevant policies/pack agents, and configuration/tool documentation.

**Invariants:** advertisement and policy authorization are both required; lifecycle-gated mutations/commands require the correct planning action; tool input is untrusted; cancellation and output limits must propagate; tool effects drive authorization and parallel scheduling behavior.

**Verify:**

```bash
go test ./internal/tool/... ./internal/runtime ./internal/config
```

### Add an event

1. Add the stable string constant in `internal/event/event.go`.
2. Publish with `event.New`/`NewChild`; use `event.ToConversation` for graph child-session output that must appear in the parent transcript. Keep secrets/raw commands/tool arguments out of payloads; use sizes and hashes where existing events do.
3. Update consumers only if the event is user-visible: `internal/cli/print.go`, GUI transcript/inspector/command switches, or filters. Event persistence is automatic except for the two exact delta types excluded in `runtime.persistEvents`.
4. Test the publisher payload/identity and any consumer rendering. Update `docs/operations/events.md`.

**Invariants:** bus sequence is process-local; payloads are operational data, not a versioned API; reliable persistence backpressures; best-effort UI/CLI subscribers may drop; sanitize before persistence; text/reasoning deltas remain live-only.

**Verify:**

```bash
go test ./internal/event ./internal/agent ./internal/graph ./internal/runtime ./internal/cli ./internal/gui
```

### Add a graph node type

1. Add the type constant and any runtime fields to `internal/graph/node.go`.
2. Mirror YAML fields in `yamlNode` and copy them in `Parse` (`internal/graph/yaml.go`).
3. Add required-field/reference/timeout validation in `internal/graph/validate.go` and execution in `effectiveNodeType`, `dispatchNode`, event metadata, and checkpoint safety checks in `internal/graph/executor.go`.
4. Extend `docs/schemas/workflow-v1.schema.yaml`, `docs/workflows/specification.md`, parser/validation/dispatch tests in `internal/graph/executor_test.go`, and runtime tests if new callbacks or authority are needed.

**Invariants:** `START`/`END` stay reserved; execution obeys context cancellation, run/node limits, depth, timeout, and `MaxParallel`; state merges and post-node commits remain deterministic; successful effects must not outrun durable completion checkpoints; persisted `parallel` children cannot gain uncheckpointed side effects.

**Verify:**

```bash
go test ./internal/graph ./internal/runtime
```

### Add a pack YAML command kind

This recipe applies to `kind:` in `packs/*/commands/*.yaml`.

1. Add a `Kind...` constant and required `Command` fields/tags in `internal/pack/spec.go`.
2. Keep loading/normalization in `internal/pack/load.go`; add a fixture to `internal/pack/load_test.go` proving defaults, IDs, and conflicts.
3. Add dispatch behavior to `internal/gui/packs.go:dispatchPackCommand`. Review `internal/gui/command_catalog.go` for busy-state, argument, and mutation classification coupling, then add GUI command/pack tests.
4. Document the kind and fields in `docs/packs/specification.md`. If a dedicated schema is introduced or affected, update it under `docs/schemas/` and keep `internal/config/docs_test.go` passing.

**Invariants:** slash names normalize to lowercase with `/`; first command collision wins; unknown/unhandled kinds fail visibly rather than silently mutating; file-backed view paths remain workspace-contained; lifecycle-backed actions go through `planning.Service`, not direct YAML writes.

**Verify:**

```bash
go test ./internal/pack ./internal/gui
```

### Add a config field and schema entry

1. Add the typed field and YAML tag in `internal/config/config.go`; set its built-in value in `Defaults` when optional.
2. Add overlay behavior in `merge` (`internal/config/loader.go`). If zero, `false`, or an empty collection is meaningful, use a pointer or an explicit “configured” marker like context limits/agent temperature so layering does not erase intent.
3. Add validation/default repair in `Validate`/`ensureBuiltins`. Decide explicitly whether untrusted project config may set it: add it to the reconstructed `safe` overlay only when safe; otherwise leave it denied by default and add a diagnostic when needed.
4. Wire the consumer, update `docs/schemas/forge-config-v1.schema.yaml`, `config/example.yaml` when illustrative, and `docs/configuration/overview.md`. Add loader tests for precedence, invalid values, unknown fields, and project trust. Sensitive field names are reflectively redacted by `cmd/forge`, but add a CLI test for unusual secret shapes.

**Invariants:** later accepted layers override earlier ones; project config cannot grant itself trust or introduce host paths/credentials/execution; strict mode fails diagnostics; defaults must survive absent overlays; `config effective` must not leak credentials.

**Verify:**

```bash
go test ./internal/config ./cmd/forge ./internal/runtime && go test ./...
```

### Add a SQLite migration

First choose the owning database.

1. **Runtime history:** append a new monotonically increasing `sqliteMigration` to `sqliteMigrations` in `internal/store/migrations.go`. Put all DDL/data repair in its transaction. Update `internal/store/sqlite.go`, `store.Store`, and `memory.go` only if the public persistence contract changes.
2. Add migration tests to `internal/store/store_test.go`: seed the previous schema/data, open and verify preservation/new shape, reopen to prove idempotence, and retain future-version rejection. Update `docs/operations/persistence.md` for user-visible data or operational changes.
3. **Project lifecycle authority instead:** append to `migrations` in `internal/planning/migrations.go` and test through `planning.Open`/service behavior. Do not put lifecycle tables in the runtime store.
4. **Code index:** do not use either migration list. It is reconstructible and owns `indexSchemaVersion`/`PRAGMA user_version` in `internal/codeintel/index.go`; design an explicit rebuild or compatibility path there.

**Invariants:** never edit, remove, reuse, or reorder an applied version; startup migrations are transactional; older user data survives; newer unsupported schemas fail closed; foreign keys, WAL, busy timeout, and file permissions remain enforced.

**Verify runtime-store migration:**

```bash
go test ./internal/store
```

**Verify planning-store migration:**

```bash
go test ./internal/planning ./internal/tool/lifecycle ./internal/gui
```

## Final gate

After a cross-cutting change passes its focused recipe, run:

```bash
make all
```
