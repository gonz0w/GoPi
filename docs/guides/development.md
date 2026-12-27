<!-- generated-by: gsd-doc-writer -->
# Development

## Local Setup

Forge is a private-preview Go project. The repository does not currently record
a Git remote, public fork workflow, or clone URL. Obtain the approved private
repository URL from a maintainer and work from your own branch in that private
repository.

Prerequisites:

- Go `>= 1.26.12`, as declared by `go.mod`.
- Git, Bash, and a C toolchain suitable for Gio's native dependencies.
- On Ubuntu 24.04, the CI workflow installs the following GUI build
  dependencies:

  ```bash
  sudo apt-get update
  sudo apt-get install --no-install-recommends -y gcc pkg-config libwayland-dev libx11-xcb-dev libxkbcommon-x11-dev libgles2-mesa-dev libegl1-mesa-dev libffi-dev libvulkan-dev libxcursor-dev libxfixes-dev
  ```

From the repository root, download dependencies and validate the checkout:

```bash
go mod download
make check
make test
```

No `.env` file is loaded or required for builds and tests. Model-backed manual
testing needs provider configuration. See [Configuration
Overview](../configuration/overview.md). Build output is written to `dist/`,
which is ignored by Git.

## Build Commands

The root `Makefile` is the supported development interface.

| Command | Description |
| --- | --- |
| `make all` | Run `check`, `test`, `build`, and the CLI smoke test. |
| `make format` | Rewrite all repository Go files with `gofmt`. |
| `make fmt` | Alias for `make format`. |
| `make check` | Run the formatting check, module check, and `go vet`. |
| `make check-format` | Fail if any Go file needs `gofmt`. |
| `make mod-check` | Run `go mod verify`, run `go mod tidy`, and fail if tracked `go.mod` or `go.sum` changes. |
| `make vet` | Run `go vet ./...`. |
| `make test` | Run `scripts/test-deploy.sh`, then the uncached Go test suite with `go test -count=1 ./...`. |
| `make race` | Run the complete Go test suite with the race detector and no test cache. |
| `make build` | Build both `dist/forge` and `dist/forge-app`. |
| `make build-cli` | Build the CLI/desktop entry point at `dist/forge`. |
| `make build-gui` | Build the app entry point at `dist/forge-app`. |
| `make smoke` | Build the CLI and verify that its isolated `--help` output contains the expected commands. |
| `make clean` | Remove the configured distribution directory, `dist/` by default. |

Build callers can override `GO`, `VERSION`, `COMMIT`, `BUILD_DATE`, and `DIST`.
The Makefile supplies `VERSION`, `COMMIT`, and `BUILD_DATE` as linker values for
`internal/buildinfo`. Only `cmd/forge` imports that package and exposes the
values through `forge --version`. `cmd/forge-app` has no version command. A
macOS GUI's user-visible marketing/build versions are
`CFBundleShortVersionString` and `CFBundleVersion` in the staged app bundle's
`Info.plist`. Builds also use `-trimpath` and disable VCS stamping. CI supplies
`VERSION=ci` and the GitHub commit SHA to its build commands.

The commands above were checked against the current `Makefile`. `make all` and
`make race` also pass on the current macOS/arm64 development checkout with Go
1.27.0. This local result does not replace hosted CI or target-platform GUI
launch testing.

## Source Organization

Forge keeps executable behavior in Go and user-facing catalogs in YAML:

```text
cmd/forge/          Combined CLI and desktop entry point
cmd/forge-app/      App-bundle GUI entry point
internal/runtime/   Composition root and top-level runtime operations
internal/agent/     Agent definitions, registry, and model/tool turn loop
internal/graph/     Workflow validation, scheduling, state, and checkpoints
internal/tool/      Tool contracts and files, shell, Git, web, MCP, and lifecycle tools
internal/policy/    Tool, path, command, network, and resource authorization
internal/sandbox/   Local and container command execution
internal/config/    Defaults, layered YAML loading, trust filtering, and validation
internal/event/     Sequenced event bus and persistence sanitization
internal/store/     In-memory and SQLite persistence
internal/planning/  Project lifecycle state and authorization
internal/codeintel/ Tree-sitter indexing, search, maps, and patch handling
internal/gui/       Gio presentation and interaction code
agents/             Standalone agent YAML
policies/           Standalone policy YAML
workflows/          Runnable workflow YAML
packs/              Managed bundled feature packs
docs/               Architecture, configuration, operations, and reference docs
scripts/            Deployment verification and CLI smoke tests
```

Go tests are normally adjacent to implementation files as `*_test.go`. Keep
package boundaries under `internal/`. Add declarative behavior to the matching
catalog only when it does not weaken an invariant enforced by Go. See
[Architecture](../architecture.md) for the complete component and data-flow
model.

## Code Style

- **Formatter:** `gofmt`, invoked with `make format`. Run `make check-format`
  when a non-writing check is needed.
- **Static checks:** `go vet ./...`, invoked with `make vet` or `make check`.
- **Modules:** keep `go.mod` and `go.sum` tidy. `make mod-check` verifies module
  content and rejects tracked tidy drift.
- **YAML and Markdown:** no repository formatter is configured. Preserve the
  surrounding file's structure and validate YAML-facing changes through the Go
  tests and versioned schemas under `docs/schemas/`.
- **Technical prose:** write human docs, skills, agent prompts, tool
  descriptions, and system prompts with
  [`packs/prime-directive/skills/technical-prose.yaml`](../../packs/prime-directive/skills/technical-prose.yaml).
  Do not change meaning. Do not add claims.

There is no ESLint, Prettier, Biome, golangci-lint, or EditorConfig
configuration in this repository.

## Trust and Security Invariants

Security-sensitive changes must preserve these boundaries:

- Model output is untrusted. Agents expose only configured tools. Every
  requested tool is checked again by policy before dispatch.
- Missing or unknown policies fail closed. Deny rules take precedence. An
  empty allow list authorizes nothing.
- Filesystem authorization must retain canonical workspace containment and
  symlink/traversal checks, including for paths that do not yet exist.
- Command authorization applies to the actual execution path. Command-capable
  agents must select a sandbox explicitly.
- `trusted-local` runs with the Forge process user's privileges and is not an
  isolation boundary. Container execution delegates isolation to Docker and
  must enforce or reject configured network and resource limits.
- Untrusted project configuration must not enable its own command trust,
  interpolate process secrets, replace protected user definitions, introduce
  providers/models/MCP servers/sandboxes, or select host store, log, and index
  paths. Executable project configuration requires the user-level
  `security.trust_project_commands: true` opt-in.
- Prime Directive lifecycle authorization is separate from tool policy. Actor,
  run, session, role, task claim, and current lifecycle state remain part of the
  authorization decision.
- Persisted event data must pass through sanitization and redaction. Do not add
  raw command arguments or credential-bearing output to persisted events.
- Safety algorithms, path containment, process isolation, checkpoint integrity,
  event redaction, and concurrency controls stay in reviewed Go code. YAML can
  provide declarative inputs, not replacement algorithms.

For the detailed model and known limitations, read [Policy
Model](../security/policy-model.md) and [Concurrency](../concurrency.md). Changes
at these boundaries require adversarial regression tests, not only happy-path
coverage.

## Branch Conventions

`main` is the current integration branch. The root [contribution
guide](../../CONTRIBUTING.md) defines the following branch convention for
private-preview work. No historical branch pattern, PR template, or remote is
present:

- Branch from the latest approved `main`.
- Use `feature/<short-name>`, `fix/<short-name>`, `security/<short-name>`,
  `docs/<short-name>`, or `chore/<short-name>`.
- Keep one reviewable concern per branch. Separate broad refactors from behavior
  or security fixes.
- Push only to the approved private remote. Do not publish preview source,
  artifacts, configuration, user data, database files, or credentials to public
  forks.

## PR Process

1. Open a PR against `main` with a concise problem statement, implementation
   summary, risk assessment, and exact validation commands/results.
2. Call out changes to trust zones, policy behavior, execution, persistence,
   concurrency, configuration precedence, schemas, or platform packaging.
3. Add focused regression tests beside the affected package. Security fixes
   must demonstrate the denied or fail-closed case.
4. Run `make all` and `make race` before requesting review. The `CI` workflow
   repeats formatting, module, vet, test, race, CLI build/smoke, and Linux GUI
   build checks on pushes and pull requests.
5. Obtain maintainer review before merge. A green Ubuntu workflow does not by
   itself verify macOS packaging or a launched Linux/macOS GUI. Attach relevant
   target-platform evidence when those surfaces change.

The CI security job pins and runs `govulncheck` as a blocking job. A failed scan
fails the workflow. Reviewers must still retain the successful job result for
the exact reviewed commit rather than treating workflow configuration as run
evidence.

## Review Expectations

Reviewers must trace the changed behavior from entry point through at least
the next authorization, execution, or persistence boundary. In particular:

- Check failure and cancellation paths, idempotency, concurrent execution, and
  resume behavior for graph or externally effectful operations.
- Confirm CLI and GUI behavior remain aligned because both consume the shared
  runtime and event bus.
- Verify configuration changes preserve precedence, diagnostics, secret
  handling, and untrusted-project filtering. Update schemas and configuration
  docs together.
- Require tests for malformed input, denied access, path escape, symlink,
  credential redaction, and rollback cases when relevant.
- For private-preview platform work, review the produced artifact rather than
  relying only on compilation. CLI smoke coverage does not launch either GUI.

The dated [Production Review](../release/PRODUCTION-REVIEW.md) is evidence and a
release checklist, not a substitute for re-verifying the current source.

## Definition of Done

A change is done when all applicable items are true:

- The implementation and adjacent tests cover success, failure, and relevant
  trust-boundary cases.
- `make check`, `make test`, `make race`, `make build`, and `make smoke` pass.
  Equivalently, `make all` plus `make race` passes.
- No formatting, module, generated artifact, credential, runtime database, or
  local configuration drift is included in the PR.
- Security and lifecycle invariants remain enforced in Go and are backed by
  regression tests when touched.
- User-visible behavior, YAML shape, CLI output, or operational behavior is
  reflected in the corresponding docs and schemas.
- A reviewer has enough command output and platform evidence to reproduce the
  result. GUI or packaging changes include relevant macOS and/or Linux launch
  evidence beyond the current Ubuntu compile-only CI coverage.
- Required maintainer review is complete and all blocking CI findings are
  resolved or explicitly dispositioned before merge.

For deeper testing conventions, see [Testing](../testing/testing.md).
