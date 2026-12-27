# Technology Stack

**Analysis Date:** 2026-08-30

## Languages

**Primary:**
- Go 1.26.12 - Entire product: CLI (`cmd/forge`), GUI (`cmd/forge-app`), runtime, tools, providers, persistence, and tests. Module path is `forge` in `go.mod`.

**Secondary:**
- YAML - User-facing catalogs and configuration: agents, policies, workflows, packs, themes, layouts, providers, hooks, and schemas under `docs/schemas/`.
- Bash - `Makefile` targets, `deploy.sh` pack install, `scripts/smoke.sh`, `scripts/test-deploy.sh`, and GitHub Actions steps in `.github/workflows/ci.yml`.
- C (via CGO) - Gio native windowing and tree-sitter grammar bindings. Not authored in-repo; pulled in by `gioui.org` and `github.com/tree-sitter/*`.

Do not add a second application language. Keep executable behavior in Go and declarative catalogs in YAML.

## Runtime

**Environment:**
- Go toolchain `>= 1.26.12` as declared by `go.mod`. Local checkouts may run newer toolchains (development docs mention Go 1.27.0); CI reads the version from `go.mod` via `actions/setup-go`.
- CGO enabled for GUI and code-intelligence builds. `docs/release/process.md` states Gio executables use CGO and the repo has no cross-compilation path.
- Standard library `net/http` for outbound provider, MCP, and web-tool traffic. No inbound HTTP server.

**Package Manager:**
- Go modules (`go.mod` / `go.sum`)
- Lockfile: `go.sum` present and enforced by `make mod-check` (`go mod verify`, `go mod tidy`, then `git diff --exit-code -- go.mod go.sum`)

Do not introduce npm, pip, Cargo, or another package manager for the Forge binary itself. Language-specific tools belong in the setup pack recipes under `packs/setup/`, not in `go.mod`.

## Frameworks

**Core:**
- Gio (`gioui.org` v0.10.2) - Immediate-mode native GUI in `internal/gui/`. Window, layout, input, clipboard, and material widgets. Used by both `cmd/forge` (interactive launch) and `cmd/forge-app` (app-bundle entry).
- `gopkg.in/yaml.v3` v3.0.1 - All config and catalog parsing (`internal/config/loader.go`, packs, connect catalog, hooks).
- `github.com/yuin/goldmark` v1.7.13 - Markdown parse/render for GUI transcript display in `internal/gui/markdown.go`.
- Standard library `log/slog` - Process logging via `internal/logging/logging.go` (text or JSON handlers).
- Standard library `database/sql` + `modernc.org/sqlite` - All SQLite access. No ORM.

**Testing:**
- Go `testing` package - Co-located `*_test.go` files. Run with `go test -count=1 ./...` from `Makefile`.
- Race detector via `make race` (`go test -race -count=1 ./...`).
- Bash smoke/deploy checks: `scripts/smoke.sh`, `scripts/test-deploy.sh`.
- In-repo eval corpus (`eval/corpus.json`) and portable result types in `internal/eval/workflow.go` — hermetic scoring, not a third-party eval SaaS.

**Build/Dev:**
- `Makefile` - Canonical build interface (`format`, `check`, `vet`, `test`, `race`, `build-cli`, `build-gui`, `smoke`).
- `gofmt` - Formatting; `make check-format` fails on drift.
- `go vet ./...` - Static analysis.
- `golang.org/x/vuln/cmd/govulncheck@v1.1.4` - Pinned in CI security job.
- Linker stamping via `-ldflags` into `internal/buildinfo` (`Version`, `Commit`, `Date`). Flags: `-trimpath -buildvcs=false`.

Do not add a JS bundler, CSS framework, or web UI toolkit. The GUI is Gio, not HTML.

## Key Dependencies

**Critical:**
- `gioui.org` v0.10.2 - Native desktop UI. Requires gcc/pkg-config and platform GUI libs (Wayland/X11/EGL on Linux; Cocoa via CGO on macOS).
- `github.com/modelcontextprotocol/go-sdk` v1.7.0 - MCP client for `mcp.discover` / `mcp.call` in `internal/tool/mcp/mcp.go`. Transports: streamable HTTP and stdio.
- `github.com/tree-sitter/go-tree-sitter` v0.25.0 plus language grammars - Source indexing in `internal/codeintel/parser.go`:
  - `tree-sitter-go` v0.25.0
  - `tree-sitter-javascript` v0.25.0
  - `tree-sitter-python` v0.25.0
  - `tree-sitter-typescript` v0.23.2
  - `tree-sitter-rust` v0.24.2
  - `tree-sitter-c` v0.24.1
  - `tree-sitter-elixir` v0.3.5 (replace: `github.com/elixir-lang/tree-sitter-elixir`)
- `modernc.org/sqlite` v1.57.0 - Pure-Go SQLite driver (no libsqlite CGO). Used by `internal/store/sqlite.go`, `internal/planning/service.go`, and `internal/codeintel/index.go`.
- `gopkg.in/yaml.v3` v3.0.1 - Config and catalog decode.
- `github.com/yuin/goldmark` v1.7.13 - GUI markdown.
- `golang.org/x/sync` v0.22.0 - `errgroup` in `internal/graph/executor.go` for parallel graph nodes.

**Infrastructure:**
- `golang.org/x/sys`, `golang.org/x/text`, `golang.org/x/image`, `golang.org/x/net`, `golang.org/x/time` - Indirect, pulled by Gio / sqlite / MCP.
- `golang.org/x/oauth2` v0.35.0 - Indirect via the MCP SDK. Forge does not call OAuth; do not add OAuth client flows without a protocol change.
- `github.com/google/jsonschema-go` v0.4.3 - Indirect MCP JSON Schema support.
- `github.com/google/uuid` v1.6.0 - Indirect.
- `modernc.org/libc`, `modernc.org/mathutil`, `modernc.org/memory` - Indirect sqlite runtime.

Do not add a third-party OpenAI SDK. Provider HTTP is hand-rolled in `internal/provider/openai/openai.go`. Do not add libsqlite / mattn CGO sqlite; stay on `modernc.org/sqlite`.

## Configuration

**Environment:**
- Forge does not load `.env` files. Variables must already be in the process environment (`docs/configuration/overview.md`, `internal/config/loader.go`).
- Layered YAML, later accepted values win: compiled defaults (`config.Defaults()` in `internal/config/config.go`) → `~/.forge/config.yaml` → `~/.forge/ui.yaml` (legacy `tui.yaml`) → workspace `.forge/config.yaml` → `--config` → automatic `OPENAI_*` provider only if no providers exist → project agent/policy sidecars → CLI flags.
- Environment interpolation in trusted config: `${NAME}`, `${NAME:-default}`, `${NAME:?message}`. `config.missing_env` is `empty` by default, `error` in `config/example.yaml`.
- Project YAML is untrusted unless `security.trust_project_commands: true` was already set by user config. Untrusted project files are not env-expanded and cannot set providers, models, MCP servers, store/log paths, or security flags.
- Schema: `docs/schemas/forge-config-v1.schema.yaml` (`version: 1`).

**Key configs required:**
- A model provider (YAML `providers` / `models`, `/connect` catalog, or `OPENAI_API_KEY` / `OPENAI_BASE_URL`).
- Optional: `XAI_API_KEY` for bundled xAI connect spec (`internal/connect/bundled/xai.yaml`).
- Optional: `FORGE_HOME` for `deploy.sh` pack install destination (default `$HOME/.forge`).
- UI prefs: `theme` / `layout` in `~/.forge/ui.yaml`.

**Build:**
- `go.mod` / `go.sum` - Module graph.
- `Makefile` - Build flags, macOS deployment target `12.0` (`MACOSX_DEPLOYMENT_TARGET`).
- `.github/workflows/ci.yml` - Format, modules, vet, test, race, CLI/GUI build, smoke, govulncheck.
- No `tsconfig`, `package.json`, `Dockerfile`, or `docker-compose` in the repo.
- `.gitignore` ignores `/dist/`, `.forge/`, `*.db*`, coverage, and local binaries.

**Runtime files (not committed):**
- `~/.forge/config.yaml`, `~/.forge/ui.yaml`, `~/.forge/connections.yaml`, `~/.forge/secrets.yaml`
- `~/.forge/forge.db` (default store path)
- `<workspace>/.forge/config.yaml`, `<workspace>/.forge/workflow.db`
- User cache `forge/codeintel/<hash>.db`

## Platform Requirements

**Development:**
- Go `>= 1.26.12`, Git, Bash, and a C toolchain.
- Linux GUI builds need: `gcc`, `pkg-config`, `libwayland-dev`, `libx11-xcb-dev`, `libxkbcommon-x11-dev`, `libgles2-mesa-dev`, `libegl1-mesa-dev`, `libffi-dev` (installed by `.github/workflows/ci.yml`).
- Docker is optional and only required to exercise `sandboxes.*.type: container` (`internal/sandbox/container.go` shells out to `docker`).
- Commands: `go mod download`, `make check`, `make test`, `make build`. Output: `dist/forge` and `dist/forge-app`.

**Production:**
- Private-preview local desktop/CLI product. Target: macOS and Linux native binaries. Not a hosted multi-user service.
- macOS minimum deployment target 12.0. Release additionally requires bundle assembly, signing, notarization, stapling (`docs/release/process.md`). `make build` produces raw binaries, not distributable packages.
- Windows, web, and Android are out of scope. Experimental `gogio` Android recipe is not a supported release path (`README.md`).
- No container image, cloud host, or app-store pipeline in-repo.

**Where to add stack changes:**
- New Go dependency: add to `go.mod` via `go get`, keep `go.sum` tidy, no replace except the existing elixir tree-sitter replace.
- New YAML catalog kind: add a versioned schema under `docs/schemas/` and a loader under `internal/`.
- New provider protocol: implement `connect.Protocol` in `internal/connect/` and a client under `internal/provider/`. Do not special-case HTTP in the GUI.

---

*Stack analysis: 2026-08-30*
