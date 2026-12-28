# Local Go edit pilot

Keep model selection unchanged. The higher scoring prompt depended on the checkpoint. Neither prompt won on both.

## Results

[Qwen 3.8 results](https://github.com/gonz0w/GoPi/issues/5#issuecomment-8128408616) and [Qwen 4 results](https://github.com/gonz0w/GoPi/issues/5#issuecomment-8128503877) cover 240 local requests.
Each row counts all 60 attempts, including invalid or unchanged edits.
An independent pass required the candidate package to pass the three hidden examples for its task.

| Checkpoint | Source | Edits | Independent passes | Edits rejected by tests | Invalid or unchanged | Tasks passing 3/3 | Inference p50 | Inference p95 |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| Qwen 3.8 27B Quality | File | 60 | 51/60 (85%) | 9 | 0 | 17/20 | 1,640 ms | Unknown |
| Qwen 3.8 27B Quality | Function | 60 | 57/60 (95%) | 3 | 0 | 19/20 | 1,780 ms | Unknown |
| Qwen 4 35B A3B Quality | File | 60 | 57/60 (95%) | 3 | 0 | 19/20 | 625 ms | 1,106 ms |
| Qwen 4 35B A3B Quality | Function | 54 | 48/60 (80%) | 6 | 6 | 16/20 | 666 ms | 1,126 ms |

Qwen 3.8 missed nonnegative remainder with both prompts. Qwen 4 missed ceiling division for negative inputs with both.
The Qwen 4 server reported memory shedding. Another proposal overlapped the end of that run. Treat latency as descriptive.

**False passes.** A false pass requires a passing initial check followed by a failed independent check.
The function pilot had no separate initial check, so this rate is unknown.
Counting every formatted edit as success would have credited 21 failed attempts across the four rows.

**Cost.** Each checkpoint used 120 local calls with no remote inference fees.
The records lack token totals, peak memory, energy, equipment costs and end-to-end time per accepted change.
The inference timer covers the fill call. It excludes edit application and grading.

## Repeat the protocol

Use a trusted loopback server and Docker with the [pinned Go image](../../internal/codevium/agent.go).
The recorded runs used MTPLX v2.10.1 with reasoning off and temperature zero.
Set `MODEL` and `PORT` for one local checkpoint at a time.

```sh
FORGE_PILOT_MODEL="$MODEL" FORGE_PILOT_PORT="$PORT" \
  go test -timeout 16m -count=1 -v ./internal/codevium -run '^TestLocalPilot$'
```

Check for a completed run with both score lines. An unset model skips the test.
The [fixture](../../internal/codevium/pilot_test.go) limits each run to 15 minutes, including grading.
It alternates prompt order by task and round across 20 synthetic Go tasks and three rounds.
The file prompt adds a package declaration and one unrelated helper to the same function.
The model receives the task and source. The host adds the expected values after generation.
Docker grades the edits in separate packages. Missing package outcomes invalidate the run.
The fixture sorts 60 fill durations and reports positions 30 and 57.

## Separate repository evidence

The [two-file experiment](https://github.com/gonz0w/GoPi/issues/28#issuecomment-8130988063) used six other synthetic tasks and only Qwen 4.
Both full files and graph cards passed 18/18 attempts with zero observed false passes each.
The [host grader](../../internal/codevium/repository_pilot_test.go) compared one initial result and three additional results.
That experiment used MTPLX 3.2.0 with automatic reasoning. Keep its scores separate.

Neither experiment demonstrates signed Codevium acceptance or performance on real repositories.
Use a fresh [held-out baseline](https://github.com/gonz0w/GoPi/issues/110) before comparing new strategies.
