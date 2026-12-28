# Forge Documentation

[Console direction](codevium-console.md) · [Codevium operator guide](guides/codevium.md) · [Integration review](development/codevium-review.md)

Forge is a Go agent runtime with a YAML customization surface. Users describe
agents, policies, workflows, packs, providers, themes, layouts, hooks, and code
intelligence in YAML. Scheduling, state merging, policy decisions, path
normalization, process execution, persistence, and other safety invariants stay
in Go. YAML selects behavior; it does not replace the algorithms that make the
behavior safe.

## Contract Labels

This documentation uses three labels:

- **Current behavior** describes the code in this repository now.
- **Hardening contract** describes behavior that security and compatibility
  work should preserve or enforce. It is not a claim that enforcement exists.
- **Limitation** identifies an implemented gap, best-effort behavior, or
  unsupported guarantee.

The schemas in [schemas/](schemas/README.md) describe version 1 YAML shapes for
editors and external tooling. Forge does not currently load these schemas or
validate YAML against them.

## Guides

- [Getting started](guides/getting-started.md)
- [Development guide](guides/development.md)
- [Testing guide](testing/testing.md)
- [Architecture](architecture.md)
- [Concurrency](concurrency.md)
- [Compatibility](compatibility.md)
- [Configuration overview](configuration/overview.md)
- [Configuration precedence](configuration/precedence.md)
- [User interface](user-interface.md)
- [Workflow specification](workflows/specification.md)
- [Pack specification](packs/specification.md)
- [Prime Directive](prime-directive.md)
- [Code intelligence](code-intelligence.md)
- [Model Context Protocol](mcp.md)
- [Attribution](attribution.md)
- [Policy model](security/policy-model.md)
- [Logging](operations/logging.md)
- [Events](operations/events.md)
- [MTPLX server tuning](operations/mtplx-tuning.md)
- [Persistence](operations/persistence.md)
- [Backup and restore](operations/backup-restore.md)
- [File locations](reference/file-locations.md)
- [CLI reference](reference/cli.md)

## Development and Release

- [Package map](development/package-map.md)
- [How Forge can prepare evidence for a local model](development/project-evidence.md) (proposal)
- [Small-model development guide](development/small-model-guide.md)
- [Private-preview release process](release/process.md)
- [Production readiness review](release/PRODUCTION-REVIEW.md)

## Project Contracts

- [Product and engineering specification](../SPEC.md), the current product
  authority
- [Security policy](../SECURITY.md), including the accepted private-preview
  risk register
- [Contributing guide](../CONTRIBUTING.md)

## Authority

For current runtime behavior, Go source is authoritative. For supported
user-facing syntax, these documents and schemas are the compatibility target.
If they disagree with current code, treat the discrepancy as a documentation or
implementation defect rather than silently moving a safety rule into YAML.
