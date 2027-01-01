# Gemma implementation trial

[Issue #197](https://github.com/gonz0w/GoPi/issues/197) · [Scores](gemma-scores.csv) · [Tasks and checks](../../internal/codevium/gemma_cases_test.go)

## Results from 1 January 2027

Gemma passed all four checks on 19 of 24 tasks (79%). A single example would have accepted 21 (88%).
Keep the independent checker. Include negative inputs and exact multiples when the task involves signed division.
This trial supports no change to the default route.

| Family | First example | All four | False passes | Failures | Model seconds | Checker seconds |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Signed arithmetic | 5/6 | 3/6 | 2 | 1 | 10.57 | 11.61 |
| Capacity and prices | 5/6 | 5/6 | 0 | 1 | 22.05 | 15.21 |
| Schedules | 6/6 | 6/6 | 0 | 0 | 17.34 | 16.26 |
| Digits and bits | 5/6 | 5/6 | 0 | 1 | 16.96 | 15.43 |
| Total | 21/24 | 19/24 | 2 | 3 | 66.92 | 58.52 |

Both false passes involved signed division (`signed-floor` and `signed-ceil`).
The other failures were `signed-even`, `cost-seats` and `digit-alt`.
No edit was invalid. No request was blocked or interrupted.
The scores identify failed tasks but cannot establish the cause of each error.

The model used 3,178 input tokens and 1,272 output tokens. It reported zero cached tokens and a peak of 19.67 GiB.
The server process peaked at 20.54 GiB under macOS `time -l`. Startup through the first successful model listing took about four seconds.
The CSV uses microseconds for elapsed times and bytes for the provider peak. Times in the table exclude startup.

This single fixed-order sample tests one local checkpoint on small functions. Four examples cannot prove correctness for every input.
The tasks differ from the original six. The results cannot rank models or predict complete worker performance.

## Scope

The [worker pool benchmark](worker-pool-benchmark.md) gave Gemma six implementation tasks.
This follow-up uses 24 different tasks, six per family. Each request starts with the same Go identity function.
Only the implementation route runs. The model receives the goal and source. It never sees the four examples.
An offline Go container runs the proposed edit. The host compares the output with all four expected results.

A pass requires all four results. A false pass matches the first result but misses a later one.
A failure misses the first result or lacks complete output. An invalid edit never reaches the checker.
Stop on a blocked request, interruption, identity mismatch, isolation failure or budget overrun. Never score an incomplete block.

## Reproduction

Use the [registered order and limits](https://github.com/gonz0w/GoPi/issues/197#issuecomment-8290760716).
Verify the task file with `shasum -a 256 internal/codevium/gemma_cases_test.go`.
Check the [Gemma target digest](isolated-pair.md#reproduction) and the local Go image before launch.
Follow the [server instructions](worker-pool-benchmark.md#reproduction) for `Bimplementation` only.
Use one fresh MTPLX 3.2.1 server on port 49283 and its built-in warmup.
Check the model ID and 8192 context limit at `/v1/models`.
Use the local Docker socket. Set `DOCKER_HOST` explicitly if the private test home lacks the socket configuration.

Run once from the repository root.

```sh
GOTOOLCHAIN=go1.26.12 FORGE_ROLE_MODEL=youssofal-gemma4-mtplx-optimized-speed \
  FORGE_ROLE_BLOCK=GemmaExpanded go test -timeout 10m -count=1 -v ./internal/codevium -run '^TestPoolRoleTrial$'
```

Allow one minute per task and 1024 output tokens per request. Do not retry.
Keep only the 24 `role:` rows in source order under the [original CSV header](pool-scores.csv).
Stop the server. Verify the scores before you discard temporary logs.
Run the fixture and score tests without a server.

```sh
GOTOOLCHAIN=go1.26.12 go test -count=1 -v ./internal/codevium -run '^Test(GemmaCases|GemmaScores|PoolRoleScores|PoolRoleReplay)$'
```
