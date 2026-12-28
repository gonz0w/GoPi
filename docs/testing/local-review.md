# Local review allocation

Keep the independent grader. The [two-file baseline](holdout-baseline.md) passed the most attempts and used one call per task.
Among the strategies with at least 45 passes, it also used the fewest uncached input and output tokens.
No strategy proved reliable for unattended work. The graph-only arm had zero observed false passes but missed 27 attempts.

[Team scores](team-scores.csv) · [Go harness](../../internal/codevium/team_trial_test.go) · [Graph and evidence trials](graph-comparison.md)

## Design

Both arms reuse the frozen graph with class decisions from [#111](https://github.com/gonz0w/GoPi/issues/111).
Each starts a fresh local server. Every attempt uses the same goal and approved fragment.
All 20 tasks repeat three times in manifest order.
The synthetic schedule serializes work and assigns a single writer. No live claims or simultaneous edits occurred.

**Review** gives every worker draft to a separate request on the same checkpoint.
The reviewer receives the task, evidence and untrusted draft. It receives no worker transcript, tools, grades or expected results.
It returns a final function body. It may replace an invalid draft.
The reviewer shares model biases with the worker. Only the host grader measures correctness.

**Adaptive** adds that reviewer for a hard task or multiple named helpers.
Other recognized tasks use one worker. Unknown difficulty, missing symbols or unavailable inference stop the attempt.
Selection uses the difficulty label and symbol count before generation. No held-out score enters allocation.

The shared limit is 2,048 generated tokens per attempt, split evenly for two calls.
Each request has an 8,192-token context window. The team harness also caps submitted message text at 6,000 bytes per call.
A reviewer consumes additional input. The table charges every request and includes invalid edits in the denominator.
No retries, manual repairs or interventions occurred in any of the five arms.

[OpenCollab](https://arxiv.org/abs/2609.38345) compares configured collaboration with actual role behavior.
Here the log records planned calls, dispatched calls and draft changes. Role counts alone cannot establish useful review.
The related [Codevium allocation study](https://github.com/gonz0w/codevium/issues/90) covers contention and verified throughput.
This serial replay cannot measure starvation, shared-file conflicts or signed acceptance.

## Predictions and observed roles

The [preregistered estimates](https://github.com/gonz0w/GoPi/issues/113#issuecomment-8164076600) use the earlier [handoff](client-handoff.md) only.
They assume 237 input tokens per role plus 48 for a reviewed draft, one sandbox and four output checks.
They allow 4,110 ms for one role and another 960 ms for review.
That small calibration sample had four misses in eight attempts. Its 50% miss rate is a weak conflict proxy.
There was no prior paired reviewer sample or calibrated uncertainty interval.

| Schedule | Calls planned / actual | Input expected / actual | Sandboxes planned / actual | Total seconds expected / actual |
|---|---:|---:|---:|---:|
| Fixed review | 120 / 120 | 31,320 / 23,658 | 60 / 57 | 304.20 / 176.61 |
| Adaptive | 81 / 81 | 20,205 / 14,769 | 60 / 48 | 266.76 / 149.64 |

Fixed reviewers kept 33 formatted bodies, replaced 12 and converted 12 invalid drafts to valid edits.
Three draft pairs were invalid throughout.
Adaptive used 39 solo workers and 21 worker-reviewer pairs.
Its reviewers kept 12 bodies, replaced six and converted three invalid drafts to valid edits.
The replacement rates among pairs with two valid bodies were 12/45 and 6/18.
A replacement indicates disagreement. The experiment grades only the final body, so a change alone cannot establish improvement.

## Results

Each strategy ran 60 times. Peak is macOS server process footprint through shutdown, excluding Docker.
Class-level memory is unknown. All tasks in each arm shared a process.
The host ran other work, cache hits varied, and invalid edits skipped Docker. Treat timing as descriptive.
Cold and warm rounds are separate in the score tables. No external model fees applied. Energy cost remains unknown.

| Strategy | Pass | False pass | Other failure | Invalid | Calls | Uncached input | Output | Model s | Total s | Peak GiB |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| file | 48 | 3 | 9 | 0 | 60 | 7,320 | 2,769 | 52.37 | 215.36 | 44.01 |
| graph | 33 | 0 | 12 | 15 | 60 | 4,263 | 2,943 | 68.51 | 215.18 | 44.01 |
| evidence | 30 | 9 | 6 | 15 | 60 | 4,722 | 3,006 | 51.75 | 137.99 | 44.03 |
| review | 45 | 9 | 3 | 3 | 120 | 12,003 | 5,688 | 87.13 | 176.61 | 48.01 |
| adaptive | 36 | 12 | 0 | 12 | 81 | 6,288 | 4,158 | 66.62 | 149.64 | 45.54 |

### By task class

Each row covers 12 attempts. Each graded edit had one isolated execution.
Each attempt used one worker. Calls above 12 count reviewer requests.

| Class | Strategy | Pass | False pass | Invalid | Calls | Graded | Uncached | Output | Seconds |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|
| capacity | file | 9 | 3 | 0 | 12 | 12 | 1938 | 498 | 48.02 |
| capacity | graph | 6 | 0 | 3 | 12 | 9 | 562 | 405 | 38.97 |
| capacity | evidence | 6 | 3 | 3 | 12 | 9 | 638 | 453 | 25.29 |
| capacity | review | 6 | 3 | 3 | 24 | 9 | 3078 | 906 | 29.26 |
| capacity | adaptive | 6 | 3 | 3 | 15 | 9 | 892 | 609 | 25.23 |
| ledger | file | 9 | 0 | 0 | 12 | 12 | 1576 | 474 | 41.21 |
| ledger | graph | 6 | 0 | 3 | 12 | 9 | 805 | 753 | 47.56 |
| ledger | evidence | 3 | 3 | 3 | 12 | 9 | 626 | 483 | 25.15 |
| ledger | review | 6 | 6 | 0 | 24 | 12 | 3050 | 918 | 34.05 |
| ledger | adaptive | 6 | 6 | 0 | 18 | 12 | 1088 | 651 | 32.11 |
| schedule | file | 12 | 0 | 0 | 12 | 12 | 1344 | 558 | 42.04 |
| schedule | graph | 6 | 0 | 3 | 12 | 9 | 1196 | 570 | 47.35 |
| schedule | evidence | 3 | 3 | 3 | 12 | 9 | 1026 | 678 | 29.07 |
| schedule | review | 12 | 0 | 0 | 24 | 12 | 2264 | 1323 | 38.54 |
| schedule | adaptive | 6 | 3 | 3 | 18 | 9 | 1217 | 996 | 31.11 |
| encoding | file | 6 | 0 | 0 | 12 | 12 | 1212 | 648 | 42.31 |
| encoding | graph | 6 | 0 | 3 | 12 | 9 | 1028 | 600 | 43.38 |
| encoding | evidence | 6 | 0 | 6 | 12 | 6 | 1180 | 774 | 25.56 |
| encoding | review | 9 | 0 | 0 | 24 | 12 | 1574 | 1329 | 38.04 |
| encoding | adaptive | 6 | 0 | 6 | 15 | 6 | 1288 | 1062 | 27.09 |
| signal | file | 12 | 0 | 0 | 12 | 12 | 1250 | 591 | 41.77 |
| signal | graph | 9 | 0 | 3 | 12 | 9 | 672 | 615 | 37.92 |
| signal | evidence | 12 | 0 | 0 | 12 | 12 | 1252 | 618 | 32.93 |
| signal | review | 12 | 0 | 0 | 24 | 12 | 2037 | 1212 | 36.73 |
| signal | adaptive | 12 | 0 | 0 | 15 | 12 | 1803 | 840 | 34.10 |

## Repeat or withdraw

Follow the [graph comparison setup](graph-comparison.md#repeat) with the same checkpoint and budgets.
Run the offline checks. Use a fresh server for each arm, first `review`, then `adaptive`.
Set `ARM` accordingly. Stop on infrastructure failure. Stop each trial server afterward.

```sh
go test -race -count=1 ./internal/codevium -run '^Test(TeamLimits|TeamScoreTable|GraphSelections|HoldoutManifest)$'
FORGE_TEAM_MODEL=mtplx-qwen4-35b-a3b-optimized-quality FORGE_TEAM_PORT=49283 \
FORGE_TEAM_ARM="$ARM" go test -v -count=1 -timeout 31m ./internal/codevium -run '^TestTeamTrial$'
```

Allow 30 minutes per arm and 1 GiB of temporary storage beyond model, Docker image and build caches.
Check all 120 `team:` rows before drawing conclusions. Mark missing measurements unknown.
Reject a proposed rollout if it increases false passes, exceeds the budget or loses required evidence.
Retain the existing worker and verification path. Remove the test, scores, report and index link to withdraw the experiment.
