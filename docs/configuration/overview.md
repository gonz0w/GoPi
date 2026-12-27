# Configuration Overview

## Main Config

Forge config is YAML with these top-level sections:

| Section | Purpose |
| --- | --- |
| `version` | Main configuration format version; currently `1` |
| `config` | Validation, extension-error, and missing-environment behavior |
| `runtime` | Workspace, graph limits, context budget, and model retry settings |
| `providers` | Runtime provider credentials and endpoints |
| `models` | Named model profiles referring to `providers` |
| `agents` | Named agent definitions |
| `policies` | Named tool, filesystem, command, network, and resource policies |
| `sandboxes` | Named local or Docker-backed command runners |
| `store` | SQLite database path |
| `log` | Structured logging level, format, destination, source, timestamps, and redaction keys |
| `ui` | Theme and layout selection |
| `sessions` | Session retention and input-history limits |
| `security` | Explicit trust for project-provided executable configuration |
| `tools` | User-facing limits and exclusions for built-in tool families |

See [the version 1 schema](../schemas/forge-config-v1.schema.yaml) and
`config/example.yaml` for the complete shape.

## Defaults

**Current behavior:** Runtime defaults include graph parallelism `8`, graph
depth `5`, context maximum `64000`, context reserve `8000`, three model
attempts, a two-minute model stream inactivity timeout, and tool parallelism
`4`. If absent, Forge creates:

- `default` agent with up to 32 turns
- `developer` policy with common file, Git, shell, composition, and pack tools
- `trusted-local` local sandbox

The workspace defaults to the process working directory. The store defaults to
`~/.forge/forge.db`.

If no providers are configured, `OPENAI_API_KEY` or `OPENAI_BASE_URL` creates an
`openai` provider and a `default` model. `OPENAI_MODEL` selects the model ID and
defaults to `gpt-4o-mini`.

## Environment Interpolation

Main config and agent/policy sidecars replace `${NAME}` with the process value.
`${NAME:-default}` supplies a default and `${NAME:?message}` makes a variable
required. Bare missing variables follow `config.missing_env`: `empty`, `error`,
or `preserve`. Other YAML catalog families do not perform interpolation.

## Effective and Reserved Fields

- `runtime.graph.max_parallel_nodes`, `max_depth`, `max_node_executions`, and
  `timeout` are enforced by the graph executor. The default whole-run bounds
  are 256 node executions and one hour, including nested graphs.
- `runtime.context` controls message compaction estimates. Forge starts
  deterministic compaction at 90% of the configured input budget, before the
  hard limit, keeps tool exchanges atomic, and, when budget permits, anchors
  retained work with the newest omitted user request.
- Model retry strategy, initial delay, maximum delay, stream inactivity timeout,
  and jitter are enforced. Inactive streams are canceled before retry so local
  inference capacity is released.
- Agent and tool timeouts use Go duration syntax; invalid values fail validation.
- Agent `max_tokens`, `temperature`, `max_turns`, tools, skills, policy, and
  sandbox are active.
- Agents exposing tools must name a policy, and each exposed tool pattern must
  be covered by that policy's allow list. Agents that can cause command
  execution must also name a sandbox explicitly; there is no registry fallback.
- `runtime.max_tool_parallelism` bounds concurrent tool calls while preserving
  tool-result order.
- Policy runtime, memory, CPU, and default network values flow into sandbox
  execution. Docker enforces memory, CPU, and network; local execution only
  enforces timeout and output bounds.
- A sandbox-specific `workspace` is stored on the configured sandbox, but
  current runtime tool execution supplies `runtime.workspace` as its working
  directory, so the sandbox-specific value is not honored on that path.
- File reads support zero-based `offset` and line `limit` pagination. Truncated
  results include arguments for the next call instead of silently clipping.
- File read/search byte limits, match limits, and excluded trees are configured
  under `tools.files`.
- `tools.codeintel` controls the persistent index, optional database path,
  maximum indexed file size, and frozen child-session context budget.
- `tools.mcp` names lazy HTTP or stdio MCP servers, bounds discovery results,
  and sets a per-operation timeout. See [Model Context Protocol](../mcp.md).
- Provider `dialect` selects explicit OpenAI-compatible behavior. `openai`,
  `ollama`, `omlx`, and `vllm` use the generic transport; `mtplx` additionally
  enables exact token counting, stable session/request headers, structured
  output, and cache telemetry. Embedding and reranking flags remain disabled
  until the selected implementation exposes executable provider-neutral
  interfaces.
- MTPLX prefix caching, MTP, speculative decoding, KV quantization, draft
  models, and hierarchical cache are server deployment settings, not Forge
  provider or model request settings. See [MTPLX Server
  Tuning](../operations/mtplx-tuning.md).
- Unknown fields warn by default and fail in `strict` mode. Malformed discovered
  main configuration fails instead of disappearing silently.
- Custom themes and layouts are loaded from `~/.forge`, workspace, and
  workspace `.forge` directories. Invalid files are skipped with diagnostics.
  `/reload-ui` refreshes themes, layouts, and status-bar overlays without a
  restart while retaining the last valid active surface.

## Secrets

Prefer environment interpolation or `/connect` over committing `api_key`.
`/connect` stores connection metadata in `~/.forge/connections.yaml` and secrets
in `~/.forge/secrets.yaml`, both written with mode `0600` on Unix-like systems.
This is file permission protection, not encryption.

## Environment Variables

Forge does not load `.env` files. Variables must already be present in the
process environment. Fixed runtime variables and interpolation are handled as
follows:

| Variable | Required | Default | Description |
| --- | --- | --- | --- |
| `OPENAI_API_KEY` | No | Unset | When `providers` is empty, a non-empty key creates the `openai` provider and `default` model. |
| `OPENAI_BASE_URL` | No | `https://api.openai.com/v1` when automatic OpenAI configuration is activated | A non-empty value also activates automatic OpenAI configuration when `providers` is empty. |
| `OPENAI_MODEL` | No | `gpt-4o-mini` | Model ID used only when Forge creates the automatic `default` model. |
| Any name referenced as `${NAME}` | Depends on the expression and `config.missing_env` | None | Makes that process variable available to interpolated YAML. `${NAME:-value}` supplies a fallback and `${NAME:?message}` fails configuration loading when the variable is unset. An explicitly set empty value counts as set. |
| `HOME` (or the platform user-home equivalent) | Required when a per-user path is needed | Operating-system user home | Resolves `~/.forge/config.yaml`, the default store, connection files, and other per-user catalogs. |
| `FORGE_HOME` | No | `$HOME/.forge` | Used by `deploy.sh` as the stock-pack installation root. It does **not** relocate Forge's runtime config or store paths. The script requires an absolute, non-empty, non-symlinked safe target. |

Environment expansion occurs in the user config and an explicit `--config`
file. It also occurs in project config and agent/policy sidecars only when the
user-level config has set `security.trust_project_commands: true`. Without that
opt-in, project `${...}` text remains literal so a repository cannot read
secrets from the launching process.

## Config File Format

Configuration uses YAML. A minimal provider and model configuration is:

```yaml
version: 1
config:
  missing_env: error

providers:
  openai:
    type: openai
    base_url: https://api.openai.com/v1
    api_key: ${OPENAI_API_KEY:?set OPENAI_API_KEY}

models:
  default:
    provider: openai
    model: gpt-4o-mini
```

Forge layers configuration in this order, with later accepted values
overriding earlier ones:

1. Built-in defaults.
2. `~/.forge/config.yaml`, then `~/.forge/ui.yaml` (with legacy UI values read
   from `~/.forge/tui.yaml`).
3. `<workspace>/.forge/config.yaml`.
4. The file supplied with `--config PATH`, if any.
5. Automatic `OPENAI_*` defaults, but only if no provider exists yet.
6. Agent sidecars in `<workspace>/agents/` and
   `<workspace>/.forge/agents/`, followed by policy sidecars in the matching
   `policies/` directories.
7. `--workspace` and `--model` command-line overrides, then missing built-ins.

Project configuration is an untrusted layer by default. It can contribute
read-only agents, policies, UI values, and safe runtime limits. It cannot
define providers, models, sandboxes, MCP servers, host output/store/index
paths, network policy, executable agents, or executable policies. It also
cannot enable its own trust or replace protected user and built-in agent/policy
definitions. Only `security.trust_project_commands: true` in the user-level
config enables executable project configuration and project-side environment
expansion.

Use `forge config validate` to validate the effective configuration and
`forge config effective` to print a redacted merged view.

## Required vs Optional Settings

All configuration files are optional; built-in values produce a structurally
valid configuration. A provider and model become operationally necessary when
an agent makes a model request. Configuration loading fails for malformed
discovered YAML, unsupported `version` values, invalid references, unsafe
credentialed endpoints, invalid limits or durations, and required environment
expressions whose variables are unset. Setting `config.validation: strict`
also turns unknown-field diagnostics into errors.

Configured agents have additional safety requirements:

- An agent exposing tools must name an existing policy, and every exposed tool
  pattern must be allowed by it.
- An agent exposing command-capable tools must name an existing sandbox.
- Provider and model endpoints must use HTTPS. Plain HTTP is accepted only for
  verified loopback hosts without credentials.
- `agent.timeout`, graph timeout, MCP timeout, and model retry durations must be
  positive Go durations. `runtime.tool_timeout` must be a valid Go duration.

The timeout and retry defaults are:

| Setting | Default | Behavior |
| --- | --- | --- |
| `runtime.tool_timeout` | `5m` | Default sandbox command execution limit, reduced when a policy's `limits.runtime_seconds` is lower. |
| `runtime.graph.timeout` | `1h` | Bounds the whole graph run, including nested execution. |
| `tools.mcp.timeout` | `30s` | Bounds each MCP operation. |
| `agents.<name>.timeout` | Unset | Optional deadline for the complete agent run. |
| `runtime.retry.model.attempts` | `3` | Total model attempts; Forge retries only errors marked retryable. |
| `runtime.retry.model.backoff` | `exponential` | Starts at `200ms`, caps the pre-jitter delay at `4s`, then applies `0.2` proportional jitter. |
| `runtime.retry.model.stream_idle_timeout` | `2m` | Resets whenever a stream event arrives; inactivity cancels that attempt and produces a retryable error. |

## Per-Environment Overrides

Forge does not automatically select `.env.development`, `.env.test`,
`.env.production`, or environment-named YAML files. Keep common user defaults
in `~/.forge/config.yaml`, safe repository defaults in
`<workspace>/.forge/config.yaml`, and pass an environment-specific overlay
explicitly:

```bash
forge --config <path-to-environment-config.yaml> config validate
forge --config <path-to-environment-config.yaml> config effective
```

Export secrets in the invoking environment and reference them with `${NAME}`.
Do not put secret values in an environment overlay. Remember that `--config`
is an overlay rather than a replacement. Executable project trust can
only be granted by the user-level config.
