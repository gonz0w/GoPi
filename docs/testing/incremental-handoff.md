# Context after a local model switch

**Keep the current defaults.** Each strategy passed nine of ten return attempts.
The delta cut transfer bytes by 54% relative to the summary. Both sent the same 2,566 input tokens to the models.
The two compact strategies also produced a false pass that history avoided.

[Issue #130](https://github.com/gonz0w/GoPi/issues/130) · [Individual scores](incremental-scores.csv) · [Go fixture](../../internal/codevium/incremental_test.go)

## Results

| Strategy | Calls | Pass | False pass | Invalid | Repeated edit | Transfer bytes | Input tokens | Cached tokens | Output tokens | Attempt seconds |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Seed | 10 | 8 | 1 | 1 | N/A | 4,108 | 2,024 | 0 | 1,095 | 68.73 |
| History | 10 | 9 | 0 | 1 | 3 | 8,400 | 3,220 | 0 | 1,131 | 68.98 |
| Summary | 10 | 9 | 1 | 0 | 4 | 6,424 | 2,566 | 793 | 719 | 61.68 |
| Delta | 10 | 9 | 1 | 0 | 4 | 2,956 | 2,566 | 1,768 | 719 | 59.55 |
| Refund control | 2 | 0 | 1 | 1 | 1 | 1,196 | 487 | 0 | 75 | 7.00 |

The table sums each block or strategy. Cached tokens form part of input.
The delta still required 6,424 bytes of context after reconstruction.
Order affected which request could reuse an identical prompt. The times do not establish a speed advantage.
Server readiness took 25, 6, 11 and 7 seconds in block order. Peak memory footprint reached 42.61 GiB.

On `refund`, Qwen returned invalid edits for the seed, history and control.
Gemma passed with history but repeated its seed error in the control.
Zero units require a zero refund even without a correct price. The first check missed that error.
Both models passed with the cited declaration in the compact strategies.
The excerpt added 18 input tokens for Qwen and 19 for Gemma relative to the control.

On `spill`, Gemma passed with the seed and history. Both compact strategies passed the first example but failed a later check.
The first example never fills a tank. All other return attempts passed.
One run per strategy on five known synthetic tasks cannot separate the effects of layout, order and model choice.

Use a fresh authorized summary as the comparison point for future studies.
Test deltas only where transfer cost matters and the receiver can validate its copy.
Revert to fresh context on any new false pass, lost correction, missing citation or repeated failed edit.
Stop if current access or source identity cannot be verified. Require independent checks before acceptance.
This study adds no switch, persistent session state or default. Remove the fixture to retire the experiment.

## What crossed the boundary

Each checkpoint first received five synthetic tasks. The other checkpoint ran before the first one returned.
Each return used a fresh server. The receiver retained a local copy of each completed seed prompt fragment.
A digest bound that copy to the target, project, task, objective, baseline, paths, decision version and source contents.

The [graph selector](graph-comparison.md) supplied the goal, cited declarations and a prior decision with a rejected alternative.
The seed assumed that helpers named in the goal suffice. A synthetic user correction superseded that assumption.
The update recorded a successful Go type check. Implementation and behavioral verification remained open.
No edit became part of the baseline. Neither checkpoint saw the other model's answer.

| Strategy | Context sent to the receiver |
| --- | --- |
| History | Permitted seed, both source files and update |
| Summary | Seed facts, update and any requested declaration |
| Delta | 64 ASCII bytes for the cursor, update and any requested declaration |

The receiver checked current access and recomputed the seed before reuse.
The delta restored the same fragment as the summary. It required no provider session.
Transfer bytes count the fixture payload. They exclude the common request wrapper, transport framing and local receipt files.
Input tokens cover the complete model request. Reported cache hits can vary within a block.

All compact fragments omit the unrelated declarations `Previous` and `LegacyLimit`.
The `refund` goal names `Group` but omits the unit price.
An explicit fixture request restored `Price` from `pkg/rules.go:2:29` after a fresh scope and digest check.
The citation and declaration cost 48 bytes. The control omitted both.
This tests a known request. It does not test whether a model can detect the gap.

The [handoff checks](client-handoff.md) and the new tests use synthetic grants.
A missing or stale cursor, changed receiver or damaged prefix forces a fresh summary.
A smaller window can replace history with a summary. An incomplete update or insufficient space stops the handoff.
A changed dependency, cancellation or loss of file access stops reuse and expansion.
The measured trial requires matched receipts and stops on drift.

[Codevium A06](https://github.com/gonz0w/codevium/issues/89) requires replacement without a transcript.
The summary can carry a rejected alternative and its rationale. A new worker cannot assume a previous worker's cursor.
The fixture excludes reasoning traces, tool state, hidden examples and inherited authority.
It performs no live discovery, claim, lease renewal or publication. It cannot establish A06 acceptance.

## Reproduction

Use Go 1.26.12 and MTPLX 3.2.1. Verify the [two checkpoint digests](isolated-pair.md#reproduction).
Use the [offline server command and pinned Go image](holdout-baseline.md#repeat-the-baseline) from the current checkout.
Keep one 56G engine on loopback port 49283 with stable AR, 8192 context, zero temperature, reasoning off and SSD cache off.
Each isolated container has two CPUs, 2 GiB, no network and 30 seconds.

Allow 90 minutes overall and 20 minutes per block.
Reserve 1 GiB for temporary files outside reusable caches.
Use a new private directory for all four blocks.
Set the model variable to the ID from the local server.
Run the command once per block. Stop each trial server before the next start.

| Block | Side | Phase | Calls |
| --- | --- | --- | ---: |
| Qwen 4 | A | seed | 5 |
| Gemma 4 | B | seed | 5 |
| Qwen 4 | A | return | 16 |
| Gemma 4 | B | return | 16 |

```sh
export GOTOOLCHAIN=go1.26.12
export FORGE_INCREMENTAL_DIR="$(mktemp -d)"
```

```sh
FORGE_INCREMENTAL_SIDE="$SIDE" FORGE_INCREMENTAL_PHASE="$PHASE" FORGE_INCREMENTAL_MODEL="$MODEL" \
  go test -timeout 20m -count=1 -v ./internal/codevium -run '^TestIncrementalTrial$'
```

Use `spill`, `refund`, `rotate`, `runs` and `sample` in manifest order.
Rotate history, summary and delta left by the zero-based task index. Add one position for B.
Append the control after the three `refund` arms. Allow 1024 output tokens per call and 43,008 overall.
Cap history at 4096 bytes and compact fragments at 1024 bytes. Stop on interruption. Do not retry.

The host grades four examples per edit. A false pass matches the first example but fails a later check.
A repeat means an exact match with that checkpoint's seed edit by SHA-256. Invalid edits have no fingerprint.
This measure misses equivalent rewrites. It also counts correct repeats.

Keep only the `handoff:` rows in block order for the score table. Times use microseconds.
Attempt time includes preparation, inference, isolation and verification. It excludes server startup and receipt I/O.
Retire owned temporary receipts after export and verification. Run the offline checks without a model.

```sh
go test -count=1 -v ./internal/codevium -run '^Test(IncrementalBoundaries|IncrementalIsolation|IncrementalScores|GraphSelections|HandoffBoundaries)$'
```
