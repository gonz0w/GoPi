# Forge as the Codevium console

Forge will serve Codevium exclusively. The native GUI and CLI will share a Go
agent runtime with unattended workers. Codevium accepts other clients through
the same authenticated contracts. This decision sets direction for new work.

## What works today

The [local pilot](guides/codevium.md) inspects assigned work, proposes one
Go function body and recovers a publication through the installed client.
It needs an explicit assignment and baseline. It has no production guarantee.

[Standalone Prime Directive](prime-directive.md) still uses
`.forge/workflow.db`. Keep existing records intact. Never create a second
claim or verdict for Codevium work. If the service disconnects, show stale
data and reconcile before acting. Never fall back to standalone delivery.

## What stays in Forge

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

[Milestone 06](https://github.com/gonz0w/GoPi/milestone/12) uses explicit work
and the existing [alpha client](https://github.com/gonz0w/codevium/issues/115).
Two model-backed workers must handle conflicting proposals and a repair.
Close the GUI during work. Compare the recovered composition and signed
acceptance with the authenticated client after reconnect.

Broader discovery depends on [G01](https://github.com/gonz0w/codevium/issues/31).
Keep the [factory roadmap](https://github.com/gonz0w/codevium/blob/main/docs/product/forge-replacement.md)
as the reference for delivery and recovery gates. Show unsupported operations
as unavailable. Keep one thin browser inspection tool in Codevium.
