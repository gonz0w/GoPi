# Production Readiness Re-review

> **Historical snapshot:** This review records the repository and evidence seen
> at its review timestamp. Later contract, CI, and runbook edits, including
> making `govulncheck` blocking and documenting replay risk, do not alter this
> NO-GO disposition or supply missing execution evidence. Produce a fresh review
> rather than editing the findings below into a current approval.

**Reviewed:** 2026-08-30T17:32:52Z  
**Preview target:** CLI, macOS GUI, Linux GUI  
**Disposition:** **NO-GO for private preview**  
**Original findings:** 7 RESOLVED, 1 OPEN  
**Current open findings:** 5 — 1 BLOCKER, 4 WARNING

## Executive result

The submitted hardening resolves the original destructive deployment, multi-file patch parsing, direct file truncation, invalid timeout, catalog error suppression, and event-persistence redaction defects. The original parallel graph replay warning remains open.

Re-review found one new release blocker in the project trust boundary: an untrusted repository's `.forge/config.yaml` can still replace provider/model configuration, interpolate process secrets, and select arbitrary store/log/index paths. This defeats the new workspace catalog restrictions and can exfiltrate credentials or cause writes outside the workspace. Private preview remains **NO-GO** until that boundary is fixed and regression-tested.

## Verification performed

Executed successfully on **Go 1.27.0, darwin/arm64**:

- `go test -count=1 ./...`
- `go vet ./...`
- `go test -race -count=1 ./...`
- `bash scripts/test-deploy.sh`
- `go mod verify`
- CLI and GUI builds with `-trimpath -buildvcs=false`
- CLI smoke test
- versioned CLI build and `--version` metadata check
- `bash -n` for deployment/smoke scripts
- `plutil -lint app/macos/Info.plist`
- repository Go formatting check

The configured GitHub-hosted Ubuntu workflow was reviewed but not executed during this local review. No macOS hosted CI job exists. The repository still has no commits, so no clean-checkout CI result is available.

## Original finding status

### BL-01 — RESOLVED: `config effective` named credential fields

**Current evidence:** `cmd/forge/main.go:192-214`, `cmd/forge/main.go:217-308`, `cmd/forge/main_test.go:27-104`

`config effective` now marshals a recursively cloned configuration. Provider API keys and every MCP `headers`/`env` value are replaced with `***`, and the clone does not alias or mutate live maps/slices. Tests cover provider keys, authorization/cookie/arbitrary headers, arbitrary environment values, parseable output, and alias isolation.

**Status qualification:** The original header/environment disclosure is fixed. Credential-bearing URL query parameters remain an open new warning, NWR-01 below.

### BL-02 — RESOLVED: multi-file unified diff parsing

**Current evidence:** `internal/codeintel/patch.go:95-204`, `internal/codeintel/patch.go:222-300`, `internal/codeintel/patch_test.go:10-101`

Each `---`/`+++` pair now creates and finalizes a distinct file record. The parser rejects missing/duplicate headers, duplicate targets, unsupported deletes/renames, malformed ranges, count mismatches, and out-of-order new-file positions. Tests apply a real two-file patch and verify malformed and stale second-file patches leave all files unchanged.

### BL-03 — RESOLVED: destructive deployment

**Current evidence:** `deploy.sh:12-89`, `deploy.sh:91-123`, `deploy.sh:125-196`, `scripts/test-deploy.sh:10-45`

Deployment validates and canonicalizes `FORGE_HOME`, rejects unsafe/symlinked targets, stages only manifests marked `managed: true`, preserves custom packs, archives replaced/retired managed packs, retains archives, maintains a managed inventory, and installs through rename operations. The exit trap restores moved packs when mutation fails before commit. The deployment test verifies custom preservation, managed replacement/removal, archive retention, inventory contents, and unsafe-root rejection.

**Status qualification:** Automated fault injection does not currently exercise the rollback branch; this remains a preview release gate rather than evidence that the original destructive behavior persists.

### BL-04 — RESOLVED: direct truncating writes

**Current evidence:** `internal/fsx/atomic.go:10-85`, `internal/tool/files/files.go:175-184`, `internal/codeintel/patch.go:19-69`, `internal/fsx/fsx_test.go:116-167`, `internal/tool/files/files_test.go:43-74`, `internal/codeintel/patch_test.go:62-101`

`files.write` and patch application now write synced same-directory temporary files, preserve existing modes, and rename over destinations. Patch application validates and stages every output before the first commit; a later commit failure is explicitly returned as indeterminate with the committed-file count. Tests cover mode preservation, cleanup, first-commit failure, multi-file validation failure, and no temporary-file residue.

**Status qualification:** Parent-directory sync errors are currently discarded; see NWR-02.

### WR-01 — OPEN: failed parallel graph batches replay completed effects

**Current evidence:** `internal/graph/executor.go:150-185`, `internal/graph/executor.go:198-249`; no matching regression test in `internal/graph/executor_test.go`

Ready nodes still execute in one `errgroup`, and no successful sibling is committed until `grp.Wait` succeeds. If one node fails after another completes an external effect, execution returns at lines 179-180 before any post-node completion checkpoint. Resume therefore replays the successful sibling. Documentation at `docs/concurrency.md:37-40` acknowledges at-least-once rather than exactly-once recovery, but arbitrary effectful graph tools remain exposed.

**Required action:** Persist successful node completion independently, enforce idempotency for every effectful node, or disable/reject resumable parallel effectful workflows for preview.

### WR-02 — RESOLVED: non-positive agent timeouts

**Current evidence:** `internal/config/loader.go:800-805`, `internal/config/loader_test.go:424-431`

Configured `0s` and negative agent timeouts now fail validation as non-positive durations. Tests cover both boundaries. An omitted timeout remains intentionally unbounded apart from cancellation/stream-idle handling; preview documentation should state that behavior.

### WR-03 — RESOLVED: provider catalog errors and workspace trust

**Current evidence:** `internal/connect/catalog.go:82-118`, `internal/connect/catalog.go:129-151`, `internal/connect/manager.go:28-51`, `internal/connect/catalog_test.go:51-87`

Catalog read, strict-decode, validation, and add errors now propagate with source context. Runtime loading treats user provider directories as trusted overlays while workspace provider directories cannot override existing providers or introduce command authentication. Tests verify malformed-file failure and rejection without mutating the bundled catalog.

**Status qualification:** These protections apply to provider catalog directories, but not to provider/model entries in the main project config; see NBL-01.

### WR-04 — RESOLVED: persisted tool/sandbox output credentials

**Current evidence:** `internal/event/sanitize.go:28-143`, `internal/event/sanitize.go:155-225`, `internal/runtime/runtime.go:399-413`, `internal/event/sanitize_test.go:9-85`, `internal/runtime/runtime_test.go:1154-1181`

Persistence now recursively redacts sensitive keys and scans bounded free-text output/error fields for authorization schemes, credential assignments, and private-key blocks. Malformed or oversized payloads fail closed, terminal controls are stripped, and persisted events are sanitized before storage. Tests cover nested keys, escaped JSON, bearer/password output, private keys, terminal controls, bounds, and the actual persistence path.

**Status qualification:** Live bus subscribers still receive pre-persistence data by design (`docs/operations/events.md:69-76`), and session messages remain plaintext. Those are documented trust boundaries, not a claim that arbitrary secrets can be detected perfectly.

## New open findings

### NBL-01 — BLOCKER: untrusted project config can still exfiltrate secrets and select host write targets

**Evidence:** `internal/config/loader.go:29-62`, `internal/config/loader.go:209-245`, `internal/config/loader.go:366-390`, `internal/config/loader.go:419-428`, `internal/config/loader.go:513-532`, `cmd/forge/main.go:66-94`, `internal/logging/logging.go:33-46`, `internal/runtime/runtime.go:355-364`

**Issue:** User trust is captured before loading `.forge/config.yaml`, but the untrusted-project filter removes only executable agents/policies, sandboxes, stdio MCP servers, a workspace override, and attempts to self-enable trust. It does not remove or prevent overrides of `Providers`, `Models`, `Store.Path`, `Log.Output`/`Log.Path`, `Tools.CodeIntel.Path`, or HTTP MCP servers. Environment interpolation occurs before filtering.

**Impact:** A cloned repository can place `${OPENAI_API_KEY}` or another process secret into a provider, model/system-prompt, URL/header, or other accepted field and route model/MCP traffic to an attacker-controlled HTTPS endpoint. It can also set log, store, or code-index paths outside the workspace; logging opens the selected path before runtime creation, while the store opens and chmods its selected path. Provider catalog restrictions do not protect these main-config maps. Merely starting Forge in an untrusted repository activates this configuration without an explicit trust grant.

**Minimal remediation:** Treat project configuration as an allowlisted data overlay when project trust is false. Reject provider/model overrides, store/log/index paths, all credential-bearing/network endpoints, executable or delegating capabilities, and overrides of existing user-owned definitions. Do not interpolate arbitrary process environment variables in untrusted project files. Add tests proving a project cannot read an environment secret into any accepted field, replace the active provider/default agent, configure HTTP MCP, or cause file creation outside the workspace. If broader project configuration is required, gate it behind a separate explicit user trust decision rather than command trust alone.

### NWR-01 — WARNING: effective-config sanitization and URL validation allow query-string credentials

**Evidence:** `cmd/forge/main.go:217-308`, `internal/config/config.go:65-76`, `internal/config/config.go:173-180`, `internal/config/loader.go:814-843`

**Issue:** Sanitization is field-name based. `BaseURL` and `URL` are not sensitive names, and endpoint validation accepts any query or fragment on an HTTPS URL. Values such as `https://service/mcp?token=actual-secret` therefore survive `sanitizeConfig` and are printed by `config effective`.

**Impact:** Signed URLs and query-key authentication can still leak through diagnostics even though header and environment credentials are now protected.

**Minimal remediation:** Parse URL-valued fields in the sanitized view and redact values for sensitive query keys (or redact all query values). Reject URL fragments and credential-like query parameters where query authentication is unsupported. Add effective-config tests for token, key, signature, and mixed-case query names.

### NWR-02 — WARNING: atomic-write durability errors are reported as success

**Evidence:** `internal/fsx/atomic.go:57-67`, `internal/fsx/atomic.go:88-94`

**Issue:** After a successful rename, `syncDir` silently ignores directory open, sync, and close failures and `Commit` always returns success. The content replacement is atomic for observers, but a crash can lose the directory entry on filesystems requiring a successful parent-directory fsync.

**Impact:** Callers receive a success result without a durable commit guarantee. This matters for source edits and deployment/config metadata expected to survive abrupt power or kernel failure.

**Minimal remediation:** Make `syncDir` return an error and propagate sync/close failures from `Commit`, while documenting that the rename may already have occurred. Add an injectable filesystem seam or platform-specific test for post-rename sync failure.

### NWR-03 — WARNING: CI and packaging do not gate the stated preview platform matrix

**Evidence:** `.github/workflows/ci.yml:10-42`, `.github/workflows/ci.yml:44-65`, `Makefile:42-53`, `app/macos/Info.plist:7-20`

**Issue:** CI has only an Ubuntu job. It compiles the Linux GUI but does not launch it under Wayland/X11. There is no macOS job, app-bundle assembly, launch smoke test, signing/notarization check, or automated synchronization between build `VERSION` and the static plist version. The vulnerability job is `continue-on-error: true`, so a confirmed reachable vulnerability does not block the workflow.

**Impact:** A green workflow does not establish that either GUI target launches as distributed, that the macOS bundle metadata matches the binary, or that the dependency set passes the configured vulnerability gate.

**Minimal remediation:** Add macOS and Linux GUI matrix jobs; assemble and launch-smoke the actual artifacts (using a virtual display/compositor on Linux); generate plist versions from release metadata; make `govulncheck` blocking for preview tags; and retain the current CLI smoke/build metadata checks.

## Preview release gates

### Mandatory before private preview

1. Fix NBL-01 and add adversarial project-config tests covering secret interpolation, provider/model override, HTTP MCP, and host file paths.
2. Re-run all unit, race, vet, deploy, smoke, and build checks from a clean tracked checkout.
3. Obtain a successful hosted Ubuntu CI run and a blocking `govulncheck` result.
4. Build the real macOS app bundle, synchronize plist/binary versions, and launch-smoke it on the minimum supported macOS version.
5. Launch-smoke the Linux GUI artifact under at least one supported Wayland or X11 environment.
6. Fault-inject deployment after pack mutation and verify automatic rollback restores packs and the managed inventory.
7. For WR-01, either fix replay semantics or explicitly reject/restrict effectful parallel resume in the preview build and release notes.

### Can follow during preview hardening

1. Resolve URL-query credential sanitization (NWR-01) before asking users to share effective config output.
2. Propagate parent-directory durability failures (NWR-02) before claiming crash-durable edits.
3. Update `docs/operations/logging.md:29-39`, which still describes the removed narrow-regex implementation and now understates current redaction behavior.
4. Add static analysis beyond vet/race (`staticcheck`, `gosec`) and make release security checks non-optional.

## Decision

**NO-GO for private preview.** Seven of eight original findings are resolved, but the remaining graph replay warning needs an explicit preview policy and the newly identified untrusted-project configuration boundary is release-blocking. Re-review should be repeated after NBL-01 is fixed and the mandatory platform/release gates have evidence from clean artifacts.
