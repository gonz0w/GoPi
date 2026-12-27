# Configuration Precedence

## Main Load Order

**Current behavior:** Later effective values win in this order:

1. Compiled defaults
2. `~/.forge/config.yaml`
3. `~/.forge/ui.yaml`
4. Legacy `~/.forge/tui.yaml`, only for still-empty UI fields
5. `<workspace>/.forge/config.yaml`
6. The file passed with `--config`
7. OpenAI environment defaults, only when the provider map is empty
8. Workspace agent and policy sidecars
9. CLI `--workspace` and `--model` overrides
10. Missing built-in agent, policy, sandbox, and runtime defaults
11. Pack agents and policies, only when a name is still absent

`forge config validate` and `forge config effective` stop at the loaded
pre-runtime configuration after step 10. They do not initialize the runtime, so
pack-contributed agents and policies from step 11 are omitted.

The workspace used for project discovery is `--workspace` when supplied.
Otherwise it is the process working directory. A `runtime.workspace` value can
set the effective runtime workspace when `--workspace` is absent. Project config
and sidecars were already discovered relative to the original discovery
workspace.

## Merge Rules

Most scalar non-zero/non-empty values replace earlier values. Pointer-backed
boolean and jitter fields preserve explicit zero/false values. Named maps merge by
key. A later map entry replaces the whole earlier struct. For example, a project
agent named `coder` does not inherit omitted fields from the user `coder` agent.
MCP server maps also merge by name. A later server replaces the complete
earlier server definition.

Sidecars are loaded in this order:

1. `<workspace>/agents/*.{yaml,yml}`
2. `<workspace>/.forge/agents/*.{yaml,yml}`
3. `<workspace>/policies/*.{yaml,yml}`
4. `<workspace>/.forge/policies/*.{yaml,yml}`

Within a sidecar directory, files are processed in `os.ReadDir` filename order.
A sidecar can contain a direct object named by its filename or an `agents:` or
`policies:` map. Direct agent files are accepted only when `model` is non-empty.
Found sidecar errors follow `config.extension_errors`: warn, fail, or ignore.
Unknown fields participate in warning/strict validation.

## Project Trust Boundary

Unless a user-owned layer loaded before project discovery explicitly sets
`security.trust_project_commands: true`, project main config and sidecars are
untrusted and are not environment-interpolated. The loader rebuilds project
main config from an allowlist of safe UI values, limits, logging presentation,
session-history settings, and bounded file/code-intelligence/MCP settings. It
rejects project providers, models, sandboxes, MCP servers, network rules,
security flags, session retention, runtime workspace, host store/log/index
destinations, redaction-key changes, executable agents or policies, and
overrides of protected user or built-in agents and policies. Accepted read-only
project strings retain literal `${...}` text. Rejections include source
diagnostics.

An explicit `--config` file is itself a trusted, environment-interpolated
overlay. It is loaded after the project main config and after the project-trust
decision has been captured. It cannot undo project sanitization or make the
subsequently loaded project sidecars trusted. The project also cannot
grant itself trust. The opt-in must come from the earlier user-owned layer.

## Catalog Precedence

- Themes and layouts: bundled, user directory, workspace visible directory,
  workspace `.forge` directory. Later IDs replace earlier IDs.
- Provider plugins: bundled, `~/.forge/providers`, `<workspace>/providers`, then
  `<workspace>/.forge/providers`. User entries are trusted overrides. Workspace
  entries can add IDs but cannot replace an existing provider or use command
  authentication.
- Code intelligence: bundled languages and user file. Workspace executable
  definitions load only with `security.trust_project_commands: true`.
- Hooks: compiled defaults, then a non-empty user hook list, then a non-empty
  workspace hook list. Each file replaces the entire list.
- Statusbar: compiled defaults, user file, workspace file, then each loaded pack.
  Segments merge by non-empty `id` unless an overlay has `replace: true`.

## Packs

At runtime, managed stock packs beside the executable, including a macOS
bundle's `Contents/Resources/packs`, can be installed to `~/.forge/packs`.
Forge replaces each managed stock pack as a unit, removing stale installed
files, then loads only `~/.forge/packs`. Existing unmanaged user packs are left
unchanged. Workspace `packs/` directories, including symlink-resolved paths into
the workspace, are excluded from global installation and do not persist
project-supplied packs in the user catalog.

**Hardening contract:** Precedence must remain deterministic, observable, and
documented. A future loader must report each source and rejected overlay in an
effective-configuration diagnostic.
