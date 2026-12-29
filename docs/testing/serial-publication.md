# Serial publication with the updated Codevium client and server

[GoPi #137](https://github.com/gonz0w/GoPi/issues/137) uses the
[Codevium diagnostics](https://github.com/gonz0w/codevium/blob/a7713e0cec35e8c7e4d491bd3f1cc7ce5bbfc98c/docs/implementation/publication-diagnostics.md).
Keep dispatch serial. Leave all earlier assignments and journals untouched.
The [earlier receipt](receipt-disposition.md) remains `unknown`.

The [cold prompt trial](cold-serial.md) uses different tasks and checks cache use before each claim.

## Twelve-pair follow-up

In [#139](https://github.com/gonz0w/GoPi/issues/139), Codevium accepted all 12 compositions.
The operator verified all 24 publication receipts after restart. No publication had an uncertain outcome.
All 24 workers passed the full isolated check on their first attempt.

The batch used GoPi `ea3a5b2` and the same Codevium `a7713e0` tools as the two-pair trial below.
Each pair had a new project, two fresh assignments and its own database and request journal.
Worker B waited for A's proposal. Each task had one claim and one publication request.
After each restart, the verifier checked both recovered proposals and the combined source against the signed acceptance.
All 12 decisions matched. The audits left all request filenames and hashes unchanged.

| Stage per pair | Minimum (s) | Median (s) | Maximum (s) |
|---|---:|---:|---:|
| Both workers | 13.802 | 18.037 | 23.422 |
| Independent verification | 6.219 | 7.342 | 10.459 |
| Dispatch through verification | 20.021 | 25.011 | 33.882 |

The fixture reports each interval separately in whole milliseconds. Each median averages the two middle observations.
The batch took about 5 minutes 26 seconds from the first setup through the last audit.
This includes deployment and restart time. It excludes model warmup and final teardown.
The deployments used about 883 MiB. The lowest free memory sample was 33%.
The operator stopped the trial services and restored Docker Desktop to its prior stopped state.

The assignments repeated the same double and triple tasks on one local Qwen 4 process.
The model reported cached input tokens on 22 of 24 calls. The Mac also hosted unrelated VM workloads.
These times apply to this fixture. The batch did not test live failure labels or overlap.

To reproduce the batch, follow the [serial procedure](#select-serial-work-only) with a new private root and log per pair.
Select only subtest `0` once per root. Skip subtest `5` for this batch.
Finish the audit and stop the server before the next pair.
Stop the whole batch on any uncertainty, failed check or mismatch. Never replace a failed pair.
The limits were 12 pairs, 20 minutes, 12 GiB of state, 4 GiB of tools and at least 20% sampled free memory.

## Initial two-pair results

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
For the initial two-pair procedure only, select `^TestWorkerOverlap$/^5$` with a separate log after the first audit passes.
Audit that deployment separately.
