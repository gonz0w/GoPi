# How Forge can prepare evidence for a local model

Proposal for [#80](https://github.com/gonz0w/GoPi/issues/80), 2026-12-27.
The [operator guide](../guides/codevium.md) describes the current worker.
The [server proposal](https://github.com/gonz0w/codevium/issues/134) covers shared history.
Neither proposal adds an API, changes a grant or selects a default.

## What belongs on each machine

A fresh client needs the reason for a past decision and the evidence that still applies.
The server can preserve both across client changes. Forge can select the smallest useful excerpts for the current model.

| Question | Standalone Forge | Forge on a Codevium assignment |
| --- | --- | --- |
| Who owns work? | Prime Directive uses `.forge/workflow.db`. | Codevium owns tasks, leases, checkpoints, revisions and acceptance. |
| Which sources qualify? | Local policy and lifecycle scope limit the project graph. | The verified revision, current grant and operator selection limit every read. |
| What survives a client change? | Project records remain local. Runtime history stays in `~/.forge/forge.db`. | Authorized project records and explicit checkpoints survive. Private prompts and local edits stay on the client. |
| Who decides success? | The local workflow applies its gates. | Forge reports local checks. Only Codevium records acceptance. |

Keep Codevium claims out of Prime Directive. Keep credentials, private profiles and tool authority outside the prompt.
By default, the submit worker gives the model a function and same-file context.
For a single target, the operator can select [cross-file Go context](../guides/codevium.md#select-cross-file-go-context) within the grant.
Declared reads alone add no prompt text. Test proposed evidence retrieval in a separate fixture.

## A handoff without a transcript

Client A finds a unit conversion error. A test shows that a second conversion loses precision.
A proposes the failed approach and its evidence for the project record.
Client B starts with a fresh session and a different local model.

1. Verify the assignment, server incarnation, project, base revision and tree.
2. Resolve the prior decision, test and unit contract within current access. Treat retrieved prose as untrusted data.
3. Match each source digest and span. Check dependencies, build settings, decision version and test inputs.
4. If the contract changed, exclude the old conclusion. Report the missing proof and request fresh evidence within scope.
5. Select the exact function, unit declaration and relevant assertion. Record why each excerpt matters.
6. Preserve every source dependency that influenced the edit, including explicit reads. Keep candidate changes separate from the baseline.
7. Run authorized local checks on the exact candidate. Keep publication and acceptance on the existing paths.

If access changes, discard the affected cache entries and prompt. Recheck before any expansion or submission.
If the server cannot confirm authority, stop dependent work. Standalone mode cannot bypass that check.
A generation gap requires a fresh authorized view. Revocation cannot recall prior disclosures.

## Reduce work before inference

| Input | Proposed local work | What reaches the model |
| --- | --- | --- |
| Many search hits | Combine exact names, graph edges and test links. Deduplicate by revision and span. | A short list with reasons. Preserve ambiguity when candidates disagree. |
| Long test output | Parse test events and compare like-for-like baseline results. | New failures, exact assertions, known failures and incomplete checks. |
| Repeated compiler errors | Group exact duplicates by location and cause. | One diagnostic per group, counts and authorized references for detail. |
| Prior tool output | Keep relevant facts and references outside the active prompt. | Current evidence, omissions and a way for the client to retrieve detail. |

Preserve unparsed errors and exit status. A timeout or missing result never counts as success.
A fast affected-package check cannot replace a required check. Keep edits and tool dispatch behind policy and checkpoints.
Test deterministic transforms separately before any automatic repair.

The [repository prefix](../../internal/runtime/repository_context.go) and [tool observations](../../internal/agent/observation.go) belong to the general agent path.
The [worker metrics](../guides/codevium.md#measure-the-worker) describe a separate path.
Keep stable instructions first when scope permits. Never preserve stale content for a cache hit.

## Compare four runs

Use the [client experiment](https://github.com/gonz0w/GoPi/issues/81) and [server research](https://github.com/gonz0w/codevium/issues/89).
Pin the synthetic task, revision, grants, checks, model profile, input limit and output limit per comparison.
Use a fresh replacement session in every arm. Hold the model fixed across arms before a separate model swap.

| Arm | Checkpoint and approved source | Local reduction | Prior decision and evidence |
| --- | --- | --- | --- |
| Baseline | Yes | No | No |
| Local | Yes | Yes | No |
| Shared | Yes | No | Yes |
| Combined | Yes | Yes | Yes |

Run cold and warm trials separately. Record time to first useful edit, total time, calls, repeated work and omitted evidence.
Report cached input, uncached input and output separately. Leave absent counters unknown.
Compare independent correctness, wrong reuse and scope violations before speed. Reject any access leak or loss of required evidence.
The [loopback replay](../testing/codevium-reuse.md) measures prompt reuse alone. Report live acceptance separately when available.

## Why test these choices?

[CodeNib](https://arxiv.org/abs/2607.25431) tests agreement across indexes for file discovery.
[SWELSP](https://arxiv.org/abs/2612.29124) connects search hits to symbol navigation.
[Observation masking](https://kairos.jetbrains.com/research/articles/the-complexity-trap) motivates a simple baseline for old tool results.
[Context Has a Price](https://arxiv.org/abs/2611.22238) shows why shorter prompts can cost more across a task.
These studies supply hypotheses. Forge needs local measurements.

Reuse [scoped context](https://github.com/gonz0w/GoPi/issues/39), [fast checks](https://github.com/gonz0w/GoPi/issues/41)
and the [navigation study](https://github.com/gonz0w/GoPi/issues/42) where applicable.
Defer new model services until the simpler approach has a measured limit.
