# Coding Conventions

**Analysis Date:** 2026-08-30

## Naming Patterns

**Files:**
- Go source: lowercase, no package-prefix, one concern per file. Examples: `internal/policy/engine.go`, `internal/event/sanitize.go`, `internal/gui/command_catalog.go`.
- Tests: same basename with `_test.go` suffix, colocated in the implementation package. Examples: `internal/policy/engine_test.go`, `cmd/forge/main_test.go`.
- Multi-word Go files use underscores only when the name is a compound noun: `command_catalog.go`, `packs_planning_test.go`, `milestone_control_test.go`.
- YAML catalogs: kebab-case filenames matching the entity id. Examples: `packs/prime-directive/agents/project-researcher.yaml`, `workflows/implement-feature.yaml`, `docs/schemas/forge-config-v1.schema.yaml`.
- Bundled assets live next to the Go loader as `bundled/*.yaml` (`internal/theme/bundled/`, `internal/layout/bundled/`, `internal/connect/bundled/`, `internal/help/bundled/`).
- Scripts: kebab-case bash under `scripts/` (`scripts/test-deploy.sh`, `scripts/smoke.sh`).

**Functions:**
- Exported: MixedCaps verbs or constructors. Use `New` / `NewX` for in-memory construction (`internal/event/bus.go` `NewBus`, `internal/policy/policy.go` `New`, `internal/runtime/runtime.go` `New`). Use `Open` for persistence that owns a file or database (`internal/store/sqlite.go`, `internal/planning/service.go`).
- Unexported: camelCase. Keep helpers next to the caller in the same file (`missingPolicyReason` in `internal/policy/engine.go`, `hexID` in `internal/id/id.go`).
- Context-first, error-last: `func Run(ctx context.Context, p Params) error` (`internal/agent/runner.go`), `func (e *Engine) CheckPath(policyName, path, op string) error`.
- Boolean reporters: `ApprovedFor`, `IsKind`, `IsRetryable`, `IsNotFound`, `Enabled`.
- Authorization gates: `RequireX` returns a sentinel error (`RequirePrincipal`, `RequireApproval` in `internal/authz/authz.go`).

**Variables:**
- Short names in small scopes: `err`, `cfg`, `ctx`, `dir`, `ws`, `rt`, `got`, `want`, `tc`/`tt` for table rows.
- Receivers are a single letter or a short type mnemonic: `e *Engine`, `a *App`, `s *Service`, `h *sanitizingHandler`, `rt *Runtime`, `b *Bus`.
- Acronyms stay uppercase in identifiers: `ID`, `URL`, `APIKey`, `JSON`, `YAML`, `MCP`, `FS`, `HTTP`.
- Table-test fields: `name`, `want`, `wantDeny`, `wantErr`. Prefer `tc` or `tt` as the range variable.

**Types:**
- Structs are nouns: `Config`, `Principal`, `Decision`, `Params`, `Event`. Config section types take a `Config`/`Rules` suffix (`RuntimeConfig`, `ToolRules`, `FSRules` in `internal/config/config.go`).
- Interfaces are small and behavioral: `Tool`, `Runtime`, `Executor`, `Store`. Do not add an `I` prefix or `er` suffix unless it is an action (`Executor`).
- Enums: `string` typed aliases for persisted/user-facing kinds (`ferr.Kind`, `tool.Effect`); `iota` ints for UI-only state (`overlayKind`, `pickKind` in `internal/gui/app.go`).
- Sentinel errors: `var ErrX = errors.New("pkg: message")` (`ErrPrincipalRequired` in `internal/authz/authz.go`, `ErrNotFound` / `ErrConflict` in `internal/planning`).
- Package names match the directory except `internal/layout`, which is `package uilayout` to avoid colliding with `gioui.org/layout`. Import it as `uilayout "forge/internal/layout"` (`internal/gui/app.go`).

**YAML / JSON field names:**
- Snake_case tags on every serialized field: `yaml:"max_tool_parallelism"`, `json:"run_id"`.
- Omit empty JSON with `omitempty` on optional event fields (`internal/event/event.go`).
- Non-serialized internals use `yaml:"-"` (`Config.Diagnostics`) or unexported sibling flags (`temperatureConfigured` in `internal/config/config.go`).

## Code Style

**Formatting:**
- Formatter: `gofmt` via `make format` (`Makefile`). `make check-format` is the non-writing gate.
- Tabs for indentation (gofmt default). Align struct tags.
- No EditorConfig, Prettier, Biome, or golangci-lint. Do not introduce a second formatter.
- YAML and Markdown have no repo formatter. Preserve surrounding structure. Validate YAML-facing changes with Go tests and `docs/schemas/`.
- Technical prose: write human docs, skills, agent prompts, tool descriptions, help bodies, and system prompts with `packs/prime-directive/skills/technical-prose.yaml`. Human docs use human mode. Skills, agent prompts, tool descriptions, and system prompts use agent mode. Do not change meaning. Do not add claims. Keep product names, paths, flags, URLs, versions, hashes, licenses, quoted errors, and fenced or inline code byte-for-byte.

**Linting:**
- Static check: `go vet ./...` via `make vet` / `make check`.
- Modules: `make mod-check` runs `go mod verify`, `go mod tidy`, and fails on `go.mod`/`go.sum` drift.
- Octal literals use the Go 1.13+ `0o` prefix: `0o600`, `0o644`, `0o700`, `0o755`. Never `0600`.

**File modes:**
- Secrets, logs, SQLite, and user config: directories `0o700`, files `0o600` (`internal/store/sqlite.go`, `internal/logging/logging.go`, `internal/planning/service.go`).
- Ordinary workspace/source fixtures: directories `0o755`, files `0o644` (`internal/project/project.go`, source-file test fixtures).
- Tests that exercise trust filtering write project config as `0o600` under `0o700` `.forge/` directories (`internal/config/loader_test.go`).

## Import Organization

**Order:**
1. Standard library (`context`, `fmt`, `testing`, …).
2. Blank line.
3. Module packages (`forge/internal/...`) and third-party packages in one `gofmt` group (`gioui.org/...`, `gopkg.in/yaml.v3`).

Example from `cmd/forge/main.go`:

```go
import (
	"context"
	"flag"
	"fmt"
	"os"

	"forge/internal/config"
	"forge/internal/ferr"
	"forge/internal/runtime"
	"gopkg.in/yaml.v3"
)
```

**Path Aliases:**
- Alias only to resolve collisions: `uilayout "forge/internal/layout"` when `gioui.org/layout` is also imported (`internal/gui/app.go`).
- Do not alias `forge/internal/...` otherwise. Do not use a `github.com/...` module path; the module is `forge`.

**Internal-only code:**
- All library packages live under `internal/`. Do not add a public API outside `cmd/forge` and `cmd/forge-app`.
- Entry points stay thin: parse flags, load config, construct `runtime.Runtime`, map errors to exit codes (`cmd/forge/main.go`, `cmd/forge-app/main.go`).

## Error Handling

**Patterns:**
- Return `error`. Do not panic except for programmer-error paths that cannot continue (`internal/id/id.go` panics if `crypto/rand` fails).
- Wrap with `%w` when the cause is useful: `fmt.Errorf("commit patch: %w", err)` (`internal/codeintel/patch.go`). Include the path or id in the message: `fmt.Errorf("inspect workspace path %q: %w", current, err)` (`internal/fsx/fsx.go`).
- Domain errors use `forge/internal/ferr`: `ferr.Policy("filesystem", ...)`, `ferr.Config("validation", ...)`, `ferr.Tool("not_advertised", ...)`, `ferr.Graph("resume", ...)`. Kind + snake_case code + message. Inspect with `ferr.IsKind`, `ferr.ExitCode`, `ferr.IsRetryable`, or `errors.As` onto `*ferr.Error`.
- Sentinel errors for in-package contracts: `errors.Is(err, authz.ErrApprovalRequired)`, `errors.Is(err, planning.ErrConflict)`, `errors.Is(err, context.Canceled)`.
- Combine independent failures with `errors.Join` (`cmd/forge/main.go` `finishApplication`, `internal/runtime/runtime.go` `Close`, `internal/graph/executor.go` checkpoint errors).
- Fail closed at trust boundaries. Missing policy, empty allow list, and unknown policy name deny (`internal/policy/engine.go`). Untrusted project config cannot enable command trust (`internal/config/loader.go`).
- CLI maps `*ferr.Error` to process exit codes via `ferr.ExitCode` (`cmd/forge/main.go`). Config errors exit 2, policy 3, provider 4, graph 5, lifecycle 6, other 1.
- Tests assert with `t.Fatal`/`t.Fatalf` on unexpected errors and `errors.Is` / `ferr.IsKind` / `strings.Contains(err.Error(), ...)` on expected failures. Do not use `testify`.

## Logging

**Framework:** `log/slog` configured by `internal/logging.Configure`. Default handler is warn-level text on stderr until config loads (`cmd/forge/main.go`).

**Patterns:**
- Call `slog.Info` / `slog.Warn` / `slog.Error` / `slog.Debug` with a short message and snake_case attribute keys: `slog.Info("tool started", "tool", call.Name, "run_id", runID)` (`internal/runtime/runtime.go`).
- Do not log secrets, raw command arguments, or unsanitized provider output. The slog handler redacts sensitive keys and free-text credentials (`internal/logging/logging.go` + `internal/event.SanitizeField`).
- Prefer structured attributes over interpolated messages. Configuration diagnostics use `slog.Warn("configuration warning", "detail", diagnostic)`.
- Use `logging.Enabled(ctx, slog.LevelDebug)` before building expensive debug attributes.
- Log files are `0o600` under a `0o700` directory when `log.output` is `file`.

## Comments

**When to Comment:**
- Package godoc on packages that encode a safety or domain contract (`internal/authz/authz.go`, `internal/eval/eval.go`, `internal/planning/models.go`).
- Exported funcs/types when the name is not the whole contract: fail-closed behavior, sanitization limits, what YAML may not override (`internal/event/sanitize.go`, `internal/fsx/atomic.go`).
- Non-obvious invariants next to the code: “Model output is untrusted”, “fail closed”, “do not persist one agent's system prompt” (`internal/agent/runner.go`).
- `//go:embed bundled/*.yaml` on loaders (`internal/theme/load.go`, `internal/layout/load.go`, `internal/connect/catalog.go`).

**JSDoc/TSDoc:**
- Not applicable. Use Go doc comments starting with the identifier name: `// Sanitize returns a copy safe for persistence or presentation.`
- Do not comment what the next line obviously does. Do not leave TODOs as a substitute for a test.

## Function Design

**Size:** Prefer a focused exported function plus unexported helpers in the same file. Large orchestrators exist (`internal/agent/runner.go`, `internal/config/loader.go`, `internal/gui/app.go`) but new code should not grow them without splitting a helper.

**Parameters:**
- `context.Context` first.
- Group related options into a struct when the argument list would exceed ~5 fields (`agent.Params`, `config.LoadOptions`, `codeintel.IndexOptions`).
- Pass interfaces at the boundary (`tool.Runtime`, `execution` runners), not concrete GUI or provider types.

**Return Values:**
- `(T, error)` or `error`. Booleans only for pure predicates (`ApprovedFor`, `Within`).
- Pointers for mutable/optional constructed values (`*Config`, `*Runtime`, `*App`). Values for small immutable results (`Decision`, `Event`, `ferr.Error` is a pointer because it wraps `Cause`).
- Do not return `(result, err)` with both set unless the result is a partial diagnostic the caller must display (setup install clips output and still returns an error — `internal/setup/install.go`).

## Module Design

**Exports:**
- Export the constructor and the methods callers outside the package need. Keep parsing, matching, and file-mode helpers unexported.
- Registries (`tool.Registry`, `agent.Registry`, `model.Registry`, `sandbox.Registry`) own lookup; do not reach around them into maps.

**Barrel Files:**
- Not used. There is no `internal/doc.go` barrel and no re-export package. Import the concrete package: `forge/internal/ferr`, `forge/internal/policy`.

**YAML vs Go:**
- Go source is authoritative for runtime and safety behavior (`CONTRIBUTING.md`). YAML supplies declarative catalogs (agents, policies, workflows, packs, themes, layouts).
- Do not move path containment, policy evaluation, sanitization, checkpoint integrity, or authorization into YAML. Update `docs/schemas/` in the same change as accepted YAML shape.

**Safety invariants to preserve:**
- Model output is untrusted; every tool call is re-checked by policy before dispatch (`internal/runtime/runtime.go`).
- Deny rules win; empty allow lists authorize nothing (`internal/policy/engine.go`).
- Filesystem checks use `internal/fsx` canonical containment, including paths that do not yet exist.
- Persisted events pass through `event.Sanitize` (`internal/cli/print.go`, runtime persist path).
- Untrusted project config cannot enable `security.trust_project_commands`, interpolate process secrets into protected definitions, or select host store/log/index paths (`internal/config/loader.go`).

---

*Convention analysis: 2026-08-30*
