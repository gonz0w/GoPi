# Forge as the Codevium console

Forge will serve Codevium exclusively. The native GUI and CLI will share a Go
agent runtime with unattended workers. Codevium accepts other clients through
the same authenticated contracts. This decision sets direction for new work.

## What works today

The [operator guide](guides/codevium.md) covers explicit local assignments.
Use `forge codevium prepare` or the native `/codevium` form to verify a
Git import and export a fresh workspace. Preparation makes no claim.

Use `forge codevium submit` or `/codevium-submit` to propose changes to
one to four existing Go function bodies in distinct files. The worker
checks the combined edits in isolation. The GUI result and CLI `--timings`
option show [timing totals, token usage, cache reuse and peak memory](guides/codevium.md#measure-the-worker).
Use `forge codevium lookup` with
the original publication receipt if the reply is lost. A proposal still
needs independent acceptance. The older `inspect`, `propose` and `recover`
commands use local deployment state and support a single edit per proposal.

[Standalone Prime Directive](prime-directive.md) still uses
`.forge/workflow.db`. Keep existing records intact. Never create a second
claim or verdict for Codevium work. If the service disconnects, show stale
data and reconcile before acting. Never fall back to standalone delivery.

## Target responsibilities

| User action | Forge responsibility | Codevium authority |
|---|---|---|
| Describe a project | Interview, research, draft requirements, designs and work plans | Versioned objectives, scope, decisions, priorities and dependencies |
| Start work | Select permitted models, skills and local roles. Rank snippets from authorized source. | Work discovery, assignment, identity, lease, budget and immutable baseline |
| Change code | Edit an isolated copy, run local checks and submit dependencies with a proposal | Source history, composition, conflicts and repair assignments |
| Ask why a check failed | Explain diagnostics and prepare a repair | Independent tests, signed evidence, acceptance and artifacts |
| Inspect a release | Explain plans, health, drift and unresolved effects from evidence | Secrets, infrastructure, deployment, observation and recovery |

The GUI can close while a separate worker has a valid assignment.
Only Codevium can renew or replace that authority. Keep model credentials,
client profiles and verifier keys out of model context. Local controls can
restrict access further. Remote inference needs explicit data and cost authority.

## Independent server-side model pools

Headless workers must support separate [model pools](guides/codevium.md#use-worker-model-pools)
for implementation, testing and review. Operators must be able to change one
pool without changes to the desktop or other pools. While the grant remains
valid, work must continue if the desktop changes models or disconnects.

Codevium assigns work and limits disclosure and spend. Trusted worker
configuration defines each role's approved models, endpoints, credential
references and capacity limits. Forge selects a model from the assigned
role's pool. If no approved model is available,
Forge must report the blocked role and stop. It must never use the desktop
or another pool as a fallback.

Generated tests and reviews remain advisory. Codevium owns independent
checks and acceptance.

## Prime Directive transition

Preserve the interview and engineering methods. Reuse the shared client
instead of a local project scheduler. These are future command semantics.

- `/project` and `/plan` propose intent and work to Codevium.
- `/status`, `/backlog` and `/milestone` read authorized project state.
- `/go` reconciles receipts and refreshes assignments. `/execute` works within a live grant.
- `/verify` requests or explains independent results. Legacy `/uat` stays with old standalone projects.

Keep private chats, preferences, indexes and drafts local. Save sanitized
progress through Codevium. Preserve private request journals across lost
replies. An unknown receipt leaves the result unresolved. Never resubmit as
a new request to resolve uncertainty. A fresh console must recover accepted
work without local chat or workflow state. Unpublished edits need separate preservation.

## Delivery boundaries

[Milestone 06](https://github.com/gonz0w/GoPi/milestone/12) closed with
explicit assignments through the [alpha client](https://github.com/gonz0w/codevium/issues/115).
In the [reconnect trial](testing/codevium-reconnect.md), two workers
proposed overlapping edits. A headless run continued after the GUI closed.
Codevium accepted a repair and a fresh console reproduced the signed result.
[An unresolved publication in a separate trial](https://github.com/gonz0w/GoPi/issues/87)
still limits concurrent work. Stop on an unknown outcome.

The [factory documentation update](https://github.com/gonz0w/codevium/issues/129)
remains open. Track later work in the [Forge backlog](../BACKLOG.md).

Broader discovery depends on [G01](https://github.com/gonz0w/codevium/issues/31).
Keep the [factory roadmap](https://github.com/gonz0w/codevium/blob/main/docs/product/forge-replacement.md)
as the reference for delivery and recovery gates. Show unsupported operations
as unavailable. Keep one thin browser inspection tool in Codevium.

## Optional MCP client path

Forge already provides [bounded discovery and calls](mcp.md). For Codevium
work, evaluate those tools only when the assignment and local policy allow
the configured server. Keep the ordinary agent tool set and network defaults.
Bind each selection to the server, exact tool and reviewed schema. Treat
returned text as data. Keep credentials outside the model.

Start with a local stdio fixture and one authorized receipt lookup. Open a
fresh session for each operation. Compare the result with direct lookup.
A disconnected or denied call cannot authorize a second submission or a switch
to standalone work. Codevium retains claims, acceptance and recovery.
Remote OAuth support requires separate work. Agent2Agent (A2A) is deferred.
