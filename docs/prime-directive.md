# Prime Directive

This guide covers the standalone preview. For Codevium work, use the
[operator guide](guides/codevium.md). See the [command transition](codevium-console.md#prime-directive-transition)
for planned behavior.

Prime Directive turns an interviewed project intent into bounded, verified work.
`/project` creates and interviews a project, then hands it to autonomous delivery.
`/go` resumes that delivery from persisted lifecycle state after an interruption.

## Commands

Prime Directive exposes nine commands.

| Command | Purpose |
| --- | --- |
| `/status` | Read lifecycle status and the next authorized action |
| `/project [input]` | Create a project, answer its interview, and begin autonomous delivery |
| `/go` | Resume autonomous delivery from persisted lifecycle state |
| `/backlog` | Inspect the lifecycle backlog or manually re-enter backlog work |
| `/milestone` | Inspect milestones or manually retry/cancel milestone work |
| `/plan [constraint]` | Plan the next authorized phase |
| `/execute [constraint]` | Execute the next authorized claimed task |
| `/verify [constraint]` | Verify the next task or validate the milestone |
| `/uat <decision>` | Record legacy manual UAT for an older persisted lifecycle state |

Each leaf workflow performs one bounded transaction.
After project capture, `/project` and later `/go` invocations re-read the
authoritative directive after every transaction.
They then dispatch the next research, backlog, milestone, phase-planning,
execution, or verification workflow.
Each agent receives a fresh child session scoped to that transaction.
If it exhausts its small turn budget, Forge resumes the checkpointed graph with
another fresh child session.
Forge preserves the graph-bound task claim.
`/go` also discovers and resumes an open claim after an application restart.
Delivery stops only for an unanswered interview question, cancellation, an
unrecoverable error, eight exhausted fresh-context rollovers, eight occurrences
of the same unresolved directive, or the aggregate operation budget.

## Lifecycle

1. The project interview gathers answers and persists a brief.
   Interview answers are the intent boundary.
   The finalized brief advances automatically.
2. Project research grounds the brief in workspace evidence.
3. Backlog curation persists and activates a reviewed batch transactionally.
4. Milestone planning persists and confirms one bounded proposal.
   It commits the selected backlog items.
5. Milestone research grounds scope and risks.
   Roadmap planning persists and activates ordered phases.
6. Phase planning is progressive.
   Only the next authorized phase receives a complete task plan.
7. A deterministic graph node claims one ready task as the executor before
   product writes.
   The executor implements only that task. The harness runs the required checks
   and settles the same attempt after they pass.
   The claim is bound to its graph run, session, and operational agent.
   Another actor cannot use it.
8. A verifier returns an observed verdict and evidence for each implemented
   task.
   A deterministic graph node records it.
   After all tasks pass, the verifier validates the milestone as a whole.
9. A passing evidence-backed milestone validation closes the milestone.
   It delivers its backlog.
   It starts the next milestone when work remains.
10. Represented task or validation blockers are retried through the autonomous
    coordinator.
    Manual cancellation remains available.
    It returns committed backlog scope to `ready` without erasing execution
    history.

## Authority

`.forge/workflow.db` is the sole authority for project lifecycle state: project
definition, research, backlog batches, milestone proposals, roadmaps, phases,
tasks, claims, evidence, technical verdicts, milestone validation, review
transitions, and legacy milestone UAT.
Backlog and milestone views call the same transactional service.
Lifecycle state is not imported from other files.

`~/.forge/forge.db` is separate.
It stores runtime sessions, messages, runs, events, and graph checkpoints.
It does not store Prime Directive project state.

## Authorization

`policy.Engine` is the security boundary for model-requested tools, filesystem
paths, commands, and sandbox settings.
`planning.DirectiveEngine` is the lifecycle authority.
It derives the next action from `.forge/workflow.db` and the caller's actor
identity.
Passing one engine does not bypass the other.

Runtime Go gates Prime Directive side effects in addition to pack policy.
Executor writes and commands are code-gated.
They are allowed only after its actor-bound task claim makes settlement the
current directive.
The generic lifecycle gate permits command-effect tools during claimed
execution, task verification, or milestone validation.
Only an agent that separately advertises the tool and is allowed it by policy
can invoke it.
The shipped Prime Directive verifier is read-only and cannot execute host
commands.
The verifier has no product-write permission.
Lifecycle tools also reject stale actions, wrong IDs, and attempts owned by
another actor.

## Role context

The interviewer receives a repository summary from Go before its first model request.
It shows language counts, likely test file counts and recognized Makefile targets.
These facts cannot establish that a check passed.
The interviewer has no file tools. A missing summary can indicate a policy or context limit.

Each role advertises its configured skills by ID and short description.
Only the primary body ships by default. Extra bodies require higher file recall, symbol recall and live workflow completion.

At claim start, Forge uses the task and criteria to locate declarations.
FTS5 and personalized PageRank select candidates. Indexed outlines and up to two call edges supply context.
Each card cites a relative path and line range and includes the declaration signature and body.
Only whole cards fit into the frozen context.
The executor has no shell or navigation tools. The harness runs the named checks.

Each fill makes one model request. The executor sends edits in one tool batch.
A tool error blocks the attempt. The harness reruns checks after a successful repair batch.
A failed check can trigger one repair. Go extracts a relative `file:line` from failed check output.
The repair requires an indexed, readable declaration at that line.
Missing locations and exhausted context budgets block the attempt.

The repair reuses the original instructions, fitted source and task message.
It appends up to four recent complete tool pairs within a quarter of the source budget.
It counts omitted pairs and adds the failure location, its declaration and nearby definitions.
Unchanged cards stay in the prefix. Raw check output stays out of the repair prompt.

Before dispatch, the workflow database records a loop receipt for the owned attempt.
Replaying an interrupted node cannot start another loop on that attempt.
Inspect any partial edits before releasing an orphaned claim and claiming again.

### Settlement evidence

The harness combines task checks with catalog checks at the `produce` and `both` stages.
Task checks specify a name and command. Planning rejects nonempty task-level `hosts` lists.
Declare network hosts in the trusted check catalog.
Identical definitions run once. Conflicting definitions block the loop.
Checks at the `verify` stage alone do not enter this set.
The loop blocks if the set is empty.

In `checks.yaml`, set `class: quality` for checks such as formatting and vet.
The stock catalog marks both as quality. Use `class: test` for tests.
Task-only checks and catalog rows without a class count as tests.
An overlay replaces the entire row, so repeat the class to keep it.
Update the binary and pack together. Older strict loaders reject the new field.

Forge counts distinct failure hashes separately for each class across the attempt.
For example, formatting, vet and one unit test failing together count as two quality failures and one test failure.
That leaves one repair available if Forge can locate the failure. Every required check must still pass.
Three distinct failures in either class block the attempt, even if the other class has none.
The summary names the exhausted class or both classes in quality then test order. It omits diagnostic text.

Use `lifecycle.loop` for an attempt with required checks.
The planning service requires a matching harness pass for each check before it marks the task `implemented`.
Direct `lifecycle.task` settlement remains available only when no checks apply and no loop has started.
Use non-check evidence for direct settlement. Forge trims whitespace around evidence kinds before it validates and stores them.
The usual actor and evidence requirements still apply.

Existing open attempts use the current catalog and the task checks in the workflow database.
A saved report or model reply cannot replace a fresh harness pass.
An interrupted loop still needs the claim recovery procedure above.
Completed attempts keep their recorded status. Settlement does not grant verification or Codevium acceptance.

Successful settlement records selected file and symbol references as `snippet` evidence.
Full writes can add references for new declarations.
The graph binds each check report to the authorized `task_id` or `milestone_id`, even when it skips checks.
If the target changes, rerun verification. A report for another target cannot support a pass.
The verifier gets a check summary and current source for those references within the read policy.
The summary includes status, check names, exit codes and evidence digests. It omits raw command output.
A missing or ambiguous declaration can leave a gap. The verifier must block if the evidence is insufficient.
Older attempts can lack snippet references.

Planning and research roles receive IDs and criteria from the active directive.
Their frozen cards omit source bodies. Their separate tool policies still apply.

## Workflow projections

Workflow status reads are projected by purpose.
Every active workflow uses the same `work` projection.
That projection derives only the current action's brief, research, backlog,
exact task, or bounded phase handoff from persisted lifecycle records.
Legacy UAT uses the directive alone.
Neither projection materializes complete project history.
Full status remains available through `/status` and the default
`lifecycle.status` projection.
Full status includes unsettled claims with their run, root-session, agent, task,
and attempt identities so an interrupted executor can be located and resumed.

Project and milestone researchers can use policy-gated `web.search` and
`web.fetch` alongside workspace reads.
Web tools are HTTPS-only.
They reject local or private destinations.
They revalidate redirects and DNS.
They persist cited sources in the planning store through the research
operation.

## Failure Semantics

A tool result marked as an error fails its graph node even if the tool did not
return a separate Go error.
Corrupt checkpoints fail closed.
Named agents apply their own system instructions ephemerally.
One workflow agent cannot inherit another agent's persisted system prompt.
Each graph agent invocation also uses a private child session.
Prompts and tool transcripts are not replayed across roles or workflow steps.
After graph state is safely persisted, a successful workflow invocation deletes
only the private child sessions it created.
Children retained by earlier failed or interrupted invocations remain.
Resume of an interrupted claimed task must use the original graph run so its
operational claim identity remains stable.

Every Prime Directive agent node declares a strict JSON Schema output.
Provider structured output is validated again by the graph executor before
lifecycle tools receive it.
Bounded schema repair runs without tools and therefore cannot repeat executor
writes or commands.
