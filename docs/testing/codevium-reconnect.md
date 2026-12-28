# Codevium reconnect trial

On 2026-12-27, two local Forge workers proposed conflicting edits.
A separate verifier accepted one repair. A fresh console reproduced the signed result after one agent lost access.

## Environment

- Forge workers at `da4ba03` with Go 1.26.12 on macOS 27.3 ARM64.
- Codevium `8308f38` with Go 1.27.5, PostgreSQL 18.6 and QEMU 11.1.1.
- Alpine 3.25.1 ARM64 virt kernel from the release ISO. The release signature matched the published fingerprint.
- Linux ARM64 Go archive with the checksum from Codevium. The upstream image builder produced the offline VM images.
- MTPLX served `mtplx-qwen4-35b-a3b-optimized-quality` on loopback. Forge used the pinned Go sandbox image.

## Procedure and results

1. Create a disposable deployment with the projects option. Grant agent B access through the owner workflow.
2. Import a Git snapshot of an HTTP service. Use separate agent profiles and overlapping grants.
   The service prints its loopback address and returns `Compute(6)` for `/result`.
   The initial function returns its argument. A local test checks `Compute(0) == 0`.
3. Run [submit](../guides/codevium.md#submit-several-edits-from-one-assignment) for agent A with a request to double the input.
   Close the native window during the independent headless run.
   A test wrapper saved the successful publication response privately and exited with failure.
   Forge reported an unresolved publication. Two lookups matched the withheld revision.
   The journal contained one claim, one checkpoint and one publication for the task.
4. Request triple the input from agent B. Submit both revision IDs to `local validate`.
   Codevium reported `overlapping-writes` and supplied a repair task.
5. Use the repair task with agent A to multiply by four.
   Pass the repair revision and conflict version to the verifier.
   The separate build and test VMs checked HTTP status 200 and body `24` for `GET /result`.
   The signed result contained only the repair proposal.
6. Confirm that agent B can read its publication receipt. Revoke its membership through the owner workflow.
   The same lookup and project inspection then failed. The verifier retained access.
7. [Verify acceptance](../guides/codevium.md#verify-acceptance-after-reconnect) in a fresh console with an empty home.
   A temporary Go test overlay entered the native form values and captured its result.
   The CLI and Gio results matched the authenticated client for the same project.
   Revision, composition, evidence, receipt, artifact, digest, tree, required check and proposal IDs matched.
   No `workflow.db` existed in the fresh console directory. An altered checkout and wrong proposal each failed verification.

## Cost and limitations

Worker elapsed times were about 9 seconds for A, 8 for B and 7 for repair.
The workers ran serially. The successful trial took about 51 seconds from the first worker start to the verifier result.
These times include operator delays. No hosted model calls occurred. Token counts and electricity use were not measured.

An earlier fixture exited on standard input closure in the test VM.
A second import on that deployment stopped at an unconfirmed claim. The original receipt was unknown.
The trial retained that journal and used a fresh installation without a retry.
The owner tool targeted its default FreeBSD witness path.
The trial changed only the destination directory in the outer publication configuration for the disposable macOS installation.

Both services stopped after the trial. The private deployment, request journals and model data stay out of Git.
This trial covers one local repair and a separate verifier. It does not qualify production delivery or unattended conflict resolution.

The [worker overlap comparison](codevium-overlap.md) measures two disjoint
assignments with the same independent verification boundary.

## Active task capacity

A second trial reproduced [#74](https://github.com/gonz0w/GoPi/issues/74) on Codevium `8308f38`.
It used an independent installation and fresh task IDs.

1. Import two commits into the same project. Give both agents access to the same file.
2. Claim and publish both proposals for the first commit with the installed client.
   Leave them without a validation result.
3. Claim a task for the second commit with the client. It reported an unresolved claim.
4. Wait for both original leases to expire. Both original tasks still reported `owned`.
   Use Forge with the other agent for the other task of the second commit.
   It stopped at claim. Both receipt queries returned `unknown`. Neither task had a publication request.
5. Have the controller compose the first pair. The overlapping writes produced a repair assignment.
6. Import a third commit and run Forge with a fresh task. Claim, checkpoint and publication succeeded.

The [local installer](https://github.com/gonz0w/codevium/blob/8308f38d8e5ff2a64dee6cc0ecdfbb5b4917bc42/internal/server/local_install.go#L463) sets the initial project limit to two.
The [claim check](https://github.com/gonz0w/codevium/blob/8308f38d8e5ff2a64dee6cc0ecdfbb5b4917bc42/internal/server/workflow_task.go#L202-L204) rejects a ready task at capacity.
[Conflict repair and evidence](https://github.com/gonz0w/codevium/blob/8308f38d8e5ff2a64dee6cc0ecdfbb5b4917bc42/internal/server/governed.go#L383-L427) close tasks and release slots.
The client reports several failure causes as [unresolved](https://github.com/gonz0w/codevium/blob/8308f38d8e5ff2a64dee6cc0ecdfbb5b4917bc42/internal/serverclient/workflow.go#L59-L80).
This explains the observed capacity pattern. It does not prove the individual server response for every unknown receipt.
No uncertain claim was replayed.
