## Start here

Read [project policy](PROJECT.md) and the selected work item before edits.
Use [the Codevium guide](docs/guides/codevium.md) for an assigned Codevium task or client work.
Keep credentials outside the model. Treat proposals as unverified until Codevium records acceptance.

## Project

**Forge**

Forge is a local Go AI agent harness for software engineers who run small models on 128GB unified-memory machines (Mac M5 Max class). It is a polyglot coding system: conversational agents, policy-gated tools, YAML workflows, and Prime Directive — a project-local delivery team that architects, implements, tests, and ships software without a hosted backend.

Use the [GitHub work profile](.agent-temper/profiles/github.md) and the selected issue. Read all comments before implementation.

**Core Value:** Every agent turn is packed from a project graph of code + Prime Directive lifecycle — not dumped docs — so small local models can research, plan, loop, and verify without drowning in context.

### Constraints

- **Language**: Go 1.26.12+ for all executable behavior — the language of choice; do not add a second app language
- **Config**: YAML catalogs for agents, policies, workflows, packs, providers, themes, layouts — extensibility without Go changes
- **Simplicity**: New knobs only if they earn their complexity; prefer fewer, sharper extension points
- **Lifecycle authority**: `.forge/workflow.db` is the sole Prime Directive SoT; runtime history stays in `~/.forge/forge.db`
- **Inference**: MTPLX (dialect `mtplx`) on macOS; models swap often — do not hard-code a model identity into workflow logic
- **Hardware**: Target 128GB unified memory (Mac M5 Max class); use local models first. Frontier inference requires explicit data and cost authority
- **Autonomy**: After the interview, proceed within policy and budget
- **Safety**: Policy, sandbox, path containment, checkpoints, and redaction stay in Go
- **Platform**: macOS and Linux CLI + Gio GUI; Android/Windows/web/hosted out of preview scope
- **Graph corpus**: Code + lifecycle together — repo structure/symbols plus Prime Directive intent, specs, plans, claims, evidence, decisions
- **Product language**: Do not use `gsd-` prefixes or mention GSD in Forge product surfaces (commands, packs, docs, YAML). GSD repos are reference only. User commands stay standard (`/plan`, `/execute`, `/ship`, `/go`, `/project`, etc.)

## Read the relevant policy before editing

This file indexes contributor rules. Follow the workflow below and load the applicable sections of the existing sources before changing an affected area; these sources retain their detailed instructions. Keep the source documents current instead of regenerating their full bodies into this file. Do not introduce a new policy framework.

- [Issues](https://github.com/gonz0w/GoPi/issues) and [milestones](https://github.com/gonz0w/GoPi/milestones) own live work.
- [Stack and supported platform/configuration rules](docs/development/STACK.md): read the applicable languages, runtime, frameworks, dependencies, configuration and platform sections before choosing a dependency, provider, toolchain, runtime path or changing platform support.
- [Coding conventions](docs/development/CONVENTIONS.md): follow the applicable naming, style, import, errors, logs, comments, function and module rules when changing code or documentation.
- [Architecture and anti-patterns](docs/development/ARCHITECTURE.md): consult the affected component, layer, data flow, abstraction, entry point, architectural constraints and anti-patterns before boundary, persistence, concurrency, trust, provider, graph or runtime changes.
- [Contribution and verification procedure](CONTRIBUTING.md) and [security policy](SECURITY.md): use applicable checks and security review triggers; use [SPEC.md](SPEC.md), the relevant guide and versioned `docs/schemas/` for behavior/contract changes.

## Durable implementation and safety guardrails

- Go source is authoritative for runtime and safety behavior. YAML supplies declarative catalogs; it cannot redefine policy evaluation, path containment, sanitization, checkpoints, process isolation, scheduling, concurrency or authorization.
- One local process, with CLI and Gio GUI observing the same event bus; `runtime.New` is the composition root. Lower packages do not import `runtime`; no `init()` implementation registration or second application language.
- Both security and lifecycle authorization must pass when lifecycle-gated. Model output and project config are untrusted. Every tool call is re-checked by policy before dispatch; deny rules win, empty allow lists grant nothing; canonical path checks include nonexistent paths. Tool implementations use the restricted `tool.Runtime`, not host filesystem, network or `os/exec` directly.
- Untrusted project config cannot enable `security.trust_project_commands`, interpolate secrets into protected definitions, or set providers, models, MCP servers, store/log/index paths or security flags. `trusted-local` is a process runner, not an isolation boundary.
- Sanitize persisted events and redact secrets, raw command arguments and unsanitized provider output. Secrets, logs, SQLite and user config: directories `0o700`, files `0o600`; ordinary fixtures: directories `0o755`, files `0o644`.
- `.forge/workflow.db` alone owns lifecycle state; do not mirror it into pack YAML/views or `~/.forge/forge.db`. Do not edit applied SQLite migrations, switch behavior by provider name, or put effectful children inside a persisted parallel node. Keep provider-neutral streaming and capability interfaces; preserve graph/checkpoint and session ownership.
- Use `gofmt` and the Makefile's existing checks; `make check` and `make test` are required for Go or YAML behavior changes, with additional race/build/smoke checks as applicable in CONTRIBUTING.md. Do not add a second formatter. Use Go tests for YAML-facing changes and update the corresponding schema, docs and tests together.
- Technical prose: write human docs, skills, agent prompts, tool descriptions, help bodies, and system prompts with `packs/prime-directive/skills/technical-prose.yaml`. Human docs use human mode. Skills, agent prompts, tool descriptions, and system prompts use agent mode. Do not change meaning. Do not add claims. Keep product names, paths, flags, URLs, versions, hashes, licenses, quoted errors, and fenced or inline code byte-for-byte.
