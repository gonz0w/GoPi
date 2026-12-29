# Reconciling the staggered publication

**Worker B's publication did not commit in the preserved Codevium deployment.**
Its signed receipt still says `unknown`. The [seventh pair](staggered-verification.md#why-the-run-stopped) earns no verification credit.
Keep both assignments quarantined. Do not replay either request or resume the five unstarted pairs.

[Issue #121](https://github.com/gonz0w/GoPi/issues/121) examined the service record after the trial stopped.
No service was restarted for this review. The earlier [#44 incident](codevium-overlap.md#results) remains unresolved.
That incident involved simultaneous requests. This one involved staggered inference.
The shared symptom does not establish a shared cause.

## Evidence

The original read-only lookup matched B's publication request and the server incarnation.
It returned no status or response. Both task journals contained a claim and a publication request.
Both claims committed. The service recorded the following results.

| Check | Worker A (control) | Worker B |
|---|---:|---:|
| Manifest and dependency blobs present | Yes | Yes |
| Publication request rows across all principals | 1 | 0 |
| Successful publication receipt | Yes | No |
| Matching change and source tree | Both | Neither |
| Child revision matching change, tree and baseline | 1 | 0 |
| Governing proposal event for the task | 1 | 0 |

The entire publication ledger contained two successes. The first matched the baseline import.
The other matched A's claim principal, saved request, returned revision and proposal event.
The baseline had exactly one child. No other revision matched B's change or tree.
There was no incomplete receipt, prepared transaction, composition or acceptance.

## Why the distinction matters

At Codevium `8308f38`, the [local client](https://github.com/gonz0w/codevium/blob/8308f38d8e5ff2a64dee6cc0ecdfbb5b4917bc42/cmd/codevium-client/local_workflow.go#L82-L151)
uploads blobs and journals the command before submitting the publication.
Those artifacts can survive a failed publication.
The [receipt handler](https://github.com/gonz0w/codevium/blob/8308f38d8e5ff2a64dee6cc0ecdfbb5b4917bc42/internal/server/publication.go#L229-L257)
returns `unknown` when it finds no row for that project, principal and request.

The [publication transaction](https://github.com/gonz0w/codevium/blob/8308f38d8e5ff2a64dee6cc0ecdfbb5b4917bc42/internal/server/revision_publication.go#L220-L432)
reserves the receipt, writes the revision and completes the receipt together.
The [database constraints](https://github.com/gonz0w/codevium/blob/8308f38d8e5ff2a64dee6cc0ecdfbb5b4917bc42/internal/server/schema.sql#L363-L382)
prevent incomplete receipts from committing and protect completed receipts. Both triggers were enabled.
The missing receipt and missing revision establish the outcome in this snapshot.

The [client](https://github.com/gonz0w/codevium/blob/8308f38d8e5ff2a64dee6cc0ecdfbb5b4917bc42/internal/serverclient/workflow.go#L41-L83)
can report an unresolved command after a transport error or an unusable response.
No retained evidence distinguishes a client interruption, timeout, server rejection or rollback.
Whether the server received B's command remains unknown. Keep the signed result unchanged.

## Service-owner review procedure

1. Preserve the original private deployment, journals, work files and lookup response.
   Check for a clean database shutdown and compare the database with the evidence hold before copying.
2. Use a disposable offline database copy with matching PostgreSQL tools.
   This review used PostgreSQL 18.6 in single-user mode with networking disabled and read-only transactions.
   Keep startup and shutdown writes confined to the copy.
3. Match the server incarnation, project, objective, baseline and tasks to the journal.
   Distinguish the import from task publications. Check the claim owner, epoch and version for each worker.
4. Count each publication request across all principals. Check successful responses against the expected actor and revision.
   Cross-check the change, tree, parent, task event and acceptance records independently.
   Use a known success from the same deployment as a control. Stop if any binding conflicts.
5. Retain only aggregate findings in shared reports. Verify that the original evidence still matches the hold.

## Recovery ownership

The operator preserves the evidence and follows [read-only recovery](../guides/codevium.md#stop-rules-and-recovery).
The Codevium service owner handles any further investigation of the missing response.
A database finding cannot grant a new lease or convert the original receipt into a rejection.

Keep serial dispatch and all acceptance checks. A new live overlap trial needs a separate owner decision.
Require fresh disposable deployments and grants, separate journals, host coordination, fixed resource limits and an ambiguity stop.
Arrange sanitized client and service diagnostics before starting so a future failure can be classified.
