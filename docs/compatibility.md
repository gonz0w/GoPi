# Compatibility

## Current Behavior

Forge config consumes `version: 1`. It decodes compatibility-first, then runs a
known-field pass. Unknown config and sidecar fields warn by default and fail
when `config.validation: strict`. Malformed discovered main configuration fails.
Other catalog families are still being migrated to the same diagnostics model.

Version 1 schemas under `docs/schemas/` describe supported shapes. Their
`x-forge-schema-version` metadata versions the schema document. Forge config
instances use the ordinary top-level integer `version` field.

Compatibility is intentionally permissive at selected object boundaries.
Schemas use `additionalProperties: true` where current decoding ignores unknown
fields or maps intentionally carry arbitrary data. This supports forward
extensions. An unknown field has no effect.

## Stable Surface

The compatibility target is the documented YAML key spelling and meaning for:

- Forge config and standalone agents and policies
- Workflow state, nodes, edges, and routes
- Pack manifests and pack directory conventions
- Provider, theme, layout, statusbar, hooks, codeintel, and setup recipe files

Go package APIs, SQLite table layout, event payload details, bundled pack
content, and map iteration order are internal unless separately documented.

## Hardening Contract

A future strict loader must:

1. Validate a complete, interpolated document before activating it.
2. Report unknown keys as warnings during a compatibility window, then reject
   them only at a declared format boundary.
3. Reject ambiguous duplicate keys and invalid cross-references.
4. Validate semantic rules that JSON Schema cannot express, including graph
   reachability, referenced agents/tools/policies/sandboxes, safe paths, and
   supported provider protocols.
5. Fail closed for security-relevant files rather than silently skipping them.
6. Keep old schema versions available while persisted or distributed files
   still depend on them.

## Limitations

- Forge does not currently execute the supplied JSON Schemas at runtime.
- Main config and sidecars have warning/strict known-field validation.
  Several custom catalog loaders still skip malformed files.
- Zero values often mean "not supplied" during config merge.
  A later overlay cannot reliably set numeric fields to zero.
- Map entries such as an agent or policy replace the entire previous entry.
  Their nested fields are not deep-merged.
- A schema-valid document can still be ignored, partially effective, or fail at
  runtime because semantic and cross-file validation is not implemented.
