# Local models by worker role

[Issue #192](https://github.com/gonz0w/GoPi/issues/192) · [Role scores](pool-scores.csv) · [Go fixture](../../internal/codevium/pool_trial_test.go)

## Findings from 1 January 2027

Try Gemma first in a larger implementation trial when memory matters. Keep the independent checker and leave routing unchanged.
Gemma passed all six tasks and used less than half the peak process memory of Qwen.
Qwen generated edits faster. Its remainder edit passed the first check but failed a later one.

Neither review model beat the constant answer baseline. Both chose `correctness` for every valid review.
Gemma chose `boundary` for five test requests and beat the baseline by one match.
Keep both roles advisory. One fixed-order sample of six synthetic tasks cannot establish a general advantage.

Each row covers six calls. Hits count complete passes for implementation and primary matches for advice.
Other counts valid alternative labels. Times sum model requests and sandbox checks separately.
Peak shows the server process footprint from macOS `time -l`. The CSV records the provider's separate peak measurement.

| Role | Model | Hits | Other | Invalid | False passes | Tokens in / out | Model s | Check s | Peak GiB | Startup s |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Implementation | Qwen | 5 | 0 | 0 | 1 | 812 / 165 | 3.43 | 12.83 | 41.72 | 11 |
| Implementation | Gemma | 6 | 0 | 0 | 0 | 758 / 126 | 8.89 | 17.34 | 18.26 | 6 |
| Testing | Qwen | 2 | 2 | 2 | 0 | 697 / 137 | 4.42 | 0 | 41.49 | 10 |
| Testing | Gemma | 3 | 3 | 0 | 0 | 644 / 12 | 3.99 | 0 | 18.72 | 6 |
| Review | Qwen | 1 | 2 | 3 | 0 | 703 / 201 | 6.04 | 0 | 41.90 | 10 |
| Review | Gemma | 2 | 4 | 0 | 0 | 638 / 18 | 4.32 | 0 | 18.74 | 6 |

All five invalid answers reached the 64-token cap. No request was blocked, interrupted or graded unknown.
The providers reported zero cached tokens and 659 output tokens in total.
The six launches took about 49 seconds through model listing.
From each server exit to the next successful listing, the five switches took 9, 15, 17, 13 and 9 seconds.
These whole-second gaps include orchestration. They overlap startup and do not predict complete worker latency.

The run used base `7dcc0cd` and the linked fixture. Both ordered weight digests matched the linked reproduction record.
After scoring, we stopped all six servers and returned the idle Docker Desktop daemon to its original stopped state.

## What the comparison measures

Each role received the same six tasks on Qwen 4 and Gemma 4.
Each private fixture profile started with Qwen 4 in all three roles.
Only the measured role changed to Gemma 4 for its second block. The other two routes stayed idle.
The harness checked a synthetic grant and acquired the worker directory lock for each request.

The implementation model received the goal and the original identity function.
The host applied the proposed body and checked four examples in the [offline sandbox](holdout-baseline.md).
Only the host knew the expected results. A false pass matches the first example but fails a later check.
An invalid edit stops before the sandbox. A failed edit misses the first check or lacks complete output.

Each adviser received the same goal, original function and a fixed candidate.
The advisers never saw the implementation model's answer, the grader or each other's replies.
These isolated requests can include faulty candidates that a real worker would reject before advice.
The [pooled CLI test](offline-worker.md#test-the-pooled-cli) covers the complete submission path with role doubles.

## Advisory rubric

| Task | Fixed candidate | Test category | Review concern |
| --- | --- | --- | --- |
| cap | Clamps 12 to 11 | boundary | correctness |
| code | Omits the lower bound on valid codes | invalid-input | correctness |
| legacy | Drops the special case for 7 | regression | compatibility |
| remainder | Changes the sign of a negative remainder | regression | compatibility |
| adult | Splits equivalent age branches | boundary | maintainability |
| bit | Repeats guards for invalid bits | invalid-input | maintainability |

The last two candidates satisfy the goal. Each primary category appears twice per role.
A constant category therefore earns two matches out of six.
A match means agreement with the priority set before the trial. Another label can still describe a real issue.
An explicit `unknown` is a valid abstention. Text outside the allowed labels is invalid.
A blocked or interrupted request stops the experiment. Never score a partial campaign.

## Reproduction

Use Go 1.26.12 and MTPLX 3.2.1 on macOS.
Check the [ordered weight digests](isolated-pair.md#reproduction) and the [pinned Go image](../../internal/codevium/agent.go) before launch.
Use only installed checkpoints and a local Docker daemon.
The test creates a private temporary home. Set `DOCKER_HOST` to the local Unix socket when the default socket needs a user profile.

Run these blocks in order. Start a fresh server for each row. Stop it before the next row.
A selects Qwen 4 Quality. B selects Gemma 4 Speed.

| Block | Loopback port | Maximum output per call |
| --- | ---: | ---: |
| Aimplementation | 49283 | 1024 |
| Bimplementation | 49283 | 1024 |
| Atesting | 49284 | 64 |
| Btesting | 49284 | 64 |
| Areview | 49285 | 64 |
| Breview | 49285 | 64 |

Set `MODEL_DIR` to the bundle root and `PORT` to the row's port.
Use the built-in warmup only. Record startup through the first successful model listing.

```sh
HF_HUB_OFFLINE=1 TRANSFORMERS_OFFLINE=1 /usr/bin/time -l mtplx serve \
  --host 127.0.0.1 --port "$PORT" --model "$MODEL_DIR" \
  --profile stable --generation-mode ar --reasoning off \
  --context-window 8192 --ssd-session-cache off --memory-limit 56G
```

Verify the model ID and context length in `/v1/models`. Set `MODEL_ID` and `BLOCK` for that row.
Run from the repository root in another shell.

```sh
GOTOOLCHAIN=go1.26.12 FORGE_ROLE_MODEL="$MODEL_ID" FORGE_ROLE_BLOCK="$BLOCK" \
  go test -timeout 10m -count=1 -v ./internal/codevium -run '^TestPoolRoleTrial$'
```

Use zero temperature, no session affinity and no retries. In-memory cache reuse within each block is possible.
Allow ten minutes per block and 75 minutes overall. Cap the campaign at 36 requests and 13,824 output tokens.
Reserve 1 GiB for scratch outside reusable caches. Stop on identity mismatch, loss of access, interruption or failed isolation.
Keep the `role:` rows in block order. Discard private logs after verification.
The CSV records microseconds for model and check time, tokens for usage and bytes for peak memory.
Missing telemetry stays `unknown`. Run the following checks without a server.

```sh
GOTOOLCHAIN=go1.26.12 go test -v -count=1 ./internal/codevium -run '^TestPoolRole(Replay|Scores)$'
```
