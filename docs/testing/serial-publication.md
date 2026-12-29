# Serial publication with the updated Codevium client and server

[GoPi #137](https://github.com/gonz0w/GoPi/issues/137) uses the
[Codevium diagnostics](https://github.com/gonz0w/codevium/blob/a7713e0cec35e8c7e4d491bd3f1cc7ce5bbfc98c/docs/implementation/publication-diagnostics.md).
Keep dispatch serial. Leave all earlier assignments and journals untouched.
The [earlier receipt](receipt-disposition.md) remains `unknown`.

## Results

Codevium accepted both compositions on fresh deployments. Each deployment had two distinct assignments.
All four workers passed the full isolated check on their first attempt.
Worker B started after worker A returned its proposal.
The operator completed the first audit before the second deployment started.

| Serial subtest | Both workers (ms) | Independent verification (ms) | Total (ms) | Committed receipts after restart |
|---|---:|---:|---:|---:|
| 0 | 14,887 | 6,337 | 21,225 | 2/2 |
| 5 | 14,399 | 6,298 | 20,698 | 2/2 |

Timers truncate independently. Totals exclude setup, shutdown and the later audit.
Each task had one claim and one publication request.
After each restart, the original receipts identified the expected tasks and committed proposals.
The verifier checked the combined source and both recovered members against the signed acceptance.
The revision, acceptance receipt, composition, evidence and artifact matched the original decision.
Request filenames and hashes stayed unchanged.

The two deployments used about 147 MiB. Free memory stayed at or above 31% in the samples.
The operator stopped both servers, both databases and the local model.
The original VM processes and Docker inventory remained in place.
The Mac also hosted unrelated workloads. Two pairs cannot establish throughput or reliability.
No publication failed, so this trial did not exercise the new failure labels or justify overlap.

## Prepare the deployment

Use a short, private path without spaces for deployment state.
The first setup stopped before it created a work file or request journal.
PostgreSQL used a literal space in its socket path. The installer tried a plus sign there.
The operator preserved the failed setup and confirmed shutdown.

Use GoPi `da773d8` with Go 1.26.12 and Codevium `a7713e0` with Go 1.27.5.
Verify modules before `make local-build`. Keep the installer, server and client together in a new directory.
Check the [VM inputs](publication-controls.md#reproduce-on-a-dedicated-host) against the trusted manifest.
The rebuilt Linux ARM64 initializer matched the previous binary byte for byte.

## Select serial work only

Use the [paired fixture](../../internal/codevium/overlap_test.go) and the [local model](holdout-baseline.md).
Start the model on loopback. Wait for warmup to finish.
Both pairs used one `mtplx-qwen4-35b-a3b-optimized-quality` process with the stable AR profile and SSD session cache off.
Set `PRIVATE` to a new, absolute, space-free directory with mode `0700`.
Set `BIN`, `VM_DIR`, `QEMU` and `PG_BIN` to absolute paths.
Use the directory with `kernel` and `images/` for `VM_DIR`.
Set `MODEL` and `PORT` to the local model ID and port.

The unfiltered fixture also runs overlap modes. Select one serial subtest per invocation.

```sh
export FORGE_PAIR_ROOT="$PRIVATE/pairs"
mkdir -m 700 "$FORGE_PAIR_ROOT"
export FORGE_PAIR_BIN="$BIN" FORGE_PAIR_VM="$VM_DIR"
export FORGE_PAIR_QEMU="$QEMU" FORGE_PAIR_PG="$PG_BIN"
export FORGE_PAIR_MODEL="$MODEL" FORGE_PAIR_PORT="$PORT"
go test -c -o "$PRIVATE/pairs.test" ./internal/codevium
"$PRIVATE/pairs.test" -test.v -test.timeout 120s -test.run '^TestWorkerOverlap$/^0$' >"$PRIVATE/first.log" 2>&1
```

Keep logs private. Check for an actual serial verification result. A skipped test earns no credit.
Use the [receipt audit](publication-controls.md#what-the-evidence-establishes) on that new deployment.
Stop on any failure or uncertainty. Never repeat a publication.
Only after the audit passes, select `^TestWorkerOverlap$/^5$` with a separate log.
Audit that deployment separately.
