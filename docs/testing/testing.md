<!-- generated-by: gsd-doc-writer -->
# Testing

Use the [Gio comparison baseline](gio-baseline.md) before and after each UI phase.
See the [paired Gio measurements](gio-comparison.md) for startup and frame timing across revisions.

See the [local Go edit pilot](local-model-pilot.md) for checkpoint results, scoring limits and replay instructions.

Use the [held-out Go baseline](holdout-baseline.md) to compare strategies on a fixed set of two-file tasks.

The [client handoff experiment](client-handoff.md) compares checkpoint context, scoped selection and prior evidence.

See [graph selection results](graph-comparison.md) for the paired declaration and decision strategies.

The [local review experiment](local-review.md) compares all five strategies and records planned and actual role use.

See the [independent implementation trial](isolated-pair.md) for matched controls, selection results and missed solutions.

The [incremental handoff study](incremental-handoff.md) compares transfer size and model input after a checkpoint switch.

See the [worker pool benchmark](worker-pool-benchmark.md) for isolated implementation, testing and review results.

The [Gemma implementation trial](gemma-implementation.md) checks 24 additional edits against four examples each.

The [paired Qwen comparison](qwen-comparison.md) uses the same 24 tasks and reports where the models disagree.

The [single correction trial](one-repair.md) measures recovery and extra cost after a failed edit.

The [two-file comparison](multi-file-comparison.md) tests coordinated edits and compatibility with an unchanged caller.

## Test framework and setup

Forge uses Go's standard `testing` package. Tests are colocated with the code as
`*_test.go` files under `cmd/forge` and `internal/`; there is no separate test
framework or test-runner dependency. The module declares Go `1.26.12` in
`go.mod`.

Download the module dependencies before running the suite:

```bash
go mod download
```

The full suite compiles the Gio GUI packages. On Ubuntu, CI installs these
native dependencies first:

```bash
sudo apt-get update
sudo apt-get install --no-install-recommends -y \
  gcc pkg-config libwayland-dev libx11-xcb-dev libxkbcommon-x11-dev \
  libgles2-mesa-dev libegl1-mesa-dev libffi-dev
pkg-config --exists wayland-client wayland-egl xkbcommon xkbcommon-x11 egl glesv2
```

The tests use temporary directories, local HTTP test servers, and in-process
test doubles. No test credentials are configured by the repository.

## Running tests

### Full suite

Run the deployment regression followed by every Go test, with test caching
disabled:

```bash
make test
```

`make test` expands to:

```bash
bash scripts/test-deploy.sh
go test -count=1 ./...
```

For the complete local gate represented by the Makefile, then the separately
defined race pass, run:

```bash
make all
make race
```

`make all` runs format, module, and vet checks, the deployment and Go tests,
CLI and GUI builds, and the CLI smoke test. It does not include `make race`.

### Focused package and test runs

Go tests are package-scoped. Run only the package that contains the test file:

```bash
go test -count=1 ./internal/config
go test -count=1 ./cmd/forge
```

Use `-run` with an anchored test name to execute one test, or a prefix to run a
related group:

```bash
go test -count=1 ./internal/config -run '^TestLoadMergeAndInterpolate$'
go test -count=1 ./internal/config -run '^TestLoad'
```

Go does not isolate a `*_test.go` file from the rest of its package. Target its
package and select the relevant `Test...` function with `-run` instead.

### Race detector

Run every package under the race detector with caching disabled:

```bash
make race
```

This invokes `go test -race -count=1 ./...` and is a separate CI step from the
ordinary test suite.

### Static and repository consistency checks

Check formatting without changing files:

```bash
make check-format
```

Apply `gofmt` to every workspace Go source discovered by the Makefile (excluding
`.git/`):

```bash
make format
```

Run Go's static analyzer:

```bash
make vet
```

Verify downloaded module content, run `go mod tidy`, and fail if `go.mod` or
`go.sum` changes:

```bash
make mod-check
```

The combined non-test check is:

```bash
make check
```

### Deployment regression

The deployment regression exercises `deploy.sh` in temporary `HOME` and
`FORGE_HOME` directories:

```bash
bash scripts/test-deploy.sh
```

It verifies preservation of custom packs, replacement and retirement of managed
packs, archive retention, managed-pack inventory updates, adoption of matching
runtime-installed managed packs, rejection of invalid ownership claims, and
rejection of unsafe deployment roots. It also injects deterministic failures
during archive, after archive, during install, and after managed-inventory
replacement, then compares packs and inventory with their exact pre-deployment
state and checks staging cleanup. Separate injected rollback-operation failures
verify explicit errors and retention of archive/staging material needed for
manual recovery. This script is already the first step in `make test`.

Rollback-operation fault coverage does not claim that an incomplete rollback
can restore itself; operator recovery from the retained material is still
required. The regression does not deliver `INT`/`TERM` or run concurrent
`deploy.sh` and runtime pack installers. Those remain coverage gaps. Neither
installer has an inter-process pack lock, so tests and real deployment must not
target a Forge home used by a running Forge or another deployment.

### CLI smoke test

Build the CLI and verify that its isolated `--help` output contains the expected
usage and configuration command:

```bash
make smoke
```

`scripts/smoke.sh` defaults to `dist/forge`. It can also check another built
binary directly:

```bash
bash scripts/smoke.sh /path/to/forge
```

### Platform build checks

Build both release entry points on the current supported desktop platform:

```bash
make build
```

They can also be checked independently:

```bash
make build-cli
make build-gui
```

These commands write `dist/forge` and `dist/forge-app`. CI builds both on
Ubuntu 24.04 after installing Gio's Linux dependencies. There is no hosted
macOS CI job. macOS GUI changes must therefore be built locally. The macOS app
metadata can be checked separately with:

```bash
plutil -lint app/macos/Info.plist
```

## Writing new tests

- Place tests beside the implementation and name files `*_test.go`. Existing
  tests use the implementation package name rather than an external
  `package_name_test` package, allowing package-private behavior to be tested.
- Name tests `TestBehavior` and use table-driven cases with `t.Run` when the
  same contract has multiple inputs or boundaries.
- Create filesystem fixtures under `t.TempDir()` and write only the minimal
  files needed by the case. Use `t.Setenv` for temporary environment changes
  and `t.Cleanup` or `defer` for resources that need explicit cleanup.
- Use `httptest.NewServer` for provider and web behavior instead of external
  services. Small injected interfaces and same-file fakes are the established
  pattern for command runners and similar dependencies.
- Mark reusable assertion or setup functions with `t.Helper()` so failures are
  reported at the caller.
- Keep durable fixtures only when their directory layout is itself part of the
  contract. The current static fixture is `eval/testdata/tiny/`, whose Go,
  Python, and TypeScript files correspond to labels in `eval/corpus.json`.

There is no shared test-helper package or repository-wide fixture directory.
Most tests construct their data inline in an isolated temporary directory.

## Coverage requirements

No coverage threshold is configured in the Makefile or GitHub Actions workflow,
and CI does not currently produce a coverage profile.

| Type | Threshold |
| --- | --- |
| Lines | Not configured |
| Branches | Not configured |
| Functions | Not configured |
| Statements | Not configured |

Coverage can be inspected locally, but these commands are informational rather
than release gates:

```bash
go test -cover ./...
go test -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

## CI integration

`.github/workflows/ci.yml` defines the **CI** workflow and runs on every `push`
and `pull_request`. It contains two Ubuntu 24.04 jobs:

| Job | Behavior |
| --- | --- |
| `test` | Installs Go from `go.mod` and Gio native dependencies, then runs `make check-format`, `make mod-check`, `make vet`, `make test`, `make race`, the CLI build and smoke test, and the Linux GUI build. |
| `security` | Installs `govulncheck` `v1.1.4` and runs it against `./...` as a blocking job. |

The `test` job has a 25-minute timeout. `security` has a 10-minute timeout. The
workflow has no macOS runner or coverage step.
The blocking configuration does not by itself prove a successful hosted scan.
Release evidence must identify a successful run for the exact commit.

## Codevium compiler repair

Run `go test ./internal/codevium` for the captured Go event cases.
The fixture uses the pinned Go 1.26.12 image with synthetic packages.
One package fails to compile, one test fails and one package passes.
The fixture omits timestamps and elapsed times.

For a live check, start Docker and use the pinned image from `internal/codevium/agent.go`.

```sh
FORGE_TEST_CODEVIUM_DOCKER=1 go test -count=1 ./internal/codevium -run TestCompilerRepair
```

The test uses a model double and client double.
The first answer refers to an undefined identifier.
The next answer must pass on a fresh copy before the simulated publication.
