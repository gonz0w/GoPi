# Persistence

## Store

Forge opens the runtime SQLite store at `store.path`, which defaults to
`~/.forge/forge.db`. It contains runtime sessions, messages, runs, events, and
checkpoints. It is not project lifecycle authority. The driver enables a
five-second busy timeout, WAL journal mode, and foreign keys. Startup applies
numbered transactional migrations and rejects databases created by a newer
unsupported schema.

Stored domains are:

- `sessions`: identity, optional parent session, title, pin timestamp,
  timestamps, selected agent/model, usage, metadata, and input history
- `messages`: ordered full model message JSON, including tool calls/results
- `runs`: agent or graph status, parent run, graph path/hash, and graph input
- `events`: selected structured runtime events, including parent run identity
- `checkpoints`: graph completion/routing/state snapshots

Session saves transactionally upsert the session, replace all message rows, and
commit. Run updates preserve the original immutable columns on conflict and
update status and timestamp. Event and checkpoint writes are separate calls.

## Retention

Creating a session prunes root sessions. `sessions.retain` defaults to 30 root
conversations that contain a non-empty user message and protects the active and
pinned sessions. When a GUI window creates a session, it also protects the outgoing session and sessions with drafts in that window.
That protection applies to one pruning pass. It writes no pins or draft text.
Loading a session is read-only and does not change its update
time. Root listings order pinned sessions by newest pin first, followed by
unpinned sessions by newest update. Graph agent invocations use child sessions,
which are hidden from normal session listing and do not consume retention slots.
After a graph completes and its run record is saved, Forge deletes the child
sessions created by that successful run. Children from failed or interrupted
runs remain available for diagnosis and checkpoint resume.
Deleting a root session recursively deletes its child sessions, messages,
events, runs, and run checkpoints through explicit statements.

Request-level token telemetry is persisted in event payloads. Session usage is
the cumulative provider-reported total and tracks cached input separately. Cached
input is a subset of input, not an additional token total.

Input history uses `sessions.history_entries`, defaults to 30 non-empty entries,
and suppresses adjacent duplicates.

## Checkpoint and Resume

The graph executor writes a checkpoint before and after node dispatch. A
checkpoint contains completed nodes, selected routes, current nodes, state, and
sequence. Resume loads the recorded run, graph path, original input, session,
and latest checkpoint, then starts the executor again with the same run ID.
Resume rejects workflows whose content hash differs from the graph recorded at
run creation.

For an ordinary concurrently ready batch, successful siblings are merged and
completion-checkpointed even when another sibling fails or cancellation has
begun. Resume therefore skips those completed siblings. Persisted workflows
reject `parallel` nodes with `agent`, `tool`, or `subgraph` children because
children internal to a `parallel` node have no independent completion
checkpoints. Structural `router` and `join` children remain valid.

**Limitation:** Checkpoints and external side effects are not one transaction.
A crash can cause a tool or agent node to run again. Runs created before graph
identity recording cannot be resumed and must be restarted.

## Atomic File Writes

`files.write` and code patch application stage same-directory temporary files,
preserve an existing target's mode, sync staged content, close it, and rename it
over the target. After rename Forge syncs the parent directory so the directory
entry is durable. A parent-directory sync error is reported as possibly already
committed because the atomic replacement has occurred even though durability
could not be confirmed. Multi-file patches validate and stage every output
before the first commit, but the set of renames is not one filesystem
transaction.

## Other Files

Connection metadata and secrets are YAML files rather than SQLite. Project pack
data, codeintel overrides, and UI preferences are also independent files. See
[File locations](../reference/file-locations.md).

The code-intelligence database is a separate reconstructible cache under the
platform user-cache directory by default. It uses schema versioning, WAL mode,
mode `0600`, and a workspace-path hash for isolation. It contains indexed source
text, file hashes, definitions, references, and FTS5 data in plaintext. Deleting
the database is safe. Forge recreates it incrementally. Child sessions can also
persist their frozen repository-context snapshot in the main runtime store.
Versioned snapshot metadata includes its hash, index generation, selected paths,
and token-count provenance. A legacy raw-text metadata key is retained for
session compatibility.

## Project Planning Store

An initialized project opens `.forge/workflow.db` lazily when a planning-backed
view or tool is first used. It uses WAL, foreign keys, a five-second busy
timeout, and numbered schema migrations. It is the sole authority for project
definition, research, backlog batches, milestone proposals, roadmaps, phases,
tasks and dependencies, actor-bound claims, evidence, technical verification,
milestone validation, review transitions, and legacy milestone UAT. Planning
views and lifecycle tools use this same transactional service. Lifecycle state
is not imported from other files.

## Project Graph Store

An initialized project may open `.forge/knowledge.db` lazily as a reconstructible
derived index of code definitions plus Prime Directive lifecycle relationships.
It uses WAL, `PRAGMA user_version`, and mode `0600` on the database including
existing WAL and SHM files. Nodes store labels and ids only — no source file
bodies and no evidence blobs. Deletion is safe because Rebuild is legal. The
index is recreated from codeintel definitions and `.forge/workflow.db`. Backup-
critical source of truth remains `workflow.db`. The project graph is not a
lifecycle authority and must not write claims, evidence, or next-action.

## Security and Operations

- SQLite contains conversation content, model output, tool results, metadata,
  graph input, checkpoints, and selected events in plaintext.
- The code index duplicates supported workspace source text in plaintext unless
  `tools.codeintel.enabled` is false.
- `.forge/workflow.db` contains project lifecycle state, evidence, approvals,
  and UAT results in plaintext and is mode `0600`.
- `secrets.yaml` is plaintext with file mode `0600`. It is not encrypted.
- The runtime-store parent may be tightened to `0700` where safe. The planning
  database is set to `0600`, as are existing WAL and SHM files, but Forge does
  not automatically tighten an existing project `.forge` directory.
- No built-in backup, compaction, integrity check, encryption,
  retention-by-age, or database size limit is implemented. Follow the
  [backup and restore guide](backup-restore.md) for operator-managed procedures,
  including SQLite WAL/SHM handling and post-restore verification.

**Hardening contract:** Persisted sensitive data needs documented permissions,
redaction boundaries, migration/version strategy, atomic checkpoint semantics,
backup/restore guidance, and observable write failures.
