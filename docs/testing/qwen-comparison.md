# Qwen and Gemma on the same 24 Go tasks

[Issue #199](https://github.com/gonz0w/GoPi/issues/199) · [Qwen scores](qwen-scores.csv) · [Gemma scores](gemma-scores.csv)

## Results from 1 January 2027

Gemma 4 Speed passed 19 tasks (79%). Qwen 4 Quality passed 14 (58%).
The first example alone reversed that order. It accepted 22 Qwen edits and 21 Gemma edits.
Later examples caught eight false passes for Qwen and two for Gemma.

Prefer Gemma for further trials where memory and full passes matter. Qwen took less time to generate edits.
Keep the independent checker for both models. Leave production routing unchanged.

| Family | Qwen first | Gemma first | Qwen all four | Gemma all four |
| --- | ---: | ---: | ---: | ---: |
| Signed arithmetic | 6/6 | 5/6 | 4/6 | 3/6 |
| Capacity and prices | 6/6 | 5/6 | 4/6 | 5/6 |
| Schedules | 4/6 | 6/6 | 3/6 | 6/6 |
| Digits and bits | 6/6 | 5/6 | 3/6 | 5/6 |
| Total | 22/24 | 21/24 | 14/24 | 19/24 |

Both models passed 13 tasks. Qwen alone passed `signed-even`.
Gemma alone passed `cost-bundle`, `time-shift`, `time-bus`, `time-rest`, `digit-gray` and `digit-flips`.
Neither passed `signed-floor`, `signed-ceil`, `cost-seats` or `digit-alt`.
Both signed division tasks produced false passes for both models.

Apart from false passes, Qwen had two failures and Gemma had three.
Neither run had invalid edits, blocks or interruptions.

## Cost per 24 requests

| Measurement | Qwen | Gemma |
| --- | ---: | ---: |
| Model seconds | 18.02 | 66.92 |
| Checker seconds | 39.66 | 58.52 |
| Approximate startup seconds | 9 | 4 |
| Input tokens | 3,398 | 3,178 |
| Cached tokens | 0 | 0 |
| Output tokens | 1,061 | 1,272 |
| Server process peak GiB | 44.80 | 20.54 |
| Provider peak GiB | 41.15 | 19.67 |

Model and checker times sum the individual calls. Startup covers launch through the first successful model listing.
macOS `time -l` reports the process peak. The CSV files use microseconds for time and bytes for the provider peak.

## Method and limits

We reused the [Gemma scores](gemma-scores.csv) from [#197](gemma-implementation.md).
We verified the [fixture](../../internal/codevium/gemma_cases_test.go) and reference scores against the [registered digests](https://github.com/gonz0w/GoPi/issues/199#issuecomment-8291022631).
Each model saw the same goals and Go source in the same order. The advisers stayed idle.
The model proposed a replacement body. The host checked four results from the offline container.

A false pass matches the first example but misses a later check.
A failure misses the first example or lacks complete output. An invalid edit stops before the checker.
A full pass covers only those four examples.
Each checkpoint ran once at a different time. Host load and warm cache effects can affect timing.
The models use different tokenizers. Token counts describe usage within each model.
This comparison cannot establish a general ranking or predict complete worker performance.

## Reproduction

Verify the [Qwen Quality weight digest](isolated-pair.md#reproduction) and the local Go image.
Use the [worker pool setup](worker-pool-benchmark.md#reproduction) for `Aimplementation` only.
Start one fresh offline MTPLX 3.2.1 server on port 49283.
Check the model ID and context length at `/v1/models`.
Use a local Docker socket. Set `DOCKER_HOST` if the private test home needs an explicit socket path.

Run once from the repository root.

```sh
GOTOOLCHAIN=go1.26.12 FORGE_ROLE_MODEL=mtplx-qwen4-35b-a3b-optimized-quality \
  FORGE_ROLE_BLOCK=QwenExpanded go test -timeout 10m -count=1 -v ./internal/codevium -run '^TestPoolRoleTrial$'
```

Allow 60 seconds and 1024 output tokens per task. Do not retry.
Stop on a blocked request, wrong identity, interruption, isolation failure or budget overrun.
Stop the server after the trial. Never score a partial run.
Keep only the 24 `role:` rows under the [original CSV header](pool-scores.csv).
Verify the scores before you discard temporary logs.

```sh
GOTOOLCHAIN=go1.26.12 go test -count=1 -v ./internal/codevium -run '^Test(GemmaCases|GemmaScores|QwenScores|PoolRoleScores|PoolRoleReplay)$'
```
