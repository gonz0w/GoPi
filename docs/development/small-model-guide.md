<!-- generated-by: gsd-doc-writer -->
# Small-Model Forge Implementation Protocol

## Overview

This protocol is for a small-context coding model making bounded changes to
Forge. It turns each assignment into one testable behavior. It limits the files
and relationships held in context. It requires evidence before completion.
Follow it literally. Do not fill gaps with plausible behavior. Do not broaden
scope to clean up nearby code. Do not weaken a safety boundary to make a test
pass.

The companion [product and engineering specification](../../SPEC.md) defines
the intended product. The [package map](package-map.md) identifies package
ownership and common change paths. This guide remains the operational procedure.
If either companion document is unavailable, contradictory, or stale for the
assigned area, stop and report that fact rather than guessing.

## Mandatory Read Order

Do not edit code until this sequence is complete.

1. **The task specification.** It must state scope, non-goals, acceptance
   criteria, tests, and rollback. If it does not, complete the template at the
   end of this guide and request confirmation.
2. **[`SPEC.md`](../../SPEC.md).** Locate the behavior, compatibility promise,
   and explicit exclusions that govern the task.
3. **[`package-map.md`](package-map.md).** Identify the owning package, entry
   points, direct dependants, and normal test command.
4. **Repository-wide contracts.** Read [`docs/index.md`](../index.md) and the
   relevant portions of [`docs/architecture.md`](../architecture.md). For work
   involving tools, paths, commands, networking, sandboxes, or lifecycle state,
   also read [`docs/security/policy-model.md`](../security/policy-model.md).
5. **The public contract for the changed feature.** Read the applicable guide,
   YAML schema under `docs/schemas/`, example configuration, CLI help, or
   workflow/pack definition. Do not read unrelated contracts.
6. **Tests in the owner package.** Read the closest existing success, failure,
   and boundary tests before reading the full implementation.
7. **Implementation and coupling points.** Read the target symbol, its direct
   callers, the interface it implements or consumes, and one level of data
   conversion on each side.
8. **Current workspace state.** Inspect existing changes. Treat edits not named
   by the task as user-owned and do not modify or revert them.

Record the files read and the conclusions that affect the edit. Reading a
repository map or summary never substitutes for reading the current target file.
Forge's saved code-context snapshots are navigation aids and can become stale
after edits.

## Source-of-Truth Hierarchy

Apply these authorities from strongest to weakest:

1. **Security, integrity, and lifecycle invariants** documented in this guide
   and the policy model. A task cannot silently override them.
2. **The accepted task specification and `SPEC.md`** for intended behavior. The
   task narrows the product specification; it does not expand or contradict it.
3. **Versioned schemas and user-facing documentation** for supported syntax and
   compatibility commitments.
4. **Current Go source and tests** for implemented runtime behavior. Go is
   authoritative for safety algorithms, scheduling, state transitions, and
   other executable behavior.
5. **`package-map.md`** for navigation and ownership, not behavioral truth.
6. **Comments, names, examples, and inferred conventions.** Verify these against
   a stronger source before relying on them.

An intended change commonly means the task specification differs from current
source. That is not a conflict when the acceptance criteria describe the exact
delta. Stop when two authorities describe incompatible end states and the task
does not explicitly resolve the discrepancy.

## Task Slicing Rules

The default implementation slice has all of these properties:

- One acceptance criterion or one inseparable group of criteria.
- One observable behavior and one primary owner package.
- At most one adjacent production package changed for necessary wiring.
- No more than five production files, excluding focused tests and matching docs.
- One red test that demonstrates the missing or incorrect behavior.
- One rollback that can restore the prior behavior without unrelated changes.

Split work further when it combines any of the following:

- Data model changes and UI/CLI presentation.
- New configuration syntax and runtime behavior.
- Persistence migration and unrelated business logic.
- Refactoring and behavior change.
- Security-policy changes and feature implementation.
- More than one independent failure mode.
- Changes to multiple registry, provider, or storage implementations.

Order slices as **contract/test -> owner implementation -> integration wiring ->
documentation**. Each slice must compile and have its focused tests pass before
the next begins. If a temporary broken state is unavoidable, the slice is too
large or incorrectly ordered.

## Bounded Context Strategy

### Build a context packet

Keep one small packet for the active slice:

1. The exact acceptance criterion and non-goals.
2. The owning package's relevant test file.
3. The target symbol and no more than one direct caller and callee at a time.
4. The interface or serialized shape crossing the package boundary.
5. The applicable security or compatibility rule.
6. A short ledger of verified facts and unresolved questions.

Search for symbols before opening files. Prefer definitions, callers, and tests
over whole-directory reads. Do not load every implementation of a broad
interface unless the task changes that interface.

### Expand one edge at a time

Expand context only to answer a named question, such as “Who constructs this
value?” or “Which consumers require this event field?” Add one dependency edge,
answer the question, record the result, and discard unrelated details. If three
or more new package edges appear, stop and reslice or escalate.

After every edit, re-read the changed function and its test from disk. Before
changing a second package, re-check the package map and confirm that the first
package cannot own the complete behavior.

### Maintain a context ledger

Use this compact form while working:

```text
Criterion: AC-<n>
Owner: <package and symbol>
Verified inputs: <types/callers>
Verified outputs: <types/callers>
Invariant: <security/compatibility rule>
Open question: <one question or "none">
Next read/edit: <one file and reason>
```

## No-Assumption Rules

- Never invent a file, symbol, interface method, event type, configuration key,
  schema field, default, command, or error string. Search for and read it.
- Never infer behavior from a package or function name alone.
- Never assume all implementations behave alike. Read the selected
  implementation and its contract.
- Never assume an empty value means “allow,” “default,” or “disabled.” Trace its
  validation and use.
- Never assume local execution is sandboxed; Forge's `trusted-local` runner uses
  the Forge process user's authority.
- Never assume a passing happy-path test covers denial, cancellation,
  persistence, ordering, or restart behavior.
- Never add a dependency or modify `go.mod`/`go.sum` unless the task explicitly
  permits it.
- Never repair a pre-existing test failure as part of another task. Record it
  and stop unless the task owner narrows the scope to that failure.
- Never overwrite, delete, reformat, or revert unrelated workspace changes.
- When a required fact remains unknown after a targeted search, stop and ask a
  concrete question. Do not choose the most likely answer.

## Forge Change Landmarks

Use the package map for the complete ownership table. These landmarks are enough
to orient a bounded change:

| Area | Primary location | Contract to inspect |
| --- | --- | --- |
| Process assembly and top-level operations | `internal/runtime/` | `runtime.Runtime` and callers in `cmd/forge` or `cmd/forge-app` |
| Agent turn loop | `internal/agent/` | `agent.Agent`, model requests, tool observations, and session updates |
| Provider-neutral model behavior | `internal/model/`, `internal/provider/` | `model.Model` and optional capability interfaces |
| Tool definition and dispatch | `internal/tool/` | `tool.Tool`, `tool.Runtime`, and `tool.Registry` |
| Tool and resource authorization | `internal/policy/`, `internal/authz/` | `policy.Engine` plus lifecycle authorization where applicable |
| Workflow scheduling and state merge | `internal/graph/` | `graph.Graph`, `graph.Executor`, checkpoints, and cancellation |
| Runtime persistence | `internal/store/` | `store.Store` and both SQLite/in-memory behavior |
| Project lifecycle authority | `internal/planning/` | persisted directive, actor-bound claims, evidence, and transitions |
| Events and consumers | `internal/event/`, `internal/cli/`, `internal/gui/` | sequencing, filtering, backpressure, redaction, and presentation |
| Workspace and atomic filesystem operations | `internal/fsx/` | containment, symlink rejection, staging, sync, and replacement |
| Code indexing and patching | `internal/codeintel/` | current indexed reads, bounded context, and patch validation |
| YAML loading and validation | `internal/config/` and feature loaders | Go structs, defaults, diagnostics, examples, and `docs/schemas/` |

Do not move logic into `runtime` merely because it is the composition root.
Place behavior in the package that owns the invariant, and keep `runtime` wiring
thin unless orchestration itself is the behavior under test.

## Key Contracts to Trace

Before changing one of these boundaries, identify both producer and consumer:

- `model.Model` is the minimal streaming provider contract; optional model
  capabilities must remain optional and executable only when implemented.
- `tool.Registry` resolves and dispatches tools, but policy and lifecycle gates
  must authorize model-requested side effects before execution.
- `policy.Engine` owns tool, path, command, and network decisions. Its result is
  not a substitute for Prime Directive lifecycle authorization.
- `graph.Executor` owns readiness, bounded parallel execution, deterministic
  merge ordering, cancellation, and checkpoint behavior.
- `event.Bus` separates best-effort presentation subscribers from reliable
  persistence subscribers; changing delivery semantics affects both producers
  and consumers.
- `store.Store` is implemented by persistent and in-memory stores. Contract
  changes normally require matching behavior and tests for each implementation.
- `fsx.StageWrite`/`AtomicWrite` preserve same-file replacement semantics.
  Multi-file patch commits are sequential and can be indeterminate after a
  partial commit, so callers must not claim transactionality across files.

## File Ownership and Coupling Checklist

Complete this checklist before the first production edit:

- [ ] Name the owner package and target symbol.
- [ ] Confirm each proposed file is in scope; explain every file outside the
      owner package.
- [ ] Find all direct callers of a changed function, constructor, or method.
- [ ] Find every implementation and compile-time use of a changed interface.
- [ ] Trace serialized fields through producer, storage, and consumer.
- [ ] For configuration changes, inspect Go types, defaults, merge precedence,
      validation, example YAML, and the matching schema/documentation.
- [ ] For persistence changes, inspect migrations, SQLite behavior, in-memory
      behavior, restart/load paths, and rollback compatibility.
- [ ] For event changes, inspect event creation, sanitization, persistence, CLI,
      and GUI consumers.
- [ ] For concurrent code, identify lock ownership, cancellation propagation,
      ordering rules, and race tests.
- [ ] For filesystem, command, network, sandbox, or lifecycle work, identify
      every authorization gate and its denial tests.
- [ ] Identify focused tests and the smallest broader regression set.
- [ ] Confirm no unrelated changed file will be touched.

Repeat the checklist if the implementation crosses a package boundary not named
in the original slice.

## Security Invariants

These rules are non-negotiable. Preserve them even if acceptance criteria omit
security details:

1. **Model output is untrusted.** A tool must be exposed to the agent and pass
   policy checks before dispatch.
2. **Authorization fails closed.** Missing or unknown policies deny access;
   deny patterns win over tool allow patterns, and empty filesystem operation
   allow lists deny that operation.
3. **Paths remain contained.** Preserve canonical workspace resolution, parent
   traversal rejection, outside-path rejection, symlink-component rejection,
   and non-directory ancestor checks for reads and writes.
4. **Command filters are not isolation.** Token denial is defense in depth, not
   shell parsing. Do not describe it as complete command authorization or use it
   to justify broader command access.
5. **Sandbox labels remain honest.** `trusted-local` is not a filesystem,
   network, CPU, or memory isolation boundary. Container restrictions belong in
   Go and the actual Docker execution specification.
6. **Lifecycle and policy authorization are independent.** Product writes and
   commands by an executor require its actor-bound unsettled claim. Verification
   permits verification commands only and does not grant product-write access.
7. **Safety algorithms stay in Go.** YAML may select declarative values; it must
   not implement policy evaluation, path containment, process isolation,
   checkpoint integrity, redaction, locking, or scheduling algorithms.
8. **Security-relevant invalid configuration does not silently activate.** Keep
   source-aware diagnostics and fail-closed behavior.
9. **Cancellation and limits remain effective.** Do not introduce unbounded
   goroutines, output, retries, graph execution, or background processes.
10. **Evidence and logs contain no secrets.** Report identifiers, hashes,
    counts, and redacted summaries rather than credentials, raw sensitive
    payloads, or command arguments that may contain secrets.

Any change to one of these invariants requires explicit scope, negative tests,
and escalation before implementation.

## Test-First Workflow

1. **Establish a baseline.** Run the narrow existing package test without cache:

   ```bash
   go test -count=1 ./internal/<owner-package>
   ```

   Use `./cmd/forge` or another exact package path when that is the owner. If the
   baseline fails, save the command and failure and stop.

2. **Write one failing test.** Name it for the required behavior. Prefer a table
   row when the file already uses table-driven tests. Include denial and boundary
   cases when the behavior touches an invariant.

3. **Prove the test is red for the right reason.** Run only the new test first:

   ```bash
   go test -count=1 ./internal/<owner-package> -run '^TestExactName$'
   ```

   A compile error caused by an intentionally not-yet-added API is acceptable
   only when the task explicitly changes that API. An unrelated failure is not
   valid red evidence.

4. **Make the smallest production edit.** Implement only enough behavior to
   satisfy the active criterion. Do not refactor neighboring code unless the
   test cannot pass safely without it and the refactor is added to scope.

5. **Prove focused green.** Re-run the exact test, then the owner package:

   ```bash
   go test -count=1 ./internal/<owner-package> -run '^TestExactName$'
   go test -count=1 ./internal/<owner-package>
   ```

6. **Run coupled tests.** Test the directly dependent package and every modified
   implementation of a shared interface.

7. **Run repository gates.** Before completion, run:

   ```bash
   make check
   make test
   ```

   Run `make race` for concurrency, cancellation, registry, event, store, graph,
   session, or shared-state changes. Run `make smoke` for CLI startup or command
   changes. These match the repository's CI gates; CI also builds CLI and GUI.

8. **Map evidence to acceptance criteria.** A passing command is evidence only
   when its assertions exercise the stated criterion.

Do not delete, weaken, skip, or over-mock an existing test to obtain green.

## Atomic Edit Expectations

- Make one logical edit at a time: test, implementation, wiring, then docs.
- Use the smallest patch that uniquely targets the intended code. Re-read the
  changed block immediately after applying it.
- Format only changed Go files with `gofmt`; do not use broad formatting to
  rewrite unrelated files.
- Inspect the diff after each logical edit. Unexpected paths or hunks are a stop
  condition.
- Preserve public names, error semantics, serialized fields, and ordering unless
  the task explicitly changes them.
- Do not combine renames, file moves, dependency updates, generated artifacts,
  and behavior changes in one slice.
- For crash-sensitive single-file writes in Forge code, use the established
  `internal/fsx` staging and atomic-replacement path rather than direct truncate
  and rewrite.
- Do not claim a multi-file operation is atomic. If a sequential commit reports
  that some files were committed before failure, stop and report the exact
  indeterminate set before any retry.
- Leave the workspace in a buildable, testable state after every completed
  slice. Do not hide unfinished work behind an unrelated fallback.

## Evidence Format

Return completion evidence in this exact structure:

```text
Result: PASS | BLOCKED
Task: <task identifier and one-sentence behavior>
Scope completed: <acceptance criterion IDs>

Files changed:
- <path>: <one factual change>

Acceptance evidence:
- AC-1: <test name or direct observation and why it proves the criterion>

Commands:
- `<exact command>` -> PASS (exit 0; <salient package/test summary>)
- `<exact command>` -> FAIL (exit <n>; <concise failure>)

Security/integrity checks:
- <invariant>: preserved by <test or inspected path>

Workspace notes:
- Pre-existing changes: <paths or none>
- Residual risks/untested paths: <facts or none>

Rollback:
- <minimal files or behavior to revert and any data consideration>
```

Do not report “tests pass” without commands. Do not paste unbounded logs; include
the exit status and the smallest output excerpt that identifies the result. A
blocked report must include the last verified fact, the precise unknown or
conflict, and one concrete question or proposed split.

## Stop and Escalate Conditions

Stop editing, preserve the current workspace, and report evidence when any of
these occurs:

- `SPEC.md`, `package-map.md`, the task specification, or a required contract is
  missing or internally contradictory.
- Acceptance criteria are not observable, conflict with non-goals, or permit
  multiple materially different behaviors.
- The change exceeds the default slice limits or crosses an unplanned package
  boundary.
- A public API, YAML schema, persisted shape, migration, or compatibility promise
  must change but is not explicitly in scope.
- A security invariant, lifecycle gate, sandbox boundary, redaction rule, or
  authorization default would change.
- Existing focused tests fail before the edit, or the new test cannot be made to
  fail specifically for the intended missing behavior.
- Concurrency ordering, cancellation, transaction boundaries, or restart
  semantics cannot be established from source and tests.
- The task requires a new dependency, network access, credentials, destructive
  command, or modification outside the workspace without explicit approval.
- The working tree contains overlapping user changes.
- A patch or file operation partially commits, reports an indeterminate state,
  or changes an unexpected file.
- Full required verification cannot run in the available environment.

Escalation is a correct outcome. Do not compensate for missing information by
adding permissive defaults, bypasses, broad retries, silent fallback, or extra
scope.

## Reusable Task-Spec Template

Copy and complete this template before assigning implementation to a smaller
model:

```markdown
# Task: <imperative, behavior-focused title>

## Objective
<One observable end-state in 1-2 sentences.>

## Governing Sources
- Product specification: `SPEC.md` -> <section>
- Package ownership: `docs/development/package-map.md` -> <package/recipe>
- Public/security contract: <exact doc/schema/source paths>

## Scope
- Owner package: `<path>`
- Allowed production files: <explicit paths or symbols>
- Allowed test files: <explicit paths>
- Observable behavior to change: <current -> required>

## Non-Goals
- <behavior, refactor, package, platform, or migration that must not change>
- <second explicit exclusion>

## Invariants
- <security, compatibility, ordering, persistence, or cancellation rule>

## Acceptance Criteria
- AC-1: Given <state>, when <action>, then <observable result>.
- AC-2: Given <boundary/failure state>, when <action>, then <safe result>.

## Tests
- Baseline: `<exact existing command>`
- Red test: `<package and proposed exact test name>`
- Focused green: `<exact command>`
- Coupled regression: `<exact package commands>`
- Repository gates: `make check` and `make test`
- Conditional gates: <`make race`, `make smoke`, or none with reason>

## Evidence Required
- <acceptance criterion -> test/observation mapping>
- <security or integrity check>

## Rollback
- Code: <smallest files/symbols to revert>
- Data/config: <compatibility or cleanup step, or "none">
- Rollback verification: `<exact command>`

## Stop/Escalate Triggers
- <task-specific ambiguity or boundary>
- <condition that requires reslicing or approval>
```

### Example slice

For a path-authorization defect, assign only the failing containment case to
`internal/fsx` or `internal/policy`, not containment, command filtering, and UI
diagnostics together. Read the policy contract, identify the actual owner from
the package map, add a focused rejection test, make the minimum owner-package
change, then run the owner tests, direct policy dependants, `make check`, and
`make test`. If the fix requires relaxing symlink rejection or workspace
containment, stop: that conflicts with a security invariant and requires an
explicitly reviewed task rather than a larger patch.
