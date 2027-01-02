<!-- generated-by: gsd-doc-writer -->
# Contributing to Forge

Read [project policy](PROJECT.md) before changes. Source is public under [BSD-3-Clause](LICENSE).
Use GitHub Issues for work and pull requests for review.

## Read Before Changing Code

- [Getting started](docs/guides/getting-started.md)
- [Development guide](docs/guides/development.md)
- [Testing guide](docs/testing/testing.md)
- [Product specification](SPEC.md)
- [Architecture and package map](docs/development/package-map.md)
- [Security policy](SECURITY.md)
- [Private-preview release process](docs/release/process.md)

Go source is authoritative for runtime and safety behavior. The documentation and versioned files under [`docs/schemas/`](docs/schemas/) are the compatibility contract for supported YAML.

Write human docs, skills, agent prompts, tool descriptions, and system prompts with [`packs/prime-directive/skills/technical-prose.yaml`](packs/prime-directive/skills/technical-prose.yaml). Do not change meaning. Do not add claims.

## Branches and Atomic Changes

Branch from `main` and use one of these forms:

- `feature/<short-name>`
- `fix/<short-name>`
- `security/<short-name>`
- `docs/<short-name>`
- `chore/<short-name>`

Keep each branch, commit, and pull request focused on one concern. Do not mix behavior changes with unrelated refactors or formatting. Write imperative commit summaries. Make every commit buildable and reviewable.

## Development Workflow

1. Install dependencies and configure a development environment using the linked guides.
2. Make the smallest complete change that satisfies the specification.
3. Format Go changes with `make format`.
4. Add or update tests alongside the affected package. Every bug fix requires a regression test.
5. Run the required checks and inspect the final diff before opening a pull request.

Do not commit credentials, tokens, authorization headers, private provider configuration, signed URLs, or real user data. Do not commit local runtime or generated build artifacts such as `.forge/`, databases, `dist/`, app/APK bundles, coverage files, or debug symbols. Changes to `go.mod` and `go.sum` are allowed only when intentional and verified with `make mod-check`.

## Required Verification

All Go or YAML behavior changes must pass:

```bash
make check
make test
```

`make test` includes deployment checks and the complete Go test suite. Also run:

- `make race` for concurrency, eventing, persistence, agent, graph, or shared-state changes.
- `make build && make smoke` for CLI, GUI, runtime assembly, packaging, or release-facing changes.
- Focused `go test` commands while iterating. Report both focused and required-suite results in the pull request.

The pull request must pass the repository CI workflow. Both tests and the vulnerability scan must pass.

### Verification after merge

Run CI on pull requests. A feature branch push alone no longer starts another build.
Use a manual dispatch for an explicit checkpoint. Tags retain the general build.
Offline worker checks still follow their path filter.

On main, each workflow checks the signed squash against the previous main commit and one merged PR.
The required jobs must have passed on the same preview, with the expected base, head and tree.
The audit reads GitHub metadata without checking out code.
GitHub can publish evidence after the push. The audit checks immediately, then waits five and fifteen seconds between attempts.
If evidence remains missing, ambiguous or mismatched, the applicable build runs again.
Review the audit and any fallback results before accepting the integration.
A skipped build alone supplies no evidence.

## Security Review Triggers

Request security review before merge when a change affects any of these boundaries:

- policy or lifecycle authorization
- filesystem containment, atomic writes, shell execution, or sandboxing
- provider authentication, MCP, network destinations, hooks, or setup commands
- project trust, environment interpolation, credentials, configuration paths, or redaction
- event, log, session, SQLite, or checkpoint persistence
- dependencies, deployment, packaging, or release controls

Document the threat, trust boundary, failure mode, and negative tests in the pull request. Security-relevant code must fail closed. Changes to safety invariants require reviewed Go implementation and tests rather than YAML-only enforcement.

## Documentation and Schema Coupling

Update documentation in the same pull request as behavior changes:

- YAML fields or accepted shapes: update the corresponding file in `docs/schemas/`, its prose guide, and validation tests.
- CLI commands or flags: update `docs/reference/cli.md` and command tests.
- paths, defaults, precedence, or persistence: update the relevant configuration, file-location, or operations guide.
- security or trust behavior: update `docs/security/policy-model.md` and label limitations honestly.

Do not claim schema enforcement that the runtime does not perform. If implementation, docs, and schemas disagree, resolve the mismatch rather than treating one surface as optional.

## Pull Request Evidence

Every pull request must include:

- the intent and relevant specification or internal work item
- a concise scope summary and any compatibility or migration impact
- risk assessment, including whether a security-review trigger applies
- exact verification commands and results
- user-visible evidence such as CLI output, screenshots, or representative YAML when applicable
- links to coupled documentation and schema changes, or a reason none are needed

## Review and Merge Checklist

- [ ] The change is small, focused, and matches the stated intent.
- [ ] New behavior and regressions have tests. Required verification passes.
- [ ] Security boundaries and failure paths were reviewed where triggered.
- [ ] User-facing docs and versioned schemas match the implementation.
- [ ] The diff contains no secrets, personal data, or local/generated artifacts.
- [ ] Compatibility, migration, and rollback implications are documented.
- [ ] Pull-request evidence is sufficient to reproduce the result.
- [ ] CI is green and vulnerability findings have been evaluated.

Merge only after an owner of the affected area approves the change. Private-preview artifacts can be released only by the release owner after the current production review records a go decision and all mandatory gates have evidence.
