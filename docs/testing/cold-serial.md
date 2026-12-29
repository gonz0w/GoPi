# Serial assignments with cold prompts

[GoPi #141](https://github.com/gonz0w/GoPi/issues/141) defined 24 distinct Go edits across 12 scenarios.
Codevium accepted eight scenarios. All 23 publication attempts had committed receipts.
Two compositions needed repair despite successful local checks. Keep independent verification and serial dispatch.

## What the counts mean

The two fresh-process runs used 14 new projects. Calendar and importer each ran twice with fresh assignments.
Every prompt reported zero cached input tokens. The table excludes the [first stop](#first-stop) on a shared process.

| Harness | Pairs started | Workers started | Publications confirmed | Accepted | Repair requested | Incomplete |
|---|---:|---:|---:|---:|---:|---:|
| `f1235e9` | 7 | 14 | 12 | 5 | 0 | 2 |
| `3c451f9` | 7 | 13 | 11 | 3 | 2 | 2 |
| Total | 14 | 27 | 23 | 8 | 2 | 4 |

The 14 projects had 28 fresh assignments. One worker never started because its predecessor failed.
All 23 workers who published passed the full sandbox check. The other four stopped before any claim.
Every published task had exactly one claim and one publication request.
The operator checked original receipts after restart. No publication was uncertain or repeated.
For each accepted pair, the verifier checked the source, both members and the signed decision.

The [earlier batch](serial-publication.md#twelve-pair-follow-up) repeated the same arithmetic tasks.
These [fixtures](../../internal/codevium/cold_cases_test.go) use synthetic data and common application rules.
They exercise single-function edits in a small service.
The tasks, prompt constraints and model lifecycle changed. These results cannot isolate the effect of cold prompts.

## Cold prompt rule

The [trial](../../internal/codevium/cold_test.go) requires positive input tokens and zero cached input tokens from explicit model usage.
The worker checks each attempt before it can claim the task. This includes local corrections.
Missing counts, estimates and cache hits fail the check. Model warmup alone says nothing about prompt reuse.

Each worker gets its own function and goal. The isolated Go check adds examples only to the sandbox copy.
The first batch used three local examples per task. The [follow-up](#edge-case-follow-up) uses four.
Codevium checks a separate example per function through HTTP after it builds the combined service.
The model does not see the expected outputs. Worker B waits for A's proposal.
Only two committed receipts and a verified, signed composition earn credit for a pair.
Stop all dispatch on any uncertain publication. Keep the deployment and original journals private.
Never replay a publication.

## First stop

At GoPi `0b4986f`, the first pagination edit referenced `math.MaxInt` without an import.
The full isolated check failed. The first call reported 112 input tokens and zero cached tokens.
The correction reported 163 cached tokens out of 192. The cold prompt rule stopped the worker before a claim.
The second worker and the other 11 pairs never started.

The journal showed the baseline import and objective setup only.
There were no task claims, task publications or acceptances. No publication needed recovery.
The operator preserved the deployment and stopped the trial services.

Two identical preflight probes had reported zero cached tokens.
The model used the stable AR profile with SSD session cache off and a 1 MiB session bank limit.
That configuration did not prevent reuse on the correction. Check the actual usage on every call.

## Fresh processes

At `f1235e9`, the operator used fresh assignments with explicit import limits.
The [test harness](../../internal/codevium/cold_model_test.go) started one local MTPLX process per prompt.
It waited for model readiness and the loopback socket. It stopped the process before the sandbox check.
Both the initial edit and any local correction require a new process and explicit usage.

Five pairs passed in order. Calendar stopped the run.
The operator audited the committed proposal and confirmed that the second worker made no request.
The separate importer run stopped on a fixture error. Neither pair earned acceptance credit.

| Scenario | Tasks | Result |
|---|---|---|
| Pagination | Page count and bounded window | Accepted |
| Text | Search key and Unicode preview | Accepted |
| Inventory | Available stock and pack size | Accepted |
| Logs | Level extraction and event runs | Accepted |
| Billing | Discount and billable minutes | Accepted |
| Calendar | Overnight hours and next weekday | Forge rejected the second function body before checks |
| Importer | Unique tags and column lookup | The goal requested `strings` but the file lacked that import |

All 14 calls reported zero cached tokens. Twelve workers passed the full isolated check and published.
After restart, the original receipts confirmed all 12 publications. Request filenames and hashes stayed unchanged.
The two incomplete pairs each had one committed proposal and no second claim.
The lowest free memory sample was 25%. The deployments used about 498 MiB.

## Seven new pairs

At `3c451f9`, the operator used new deployments for calendar and importer plus the five unstarted scenarios.
The weekday goal specified the return range and body format. The column fixture supplied its required import.
The examples and expected results stayed the same.

| Scenario | Tasks | Result |
|---|---|---|
| Calendar | Overnight hours and next weekday | Repair requested. From day 6 to day 2, the proposed function returned −4 instead of 3. |
| Importer | Unique tags and column lookup | Accepted |
| Telemetry | Rolling mean and longest streak | Forge rejected the first function body before checks. The second worker never started. |
| Routing | URL cleanup and prefix boundaries | Repair requested. The proposed path kept two leading slashes instead of one. |
| Queue | Capped backoff and paused jobs | Accepted |
| Storage | Filename extension and distinct positive IDs | Accepted |
| Support | Email masking and ticket priority | The second worker lowercased severity but kept surrounding spaces. The sandbox check failed. |

The local examples missed week rollover and repeated leading slashes.
The independent HTTP examples exposed both errors. A committed proposal alone does not prove the edit works.
The support pair had one committed proposal. No repair task was executed.

The operator stopped on each failed pair and reviewed the journals before any further dispatch.
Only independent, unstarted cases proceeded. The operator preserved each partial deployment.
The lowest free memory sample was 26%. These seven deployments used about 498 MiB.
After each run the operator stopped the trial services and restored Docker Desktop to its prior stopped state.

## Edge case follow-up

[GoPi #143](https://github.com/gonz0w/GoPi/issues/143) adds one local example to each of the 24 tasks.
The weekday check now crosses a week boundary. The path check combines repeated slashes with a fragment.
The HTTP checks retain their original inputs. The goals and import rules stay the same.

Two synthetic implementations reproduced the earlier mistakes. One returned a negative weekday offset. The other kept extra slashes before a path.
Both passed the three local examples at `fa84045`. Both failed the four local examples at `2a8fdd9`.

The earlier reports show complete streams for two rejected edits. They cannot tell us what the model returned.
The [body check](../../internal/codevium/source.go) compares formatted bodies and rejects unchanged edits.
It also rejects invalid Go syntax, extra declarations and format errors.
On a parse error, the cold trial distinguishes a Markdown fence or a `func ` prefix from other syntax errors.
These prefixes are hints. The private diagnostic omits the response and parser text.
The worker still stops before a claim. It does not strip wrappers or retry a rejected body.

At `2a8fdd9`, Codevium accepted seven of 12 fresh pairs. All 21 prompts reported positive input counts and zero cached tokens.
Each of the 24 assignments belonged to one of 12 distinct projects. Three second workers never started.
The operator checked each stop before the next fresh pair. No task ran twice.

| Scenario | Result |
|---|---|
| Pagination, inventory, logs, billing, importer, queue, storage | Codevium accepted both edits in each pair. |
| Text | The local check stopped the first worker. Its whitespace test missed the Unicode space between words. |
| Calendar | The local check stopped the second worker. Week rollover gave a negative difference. |
| Telemetry | The first worker completed a 1,142-token output. The Go parser rejected the body as `syntax` before sandbox checks. |
| Routing | The local check stopped the first worker. The edit left repeated leading slashes intact. |
| Support | The local check stopped the second worker. The edit lowercased severity without a trim. |

The operator confirmed all 16 task publications after restart. Each had one claim and one publication request.
Calendar and support each had one committed proposal. The other three incomplete pairs had none.
For all seven accepted pairs, the verifier confirmed both members, source and signed composition.
The audits left the journals unchanged. No publication was uncertain or repeated.

Both earlier HTTP failures now stopped locally. No pair reached a repair decision.
This batch tests the local checks. It cannot establish a change in model quality or explain the old rejected bodies.
The two exclusive windows used about 841 MiB for project state. The lowest free memory sample was 25%.
The second window started on battery. The operator verified teardown and restored Docker Desktop after each window.

The [worker report](../../internal/codevium/metrics.go) uses `unconfirmed` for any worker error without cancellation.
That label alone cannot establish whether a worker attempted publication.
The text project had two objective requests and one initial revision with no task ID.
The objective referenced the assigned baseline. Neither task had a claim or publication request.
Stop on uncertainty. Inspect the original journal before any further dispatch.

## Run one case

Use Go 1.26.12 and the [dedicated Codevium tools](serial-publication.md#prepare-the-deployment) at `a7713e0`.
Use the [serial environment variables](serial-publication.md#select-serial-work-only) with a new private root per case.
Leave the loopback port free. Do not start a shared model server.
Set `FORGE_COLD_MTPLX` to the absolute path of the trusted MTPLX executable.
Set `FORGE_COLD_MODEL_DIR` to the installed model directory.
Use the matching model ID for `FORGE_PAIR_MODEL`.
The trial used `mtplx-qwen4-35b-a3b-optimized-quality` with SSD session caching off.
Choose `CASE` from the [fixture map](../../internal/codevium/cold_cases_test.go).

```sh
go test -c -o "$PRIVATE/pairs.test" ./internal/codevium
FORGE_COLD_CASE="$CASE" "$PRIVATE/pairs.test" -test.v -test.timeout 180s -test.run '^TestColdSerial$/^0$' >"$PRIVATE/$CASE.log" 2>&1
```

Check for two cold worker reports and a serial verification result. A skipped test earns no credit.
Complete the [read-only audit](publication-controls.md#what-the-evidence-establishes) after each successful pair.
On failure, stop and inspect the original task journals. A worker report alone cannot prove delivery.
Never reuse a deployment for another assignment.
