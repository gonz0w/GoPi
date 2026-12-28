# Forge

[Contributor policy](PROJECT.md) · [Work on a Codevium task](docs/guides/codevium.md)

Forge is a local Go agent runtime. Its target is a dedicated
[console and worker for Codevium](docs/codevium-console.md).
The preview supports scoped Codevium assignments and standalone projects.
GoPi publishes the Forge preview source under [BSD-3-Clause](LICENSE).
See [issues](https://github.com/gonz0w/GoPi/issues) and [milestones](https://github.com/gonz0w/GoPi/milestones).
The preview target is the headless CLI on macOS and Linux.
The preview also includes native macOS and Linux GUIs.

```
forge
forge prompt "Explain this repository"
forge agent coder --prompt "Implement issue #32"
forge run workflows/implement-feature.yaml --input task="Implement login"
forge resume <run-id>
forge config validate
forge config effective
```

## Build

```
go build -o forge ./cmd/forge
```

macOS / Linux GUI. Headless commands (`prompt`, `run`, `resume`) stay CLI.

For a source-checkout walkthrough, see [Getting Started](docs/guides/getting-started.md).

## Configure

Set `OPENAI_API_KEY`.
You can also set `OPENAI_BASE_URL` and `OPENAI_MODEL`.
Or copy `config/example.yaml` to `~/.forge/config.yaml` or `.forge/config.yaml`.

OpenAI-compatible local servers work by pointing `base_url` at `/v1`.
Use provider `dialect: mtplx` for MTPLX session affinity, exact token counting,
and cache telemetry.

Forge builds a persistent tree-sitter/FTS5 source index.
It uses ranked, token-budgeted repository maps for child-agent context. See
[`docs/code-intelligence.md`](docs/code-intelligence.md).

UI prefs (`theme`, `layout`) live in `~/.forge/ui.yaml`.

User-facing behavior, limits, policies, providers, packs, workflows, themes,
layouts, and logging are YAML-driven. Safety invariants and scheduling remain
Go code. Start with [`docs/index.md`](docs/index.md) and the versioned schemas in
[`docs/schemas/`](docs/schemas/).

## Prime Directive

Standalone Prime Directive is Forge's project-local, evidence-driven delivery workflow.
`/project` interviews for intent.
It then coordinates research, backlog and milestone planning, implementation,
testing, verification, and closeout. It stops when the project is complete.
`/go` resumes interrupted delivery from persisted state.
It uses fresh task-scoped agent contexts.
Stage-specific commands remain available for inspection and manual recovery.
Only standalone projects use `.forge/workflow.db` as lifecycle authority.
Codevium owns all assignments from its service.
Standalone commands require an installed `prime-directive` pack.
From a source checkout, run the reviewed `./deploy.sh` deployment first.

See [`docs/prime-directive.md`](docs/prime-directive.md).

## Themes and layouts

A **theme** is a color scheme (`themes/`, `~/.forge/themes/`).
A **layout** is pane geometry (`layouts/`, `~/.forge/layouts/`).

Bundled layouts: `codex` (default), `compact`, `zen`, `wide`.
Pick from the header dropdowns or `/theme` `/layout`.

## Release scope

The private-preview scope is the CLI on macOS and Linux.
It also includes the native macOS and Linux GUIs.
Android is outside release scope.
The repository's experimental `gogio` recipe is not a supported APK or release
path. Windows, web, and hosted multi-user operation are also outside the
current scope.

`make build` produces raw binaries, not distributable release packages.
A macOS release also requires bundle assembly, version synchronization, launch
testing, signing, notarization, stapling, and packaging.
Linux releases require native linkage inspection and launch testing.
Follow the
[private-preview release process](docs/release/process.md) and the current
[production readiness review](docs/release/PRODUCTION-REVIEW.md).
Do not treat the old manual bundle sketch or a successful local build as
sufficient release evidence.

## Layout

Core packages live under `internal/`.
Agents, policies, and workflows are YAML.
The GUI consumes the event bus.
Headless commands print the same events.

## Installation

Forge requires Go 1.26.12. Download the modules and build the CLI and GUI binaries:

```bash
go mod download
make build
```

The build writes `dist/forge` and `dist/forge-app`.

## Quick start

1. Build the main Forge binary:

   ```bash
   make build-cli
   ```

2. Configure an OpenAI-compatible provider:

   ```bash
   export OPENAI_API_KEY="your-api-key"
   ```

3. Run a one-shot prompt:

   ```bash
   ./dist/forge prompt "Explain this repository"
   ```

Forge streams the agent events and response to standard output.

## Project documentation

- [Product and engineering specification](SPEC.md)
- [Security policy and accepted preview risks](SECURITY.md)
- [Development guide](docs/guides/development.md)
- [Testing guide](docs/testing/testing.md)
- [Private-preview release process](docs/release/process.md)
- [Documentation index](docs/index.md)

## Usage examples

Launch the interactive GUI:

```bash
./dist/forge
```

Run a named agent without opening the GUI:

```bash
./dist/forge agent coder --prompt "Implement issue #32"
```

Run the bundled feature workflow with an input value:

```bash
./dist/forge run workflows/implement-feature.yaml --input task="Implement login"
```

On success, workflow execution prints the run ID and final workflow state.
