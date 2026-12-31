# Forge contributor policy

## Start here

Read the [Agent Temper core](.agent-temper/METHOD.md#start-here) and the selected work item.
Use the [workflow](.agent-temper/docs/reference/workflow.md) for the next action.
This checkout uses [revision e81d6eac](.agent-temper/SOURCE.md) with the [GitHub profile](.agent-temper/profiles/github.md).
The repository owner controls policy changes. Record explicit changes in the affected policy and work item.
The upstream copy stays unchanged until a reviewed update.

## Work on Forge
On 2026-12-27 the owner moved live work from the local planning archive to
[GitHub Issues](https://github.com/gonz0w/GoPi/issues).
The private archive preserves history only. No workflow command is required.
Use the [GitHub profile](.agent-temper/profiles/github.md) and its six status labels.
Use [milestones](https://github.com/gonz0w/GoPi/milestones) in numeric order, then v1.3 through v1.7.
Resume assigned work first. Otherwise select the lowest numbered ready issue in the earliest active milestone.
One agent owns one active delivery batch. Record ownership, dependencies, approach and evidence in the issues.
Read the full discussion before work. Create a bounded issue before new implementation.
Leave deferred work for owner selection. Open one coherent PR against main per delivery.
Reference full acceptance with closing keywords. Keep partial work open.
At handoff record the revision, checks, remaining limits and next action.

## Verify and deliver


Follow [engineering constraints](AGENTS.md#durable-implementation-and-safety-guardrails),
[contribution gates](CONTRIBUTING.md#required-verification) and [security policy](SECURITY.md).
Use [the specification](SPEC.md) for observable behavior.
Reproduce defects before fixes. Record the revision, command, result and limits.
Review documentation against source and follow its links from a fresh start.
For Go or YAML behavior changes, run `make check` and `make test`.
Apply the additional race, build, smoke and security checks in CONTRIBUTING.md when relevant.
Require separate review, [CI](.github/workflows/ci.yml) and [owner approval](CONTRIBUTING.md#review-and-merge-checklist) before merge.
Only the release owner can release after the required decision and evidence.

Use the [artifact rules](.agent-temper/docs/reference/artifact-lifecycle.md).
Keep at most two completed cycles of detailed logs per suite, platform and architecture.
Keep compact results and distinct failure diagnostics.
Protect active work, investigations, recovery inputs and shared dependencies.
Before large runs, identify storage limits, owners and cleanup authority.

The test and race targets stream output.
The [deployment test](scripts/test-deploy.sh) and [smoke test](scripts/smoke.sh) remove their own temporary directories on shell exit.
They do not rotate external captures.
Record the command, source, inputs, result and useful diagnostics in the issue.
Apply the two-cycle limit to authorized external captures.
After a forced stop, verify ownership and dependencies before cleanup.
Do not use the clean target to remove shared output.

Adoption grants no cleanup, network, publication or release permissions.

## Work through Forge

The owner selected [Codevium as the exclusive product target](docs/codevium-console.md) in [#30](https://github.com/gonz0w/GoPi/issues/30).
Keep new project coordination and delivery authority in Codevium.

The contributor tracker governs changes to Forge itself.
For standalone Prime Directive work, only `.forge/workflow.db` owns lifecycle state.
For an external assignment, follow [Codevium](docs/guides/codevium.md).
Keep that task in Codevium. Never import its claim as a second Prime Directive claim.
