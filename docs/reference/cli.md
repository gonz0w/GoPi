# CLI Reference

Global options include `--config`, `--model`, `--agent`, `--workspace`,
`--session`, `--verbose`, `--debug`, and `--version`.

| Command | Purpose |
| --- | --- |
| `forge [--workspace DIR] tools` | Inspect detected stacks, tool versions, enabled Go commands and available install plans offline. Use the GUI `/setup` to approve an install. |
| `forge codevium <action>` | [Prepare work, submit proposals and verify acceptance](../guides/codevium.md) |
| `forge codevium submit` with `--context-files` | [Add scoped Go references to one verified edit](../guides/codevium.md#select-cross-file-go-context) |
| `forge codevium submit --worker-pools` | [Use separate local models on a headless worker](../guides/codevium.md#use-worker-model-pools) |
| `forge codevium submit` or `propose` with `--metrics` | [Report timing and token observations on stderr](../guides/codevium.md#measure-the-worker) |
| `forge` or `forge chat` | Open the GUI |
| `forge prompt <text>` | Run one headless prompt |
| `forge agent <name> [--prompt text]` | Open or invoke a named agent |
| `forge run <workflow> [--input k=v]...` | Execute a YAML workflow |
| `forge resume <run-id>` | Resume from the latest checkpoint |
| `forge config validate` | Validate the loaded, interpolated pre-runtime config |
| `forge config effective` | Print recursively redacted pre-runtime YAML |
| `forge version` or `forge --version` | Print version, commit, and build date |

The app bundle accepts `forge-app --workspace /absolute/path` when the
[project selector](../user-interface.md) restarts the GUI. This opens a new
session and leaves the previous one in the session list.

CLI logging flags override `log.level`. Configuration commands operate on the
loaded config before runtime initialization and do not open SQLite. They include
loader-provided built-ins but omit agents and policies contributed when the
runtime loads packs.

`forge config effective` replaces sensitive fields, all MCP header and
environment values, URL user information, and every URL query value with `***`.
Malformed URLs that may contain credentials fail closed. The output can still
reveal endpoints, paths, model names, and policy structure and must be reviewed
before sharing.

## Provider Catalog Search Paths

Provider plugins load in this order, with later accepted IDs replacing earlier
ones:

1. Providers bundled into the binary
2. `~/.forge/providers/*.{yaml,yml}`
3. `<workspace>/providers/*.{yaml,yml}`
4. `<workspace>/.forge/providers/*.{yaml,yml}`

User providers are trusted overlays. Workspace providers cannot replace an
existing provider or introduce command authentication.

Direct `forge run` and `forge resume` invocations identify the caller as the
local user for unbound deterministic nodes. Role-bound lifecycle nodes execute
with non-human operational identities. GUI `/project` creates and interviews a
project, while `/go` resumes its coordinated leaf workflows. Direct CLI workflow
runs execute one graph only:

```sh
forge run packs/prime-directive/workflows/project.yaml --input args="project intent"
```

Each repeated `--input k=v` parses `v` as JSON when valid, so strict workflow
state fields can receive booleans, numbers, arrays, objects, and null. JSON
integers remain integers. Quote JSON strings for explicit JSON syntax; an
unquoted non-JSON value remains a string for the existing convenience form.
Bare `k=v` arguments and `--input=k=v` are also accepted.

```sh
forge run workflow.yaml \
  --input enabled=true \
  --input retries=3 \
  --input tags='["cli","release"]' \
  --input options='{"dry_run":false}' \
  --input optional=null \
  --input title='"Explicit JSON string"' \
  --input note="plain string"
```

Every input must contain a non-empty key and `=`. Malformed object, array, or
quoted-string JSON is rejected rather than silently treated as text.
