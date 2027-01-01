# Forge YAML Schemas

These files are JSON Schema draft 2020-12 documents serialized as YAML. They are
versioned editor and tooling contracts for Forge's YAML surface.

| YAML kind | Schema |
| --- | --- |
| Forge config | `forge-config-v1.schema.yaml` |
| Agent | `agent-v1.schema.yaml` |
| Policy | `policy-v1.schema.yaml` |
| Workflow | `workflow-v1.schema.yaml` |
| Pack manifest | `pack-v1.schema.yaml` |
| Provider plugin | `provider-v1.schema.yaml` |
| Theme | `theme-v1.schema.yaml` |
| Layout | `layout-v1.schema.yaml` |
| Statusbar | `statusbar-v1.schema.yaml` |
| Hooks | `hooks-v1.schema.yaml` |
| Code intelligence | `codeintel-v1.schema.yaml` |
| Checks | `checks-v1.schema.yaml` |
| Codevium advice approval | `codevium-advice-v1.schema.yaml` |
| Codevium worker pools | `codevium-worker-pools-v1.schema.yaml` |
| Setup recipe | `setup-recipe-v1.schema.yaml` |

Each schema has a relative `$id`, `x-forge-kind`, and
`x-forge-schema-version`. The schema version is metadata for the schema; it is
not the same as the `version: 1` field consumed by main Forge config instances.

Forge does not currently discover or execute these schemas. Main config and
agent/policy sidecars perform Go-struct validation and warn or fail on unknown
fields according to `config.validation`; schema validation itself must be run by
an editor or external tool. Passing a schema does not guarantee that referenced
agents, policies, tools, paths, node IDs, commands, or protocols exist. No test
or runtime validation claim is made by this documentation set.

Most object boundaries permit additional properties for forward compatibility.
Unknown main-config properties warn by default; several catalog loaders still
ignore them. Unknown properties should not be assumed effective. Arbitrary-value maps such as workflow
state and node input are intentionally open.

The main config's `providers` entries are runtime credentials/endpoints. The
standalone provider schema instead describes provider catalog plugins loaded
from a `providers/` directory.
