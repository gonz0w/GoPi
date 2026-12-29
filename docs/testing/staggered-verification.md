# Staggered inference during verification

**Keep serial dispatch.** The [#112 trial](https://github.com/gonz0w/GoPi/issues/112) stopped on pair seven of twelve.
All three serial pairs verified. Three of four staggered pairs verified.
[Service evidence](receipt-disposition.md) showed no commit for worker B in the fourth staggered pair.
Its signed receipt remains `unknown`. Further live overlap trials remain suspended.

## Why the run stopped

Both workers passed the required isolated check. Worker A returned a proposal.
Worker B returned an unresolved publication. The pair stopped 14.185 seconds after dispatch.
The private journals contain one claim and one publication request per task.
Forge stopped before validation. The pair earned zero credit. Five scheduled pairs never started.

The operator restarted only this new deployment and queried B's original publication receipt once.
The signed response from the matching server incarnation reported `unknown`.
The lookup added no request files. No mutation was repeated.
Keep the work files, deployment and journals private for the service owner.
Follow [read-only recovery](../guides/codevium.md#stop-rules-and-recovery).

The same symptom appeared in [#44](codevium-overlap.md) with simultaneous requests.
Here B started inference during A's isolated check. The requests did not need to reach the model together.
The evidence establishes no common cause, rejection, timeout or confirmed delivery.
The [six earlier controls](publication-controls.md) remain separate.

## Results

[Worker samples](staggered-samples.csv) repeat pair fields on both rows. Count each block and mode once.
Slot 0 is A and slot 1 is B. The CSV calls staggered dispatch `pipeline`.
All 14 workers completed a single model call and passed the full sandbox check.
There was one unknown receipt and one operator intervention.
No worker reported a lease expiry or scope violation.

| Mode | Prompt cache | Verified / started | Verified per hour | Attempt p95 (s) |
|---|---|---:|---:|---:|
| Serial | Cold | 2/2 | 98.4 | 38.2 |
| Serial | Warm | 1/1 | 98.3 | 36.6 |
| Staggered | Cold | 1/2 | ≈46 | ≈52 |
| Staggered | Warm | 2/2 | 147.5 | 25.2 |

Divide signed compositions by elapsed hours from dispatch through independent verification or failure and recovery.
Charge the failed attempt 14.185 seconds plus about 38 seconds from test exit through operator response and shutdown.
That interval includes 337 ms for restart, receipt lookup and shutdown.
The CSV gives dispatch time through failure before this extra interval.
No other pair needed recovery. The unresolved pair has no time to acceptance.
Attempt p95 uses nearest rank, the largest observed value in each small group.

Across cache conditions, serial yielded 98.4 verified compositions per hour and staggered about 85.
The seven test invocations took 213.01 seconds, including about 14.7 seconds of setup, teardown and harness overhead.
Including model restarts, setup and operator response, six compositions verified in about 301 seconds (72 per hour overall).
Minimum sampled free memory was 28%. Private trial files used about 505 MiB.

### Mean stage times in milliseconds

| Dispatch | Cache | B queue | First token | Generation | Sandbox | Client | Verifier |
|---|---|---:|---:|---:|---:|---:|---:|
| Serial | cold | 13411.7 | 267.2 | 153.5 | 12793.2 | 136.4 | 9859.5 |
| Serial | warm | 13319.6 | 40.2 | 103.9 | 12731.6 | 132.1 | 10597.0 |
| Staggered | cold | 616.8 | 272.3 | 190.4 | 13839.5 | 169.9 | 10099.0 |
| Staggered | warm | 162.9 | 36.4 | 103.8 | 13524.9 | 149.2 | 10473.5 |

Queue time runs from pair release to B's worker start. A waited 18–60 microseconds.
First token includes provider queueing and prompt processing. MTPLX exposed no separate internal wait counter.
Generation starts at first token. These model, sandbox and client means include both workers and the failed pair.
Verifier means cover only pairs reaching independent validation. Overlapping stages cannot be added to estimate pair time.

## Frozen design and limits

The [preregistration](https://github.com/gonz0w/GoPi/issues/112#issuecomment-8168543685) set 60 verified compositions per hour and p95 at most 60 seconds in each stratum.
Qualification also required full quality, no intervention and no ambiguity.
Only serial met those conditions in the observed sample.
The early stop left unequal counts and just one warm serial observation. These data cannot establish long-run reliability.

The experiment used the [dedicated environment](publication-controls.md#reproduce-on-a-dedicated-host) and
[paired Go fixture](../../internal/codevium/overlap_test.go) with test-only dispatch and failure timing.
Each deployment used fresh journals, disjoint grants and the same double and triple tasks.
The independent verifier checked both HTTP results, composition membership, source, artifact and signed evidence.
Worker checks, model settings, grants and leases stayed unchanged.

A balanced shuffle put serial first in blocks 1, 2 and 5 and staggered first in 3, 4 and 6.
Each block started a fresh local model process with SSD session caching off.
The second pair used the opposite mode on that same model.
Cold means the first task prompts after model warmup. Both workers reported zero cached tokens.
Warm pairs reused 171 of 173 input tokens. This design leaves cache state coupled to position within each block.

The harness used a new private root per block and selected subtest 0 for serial or 1 for staggered.
For example, the first pair selected `-test.run '^TestWorkerOverlap$/^0$'` from the compiled test binary.
Each invocation had a 120-second timeout. Limits were 30 minutes, 12 GiB and at least 20% sampled free memory.
The deployments and model endpoint were dedicated to this trial. The physical Mac also ran unrelated VM workloads.
Host contention could affect timings. The operator stopped the trial services and retained the private journals.
The stop rule precludes filling the missing rows or continuing from this deployment.
