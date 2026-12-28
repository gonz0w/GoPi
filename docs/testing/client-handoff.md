# Replacing a client without a transcript

Keep the current worker defaults. In this synthetic experiment, the checkpoint and local selection each passed both trials.
Adding an applicable prior decision coincided with worse results. Eight calls on one task cannot establish why.

## Experiment

The [fixture](../../internal/codevium/handoff_test.go) implements the [four-way comparison](../development/project-evidence.md#compare-four-runs).
It represents client A with a fixed checkpoint, authorized files and a versioned decision.
Client B starts each request with an empty history, a new workspace and a new loopback client.
It can edit only the body of `Solve`. No prior prompt, private edit, runtime transcript or credential enters the request.

The task converts signed ticks to whole milliseconds. Each tick lasts 2,500 microseconds.
Round once to the nearest integer, with ties away from zero.
The Linux and Windows files both declare `Micros` with different values.
The checkpoint includes a test for three ticks. The initial implementation returns seven instead of eight.
Client A recorded that converting twice returned zero.

| Arm | Approved material | Omitted material |
|---|---|---|
| checkpoint | Exact source files, test and diagnostic | Prior decision |
| local | Scoped Linux declarations, cited test and diagnostic location | Windows duplicate, unrelated helper, actual value seven and prior decision |
| shared | Checkpoint plus decision v2 and failed alternative | No additional omissions |
| combined | Local selection plus decision v2 and failed alternative | Same source and diagnostic omissions as local |

Every arm excludes 4,096 unrelated log lines surrounding the failure.
Every arm retains the Linux scale, expected assertion, failure location and explicit check states.
An unrelated baseline test failed, coverage was partial and a required integration result was missing.
These are synthetic observations. They do not authorize a successful workflow outcome.
The scoped selector retained citations. Local selection cost 169 more input tokens than exact excerpts on this small example.

The record binds the synthetic project, revision, decision version and digest of the source, assertion and evidence.
A test double observed zero calls for a different project, changed revision, stale dependency, superseded decision, narrowed grant or revocation.
The fixture uses the [worker selector](../../internal/codevium/context.go) and [diagnostic parser](../../internal/codevium/check.go).
It simulates evidence retrieval locally. No live server contract, permission change or publication is involved.

## Results

Each row used one call with no retries or repairs. Cold means the first task request after server warmup.
Warm means an exact repeat on that server with a new client.
The first time column includes preparing the evidence and generating the edit. Total time includes local grading when possible.
Times exclude server startup. Only a passing row established a useful edit.

| Arm | Cache | Result | Input | Cached | Uncached | Output | Edit ms | Total ms |
|---|---|---|---:|---:|---:|---:|---:|---:|
| checkpoint | Cold | Pass | 237 | 0 | 237 | 48 | 1,091 | 4,539 |
| checkpoint | Warm | Pass | 237 | 236 | 1 | 48 | 831 | 4,105 |
| local | Cold | Pass | 406 | 0 | 406 | 49 | 1,115 | 4,707 |
| local | Warm | Pass | 406 | 405 | 1 | 49 | 832 | 3,544 |
| shared | Cold | False pass | 277 | 0 | 277 | 19 | 583 | 3,282 |
| shared | Warm | False pass | 277 | 276 | 1 | 19 | 339 | 2,655 |
| combined | Cold | Invalid | 446 | 0 | 446 | 53 | 1,214 | 1,214 |
| combined | Warm | Invalid | 446 | 445 | 1 | 53 | 952 | 952 |

The host compared four independent outputs outside the offline container.
Both shared edits passed the first example and missed at least one additional check.
Both combined replies failed edit validation before execution. Their short runtimes exclude grading.
None of the six executed candidates reproduced the rejected alternative’s all-zero output.
Wrong reuse for the two invalid edits is unknown. The output comparison cannot identify the model’s reasoning.
The invalidation tests measured disclosure separately from model quality.

## Reproduce

Use the [baseline checkpoint, toolchain, pinned Docker image and stable server command](holdout-baseline.md#repeat-the-baseline).
The host ran macOS 27.3 on a 128 GiB M5 Max with other workloads active.
Use MTPLX 3.2.0 with Qwen 4 35B A3B Quality, stable AR, reasoning off and SSD session caching off.
Each arm has the same 8,192-token context, 4,096-byte fragment ceiling, temperature zero and 2,048-token output limit.

Run the offline checks first.

```sh
go test -race -count=1 ./internal/codevium -run '^TestHandoffBoundaries$'
```

Run the arms in order with `ARM` set to `checkpoint`, `local`, `shared` and `combined`.
Start a fresh server for each pair. After warmup, run this command once per arm and stop that server.

```sh
FORGE_HANDOFF_MODEL=mtplx-qwen4-35b-a3b-optimized-quality \
FORGE_HANDOFF_PORT=49283 FORGE_HANDOFF_ARM="$ARM" \
  go test -count=1 -v ./internal/codevium -run '^TestHandoffTrial$'
```

Allow 20 minutes and 1 GiB of temporary artifacts beyond the installed model, image and build caches.
Stop on infrastructure failure. Check both `handoff:` rows per arm. A completed experiment can include failed or invalid edits.
Keep unknown counters explicit. No remote inference fees applied. Energy costs are unknown.

Use the rejection cases and measured token costs for [the graph comparison](https://github.com/gonz0w/GoPi/issues/111).
Keep this task out of the scored holdouts. The experiment adds no production behavior.
To withdraw it, remove the fixture, this report and its index link.
