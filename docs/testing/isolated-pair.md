# Independent local implementations

**The selector passed 57 of 60 attempts.** The writer passed 48 and the fixed reviewer passed 45.
At least one candidate passed each attempt. The selector missed the better answer three times.
All three misses passed the first example. Keep the independent grader and current defaults.
The paired experiment took 3.72 times the writer’s attempt time, including extra checks.

[Individual scores](pair-scores.csv) · [Score checks](../../internal/codevium/pair_scores_test.go) · [Issue #128](https://github.com/gonz0w/GoPi/issues/128)

## Observations

Qwen 4 served as A and Gemma 4 as B. Each row covers 60 attempts, including failed and invalid edits.
The selected pair combines both candidate rows. Count its costs only once.
The output column shows actual generated tokens. Input excludes reported cache hits.

| Block | Calls | Pass | False pass | Other failure | Invalid | Uncached input | Output |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Writer | 60 | 48 | 3 | 9 | 0 | 3,213 | 2,769 |
| Review | 120 | 45 | 9 | 3 | 3 | 7,966 | 5,688 |
| Pair A alone | 60 | 48 | 3 | 9 | 0 | 3,213 | 2,769 |
| Pair B alone | 60 | 51 | 3 | 3 | 3 | 3,048 | 2,925 |
| Selected pair | 120 | 57 | 3 | 0 | 0 | 6,261 | 5,694 |

All rounds repeated the same misses. Writer and A missed `spill`, `deposit`, `swap` and `checksum`.
Review missed `splice`, `spill`, `cash`, `refund` and `swap`.
Both controls missed `spill` and `swap` in every round. The first example accepted `spill` in all four blocks.
On A, 51 edits matched the visible check, six produced a different result and three lacked a complete result.

Gemma missed `queue`, `cash` and `window` each round. Its first example accepted `queue`.
It matched 54 visible checks and lacked six complete results.
The experiment used 300 requests and 14,151 output tokens. No attempt received a manual fix or retry.

### What the selector missed

Both candidates passed 39 times. Only A passed nine times. Only B passed 12 times.
No attempt failed on both models. Repeated tasks and shared prompts limit any inference about error independence.

The selector chose A on 45 ties and six outright wins.
B won nine times across `deposit`, `swap` and `checksum`.
On `spill`, A and B both passed the first example in all three rounds.
Two liters fit in a five-liter tank, so that example never tests the loss after a full tank.
The tie-break chose A, which failed the full suite. B passed.
On `queue`, the same tie-break chose the correct A edit over B’s false pass.
A retrospective choice with all grades could reach 60 of 60. That ceiling requires hidden information.

| Class | Writer | Review | A | B | Selected | Best after grading |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Capacity | 9 | 6 | 9 | 9 | 9 | 12 |
| Ledger | 9 | 6 | 9 | 9 | 12 | 12 |
| Schedule | 12 | 12 | 12 | 9 | 12 | 12 |
| Encoding | 6 | 9 | 6 | 12 | 12 | 12 |
| Signal | 12 | 12 | 12 | 12 | 12 | 12 |

These are pass counts out of 12 per class. The pair gained nine passes over the writer but retained three false passes.
Test stronger visible examples on new tasks before any default change. Keep the hidden cases out of selection.

### Time and memory

| Block | Ready s | Model s | Sandbox s | Attempts s | Server lifetime s | Peak GiB |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Writer | 32 | 48.616 | 146.756 | 195.381 | 242.33 | 44.14 |
| Review | 13 | 104.172 | 151.587 | 255.786 | 276.53 | 48.10 |
| Pair A alone | 11 | 45.119 | 230.860 | 275.988 | 292.92 | 44.05 |
| Pair B alone | 6 | 183.094 | 268.329 | 451.436 | 464.44 | 20.81 |
| Pair combined | 17 | 228.213 | 499.189 | 727.424 | 757.36 | 44.05 |

Pair totals sum the two serial blocks and take the larger memory peak.
They exclude the gap between blocks for checkpoint setup and other host work.
The experiment grades both candidates and runs separate visible checks. Its time cannot predict production latency.
Ready measures whole seconds from launch to the first observed local model listing. It includes probe delay.
Attempt totals include inference, edits, containers and host checks. The pair adds a separate visible check.
Server lifetime includes load, attempts, idle time and shutdown. Do not add it to attempt time.
Peak means macOS process footprint from `/usr/bin/time -l`. It excludes Docker. GPU memory and energy remain unknown.
The 128 GiB Apple M5 Max hosted other work. Cache state and load varied.
The earlier MTPLX 3.2.0 measurements and these 3.2.1 timings are incomparable.
The review control also changes prompt context. These observations cannot isolate the effect of review.

### Checkpoint change and rollback

The original B checkpoint was PokeBench Muse Glimmer 1.5 30B oQe.
Its ordered shard digest was `0430222c5a47e7478904295b26511b3f3990ed00a990e4399779a3be9499bb44`.
Its server exited with code 4 after 0.95 seconds. Offline `mtplx inspect` confirmed `incompatible-architecture` for `muse_glimmer_text`.
Muse Glimmer received no requests. The owner supplied Gemma 4 after the Qwen trials.
The [amendment](https://github.com/gonz0w/GoPi/issues/128#issuecomment-8285022333) retained the selector, examples, task order, budgets and Qwen results.
The [weight record](https://github.com/gonz0w/GoPi/issues/128#issuecomment-8285079330) preceded the first Gemma request.
MTPLX reported Gemma compatibility with full public QA pending. No compatibility override applied.
The controls were already known at substitution. Treat this comparison as exploratory.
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
Use the local model directory for each block. Use loopback inference only.
The table gives SHA-256 digests of the ordered shard checksum lists.

| Side | Local checkpoint | Digest |
| --- | --- | --- |
| A | `Youssofal/Qwen4-35B-A3B-MTPLX-Optimized-Quality` | `97894456d69fd6ba591e21e4ed1586050813606781eca4b3ab4f6b129fab1570` |
| B | `Youssofal/Gemma4-MTPLX-Optimized-Speed` | `f5bffad071427da508ff26b57647b9d3813f17db65683fc7df2a4cfde02cb8be` |

The local Qwen3.6 27B Speed V2 download lacked complete weights. It supplied no results.
For checksums, use the Qwen root or the Gemma `target` directory. Serve each bundle from its root.

```sh
(cd "$MODEL_DIR" && LC_ALL=C shasum -a 256 model-*-of-*.safetensors | shasum -a 256)
```

Allow at most 300 calls, 368,640 generated tokens, 30 minutes per block and two hours overall.
Keep one 56G engine with stable AR, zero temperature, 8,192 context, reasoning off and SSD cache off.
Each container has two CPUs, 2 GiB, no network and a 30-second limit.
Reserve 1 GiB for temporary trial files beyond local weights, image and build caches.
Stop on infrastructure failure. Retain redacted evidence. Remove only trial files and stop only trial servers.

First verify both checkpoints with `mtplx inspect`. Stop if either cannot run.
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
Keep writer, review, A and B blocks in order. Do not score partial blocks.
Use the following command to check the retained rows and the synthetic selection cases.

```sh
go test -count=1 -v ./internal/codevium -run '^TestPair(Isolation|Scores|Comparison)$'
```
