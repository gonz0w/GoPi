# Compare a short task brief with the current worker prompt

The replay uses the first four [synthetic Go tasks](../../internal/codevium/pilot_test.go).
It alternates prompt order by task. Only the objective field changes between
the original goal and the expanded brief. Both paths use the same function,
body-only contract, loopback model and generation settings.

## Run the comparison

Select a trusted local server and the pinned Go sandbox image. Run from the
repository root with Docker available.

```sh
go test -count=1 ./internal/codevium -run '^TestBrief(Boundaries|RepairPrompt|ScopeCount)$'
FORGE_BRIEF_MODEL="$MODEL" FORGE_BRIEF_PORT="$PORT" \
  go test -timeout 15m -v -count=1 ./internal/codevium -run '^TestBriefReplay$'
```

[The fixture](../../internal/codevium/brief_test.go) approves one guidance
snapshot from [Agent Temper](../../.agent-temper/METHOD.md#the-core-requirements)
at revision 238c13ed. Rules 2, 3, 5 and 6 cover scope, decisions, simplicity
and verification. The synthetic grant supplies the edit surface. The
[worker contract](../guides/codevium.md) supplies the output format.
The model sees no project guidance files, identifiers, credentials, client or tools.

The brief marks tests pending. The harness adds hidden cases after generation
and runs each valid candidate in its own offline container. An invalid edit
fails the worker body check. Scope errors count parseable extra declarations
among invalid edits. Missing token observations appear as nil. An unavailable
sandbox stops the comparison. Only the separate repair test sends a second
turn, using a model double. It checks that the prefix stays fixed while the
failure is appended. Changed approval, guidance, task, grant or baseline
invalidates reuse.

## Local observation

One serial run used MTPLX `mtplx-qwen4-35b-a3b-optimized-quality` on an
ARM64 Mac with the pinned Go 1.26.12 image. Tokens are provider usage totals.
Mean inference time excludes sandbox checks.

| Prompt | Invalid edits | Scope errors | Hidden tests passed | Input tokens | Output tokens | Mean inference |
|---|---|---|---|---|---|---|
| Current | 0 | 0 | 4/4 | 371 | 342 | 795 ms |
| Brief | 0 | 0 | 4/4 | 843 | 463 | 918 ms |

The brief added 118 input tokens per task with no observed improvement.
Four simple tasks cannot establish reliability. Cache state and concurrent
server load were uncontrolled. No client submitted work or measured
Codevium acceptance. Keep the production prompt unchanged.
