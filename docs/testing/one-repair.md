# One correction after a failed implementation check

[Issue #201](https://github.com/gonz0w/GoPi/issues/201) · [Qwen scores](qwen-repair.csv) · [Gemma scores](gemma-repair.csv)

## Results from 1 January 2027

Qwen 4 Quality recovered three tasks. Gemma 4 Speed recovered none but still passed two more tasks overall.
Keep the independent checker. The small sample and uneven gains do not justify an automatic retry for every failure.

| Measure | Qwen | Gemma |
| --- | ---: | ---: |
| Initial full passes | 14/24 | 19/24 |
| Initial false passes | 8 | 2 |
| Other initial failures | 2 | 3 |
| Corrections that passed all four checks | 3/10 | 0/5 |
| Corrections that passed the first check but missed a later one | 3 | 3 |
| Corrections that failed the first check or lacked complete output | 3 | 2 |
| Invalid corrections | 1 | 0 |
| Final full passes | 17/24 | 19/24 |
| Unresolved tasks | 7 | 5 |

All 48 initial grades matched the prior scores. No initial edit was invalid. No request was blocked or interrupted.
The checkpoints faced different sets of failed tasks. Both missed four of the same tasks on the first attempt.

| Task | Qwen correction | Gemma correction |
| --- | --- | --- |
| signed-floor | False pass | False pass |
| signed-ceil | False pass | False pass |
| signed-even | Already passed | Failed |
| cost-seats | Invalid | False pass |
| cost-bundle | False pass | Already passed |
| time-shift | Failed | Already passed |
| time-bus | Failed | Already passed |
| time-rest | Failed | Already passed |
| digit-alt | Pass | Failed |
| digit-gray | Pass | Already passed |
| digit-flips | Pass | Already passed |

Qwen recovered only digit and bit tasks. Its `time-rest` correction lost the initial first-example pass.
Gemma gained a first-example pass on `cost-seats` but still missed a later check.
Neither model corrected signed floor or ceiling division.

## Cost of the second attempt

Qwen added 23.05 seconds across ten corrections. Gemma added 19.99 seconds across five.
These totals sum model and checker times. They exclude startup and orchestration.

| Model | Phase | Calls | Model seconds | Checker seconds | Tokens in / out | Provider peak GiB |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| Qwen | Initial | 24 | 18.25 | 41.41 | 3,398 / 1,061 | 41.15 |
| Qwen | Correction | 10 | 6.82 | 16.23 | 1,939 / 367 | 43.15 |
| Gemma | Initial | 24 | 63.34 | 50.00 | 3,178 / 1,272 | 19.67 |
| Gemma | Correction | 5 | 9.40 | 10.59 | 897 / 156 | 20.64 |

The provider peak rose by 2.00 GiB for Qwen and 0.97 GiB for Gemma.
Each server stayed warm across phases. The difference includes any accumulated state.
The CSV records elapsed microseconds and provider peak bytes. Both providers reported zero cached tokens.
Under macOS `time -l`, peak process footprints were 46.82 GiB for Qwen and 21.64 GiB for Gemma.

## What the repair receives

The [previous comparison](qwen-comparison.md) kept scores and discarded replies. We generated fresh edits for the [same tasks](../../internal/codevium/gemma_cases_test.go).
Each checkpoint completed all 24 initial tasks before corrections began. The original task order also set the correction order.
Only the implementation route ran. The worker checked a fresh synthetic grant and acquired the private directory lock for every request.

The host matched four results from the offline Go sandbox. A pass required all four. A pass ended that task.
For each other result, the same model received the goal, its proposed function and one [fixed hint](../../internal/codevium/pool_repair_test.go).

| Grade | Hint content |
| --- | --- |
| False pass | The first example passed but a later check failed. |
| Failed | The initial check failed or output was incomplete. |
| Invalid | The edit was invalid. Start from the original function. |

The model saw no checker output, examples or expected values. The host applied the replacement to the original source and repeated the same checks.
A recovery required all four checks on that second attempt. Each task had at most one correction.
The fixture retained proposed functions in memory only. The CSV files use the original task ID with a `-repair` suffix for corrections.

This trial combines a second attempt, the previous edit and a hint. It cannot isolate the benefit of the hint.
The same examples grade both attempts. Four examples cannot establish correctness for every input.
Each checkpoint ran once. Timing depends on host load and cache state. The models use different tokenizers.

## Reproduction

Use [the registered limits](https://github.com/gonz0w/GoPi/issues/201#issuecomment-8291747932) and [verify both weight digests](isolated-pair.md#reproduction).
Use Go 1.26.12, MTPLX 3.2.1 and the pinned offline Go image.
Follow the [server instructions](worker-pool-benchmark.md#reproduction) for `Aimplementation` and then `Bimplementation`.
Start a fresh server on port 49283 for each block. Verify its model ID and context length.
Set `DOCKER_HOST` to the local Unix socket if the private home needs an explicit socket path.

| Block | Model ID |
| --- | --- |
| QwenRepair | `mtplx-qwen4-35b-a3b-optimized-quality` |
| GemmaRepair | `youssofal-gemma4-mtplx-optimized-speed` |

Set `BLOCK` and `MODEL_ID` from one row. Run once from the repository root.

```sh
GOTOOLCHAIN=go1.26.12 FORGE_ROLE_MODEL="$MODEL_ID" FORGE_ROLE_BLOCK="$BLOCK" \
  go test -timeout 10m -count=1 -v ./internal/codevium -run '^TestPoolRoleTrial$'
```

Stop on wrong identity, interruption, loss of authority, isolation failure or budget overrun. Never score an incomplete block.
Stop each server after its block. Keep only the `role:` rows under the [original CSV header](pool-scores.csv).
Verify the scores before you discard temporary logs.

```sh
GOTOOLCHAIN=go1.26.12 go test -count=1 -v ./internal/codevium -run '^Test(PoolRepairBoundary|PoolRepairScores|PoolRoleReplay|QwenScores|GemmaScores)$'
```
