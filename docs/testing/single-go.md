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
