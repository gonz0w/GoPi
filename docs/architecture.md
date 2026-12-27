# Architecture

## Boundary

See [Codevium ownership](codevium-console.md) for the target architecture.
The local lifecycle below applies only to standalone Prime Directive.

**Current behavior:** Forge is a single Go process. `cmd/forge` loads layered
configuration, constructs `internal/runtime.Runtime`, and invokes the GUI,
agent runner, or workflow executor. `cmd/forge-app` uses the same GUI package.

The user-facing behavior layer is YAML:

- Forge configuration selects models, agents, policies, sandboxes, storage,
  and UI preferences.
- Standalone YAML defines agents, policies, graph workflows, packs, provider
  plugins, themes, layouts, status bars, hooks, code intelligence, and setup
  recipes.
- Pack YAML contributes prompts, commands, views, workflows, agents, and
  policies.

The trusted implementation layer remains Go:

- Model streaming and retries
- Tool registration and invocation
- Policy evaluation and workspace path checks
- Sandbox process construction and cancellation
- Workflow readiness, routing, parallel scheduling, state merge, and checkpoint
  recovery
- Event sequencing, redaction, and persistence
- SQLite transactions and session retention
- UI focus, animation, validation, responsive behavior, and session actions
- Prime Directive transitions, actor-bound claims, evidence, review state, and
  validation integrity

**Hardening contract:** YAML can configure choices and declarative data. YAML
must not redefine policy evaluation algorithms, path containment, process
isolation, checkpoint integrity, event redaction, or concurrency controls.
Changes to those invariants require reviewed Go changes and tests.

## Runtime Assembly

`runtime.New` performs these major steps:

1. Open the SQLite store.
2. Install managed stock packs found beside the executable, excluding sources
   inside the active workspace, into `~/.forge/packs`. Then load that user pack
   directory and fill absent agents and policies. Source-checkout builds do not
   automatically deploy the repository's root `packs/` directory.
3. Register configured models and initialize provider connections.
4. Open the reconstructible workspace code index and register agents, tools,
   sandboxes, code intelligence, lazy MCP proxies, and hooks.
5. Construct the graph executor with graph parallelism and depth limits.
6. Subscribe a background consumer that persists non-delta events.

Agents run a turn loop against a selected model. Tool calls pass through
`policy.Engine` and then the tool registry. Commands run through the selected
local or container sandbox. Prime Directive calls also pass lifecycle gates
derived by `planning.DirectiveEngine` from persisted project state and actor
identity. Security policy authorization and lifecycle authorization are
independent requirements. Workflows dispatch agent, tool, router, join,
parallel, and subgraph nodes and merge their outputs into graph state.

The GUI and headless printer consume the same in-process event bus. SQLite
stores sessions, messages, runs, selected events, and graph checkpoints.
Initialized projects also use `.forge/workflow.db` as the sole Prime Directive
authority for project definition, backlog batches, milestones, roadmaps, phases,
tasks, claims, evidence, review transitions, validation, and legacy UAT.

The code index stores tree-sitter definitions/references and FTS5 source text.
Repository maps are ranked through a deterministic reference graph. Graph child
sessions persist one task-personalized repository snapshot and reuse it as a
stable model prefix across turns.

Provider-neutral optional interfaces expose exact token counting, embeddings,
and reranking without expanding the minimal streaming model contract. A
capability is executable only when the selected model implements its interface.
Provider names are not behavior switches.

## Trust Zones

- User and explicit configuration and installed user pack YAML are trusted local
  input, not sandboxed code. Project configuration is untrusted and
  allowlist-filtered unless user configuration enables
  `security.trust_project_commands`.
- Model output is untrusted. A model can request only tools exposed by its agent.
  Each request is evaluated again by policy.
- Provider plugins can run configured authentication commands with the Forge
  process user's privileges.
- Hooks and setup installation commands also execute host commands.
- The built-in `trusted-local` sandbox is a local process runner, not an
  isolation boundary. A `container` sandbox delegates isolation to Docker
  configuration.

**Limitation:** Theme, layout, and status-bar loaders retain bundled defaults and
surface source-aware diagnostics for invalid custom files. Some other optional
catalog loaders still continue without presenting a complete configuration
diagnostic.

## System Overview

Forge is a modular, in-process Go application.
It accepts CLI arguments, Gio UI actions, prompts, and declarative YAML.
It then produces streamed model output, tool and workflow results, workspace
changes, and persisted execution state.
The entry points assemble a shared `runtime.Runtime`.
That runtime coordinates registries, agent turn loops, graph execution,
authorization, sandboxed command execution, an event bus, and SQLite-backed
stores.
The architecture combines a central orchestration layer with event-driven
presentation and persistence.
The GUI and headless CLI observe the same execution events without separate
backend services.

## Component Diagram

Arrows show the direction of calls or emitted data.

```text
[cmd/forge, cmd/forge-app] -> [config.Load] -> [runtime.Runtime]
                                                  |       |
                                                  v       v
                                         [graph.Executor] [agent.Run] -> [model.Model/providers]
                                                  |       |
                                                  +---+---+
                                                      v
                                      [policy + lifecycle authorization]
                                                      |
                                                      v
                                          [tool.Registry + sandboxes]

[graph.Executor, agent.Run, tools] -> [event.Bus] -> [GUI, CLI printer, SQLite persistence]
```

## Data Flow

1. `cmd/forge` or `cmd/forge-app` loads defaults and layered YAML through
   `config.Load`, then passes the validated configuration to `runtime.New`.
   Runtime construction opens the main store, loads packs and providers, builds
   registries, opens the code index, and starts the reliable event-persistence
   subscriber.
2. For a prompt, `Runtime.Prompt` appends and saves the user message, resolves
   the selected agent, model, skills, and allowed tool set, records an agent run,
   and enters `agent.Run`.
3. The agent loop budgets conversation and repository context, streams a
   `model.Request`, publishes model events, and saves the assistant response. If
   the response contains tool calls, only advertised tools proceed. Policy and,
   when applicable, Prime Directive lifecycle authorization run before the tool
   registry dispatches them. Commands are delegated to the agent's selected
   local or container sandbox. Tool observations return to the next model
   turn.
4. For a workflow, `Runtime.RunGraphFile` loads and identifies the YAML graph.
   `graph.Executor` validates it, finds ready nodes, runs independent nodes up to
   the configured parallel limit, merges node output into graph state, and saves
   checkpoints. Resume reloads the stored run and checkpoint only after
   confirming that the workflow identity has not changed.
5. Agents, graph nodes, tools, policies, and sandboxes publish sequenced events
   to `event.Bus`. The GUI applies a reliable session-filtered stream. Headless
   commands render the same stream through `cli.PrintEvents`. A background
   subscriber sanitizes and persists non-delta events. Sessions, run status, and
   checkpoints are saved directly through `store.Store`.

## Key Abstractions

- `config.Load` (`internal/config/loader.go`) merges defaults, user and project
  files, sidecar agents and policies, environment defaults, and CLI overrides
  into a validated `config.Config`.
- `runtime.Runtime` (`internal/runtime/runtime.go`) is the composition root and
  façade for sessions, prompts, agents, tools, graphs, events, stores, packs,
  code intelligence, hooks, connections, and planning.
- `agent.Agent` and `agent.Run` (`internal/agent/agent.go`,
  `internal/agent/runner.go`) define configured agent behavior and implement the
  bounded model/tool turn loop, retry handling, context budgeting, and session
  updates.
- `model.Model` (`internal/model/model.go`) is the minimal provider-neutral
  streaming contract. Optional interfaces add capability reporting, exact token
  counting, embeddings, and reranking.
- `tool.Tool`, `tool.Runtime`, and `tool.Registry` (`internal/tool/tool.go`,
  `internal/tool/registry.go`) define tool metadata and execution, expose only
  authorized runtime operations, and resolve configured tool patterns.
- `policy.Engine` (`internal/policy/policy.go`, `internal/policy/engine.go`)
  evaluates tool allow/deny rules and enforces filesystem, command, and network
  restrictions relative to the workspace.
- `graph.Graph` and `graph.Executor` (`internal/graph/graph.go`,
  `internal/graph/executor.go`) represent declarative workflows and execute
  routed, parallel, nested, and checkpointed nodes over shared state.
- `event.Bus` (`internal/event/bus.go`) assigns global event sequence numbers and
  supports filtered best-effort or reliable subscriptions for presentation and
  persistence.
- `store.Store` (`internal/store/store.go`) separates session, run, event, and
  checkpoint persistence from its SQLite and in-memory implementations.
- `planning.API` and `planning.DirectiveEngine` (`internal/planning/models.go`),
  implemented by `planning.Service` (`internal/planning/service.go`), form the
  transactional Prime Directive lifecycle authority and derive the next legal
  action for an actor.

## Directory Structure Rationale

The repository separates compiled orchestration from declarative behavior and
platform packaging. Go implementation packages are kept under `internal/` so
they are private to the module. User-editable catalogs remain visible at
the repository root.

```text
cmd/          Executable entry points for the combined CLI/GUI and app bundle.
internal/     Private Go packages for runtime, agents, graphs, tools, policy,
              storage, providers, code intelligence, planning, and UI.
agents/       Standalone YAML agent definitions.
policies/     Standalone YAML security policy definitions.
workflows/    Runnable YAML graph workflows.
packs/        Bundled feature packs and their prompts, commands, workflows,
              agents, policies, help, and setup content.
config/       Example top-level Forge configuration.
providers/    Provider-plugin catalog location and guidance.
themes/       User-facing theme catalog location.
layouts/      User-facing GUI layout catalog location.
app/          macOS bundle metadata and Android packaging guidance.
eval/         Evaluation corpus, fixtures, test data, and evaluation guidance.
docs/         Architecture, operations, schemas, security, and user reference.
scripts/      Smoke and deployment verification scripts.
.github/      Repository automation, including the CI workflow.
dist/         Built `forge` and `forge-app` distribution artifacts.
```
