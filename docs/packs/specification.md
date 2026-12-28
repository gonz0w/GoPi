# Pack Specification

A pack is a directory whose `pack.yaml` manifest names optional contributions.

```text
<pack>/
  pack.yaml
  agents/*.yaml
  policies/*.yaml
  skills/*.yaml
  commands/*.yaml
  views/*.yaml
  workflows/*.{yaml,yml}
  help/*.{yaml,yml}
  statusbar.yaml
```

See [pack-v1.schema.yaml](../schemas/pack-v1.schema.yaml) for the manifest.
Contribution files use their corresponding agent, policy, workflow, and
statusbar schemas. Skills, commands, views, and help currently follow the Go
structs in `internal/pack` and `internal/help`. Dedicated schemas are not part of
this documentation set.

## Manifest

- `id`: registry identity. If omitted at runtime, the directory basename is
  used, though explicit IDs are the compatibility contract.
- `name` and `description`: display metadata.
- `version`: positive managed-pack content version.
- `managed`: marks stock content that Forge replaces from its source on startup.
- `launch`: slash commands and short launch hints.
- `requires`: advisory executable requirements with install hints and reasons.

Requirements are displayed. They are not dependency resolution or an execution
gate.

## Artifact cards

Add `artifact_views` to `pack.yaml` to customize conversation cards by kind. For example, this verification report opens the evidence panel and offers a link to Activity.

```yaml
id: reports
name: Reports
artifact_views:
  version: 1
  mappings:
    - kind: verification
      title: Verification report
      icon: report
      viewer: evidence
      actions: [activity]
```

Use `preview` for `file`. Use `evidence` for `checks`, `verification`, `validation`, `research`, `attempt` or `pack result`. Any kind can use `activity` to open the run instead. Grouped changes always keep the native review controls.

Choose `report`, `file` or `list` for the icon. Start the title with an ASCII letter or digit. Use up to 48 ASCII letters, digits, spaces, periods, underscores or hyphens. Omit trailing spaces.

List each extra action once. Use `copy` for the recorded reference, `activity` for the run unless it is already the viewer, and `recheck` for files only. Use `[]` for no extra buttons. The list controls visibility. Go still enforces access on each read.

Restart Forge to reload packs. The first valid mapping per kind applies across the registry. Forge reports invalid or duplicate mappings at startup. It skips unsupported versions and uses the default card for unmapped kinds. Existing packs need no edits.

## Contributions

File basenames provide IDs when an embedded `id` is absent. Pack agents require
a non-empty `model`. Policies are accepted whenever YAML decoding succeeds.
Workflow files are indexed by basename and parsed only when loaded.

Prime Directive advertises configured role skills by ID and description.
The first skill in the pack role supplies the primary instructions.
The runtime can attach one extra body only after the [evidence checks](../../eval/README.md#workflow-results) pass.
Prime Directive ignores `always` skills and skill tool lists. The agent declaration supplies tools.

Other packs append skill prompts to the system prompt.
They add skills marked `always` to each run. Named agent skills are then added once by skill ID.
Skill `tools` entries extend the agent-visible tool list with stable
deduplication. Agent policy checks still authorize every invocation.

Commands normalize their slash name to lowercase and add a leading `/`.
Commands and views drive GUI behavior. Their `input`, defaults, templates, and
stored list data can contain arbitrary YAML values.

A workflow command can set `init_workspace: true` to initialize `.forge` before
dispatch. `continue` maps authoritative planning action names to subsequent
workflow names. `max_operations` bounds the sequence. After each workflow
transaction the GUI reads the next action from the Go planning service. Prompts
do not select continuation routes. `start_actions` restricts which authoritative
actions can begin a command. `start_error` supplies its rejection message.
`resume_claims` discovers the graph run owning an open task claim.
`max_turn_rollovers` bounds fresh-session graph resumes after agent turn
exhaustion.

Views with `source.type: planning` and `source.entity: backlog|milestone` use
the project-local planning service instead of direct YAML persistence. The Go
service validates status values, links, and mutations. Pack YAML still defines
labels, fields, actions, and presentation.

## Loading and Conflicts

**Current behavior:** On startup, Forge installs managed stock packs to
`~/.forge/packs` from distribution roots beside the executable, including a
macOS bundle's `Contents/Resources/packs`. A source checkout's `packs/` directory
is not a runtime installation source. Run `deploy.sh` to copy repository packs
to the script's configured Forge home. Every source and destination manifest is
preflighted before any pack is changed. Managed replacement then copies a pack
to a stage, renames the installed directory to a backup, then renames the stage
into place, with rollback on reported installation errors. This removes stale
files. It is not one atomic swap. Existing destinations are replaced only when
their manifest marks them managed. An unmanaged or malformed destination is
preserved and reported as a source-qualified stock-pack collision. Pack
directories are read in filename order.
Duplicate manifest IDs keep the first loaded pack and produce a diagnostic.

Across accepted packs, the first command using a normalized slash wins and a
conflict diagnostic is produced. Later skills and views with the same registry
key replace earlier values. Pack agents and policies only fill names absent from
the effective main configuration. They do not override user/project config
or generated built-ins. Commands colliding with core names are ignored and
reported by the GUI.

Malformed packs and contribution files are generally skipped. A pack's
`statusbar.yaml` is loaded separately by the GUI.

**Limitation:** Runtime startup installation and `deploy.sh` are separate pack
mutation paths. Neither takes an inter-process lock. `deploy.sh` additionally
owns `.managed-stock-packs` and retained archives. Runtime installation uses
per-pack sibling staging and backup directories. Before running `deploy.sh` or
manually restoring packs, stop every Forge process and every other deployment
that targets the same Forge home. Do not launch Forge until the operation exits.
Concurrent installers can interleave destination, backup, and inventory changes.
Rollback is not guaranteed in that case.

## Security

Packs are trusted local extensions. They can expose shell-capable agents,
workflows, setup install commands, provider-like prompts, and paths used by GUI
actions. Installing a pack is equivalent to installing configuration that can
request host operations. Policy and sandbox enforcement must still occur in Go.

**Hardening contract:** Pack installation must verify origin/integrity,
validate every contribution atomically, report conflicts, and never permit a
pack to weaken an explicitly selected policy or sandbox.

**Limitation:** Managed replacement has no origin signature, dependency solver,
or complete atomic contribution validation today. Marking a source pack managed
means installed edits to that stock pack are intentionally discarded.
