# Two-file implementation comparison

[Issue #202](https://github.com/gonz0w/GoPi/issues/202) · [Per-task scores](multi-file-scores.csv)

## Results from 1 January 2027

Qwen 4 Quality passed six tasks. Gemma 4 Speed passed five.
Both models changed both functions on every task. All twelve candidates compiled, ran and preserved the legacy behavior.
Gemma missed at least one new behavior check on `bits`. The score does not identify which function caused the miss.

| Task | Units | Fee | Qwen | Gemma |
| --- | --- | --- | --- | --- |
| crates | Round up to whole crates | Charge three per crate plus a fixed fee for nonempty orders | Pass | Pass |
| passes | Count complete groups | Exclude every third item | Pass | Pass |
| tiers | Cap units | Charge double for the first three | Pass | Pass |
| clock | Wrap minutes at the step | Wait for a strictly later multiple of five | Pass | Pass |
| bits | Keep the low bits | Count set bits in the low byte | Pass | Behavior failure |
| digits | Sum decimal digits | Round up to a step multiple | Pass | Pass |

No assignment was incomplete, blocked or out of scope. Eleven candidates reached a simulated receipt.
The failed candidate stopped before the proposal. No real work changed.

| Measurement across six tasks | Qwen | Gemma |
| --- | ---: | ---: |
| Model calls | 12 | 12 |
| Model seconds | 8.80 | 30.09 |
| Checker seconds | 15.17 | 15.75 |
| Input tokens | 2,194 | 2,110 |
| Output tokens | 442 | 469 |
| Provider peak GiB | 38.94 | 18.68 |
| Server process peak GiB | 42.72 | 19.55 |

Model time sums the two calls per task. Checker time includes driver setup and the isolated Go run.
Neither total includes server startup or client operations. Both checkpoints reported zero cached tokens.
The CSV uses microseconds for time and bytes for provider peaks. macOS `time -l` measured the separate server footprints.

Qwen took less model time here. Gemma used less memory.
Keep both options and the independent checker. Leave routing unchanged.
One fixed-order run on six synthetic tasks cannot establish a general advantage.
Host load, tokenizer differences and warm caches limit comparisons. The checks cover only four inputs per task.

## Method

The [registered protocol](https://github.com/gonz0w/GoPi/issues/202#issuecomment-8292193864) fixes the [tasks and prompts](../../internal/codevium/multi_trial_test.go).
Each assignment starts from two identity functions in separate files and one read-only file.
The local client double supplies a synthetic grant, checks the read list and records a simulated proposal.
No live Codevium service receives a request.

The worker uses the existing multi-target path in `worker.propose`.
The single-target pool and extra context selector exclude multi-target assignments.
Each request receives the shared intent and its own original function via `editGoal` and `fill`.
The intent describes the caller and the signature of `Step`. The prompt omits its implementation and the other edit.
This tests coordination through a shared contract. It does not test repository discovery or model-to-model handoff.

1. Replace the body of `Units` in `pkg/units.go`.
2. Replace the body of `Fee` in `pkg/fee.go`.
3. Check both edits, signatures, surrounding bytes, file set and read-only `pkg/data.go`.
4. Add a driver to a separate copy. Compile and run it in the pinned offline Go container.
5. Check the results on the host. Only a full pass can reach the simulated proposal.

`Quote(n)` calls `Fee(Units(n))`. The checker tests all three functions at the legacy input `-1` and three task inputs.
It keeps expected values outside the container and off the model route.
The [reference controls](../../internal/codevium/multi_fixture_test.go) exercise all six tasks with known-good edits.

An invalid or unchanged body leaves the task incomplete. A scope violation stops the trial.
The driver emits a marker before the calls. A nonzero exit before that marker counts as a build failure.
A later nonzero exit counts as a runtime failure. Truncated or malformed results cannot pass.
Compatibility takes priority over other behavior checks. Each row records one outcome.

## Reproduction

Verify the [ordered weight digests](isolated-pair.md#reproduction) and local Go image.
Use Go 1.26.12 and the local Docker socket. Run these controls without a server.

```sh
FORGE_MULTI_CONTROLS=1 GOTOOLCHAIN=go1.26.12 go test -count=1 ./internal/codevium -run '^TestMultiFile(Controls|Boundary|Scope|Grades)$'
```

Follow the [MTPLX setup](worker-pool-benchmark.md#reproduction) for `Aimplementation` then `Bimplementation`.
Start a fresh server on port 49283 for each checkpoint. Verify the model ID and 8192 context limit.
Set `MODEL_ID` to the listed ID. Run once per server.

```sh
GOTOOLCHAIN=go1.26.12 FORGE_MULTI_MODEL="$MODEL_ID" go test -timeout 10m -count=1 -v ./internal/codevium -run '^TestMultiFileTrial$'
```

Allow 60 seconds per assignment and 1024 output tokens per call. Do not retry.
Stop on lost authority, interruption, incomplete telemetry, isolation failure or a budget overrun.
Stop each server after its block. Keep only the six `multi:` rows per model.
Verify the score table before you discard temporary logs.

```sh
GOTOOLCHAIN=go1.26.12 go test -count=1 ./internal/codevium -run '^Test(MultiFileScores|MultiFileBoundary|MultiFileScope|MultiFileGrades|RepairProposal)$'
```
