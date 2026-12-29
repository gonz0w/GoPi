# Publication controls after an unknown receipt

Keep the original [#44 outcome](codevium-overlap.md#results) unresolved.
The approved fresh experiment [stopped on a second unknown receipt](staggered-verification.md).
The [service review](receipt-disposition.md) found no commit for that request. Keep further live overlap trials suspended.
Serial dispatch remains the default. This trial grants no authority to resume the original work.

For fresh serial assignments with the updated client and server, see the [serial trial](serial-publication.md).

## What the evidence establishes

In [#87](https://github.com/gonz0w/GoPi/issues/87), six new deployments produced six independently verified compositions.
All 12 workers passed the full isolated check on their first attempt.
Each task had exactly one journaled claim at version 1, epoch 0 and one publication at version 2, epoch 1.
The import publication has no task ID and is excluded.

After shutdown, restart each **new** local server separately.
Match each task to its saved publication request. Use the same agent and work file with
`codevium-client local recover-proposal` and the original receipt.
Compare the recovered task and receipt with the journal.
Use both recovered revisions as the expected members for `local verify-acceptance`.
Check the source, revision, receipt, composition, evidence and artifact against the verified result.
Stop the server and compare the request file list before and after.

All 12 lookups returned committed success. Every recovered pair matched the signed result.
The audit added no request files. No pair required a retry, intervention or recovery during execution.

| Order | Mode | Workers (ms) | Independent verification (ms) | Total (ms) | Committed after restart |
|---|---|---:|---:|---:|---:|
| 1 | Serial | 16855 | 6902 | 23758 | 2/2 |
| 2 | Staggered | 9940 | 7354 | 17294 | 2/2 |
| 3 | Simultaneous | 10719 | 7123 | 17843 | 2/2 |
| 4 | Simultaneous | 10735 | 8207 | 18943 | 2/2 |
| 5 | Staggered | 11412 | 7688 | 19100 | 2/2 |
| 6 | Serial | 23241 | 8800 | 32042 | 2/2 |

Timers truncate independently. Totals exclude setup, teardown and the later read-only audit.
Two pairs per mode cannot establish a failure rate or explain a different deployment.

## Reproduce on a dedicated host

Use Forge `0a31d45` with Go 1.26.12 and the [overlap procedure](codevium-overlap.md#reproduce).
Use ordinary fixture permissions inside a private directory. Keep all journals and service state private.
The trial used an ARM64 M5 Max with 128 GiB on macOS 27.3.
It shared no deployment, work file, profile or journal with earlier runs.

1. Export Codevium `8308f38` to a clean directory. Verify modules and run `make local-build` with Go 1.27.5.
2. Verify the Alpine 3.25.1 ARM64 virt ISO signature against the [release key](https://www.alpinelinux.org/downloads/).
   Extract `boot/vmlinuz-virt` as `kernel`.
3. Run Codevium's `make local-vm` with a new `LOCAL_VM` image directory and the pinned `GO_LINUX_ARM64_ARCHIVE`.
   The builder checks the archive digest. Use PostgreSQL 18.6, QEMU 11.1.1 and the pinned Docker sandbox.
4. Start the [local model](holdout-baseline.md) on loopback with the stable AR profile and SSD session caching off.
   Use `mtplx-qwen4-35b-a3b-optimized-quality` and confirm warmup before dispatch.
5. Run the [offline replay](codevium-overlap.md#replay-an-unknown-publication-locally) and the six fresh controls. Audit only the new receipts.

[Limits](https://github.com/gonz0w/GoPi/issues/87#issuecomment-8168243571) were six pairs in 25 minutes, 12 GiB for deployments and 4 GiB for tools and evidence.
The harness finished in 137.39 seconds. The deployments used 440 MiB. Minimum sampled free memory was 29% against a 20% floor.

## Stop and ownership

Stop the whole trial on an ambiguous reply. Count no verified composition for that pair.
Preserve the original journal, work file and deployment. Follow [read-only recovery](../guides/codevium.md#stop-rules-and-recovery).
Never send a replacement publication to test delivery.

The operator records a client interruption or timeout only with evidence from the client or deadline.
Neither determines whether the service committed. A rejection needs an authoritative negative response.
An unknown receipt establishes neither rejection nor success. The Codevium service owner must reconcile unresolved delivery.
A matching committed publication identifies a proposal. Only independent signed verification counts toward throughput.

The earlier incident has no evidence here distinguishing an interruption, timeout or service rejection.
The [offline replay](codevium-overlap.md#replay-an-unknown-publication-locally) covers the stop path absent from these six clean pairs.
[Issue #112](https://github.com/gonz0w/GoPi/issues/112) used new assignments and retained serial controls.
