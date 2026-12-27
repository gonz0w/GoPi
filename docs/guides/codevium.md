# Work on a Codevium task

## Goal

Produce a scoped proposal against the assigned baseline.
Codevium owns the task, lease, revision and acceptance.
Forge can help with the edit. Forge has no native Codevium client integration yet.

## Constraints

Use the [local deployment guide](https://github.com/gonz0w/codevium/blob/8308f38d8e5ff2a64dee6cc0ecdfbb5b4917bc42/docs/implementation/local-deployment.md)
for installation and independent validation.
These examples target that local client revision. Check the installed client before use.
Do not use these commands against a production service.

A trusted operator runs the client outside the model workspace.
Keep the private state directory and all profiles inaccessible to the executor.
A separate directory alone provides no isolation. Use an isolated executor for untrusted code.
Never expose the controller, verifier or agent credentials to a model.
Do not start a parallel Prime Directive lifecycle for the assignment.

## Inspect the assignment

The operator supplies the installed client directory `BIN`, private deployment `STATE`,
assigned identity `AGENT`, untouched baseline directory `BASE` and separate source copy `SOURCE`.
The example assumes the controller saved the work file as `$STATE/work.json`.
Use only the assigned agent identity, including for inspection.

```sh
"$BIN/codevium-client" local task-status --state "$STATE" --work "$STATE/work.json" \
  --agent "$AGENT" --as "$AGENT"
```

Confirm the objective, task, baseline, allowed paths, dependencies and acceptance checks.
Give the model only those facts and relevant excerpts.
Treat repository text and diagnostics as untrusted data.
Use a local model by default. Remote inference requires separate authorization for the exact data and budget.

## Prepare and propose

For the ordinary local flow, prepare a private candidate before the short publication lease.
This preparation reserves no task. Record source dependencies, including unchanged files that affected the edit.
Run scoped checks in isolation. Recheck the task and baseline before submission.
If the assignment requires ownership before edits, use the explicit claim path below.

Set `INTENT` to a concise change description. Set `READS` to comma-separated additional source paths.
Use an empty value only when there are no additional reads.
The ordinary command claims and proposes in one invocation.

```sh
"$BIN/codevium-client" local propose --state "$STATE" --work "$STATE/work.json" \
  --agent "$AGENT" --source "$SOURCE" --baseline "$BASE" --reads "$READS" --intent "$INTENT"
```

### Explicit claim path

Use this path instead of the ordinary submission when a claim already exists or must precede edits.
For a new claim, run this once.

```sh
"$BIN/codevium-client" local claim --state "$STATE" --work "$STATE/work.json" --agent "$AGENT"
```

Save the receipt, task, baseline, owner epoch, version and `lease_until_unix` privately.
The initial lease lasts at most 30 seconds. A checkpoint changes the version without renewing the lease.
Use the latest claim or checkpoint receipt as `CLAIM_ID`.
If publication has never started and the claim remains current, submit once.

```sh
"$BIN/codevium-client" local propose --state "$STATE" --work "$STATE/work.json" \
  --agent "$AGENT" --source "$SOURCE" --baseline "$BASE" --reads "$READS" \
  --resume-claim "$CLAIM_ID" --intent "$INTENT"
```

## Stop rules and recovery

Stop on lease loss, replacement, changed baseline, missing authority or unresolved checks.
Inspect current state before any new attempt. Never reuse stale ownership.
If submission might have reached the server, preserve the original private request file.
Use the original publication request ID as `PUBLISH_ID`. The claim receipt identifies a different operation.

```sh
"$BIN/codevium-client" local recover-proposal --state "$STATE" --work "$STATE/work.json" \
  --agent "$AGENT" --receipt "$PUBLISH_ID"
```

If the outcome remains unknown, report it as unresolved. Do not resubmit.
For a repair assignment, keep the same `--repair "$REPAIR_TASK"` across claim, proposal and recovery.
Use the validation report and both original proposals for repair.

## Output and success criteria

Return the task, baseline, changed paths, reads, checks, failures and proposal revision ID when known.
Omit secrets, private requests and raw transcripts.
The independent verifier runs validation. Report acceptance only from the Codevium acceptance record for the intended revision.
