# Verify a single GoPi proposal

[Codevium #158](https://github.com/gonz0w/codevium/pull/158) admits one reviewed Go proposal under
[ADR 0020](https://github.com/gonz0w/codevium/blob/4b2afa235c88cf13f61d60ccb6b079ef95ced299/docs/adr/0020-reviewed-go-tests.md).
The trusted client contains the verifier.
Use the [controller procedure](https://github.com/gonz0w/codevium/blob/4b2afa235c88cf13f61d60ccb6b079ef95ced299/docs/implementation/local-deployment.md#verify-one-reviewed-go-proposal)
and the [Forge worker procedure](../guides/codevium.md#use-a-single-reviewed-go-assignment).

## Qualified artifacts

The private controls used Go 1.27.5 on macOS arm64 and PostgreSQL 18.6.
The control tree was `34cdd32b20b469ee4e06a7da77b820607dc33bf1`.
Only two server tests changed under `cmd` and `internal` before merge at `4b2afa2`.
The module files did not change.
These hashes identify the tested binaries, not every rebuild of that commit.

| Input | SHA-256 |
| --- | --- |
| Codevium client and verifier | `babda0431e346026baaa03b884c4d7c98be66dbd101a676d5dcca41e9739d947` |
| Codevium server | `9e2f7238353b688c02413e73a3a2a463546a8ff65c478496212b900732af3e9b` |
| Codevium installer | `1b7e881ae59245612260e8d270b3f258318fb6868d9e366cb6429cc7539d5fb6` |
| Linux arm64 Go 1.26.12 worker image ID | `bff91cfc2837e7dc72ae6a934bc02e54687359212520a94517bc1e0f44093f12` |
| Private controller test | `5815de969b2ac43e2f63bda5e3fe99933ef6a0eb9aa0fabf7c2c55fb2193ca65` |

Check the binaries with `shasum -a 256` and the image ID with `docker image inspect`.
Stop on a mismatch. Qualify replacements before use.

## Outcome contract for GoPi #145

Use the private controller test with SHA-256 `3f436a56835f0318e589aa1c75f81d341b8c8eaa41db3f39bb791117de22f993` for this assignment.
The earlier test in the table identifies the original qualification run. It missed regressions in interruption and success.
Keep both tests outside the worker export and model context. Stop if the new file is absent or its digest differs.

The controller runs one synchronous `TestCodeviumContract` with 17 cases.
An incomplete final required check can refine only an otherwise unconfirmed error.
Preserve interruption and success even with inconsistent check evidence.
Ignore earlier attempts and stream completion when selecting the outcome.
Preserve the original proposal, error, evidence, disabled behavior and privacy of the report.

Before dispatch, use a temporary Go overlay to bind the private file to
`internal/codevium/zz_codevium_contract_test.go` on each reviewed control.
Run `go test -mod=readonly -count=1 -overlay="$OVERLAY" -run '^TestCodeviumContract$' ./internal/codevium`.
Check the failed cases. A build error does not qualify a negative control.

| Offline control | Required result |
| --- | --- |
| GoPi `4109829` | Reject three incomplete-check cases |
| Prior unaccepted proposal on `4109829` | Reject four interruption or success cases |
| Original corrected manual control on `5fc07f2` | Pass all cases |

These controls qualify the test only. For live validation, supply the same private file to Codevium with `--go-check`.
Require the signed result for the exact reviewed checkout and sole proposal.
Never reuse a control receipt or replay a prior publication.

## Evidence and limits

Two manual controls used separate installations and clean exports of GoPi `5fc07f2`.
Only `internal/codevium/metrics.go` could change.
The controller supplied a private `TestCodeviumContract` in `internal/codevium`.
The incorrect proposal failed that test and stayed unaccepted after restart.
The corrected control passed the regression and full offline suite.
After restart the client verified the signed artifact, exact source and sole member.
The request journals did not change during recovery.

Keep the controller test outside the export and model context.
Use [read-only verification](../guides/codevium.md#verify-acceptance-after-reconnect) with the original receipt and reviewed source.
Stop if any identity or result is uncertain. Never replay a claim or publication.
Each new assignment requires its own independent acceptance.
These controls cover trusted local work only. They do not qualify hostile code or authorize release.
