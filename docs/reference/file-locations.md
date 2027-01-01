# File Locations

`<workspace>` is `--workspace` when supplied, otherwise the startup working
directory used for discovery. Config can set the effective runtime workspace as
described in [precedence](../configuration/precedence.md).

## User Files

| Path | Purpose |
| --- | --- |
| `~/.forge/config.yaml` | User Forge config |
| `~/.forge/ui.yaml` | User theme, layout, panel visibility and preferred widths in dp |
| `~/.forge/tui.yaml` | Legacy UI preference fallback |
| `~/.forge/forge.db` | Default runtime store for sessions, messages, runs, events, and checkpoints |
| `~/.forge/connections.yaml` | Provider connection metadata |
| `~/.forge/secrets.yaml` | Provider secrets, plaintext mode `0600` |
| `~/.forge/packs/<id>/` | Installed packs |
| `~/.forge/providers/*.{yaml,yml}` | Provider plugin overlays |
| `~/.forge/themes/*.{yaml,yml}` | Theme overlays |
| `~/.forge/layouts/*.{yaml,yml}` | Layout overlays |
| `~/.forge/help/*.{yaml,yml}` | Help topics |
| `~/.forge/statusbar.yaml` | Statusbar overlay |
| `~/.forge/hooks.yaml` | Hook list replacement |
| `~/.forge/codeintel.yaml` | Language configuration overlay |
| `<user-cache>/forge/codeintel/<workspace-hash>.db` | Reconstructible source index with definitions, references and syntax facts. See [cache upgrades](../code-intelligence.md#source-evidence-in-the-project-graph). |
| `~/.forge/setup/recipes/*.{yaml,yml}` | Additional discovery recipes only |

## Workspace Files

| Path | Purpose |
| --- | --- |
| `.forge/project.yaml` | `/init` project marker and metadata |
| `.forge/workflow.db` | Sole project lifecycle authority, including plans, claims, evidence, approvals, and milestone UAT |
| `.forge/knowledge.db` | Derived project graph (nodes/triples). Deleting it is safe; rebuild from codeintel definitions and cited facts plus `workflow.db`. Not a lifecycle authority. |
| `.forge/config.yaml` | Project config overlay |
| `agents/*.{yaml,yml}` | Visible agent sidecars |
| `.forge/agents/*.{yaml,yml}` | Project agent sidecars |
| `policies/*.{yaml,yml}` | Visible policy sidecars |
| `.forge/policies/*.{yaml,yml}` | Project policy sidecars |
| `workflows/*.{yaml,yml}` | Visible workflows |
| `.forge/workflows/*.{yaml,yml}` | Project workflows |
| `providers/*.{yaml,yml}` | Visible provider plugins |
| `.forge/providers/*.{yaml,yml}` | Project provider plugins |
| `themes/*.{yaml,yml}` | Visible themes |
| `.forge/themes/*.{yaml,yml}` | Project themes |
| `layouts/*.{yaml,yml}` | Visible layouts |
| `.forge/layouts/*.{yaml,yml}` | Project layouts |
| `help/*.{yaml,yml}` | Visible help topics |
| `.forge/help/*.{yaml,yml}` | Project help topics |
| `.forge/statusbar.yaml` | Project statusbar overlay |
| `.forge/hooks.yaml` | Project hook list replacement |
| `.forge/codeintel.yaml` | Project language overlay |
| `.forge/setup/recipes/*.{yaml,yml}` | Additional discovery recipes only |
| `packs/<id>/` | Stock pack source copied to the user pack directory |

## Pack Files

Each installed pack may contain `pack.yaml`, `agents/`, `policies/`, `skills/`,
`commands/`, `views/`, `workflows/`, `help/`, `statusbar.yaml`, and setup
content. Forge embeds setup managers and install recipes at build time. Runtime pack loading is from
`~/.forge/packs`; workspace packs are source material for managed stock-pack
replacement.

**Limitation:** Most file roots are based on `os.UserHomeDir` and explicit
workspace paths. The code index uses `os.UserCacheDir`. Some optional read/parse
failures are silent, so file presence alone does not prove activation.

## Codevium

`forge codevium` reads the installed client's private state and defaults to `work.json` there.
It creates temporary source, candidate and test copies under the system temporary directory.
Normal return removes those copies. Inspect interrupted runs for private `forge-agent-*` directories.
Keep the original Codevium request files until their outcomes are resolved.
The optional [advice profile](../guides/codevium.md#optional-frontier-advice) lives at `~/.forge/codevium-advice.yaml`.
The private file `~/.forge/advice-<task>.used` reserves one request before dispatch.
The private [worker pools](../guides/codevium.md#use-worker-model-pools) directory holds `~/.forge/worker/pools.yaml` and optional `*.token` files.
