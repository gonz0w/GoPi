# Held-out Go baseline

Qwen 4 passed all four checks on **48 of 60 attempts**. Sixteen tasks passed in every round.
The first example alone would have accepted 51 attempts. Three of those failed additional checks.
Keep the independent checks and current worker defaults.

[Case manifest](holdout-manifest.csv) · [Individual scores](holdout-scores.csv) · [Synthetic tasks](../../internal/codevium/holdout_cases_test.go) · [Replay harness](../../internal/codevium/holdout_test.go)

## Workload

These 20 synthetic tasks cover capacity, ledgers, schedules, encodings and signals.
Each class has one easy task, two medium tasks and one hard task.
Difficulty labels describe the intended complexity before inference.
The [earlier two-file experiment](local-model-pilot.md#separate-repository-evidence) supplied the calibration format. Its cases do not enter the scores.

The model sees an objective and two small Go files. It can replace only the body of `Solve`.
Each file pair includes unrelated code. The source fragment fits within 512 bytes.
The model receives no tools, solution, test driver, inputs or expected values.
Each attempt gets one request at temperature zero with a 2,048-token output limit.
No repair, manual edit or retry occurred in the measured rounds.

The host applies a valid edit to the frozen starting file.
A fresh offline Docker workspace contains the edited file, rules, module and driver.
The driver prints four results. The expected values stay on the host.
The first input deliberately accepts the unchanged identity function. At least one remaining input rejects it on every task.
An unchanged edit counts as invalid before execution.

The grader requires four outputs. A first-example match followed by a mismatch counts as a false pass.
Other failing checks, execution failures and malformed output count as failures.
An interrupted run cannot establish a complete baseline.
The Go test passing means the experiment completed. Consult the score table for correctness.

## Observations

| Round | Passed | False passes | Other failures | Invalid | Uncached input tokens | Output tokens | Attempt time |
|---|---:|---:|---:|---:|---:|---:|---:|
| 1 | 16 | 1 | 3 | 0 | 3,173 | 923 | 81.03 s |
| 2 | 16 | 1 | 3 | 0 | 3,173 | 923 | 71.92 s |
| 3 | 16 | 1 | 3 | 0 | 974 | 923 | 62.41 s |
| Total | 48 | 3 | 9 | 0 | 7,320 | 2,769 | 215.36 s |

The same four cases missed in every round. `spill` passed the initial check only.
`deposit`, `swap` and `checksum` failed without a passing initial result.
The score table does not identify why these edits failed.
The 60 trials repeat 20 tasks. They cannot establish general repository reliability or signed Codevium acceptance.

| Phase | Total | Median | p95 |
|---|---:|---:|---:|
| Model call | 52.373 s | 827.87 ms | 1,590.307 ms |
| Sandbox | 162.973 s | 2,688.272 ms | 3,502.346 ms |
| Host grading | 230 µs | 3 µs | 11 µs |
| Entire attempt | 215.357 s | 3,565.323 ms | 4,731.528 ms |

These times include failures. The median averages positions 30 and 31. The p95 uses position 57.
Sandbox time includes file setup, container startup, compilation and execution.
Entire attempts also include prompt preparation, parsing and edit application.
Totals exclude model startup and shutdown. Individual times use integer microseconds. A zero can mean less than one microsecond.

The provider reported one uncached token per request from `cash` onward in round three.
Uncached input subtracts reported cached tokens from reported input. Missing counters remain unknown.
The machine ran other jobs during measurement. Cache reuse and varying load limit timing comparisons.
The stable server process peaked at 44.01 GiB footprint and 15.36 GiB resident size according to macOS `/usr/bin/time -l`.
Those measurements span startup through shutdown and exclude Docker. Accelerator peak and energy cost are unknown.
There were no remote calls, inference fees or publications.

## Repeat the baseline

Start from the [worker revision](https://github.com/gonz0w/GoPi/tree/a0ae697) with this replay fixture.
Use Go 1.26.12, Docker and the [pinned Go image](../../internal/codevium/agent.go).
The run used macOS 27.3 on a 128 GiB M5 Max with MTPLX 3.2.0.
The installed checkpoint was `Youssofal/Qwen4-35B-A3B-MTPLX-Optimized-Quality`.
The SHA-256 of the ordered nine-shard checksum listing was `97894456d69fd6ba591e21e4ed1586050813606781eca4b3ab4f6b129fab1570`.

Run these commands from the project root. Set `MODEL_DIR` to the local checkpoint directory.
Confirm the checksum before serving. Use a fresh server on an unused loopback port.

```sh
(cd "$MODEL_DIR" && LC_ALL=C shasum -a 256 model-0000?-of-00009.safetensors | shasum -a 256)
go test -count=1 ./internal/codevium -run '^TestHoldout(Manifest|Replay|PromptIsolation)$'
HF_HUB_OFFLINE=1 TRANSFORMERS_OFFLINE=1 /usr/bin/time -l mtplx serve \
  --host 127.0.0.1 --port 49283 --model "$MODEL_DIR" \
  --profile stable --generation-mode ar --reasoning off \
  --context-window 8192 --ssd-session-cache off --memory-limit 56G
```

Wait for warmup to succeed. An earlier automatic-profile warmup stopped under memory pressure before any task requests.
The measured server used stable autoregressive decoding throughout. It retained in-process state across rounds.
Run the following in a second terminal. Stop the trial server afterward.

```sh
FORGE_HOLDOUT_MODEL=mtplx-qwen4-35b-a3b-optimized-quality FORGE_HOLDOUT_PORT=49283 \
  go test -timeout 31m -count=1 -v ./internal/codevium -run '^TestHoldoutBaseline$'
```

Keep all 60 `score:` rows in manifest order, three sequential passes through the suite.
The harness checks the manifest before inference. Each digest binds the task, examples, starting source, driver, module and image.
The campaign has a 30-minute limit. Each container gets two CPUs, 2 GiB and 30 seconds.
Reserve 1 GiB for temporary trial artifacts beyond the installed model, image and build caches.
Use only synthetic data. Keep server logs and generated edits private.

For later comparisons, match the manifest, toolchain, checkpoint, order, context budget, cache settings and grading rules.
Keep results separate if these conditions change. Never count replay as a live assignment or acceptance.
