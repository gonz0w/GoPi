# Independent local implementations

**The two-model comparison remains open.** MTPLX 3.2.1 rejected checkpoint B before inference.
The writer passed 48 of 60 attempts. The fixed reviewer passed 45.
Keep the independent grader and current defaults. These results cannot justify a selector.

[Individual scores](pair-scores.csv) · [Score checks](../../internal/codevium/pair_scores_test.go) · [Issue #128](https://github.com/gonz0w/GoPi/issues/128)

## Observations

All three completed blocks used checkpoint A. Each row covers 60 attempts, including failed and invalid edits.
The output column shows actual generated tokens. Input excludes reported cache hits.

| Block | Calls | Pass | False pass | Other failure | Invalid | Uncached input | Output |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Writer | 60 | 48 | 3 | 9 | 0 | 3,213 | 2,769 |
| Review | 120 | 45 | 9 | 3 | 3 | 7,966 | 5,688 |
| Pair A alone | 60 | 48 | 3 | 9 | 0 | 3,213 | 2,769 |

All rounds repeated the same misses. Writer and A missed `spill`, `deposit`, `swap` and `checksum`.
Review missed `splice`, `spill`, `cash`, `refund` and `swap`.
Both controls missed `spill` and `swap` in every round. The first example accepted `spill` in all three blocks.
On A, 51 edits matched the visible check, six produced a different result and three lacked a complete result.

The experiment used 240 requests and 11,226 output tokens. No attempt received a manual fix or retry.
B received zero requests. The selected score, retrospective best, cross-model joint failures, missed solutions and pair costs remain unknown.
The missing block counts as unavailable. It contributes no model failures.

### Time and memory

| Block | Ready s | Model s | Sandbox s | Attempts s | Server lifetime s | Peak GiB |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Writer | 32 | 48.616 | 146.756 | 195.381 | 242.33 | 44.14 |
| Review | 13 | 104.172 | 151.587 | 255.786 | 276.53 | 48.10 |
| Pair A alone | 11 | 45.119 | 230.860 | 275.988 | 292.92 | 44.05 |

Ready measures whole seconds from launch to the first observed local model listing. It includes probe delay.
Attempt totals include inference, edits, containers and host checks. The pair adds a separate visible check.
Server lifetime includes load, attempts, idle time and shutdown. Do not add it to attempt time.
Peak means macOS process footprint from `/usr/bin/time -l`. It excludes Docker. GPU memory and energy remain unknown.
The 128 GiB Apple M5 Max hosted other work. Cache state and load varied.
The earlier MTPLX 3.2.0 measurements and these 3.2.1 timings are incomparable.
The review control also changes prompt context. These observations cannot isolate the effect of review.

### Missing checkpoint and rollback

The server exited with code 4 after 0.95 seconds. Offline `mtplx inspect` confirmed `incompatible-architecture` for `muse_glimmer_text`.
The launch never reached readiness. No trial used a replacement model or a compatibility override.
Before another trial, verify both checkpoints and record a new plan.
If the runtime changes, repeat all controls under the new conditions.
Reject a comparison after manifest drift, interrupted blocks, budget overrun or any transfer of hidden data.
Keep the writer and independent checks if selection loses verified solutions or increases false passes.
This experiment changes no worker, policy, lease or Codevium acceptance behavior.

## Design

The [preregistered plan](https://github.com/gonz0w/GoPi/issues/128#issuecomment-8284553138) starts at `8d4b6db`.
The [manifest](holdout-manifest.csv) fixes 20 synthetic Go tasks, their starting files, driver, image and expected results.
Each of capacity, ledger, schedule, encoding and signal has four tasks.
Three rounds repeat the same order. The rounds do not provide 60 independent tasks.

Each strategy gets at most 2,048 generated tokens per task and round.
This limit equalizes the output allowance. Input, actual output, sandbox counts and time can differ.

1. **Writer** uses the [two-file prompt](holdout-baseline.md) with one request to A.
2. **Review** uses the [fixed reviewer](local-review.md) with two 1,024-token requests to A.
   The second request sees the first draft. This control also changes the context to graph evidence.
3. **Pair** sends the writer prompt independently to A and B with 1,024 tokens each.
   All A requests finish before B loads. Neither model receives another model’s draft, scores, examples or hidden checks.

A fresh offline container receives each valid edit. The pair runs an extra container first.
That container repeats only the first input in all four driver slots.
A complete response earns rank 2 for a first match and 1 for a miss.
An invalid edit or absent result earns 0. The higher rank wins. A wins ties.

The [selector](../../internal/codevium/pair_trial_test.go) receives only those ranks.
The independent grader runs the original four inputs on a fresh copy. Expected values stay on the host.
A false pass matches the first example but fails the full suite.
The retrospective best counts either candidate passing. A miss means the selector lost such a solution.
Neither grade can trigger a repair or another request.

## Reproduction

Use Go 1.26.12, MTPLX 3.2.1 and the [baseline image and server flags](holdout-baseline.md#repeat-the-baseline).
Use the local model directory for each block. Keep the machine offline for inference.
The table gives SHA-256 digests of the ordered shard checksum lists.

| Side | Local checkpoint | Digest |
| --- | --- | --- |
| A | `Youssofal/Qwen4-35B-A3B-MTPLX-Optimized-Quality` | `97894456d69fd6ba591e21e4ed1586050813606781eca4b3ab4f6b129fab1570` |
| B | `PokeBench/Muse-Glimmer-1.5-30B-oQe-9.2G-MLX` | `0430222c5a47e7478904295b26511b3f3990ed00a990e4399779a3be9499bb44` |

The local Qwen3.6 27B Speed V2 download lacked complete weights. It supplied no results.
Do not substitute checkpoints. Verify each directory with the following command.

```sh
(cd "$MODEL_DIR" && LC_ALL=C shasum -a 256 model-*-of-*.safetensors | shasum -a 256)
```

Allow at most 300 calls, 368,640 generated tokens, 30 minutes per block and two hours overall.
Keep one 56G engine with stable AR, zero temperature, 8,192 context, reasoning off and SSD cache off.
Each container has two CPUs, 2 GiB, no network and a 30-second limit.
Reserve 1 GiB for temporary trial files beyond local weights, image and build caches.
Stop on infrastructure failure. Retain redacted evidence. Remove only trial files and stop only trial servers.

First verify both checkpoints with `mtplx inspect`. Stop if either fails.
Run each command separately from the repository root. Use a fresh loopback server for each command.
Set A and B to the corresponding model IDs from the local server. Stop each server after its block.

```sh
export GOTOOLCHAIN=go1.26.12
FORGE_HOLDOUT_MODEL="$A" FORGE_HOLDOUT_PORT=49283 go test -timeout 30m -count=1 -v ./internal/codevium -run '^TestHoldoutBaseline$'
FORGE_TEAM_MODEL="$A" FORGE_TEAM_PORT=49283 FORGE_TEAM_ARM=review go test -timeout 30m -count=1 -v ./internal/codevium -run '^TestTeamTrial$'
FORGE_PAIR_MODEL="$A" FORGE_PAIR_PORT=49283 FORGE_PAIR_SIDE=A go test -timeout 30m -count=1 -v ./internal/codevium -run '^TestPairTrial$'
FORGE_PAIR_MODEL="$B" FORGE_PAIR_PORT=49283 FORGE_PAIR_SIDE=B go test -timeout 30m -count=1 -v ./internal/codevium -run '^TestPairTrial$'
```

For the [score table](pair-scores.csv), retain the arm, task, round, result, uncached input, output, model time, sandbox time and total time.
All time fields in the file use microseconds. Only pair rows include the visible rank.
Keep writer, review, A and B blocks in order. Omit an unavailable B block entirely.
Use the following command to check the retained rows and the synthetic selection cases.

```sh
go test -count=1 -v ./internal/codevium -run '^TestPair(Isolation|Scores|Comparison)$'
```
