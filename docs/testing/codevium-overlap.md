# Measure two local workers

**Keep serial work as the default.** Serial work met the
[preregistered target](https://github.com/gonz0w/GoPi/issues/44#issuecomment-8135925202).
Starting the second fill during the first worker's check was faster in both
pairs. Simultaneous requests had one unresolved publication. The evidence
cannot attribute it to concurrency. The [staggered follow-up](staggered-verification.md)
also stopped on an unknown receipt. Keep live overlap trials suspended.

## Replay an unknown publication locally

Run the client double without a deployment or model endpoint.

```sh
go test -race -count=1 ./internal/codevium -run '^TestPublicationBoundary$/^(lost_reply|unknown_publication)$|^TestOverlapStops$'
```

Both cases simulate a lost publication reply. In the control, the original receipt resolves to a proposal. In the unknown case, the trace shows one claim, one proposal attempt and one read-only lookup of that publication receipt. The worker reports `unconfirmed`. The pair cannot advance to validation. Even two confirmed proposals still need independent acceptance evidence.

This replay checks Forge’s response to an ambiguous delivery. It cannot explain why the service returned unknown in [#87](https://github.com/gonz0w/GoPi/issues/87). Keep the original journals private. The operator should stop and follow [read-only recovery](../guides/codevium.md#stop-rules-and-recovery). Only Codevium can confirm the outcome. Never repeat the original mutation to diagnose it.

## Reproduce

Use a dedicated 128 GiB ARM64 Mac and a private, empty directory outside all
checkouts. The [test](../../internal/codevium/overlap_test.go) makes real
local deployments, claims and publications. It requires Docker with the pinned
Go image, Codevium 8308f38 local binaries, PostgreSQL 18, QEMU, trusted
[offline validation images](codevium-reconnect.md#environment) and a trusted
loopback model. Supply absolute paths. The VM directory must contain
`kernel` and `images/`. The binary directory must contain
`codevium-install`, `codevium-server` and `codevium-client`.

```sh
go test -race -count=1 -run '^TestOverlapStops$' ./internal/codevium
export FORGE_PAIR_ROOT="$(mktemp -d /private/tmp/forge-pairs.XXXXXXXX)"
printf '%s\n' "$FORGE_PAIR_ROOT"
FORGE_PAIR_BIN="$BIN" FORGE_PAIR_VM="$VM_DIR" FORGE_PAIR_QEMU="$QEMU" \
FORGE_PAIR_PG="$PG_BIN" FORGE_PAIR_MODEL="$MODEL" FORGE_PAIR_PORT="$PORT" \
go test -v -timeout 27m -count=1 -run '^TestWorkerOverlap$' ./internal/codevium
```

Record the private root before the run if recovery may be needed.
Keep the deployment directories and original journals private. Stop after
any uncertain outcome. Use the [original receipt](../guides/codevium.md#stop-rules-and-recovery)
for read-only recovery. Never repeat an uncertain publication. The test refuses
to reuse a numbered directory. After review, a subtest filter can select only
unstarted pairs under the same root.

## Method

Each pair gets a fresh loopback deployment and two disjoint assignments on
the same synthetic baseline. Agent A doubles an integer. Agent B triples it.
They have distinct profiles, source copies, work files and temporary workers.
Both run the same fresh Docker checks. Only the two designated edited files
enter the expected composition. The separate verifier builds the composed
service and checks both HTTP results in VMs. Forge then verifies the signed
receipt, source, exact membership, composition, artifact and evidence.

The order was serial, fill during check, simultaneous fills, then the reverse.
The simultaneous mode releases both requests from a barrier. It does not
guarantee simultaneous inference inside the server. Elapsed time starts at
worker dispatch and includes verification. Deployment setup and teardown
are separate. One accepted composition counts as one revision. Rates
extrapolate measured seconds to an hour. The p95 is nearest rank, hence
the slower of two successful pairs.

Limits were six pairs, one setup preflight, 25 minutes, 12 GiB of private
storage and at least 20% system memory free. The harness checks storage
between pairs and samples macOS `memory_pressure -Q` about once a second.
Qualification requires 60 verified compositions per hour, p95 at most
60 seconds, no expired grants, intervention or scope violations and no
loss in quality. Prefer the least concurrency meeting these conditions.

## Results

MTPLX served `mtplx-qwen4-35b-a3b-optimized-quality` on loopback with
temperature zero and the worker's 2,048-token output limit.

| Mode | Verified | Pair seconds in run order | Verified per hour | p95 seconds | Cached / input tokens |
|---|---|---|---|---|---|
| Serial | 2/2 | 30.063, 24.905 | 131.0 | 30.063 | 171 / 342 |
| Fill during check | 2/2 | 19.986, 18.039 | 189.3 | 19.986 | 339 / 342 |
| Simultaneous fills | 1/2 | 19.317, unresolved | ≤114.5 | unavailable | 339 / 342 |

The failed pair ran for at least 12.140 seconds based on its longer worker.
The original run lacked a pair timer on failure. Its rate is an upper bound
that excludes recovery time. The harness now logs worker-stage elapsed time.

| Mode | Mean first token | Mean generation after first token | Mean isolated check |
|---|---|---|---|
| Serial | 226 ms | 464 ms | 9,188 ms |
| Fill during check | 37 ms | 546 ms | 10,407 ms |
| Simultaneous fills | 116 ms | 988 ms | 10,439 ms |

Means include all four worker calls per mode. First-token time includes
dispatch, any barrier wait, server queueing and prompt processing. Separate
server wait and prefill counters were unavailable. The first serial pair
reported two cache misses. All later pairs reported some reuse. Model
residency was uncontrolled, so this is a cold prompt comparison only.
The small sample and uneven cache state limit comparisons.

All twelve local checks passed. Five signed compositions covered ten
proposals. There were no observed timeouts, grant expirations or scope
errors. Minimum sampled free memory was 56%. The retained trial used about
481 MiB. Cancellation and deadline expiry were tested with model doubles.

One pair required intervention. After restarting its disposable server,
read-only recovery found the first proposal. The second publication receipt
returned `unknown`. No submission was repeated. Only the two unstarted
deployments ran after that stop. [Issue #87](https://github.com/gonz0w/GoPi/issues/87)
records the [fresh controls and recovery decision](publication-controls.md). Keep the original journals for investigation.
