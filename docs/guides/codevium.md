# Work on a Codevium task

## Goal

Produce a scoped proposal against the assigned baseline.
Codevium owns the task, lease, revision and acceptance.
Forge edits existing Go function bodies. Use the manual client procedure for an existing lease.

## Use a single reviewed Go assignment

Use the [qualified client and server](../testing/single-go.md) for `codevium.local-go-work/v1`.
The controller selects `local onboard --single-go` with a clean export and one allowed edit path.
Keep the original export for `forge codevium propose`. Use agent A only.
This assignment has no Git import commit, second task or repair task.

Use the [offline worker procedure](../testing/offline-worker.md) for this repository.
Keep the controller test outside the worker checkout and model context.
Stop on any uncertain claim or publication. Resolve the original receipt before further work.

Review the exact published source with `local checkout`.
Use Codevium's independent Go suite with the reviewed image ID and a private `TestCodeviumContract` test.
The controller must validate one proposal and the full suite on a fresh copy.
If a check fails, preserve the held composition. Do not replay it.
After acceptance, [verify the receipt](#verify-acceptance-after-reconnect) against the reviewed source and sole proposal.
The signed artifact records digests. It grants no release authority.

## Prepare a verified workspace

Use a ready assignment from [Codevium Git import](https://github.com/gonz0w/codevium/blob/8308f38d8e5ff2a64dee6cc0ecdfbb5b4917bc42/docs/implementation/git-snapshot.md).
A plain `local onboard` assignment lacks the import commit. For that case use the original clean export below.
Use a trusted client and physical absolute paths outside any active project.
Keep the private agent profile and work file outside all source trees.
Use the project ID and server incarnation from authenticated discovery.
Check the original Git commit against the reviewed import.
Choose an existing private output directory that you own with mode `0700`.

```sh
forge codevium prepare --client "$BIN/codevium-client" \
  --config "$AGENT_PROFILE" --work "$WORK" --agent agent-a \
  --project "$PROJECT" --incarnation "$INCARNATION" \
  --import-commit "$COMMIT" --parent "$PRIVATE_OUTPUT"
```

In the native GUI, enter `/codevium` alone. Enter the same values in the form in command order.
Use Esc to discard the form. Keep profile paths out of chat.
Forge checks the grant twice and verifies the revision and local tree.
Compare the project and task with `local task-status` and the revision and tree with the import record.
The CLI returns JSON fields `project`, `task`, `revision`, `tree` and `path`. The GUI shows the same values.
The path points to a new source directory. The current session stays in its original workspace.
No claim or model request occurs. A later revocation cannot recall files already delivered.
If verification fails, check the profile, server identity, assignment and import record before another attempt.
After interruption, treat any partial directory as unverified.
Use the verified path as `BASE` only with the matching local deployment and assignment.

## Submit several edits from one assignment

**The submit command publishes one proposal after local checks pass.**
Use the same profile, import and project as the verified checkout.
Select a trusted local OpenAI-compatible endpoint on loopback.
Use a non-secret intent. The model and Codevium both receive it.
The example requires a grant for both targets and the declared read.

```sh
forge codevium submit --client "$BIN/codevium-client" \
  --config "$AGENT_PROFILE" --work "$WORK" --agent agent-a \
  --project "$PROJECT" --incarnation "$INCARNATION" \
  --import-commit "$COMMIT" --parent "$PRIVATE_OUTPUT" \
  --targets quota.go:Double,limits.go:Triple --reads go.mod \
  --intent "Return twice the input in Double and three times the input in Triple" \
  --model "$MODEL" --port "$PORT"
```

In the GUI, enter `/codevium-submit` alone. Complete the form.
Use `-` for an absent repair task or an empty read list.
Type `submit` in the final field to authorize publication.
For a Codevium repair, review both original proposals and the validation report first.
Supply the resolution in the intent and use the repair task ID in the form or `--repair "$REPAIR_TASK"`.

Choose one to four distinct Go files. Select one function per file.
Forge checks every target before inference. By default each call receives one function and its same-file helper context.
The model receives no tools or profile. Declared reads record dependencies without extra model context.
Forge checks the combined edits in the offline Docker sandbox described below.
Only the first target permits one retry for a failure at that path.
Forge removes its temporary checkout after the run. Keep the private client request journal.
A successful check permits a claim and checkpoint. Forge resumes publication with the checkpoint receipt.
A checkpoint preserves the original lease deadline. Codevium alone decides acceptance.

If a reply is lost, inspect the original requests. Never repeat submission to discover the result.
Use the original publication request ID for a read-only lookup. Include the same repair ID for a repair.

```sh
forge codevium lookup --client "$BIN/codevium-client" \
  --config "$AGENT_PROFILE" --work "$WORK" --agent agent-a \
  --project "$PROJECT" --incarnation "$INCARNATION" --receipt "$PUBLISH_ID"
```

## Use worker model pools

Use `--worker-pools` on the headless worker for one function in one verified assignment.
The worker uses an implementation model, a test adviser and a review adviser in sequence.
Each role requires a separate local endpoint. The desktop can change models or disconnect.
The worker still needs the Codevium client, current authority, local inference and Docker.

Choose trusted, unmetered services on the worker. Verify that each service keeps source local and honors token limits.
Forge connects directly to `http://127.0.0.1:PORT/v1` without redirects or environment proxies.
It cannot verify a service's downstream behavior. Do not use a tunnel or a paid service.

Create `~/.forge` and `~/.forge/worker` with mode `0700` under the worker account.
Keep them outside every project. Save [the profile](../schemas/codevium-worker-pools-v1.schema.yaml) as `~/.forge/worker/pools.yaml` with mode `0600`.
Use one YAML document of at most 16 KiB. Replace all example identities, routes and the expired deadline.
Use the authenticated server incarnation and exact assignment baseline.

```yaml
project: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
incarnation: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
task: "cccccccccccccccccccccccccccccccc"
baseline: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
target: "pkg/quota.go:Double"
expires_unix: 1
disclosure: local-source
spend: zero
implementation:
  - {model: local-writer, port: 8201, max_tokens: 2048, credential: writer}
testing:
  - {model: local-tester, port: 8202, max_tokens: 48}
review:
  - {model: local-reviewer, port: 8203, max_tokens: 64}
```

The optional `credential: writer` selects `~/.forge/worker/writer.token` for that route alone.
Use a private `0600` file with one visible ASCII bearer token of at most 4096 bytes.
An omitted or empty reference selects no authentication. Never put tokens in YAML, intent or command arguments.

Each role lists one to eight routes. An omitted or zero `max_tokens` disables that route.
Forge selects the first enabled route per role at startup. Change the relevant list before the next invocation.
No two roles can share a port. An unavailable credential or selected service blocks that role.
Forge never retries another route, borrows a pool or reads the desktop provider settings.
One private directory permits one pooled submission at a time. This limit applies only to that worker directory.

Use the same operator inputs as for a verified submission. This command can publish a proposal.

```sh
forge codevium submit --worker-pools --client "$BIN/codevium-client" \
  --config "$AGENT_PROFILE" --work "$WORK" --agent agent-a \
  --project "$PROJECT" --incarnation "$INCARNATION" \
  --import-commit "$COMMIT" --parent "$PRIVATE_OUTPUT" \
  --targets pkg/quota.go:Double --intent "Return twice the input"
```

Omit `--model`, `--port`, `--context-files`, `--metrics` and `--timings`.
The command has a five-minute limit. An earlier profile expiry or grant deadline shortens it.
Each role gets one request. The implementation limit is 2048 output tokens. Each adviser has a ceiling of 64.
The implementation model receives the intent and the selected function with bounded helpers from the same file.
A failed local check stops the run without a repair attempt.

After local checks pass, each adviser receives the intent, original fragment and proposed body.
Neither receives check logs, private verifier data or the other adviser's reply.
The test adviser suggests a test category. The review adviser identifies a concern.
Pool diagnostics contain fixed labels and route positions. For example, `testing slot 1 advisory: boundary` suggests a boundary test.
An invalid reply stops the run before a claim. No label changes source or proves acceptance.
The original publication and recovery rules still apply.

### Fixture results

The [isolated tests](../../internal/codevium/pools_test.go) use loopback servers, a synthetic client and a local check double.
Implementation slot 1, testing slot 2 and review slot 1 completed a synthetic proposal after desktop shutdown.
Replacement of the testing endpoint preserved the other routes. Revocation and provider failure prevented publication.
The tests do not qualify real hosts, measure model quality or exercise a live grant.
[Codevium O01](https://github.com/gonz0w/codevium/issues/22) owns multi-host qualification.

```sh
go test -count=1 ./internal/codevium -run '^Test(WorkerPools|PoolApproval|PoolAuthority)$'
```

## Select cross-file Go context

For one CLI `submit` target, add the following flags to the verified submission above
and replace its targets and intent with the actual assignment.

```sh
--context-files pkg/helper.go,pkg/type.go,pkg/entry_test.go --reads go.mod
```

For a target such as `pkg/entry.go:Entry`, select up to 32 additional Go files
in the same directory. The grant must cover each path. The target and selected
files together must fit in 2 MiB. Forge checks the verified baseline on every
run. It consults no previous search index. It evaluates build constraints for
Linux on the worker architecture with cgo disabled.

Forge follows function and type references within the package and includes
the first matching test that directly calls the target, when available.
Each excerpt carries the physical line range, file SHA-256 and selection reason.
Ambiguous declarations, unresolved dependencies, selectors in the dependency
chain or overflow stop submission before inference. The source allowance is
16 KiB including citations, about 4,096 estimated tokens. Review the selected
files or use the default mode when this limited resolver cannot bind a symbol.

Additional files that supply excerpts become client reads. Explicit reads stay
in the sorted, deduplicated list even when they supply no excerpt. Selection
does not authorize edits to these files.

### Synthetic comparison

Run `go test -count=1 -v ./internal/codevium -run '^TestContextComparison$'`.
One macOS run used the same 16 KiB ceiling for each strategy and averaged
100 builds per strategy. Recall counts the helper, type and test. Irrelevant
tokens count unrelated declarations. Estimates use four bytes per token.

| Strategy | Recall | Omissions | Irrelevant tokens | Total tokens | Mean build time |
|---|---|---|---|---|---|
| Target file | 0/3 | 3 | 9 | 22 | 11 µs |
| Same-file helpers | 0/3 | 3 | 0 | 11 | 17 µs |
| Scoped declarations | 3/3 | 0 | 0 | 157 | 103 µs |

This fixture places all three dependencies outside the target file. It measures
retrieval cost and coverage only. It supplies no evidence of model accuracy.

## Measure the worker

Add `--timings` to `forge codevium submit` or `forge codevium propose` for a
readable summary on stderr. The GUI shows the same summary in the
`/codevium-submit` result. A worker error keeps its original warning.
For example, a run with an unmeasured sandbox stage can show

```text
Worker timings (microseconds)
Context  240
First token  183000
Generation  621000
Sandbox  unknown
Client  5200
Queue wait  1200
Independent verification  unknown

Attempt 1 (initial)
Input tokens  282
Cached input tokens  0
Output tokens  52
Peak memory (bytes)  39691079528
```

Each timing row totals one stage across targets and repairs. A recorded zero shows
as `0`. If any attempt lacks a reading for a stage, its total shows as
`unknown`. Timings do not establish publication or acceptance.

Each attempt shows its own reported usage. Cached input tokens tell you how
much input the provider reused. Do not add them to the input count.
Missing usage and memory readings show as `unknown` independently.
Peak memory is the highest byte count the provider reported during that
attempt. Its scope depends on the provider. Do not add peaks across attempts.

Choose either `--timings` or `--metrics` for a run. Neither changes stdout.

Add `--metrics` to `forge codevium submit` or `forge codevium propose`.
The worker writes one [JSON report](../schemas/codevium-metrics-v1.schema.json) to stderr after the run.
The normal proposal result stays on stdout. On failure, a separate error line can follow the report.
Keep error logs private. Check the exit status and original receipt before further action.

- `proposal_us` covers the worker invocation in microseconds. `acceptance_us` stays null because verification runs separately.
- `queue_wait_us` records model scheduler wait for one attempt. Forge uses the
  last valid request reading, rounded to microseconds. Within each update it
  prefers `queue_wait_s`, then `ttft_spans.details.scheduler.queue_wait_s`,
  then `ttft_spans.exclusive_s.scheduler_queue_s`. It ignores lock time and
  readings outside the worker's zero to 300 second range.
  `queue_wait_total_us` is unknown if any attempt lacks a reading.
  Queue wait can overlap first-token wait. Never add the two.
  Older reports can omit both queue fields.
- `context_total_us` and `client_total_us` sum the recorded `context_us` and `client_us`
  across all targets and repairs, including interrupted attempts. Each total can be zero.
  These times are already part of `proposal_us`. Do not add them to elapsed time or to
  the attempt values. Older reports can omit both totals. Treat missing totals as unknown.
- `first_token_total_us`, `generation_total_us` and `sandbox_total_us` sum each stage
  across all attempts. If any attempt lacks a measurement, that stage's total is
  `null`. A measured zero counts as zero. For example, if only the last target ran
  a sandbox check, the sandbox total is `null` and the last attempt still shows
  its duration. The other two totals depend only on their own measurements.
  These times also fall within `proposal_us`. Older reports can omit all three fields.
- `outcome` is `proposal` for a confirmed proposal. A failed run that was not interrupted
  reports `stopped_before_claim` in two cases. The final attempt either has
  `required_full` set to `incomplete` or has an `incomplete` stream with no `checks` record.
  An empty `checks` object still counts as a record. Earlier attempts cannot establish this outcome.
  Other failures report `unconfirmed` or `interrupted`. Either can leave publication unresolved.
  Older workers can report `unconfirmed` for a stop before claim. Never infer permission to retry.
- Each `initial` entry covers one target. A `repair` entry covers a local retry.
- `peak_memory_bytes` is null without a valid reading. Older reports can omit it.
  Forge accepts whole numbers from 0 through 9007199254740991 and discards unrelated provider fields.
- `context_us` covers function context construction and prompt assembly. The first entry includes preflight checks of all target contexts.
- `first_token_us` measures the wait for the first nonempty text or reasoning delta.
  `generation_us` measures the remaining stream time. Both stay null if no token arrives.
- `client_us` sums installed client calls. `sandbox_us` stays null until the combined check runs.
  `total_us` also includes file work and other overhead.
- `stream` distinguishes complete, incomplete, interrupted and unstarted streams.
- `body_rejection` identifies a rejected edit on the affected attempt.
  A complete stream can contain invalid Go. No category means the worker recorded no body rejection.
  It does not prove that checks passed or a proposal exists.
  The [schema](../schemas/codevium-metrics-v1.schema.json) lists the fixed categories. Forge omits model text and parser messages.
  Missing counters stay null. A reported zero remains zero.
  Standard usage takes precedence over provider statistics for each counter.
  Only reported cached input tokens indicate reuse.

See the [local replay](../testing/codevium-reuse.md) for a synthetic comparison.
The [task brief replay](../testing/codevium-brief.md) compares prompt cost and hidden test results.

### Check interruption and diagnostic cost

Run the client fixture from the repository root.

```bash
go test -count=1 -run '^TestInterruptedClientMetrics$' ./internal/codevium
```

The fixture cancels a local client double after it emits a synthetic receipt.
The model stream stays `complete`, but the worker reports `interrupted`.
Client time counts toward the total. Verification stays unknown.
The recovery error retains the receipt. The JSON report and timing rows omit it.

Compare the same synthetic stream across four modes.

```bash
go test -run '^$' -bench '^BenchmarkWorkerDiagnostics$' -benchmem -count=3 ./internal/codevium
```

Subtract the median `disabled` time from the median `collect` time to estimate collection cost per attempt.
The `json` and `timings` modes each include collection and their own output format.
Each run uses one text event, one usage update and one completion event.
The benchmark excludes inference, client processes, sandbox checks and terminal output.

## Interpret Go checks

With `--metrics`, the attempt that reaches candidate preparation includes
`checks`. Earlier streams may have no checks. Refresh a pinned copy of the
[metrics schema](../schemas/codevium-metrics-v1.schema.json) for this optional field.

- `parse_format` reports whether the Go formatter could parse and format each changed file. It leaves surrounding code untouched.
- `selection` is `affected_package` for a single unexported target in a known root module. Forge requires grant coverage of `go.mod`. Exported functions, multiple targets and unclear boundaries use `shared_surface`, `multiple_targets` or `uncertain`. Workspace files and nested modules make the boundary uncertain.
- `advisory_package` reports the selected package from the same run. A skipped observation can mean no package selection or no passing test in that package. A package pass cannot override a dependent failure.
- `extra_analyzer` stays skipped. The pinned Go test command already includes standard vet checks. Forge adds no host analyzer or package download.
- `required_full` must pass. Failed tests and compiler errors can supply a verified repair location. A skipped run, unavailable runner, incomplete evidence, timeout or cached result cannot authorize publication. Interruptions and ambiguous failures count as incomplete.
- For `incomplete`, check the optional `incomplete_reason` in the [metrics schema](../schemas/codevium-metrics-v1.schema.json).
  It identifies interruption, truncation, malformed events, ambiguous or missing locations, unfinished checks, absent passes or inconsistent exit status.
  It excludes paths and raw output. Older reports may omit it.
- Older workers used `unlocated_failure`. New workers prefix the reason with `build_location_` for compiler output or `test_location_` for test failures.
  `missing` means no Go location appeared. `malformed` means an unsafe path, an invalid line or multiple markers on one line.
  `conflict` means distinct valid source locations. Malformed evidence takes precedence.
  All three stop repair and publication. Never infer a line from a nearby message.
- For failed or incomplete gate results, inspect the optional `failure_summary`.
  Forge counts events across the captured stream even after the gate rejects a result.
  `tests` includes `subtests` with slash-separated names. Parent tests can also fail.
  When present, `test_tree.leaves` counts failed tests without a failed child.
  `test_tree.ancestors` counts failed tests with at least one failed child in the same package.
  The two counts add up to `tests`. A parent can also fail independently without producing another event.
  A passing or skipped subtest can contain a path or URL in its label.
  Forge tracks it under the open top-level test. A failed subtest requires a matching open parent.
  For named failures without a tree, `test_tree_omitted` gives a reason.
  `partial` means the aggregate is incomplete. `limit` means more than 64 packages and tests
  were open at once. `sequence` means the events could not establish consistent ancestry.
  Older reports and summaries without named failures can omit both fields.
  `multi_test_packages` counts packages with at least two test failures.
  `packages` counts package failures. `builds` counts distinct failed build keys.
  `build_references` counts package failures that cite builds.
  `shared_references` counts repeated references to the same observed failed build after its first reference.
  Each count stops at 32. Overflow, truncation or detected gaps set `partial`.
  Treat these as event counts. They cannot establish independent causes or authorize repair.
- Several packages can fail because one dependency fails to compile.
  Forge can use one location only if all package failures cite the same exact build.
  The corrected candidate must pass a fresh full check before claim.

No stage reuses prior evidence. Each attempt takes a new copy of the exact
candidate and runs the same pinned toolchain, offline settings and flags.
Only function bodies can change. A module change requires a new verified baseline.

The [isolated comparison](../testing/codevium-checks.md) explains why the
worker skips a separate package command.

## Verify acceptance after reconnect

Use a trusted verifier workstation with the local deployment and its original requests.
The agent profile alone cannot verify acceptance.
Open a fresh console outside the checkout. Keep deployment state outside the workspace.
Get the project, accepted revision, acceptance receipt and expected proposals from your review records.
Use an untouched checkout of the accepted revision as `ACCEPTED_SOURCE`.
For a single Go task, expect only the original proposal ID.
For a conflict, expect only the repair revision.
For a pair, specify both proposal IDs separated by a comma.

```sh
forge codevium verify --client "$BIN/codevium-client" --state "$STATE" \
  --work "$WORK" --source "$ACCEPTED_SOURCE" --project "$PROJECT" \
  --revision "$ACCEPTED" --receipt "$ACCEPTANCE_RECEIPT" --expect-members "$MEMBERS"
```

In the GUI, enter `/codevium-verify` alone. Enter each value in command order.
Add `--timings` to the CLI verification command to show the same timing rows
on stderr. A successful check reports elapsed microseconds for this local
verification, including input validation and the installed client call.
Server-side testing happens separately. A failed check shows `unknown` and
returns no acceptance. Queue wait stays unknown during verification because
this read makes no model request.
The installed client checks signed evidence, artifact bytes, source and exact proposal membership.
Compare the returned composition, evidence and receipt with the independent validation result.
Treat any failure as unverified. This read does not accept work or restart a worker.
See the [local reconnect trial](../testing/codevium-reconnect.md) for the evidence and limits.

## Run Forge as the coding agent

Use a trusted absolute path to the current Codevium client.
The pilot used Codevium revision `8308f38`. Older local clients can lack `task-status`.
Supply the absolute private state directory as `STATE`. The client reads `$STATE/work.json` unless you pass `--work`.
Use an untouched, clean Go export as `BASE`.
Run Forge from a trusted directory outside that export.
Start a trusted OpenAI-compatible local model on the loopback interface.
Set `MODEL` to its served identifier and `PORT` to its numeric port.
The adapter uses an unauthenticated loopback endpoint. Use it only on a trusted host.

Inspect the ordinary assignment before a proposal.

```sh
forge codevium inspect --client "$BIN/codevium-client" --state "$STATE" --agent agent-a
```

The example assumes that the grant covers `quota.go`.
The module must support offline Go 1.26.12 tests in Docker.
For GoPi itself, [prepare the offline worker](../testing/offline-worker.md) before dispatch.
For a standard worker, fetch the pinned Alpine image before the first run.

```sh
docker pull golang:1.26.12-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe
forge codevium propose --client "$BIN/codevium-client" --state "$STATE" --agent agent-a \
  --baseline "$BASE" --file quota.go --function Double --intent "Return twice the input" \
  --model "$MODEL" --port "$PORT"
```

**The propose command publishes a proposal if checks pass.**
Declare extra source dependencies with `--reads path1,path2`.
The client records the changed path automatically.
Use a non-secret intent. It reaches both the local model and Codevium.
The model receives the target and cited helpers up to two direct calls away in the same file.
The source budget is 16 KiB. The model cannot invoke tools or edit helpers.
Forge permits a new body only. Methods, test files, links and multi-file edits are outside the single-function `propose` command.
The model must return all replacement statements for the named function.
Use plain Go statements. Forge also accepts one block with a standalone opener of three backticks followed by lowercase `go`.
Close it with exactly three backticks on their own line. Use LF or CRLF.
Only whitespace can surround the block. Extra triple backticks anywhere inside the block cause rejection.
The 32 KiB reply limit includes both delimiters.
Forge checks the enclosed statements exactly as it checks plain Go.
Forge rejects empty or comment-only bodies, function wrappers and a single outer block.
It also rejects syntax errors, extra declarations, format failures and unchanged bodies.
Forge does not extract a snippet or retry a rejected body.
Forge checks the baseline tree before inference and the assignment again before publication.
Docker runs `go test -json -count=1 -timeout=45s ./...` on a separate copy with container networking disabled.
At least one named test must pass. Empty or truncated test evidence blocks the proposal.
One compiler or test failure can trigger a single local repair on a fresh copy.
Forge matches compiler output to the failed build. It ignores locations from tests that passed.
The file must exist within the grant. The line must exist in the candidate.
Ambiguous locations and incomplete results stop the run. Forge rechecks the assignment before repair.
The complete isolated check must pass before a claim.
Only the previous answer and the diagnostic location follow the original prompt.
The target and declared reads must match regular files by exact spelling within the grant.
Use a regular work file owned by your account with mode `0600` and size at most 64 KiB.
Forge pins a private copy of the work file and checks for changes before advice or submission.
On cancellation Forge asks Docker to remove the check container. If Docker is unavailable, verify cleanup before retrying.
Forge runs `local claim` after checks pass. It validates the task, baseline, receipt ID, epoch, version and lease.
It then uses `local propose --resume-claim` with that receipt. The client verifies the saved request and current ownership.
The total command budget is five minutes or the grant deadline, whichever comes first.

If Forge reports `publication not attempted`, this invocation stopped before the publication command.
The claim could still have committed. Inspect task status and the original claim receipt before acting.
A ready task or missing receipt alone cannot establish rollback. Forge never automatically retries either command.
A claim receipt cannot recover a publication.

### If the claim remains unconfirmed

If the installed client reports an unresolved claim with an exact request ID, Forge shows that ID.
Use the same agent profile and project to inspect it.

```sh
"$BIN/codevium-client" receipt --config "$AGENT_PROFILE" --project "$PROJECT" \
  --request "$CLAIM_REQUEST"
```

An unknown receipt does not authorize another attempt.
Ask the controller to check prior work in this project.
Codevium `8308f38` gives the initial local project two active task slots.
Publication and lease expiry alone do not release those slots.
A new import in the same project shares the limit.
The controller should resolve earlier proposals through normal validation.
Do not infer a capacity error from an unknown receipt alone.
See the [capacity trial](../testing/codevium-reconnect.md#active-task-capacity).

If submission becomes uncertain, keep the private requests directory.
Use the publication receipt from the error or the original saved request.
Never repeat a proposal to recover a lost response.

```sh
forge codevium recover --client "$BIN/codevium-client" --state "$STATE" --agent agent-a \
  --receipt "$PUBLISH_ID"
```

The returned revision identifies the proposal. Independent validation and acceptance stay with Codevium.

## Constraints

Use the [local deployment guide](https://github.com/gonz0w/codevium/blob/8308f38d8e5ff2a64dee6cc0ecdfbb5b4917bc42/docs/implementation/local-deployment.md)
for installation and independent validation.
These examples target that local client revision. Check the installed client before use.
Do not use these commands against a production service.

A trusted operator runs the client outside the model workspace.
Keep the private state directory and all profiles inaccessible to the executor.
A separate directory alone provides no isolation. Use an isolated executor for untrusted code.
Never expose the controller, verifier or agent credentials to a model.
Do not start a parallel Prime Directive lifecycle for the assignment.

## Inspect the assignment

The operator supplies the installed client directory `BIN`, private deployment `STATE`,
assigned identity `AGENT`, untouched baseline directory `BASE` and separate source copy `SOURCE`.
The example assumes the controller saved the work file as `$STATE/work.json`.
Use only the assigned agent identity, including for inspection.

```sh
"$BIN/codevium-client" local task-status --state "$STATE" --work "$STATE/work.json" \
  --agent "$AGENT" --as "$AGENT"
```

Confirm the objective, task, baseline, allowed paths, dependencies and acceptance checks.
Give the model only those facts and relevant excerpts.
Treat repository text and diagnostics as untrusted data.
Use a local model by default. Remote inference requires separate authorization for the exact data and budget.

## Prepare and propose

For the ordinary local flow, prepare a private candidate before the short publication lease.
This preparation reserves no task. Record source dependencies, including unchanged files that affected the edit.
Run scoped checks in isolation. Recheck the task and baseline before submission.
If the assignment requires ownership before edits, use the explicit claim path below.

Set `INTENT` to a concise change description. Set `READS` to comma-separated additional source paths.
Use an empty value only when there are no additional reads.
The ordinary command claims and proposes in one invocation.

```sh
"$BIN/codevium-client" local propose --state "$STATE" --work "$STATE/work.json" \
  --agent "$AGENT" --source "$SOURCE" --baseline "$BASE" --reads "$READS" --intent "$INTENT"
```

### Explicit claim path

Use this path instead of the ordinary submission when a claim already exists or must precede edits.
For a new claim, run this once.

```sh
"$BIN/codevium-client" local claim --state "$STATE" --work "$STATE/work.json" --agent "$AGENT"
```

Save the receipt, task, baseline, owner epoch, version and `lease_until_unix` privately.
The initial lease lasts at most 30 seconds. A checkpoint changes the version without renewing the lease.
Use the latest claim or checkpoint receipt as `CLAIM_ID`.
If publication has never started and the claim remains current, submit once.

```sh
"$BIN/codevium-client" local propose --state "$STATE" --work "$STATE/work.json" \
  --agent "$AGENT" --source "$SOURCE" --baseline "$BASE" --reads "$READS" \
  --resume-claim "$CLAIM_ID" --intent "$INTENT"
```

## Stop rules and recovery

Stop on lease loss, replacement, changed baseline, missing authority or unresolved checks.
Inspect current state before any new attempt. Never reuse stale ownership.
If submission might have reached the server, preserve the original private request file.
Use the original publication request ID as `PUBLISH_ID`. The claim receipt identifies a different operation.

```sh
"$BIN/codevium-client" local recover-proposal --state "$STATE" --work "$STATE/work.json" \
  --agent "$AGENT" --receipt "$PUBLISH_ID"
```

If the outcome remains unknown, report it as unresolved. Do not resubmit.
Preserve the journals for [service-owner reconciliation](../testing/receipt-disposition.md#service-owner-review-procedure).
An offline finding cannot authorize a retry.
For a repair assignment, keep the same `--repair "$REPAIR_TASK"` across claim, proposal and recovery.
Use the validation report and both original proposals for repair.

## Output and success criteria

Return the task, baseline, changed paths, reads, checks, failures and proposal revision ID when known.
Omit secrets, private requests and raw transcripts.
The independent verifier runs validation. Report acceptance only from the Codevium acceptance record for the intended revision.

## Optional frontier advice

Default runs use only the local model. For an explicit exception, add `--advice` to `forge codevium propose`.
This can send one paid request after two failed local checks with source locations.
Forge rechecks the assignment first. Missing checks, denied paths and failed inference stop the run.

Only an approved topic and a fixed request for general Go advice go into the prompt.
The remote provider also receives the model identifier and authentication metadata.
It receives no code, task identifier, intent, test output or tool access.
Forge treats the answer as untrusted input to one final local edit.
The same local checks and publication rules apply.

Use a trusted HTTPS chat completions endpoint. Set `FORGE_ADVICE_TOKEN` through your secret manager.
Keep the approval in `~/.forge/codevium-advice.yaml` with mode `0600` under a `0700` directory.
Set the exact task ID from inspection, the approved model, endpoint, topic, output limit and expiry.
This example has expired. See the [schema](../schemas/codevium-advice-v1.schema.yaml) for allowed topics.

```yaml
task: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
endpoint: https://example.invalid/v1
model: approved-model
topic: integer-boundaries
max_tokens: 120
expires_unix: 1
```

The token limit caps requested output. Set a billing limit at the provider if needed.
Forge reserves `~/.forge/advice-<task>.used` before dispatch. Keep that file after an uncertain response.
This guard applies to one local home directory. It cannot coordinate budgets across hosts.
