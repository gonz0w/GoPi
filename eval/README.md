# Hermetic Evaluation

## Snippet recall

Run `go test -count=1 -v ./internal/eval -run TestSnippetRecallAtCorpusBudgets`.
The test compares full declaration cards, graph context, snapshot and name selection on the same corpus.
The card cost includes the JSON citation, signature and body.
Each case retains its own byte-based token estimate and budget.
The test measures retrieval alone. Role instructions and acceptance criteria take extra space in a real turn.

## Repository Context

`corpus.json` is the minimal versioned corpus for relevant-file and
relevant-symbol recall. Paths are relative to `testdata/tiny`. Each case
sets the token budget that every context strategy must enforce. The fixture is
deliberately small. It proves the evaluation contract, not representative
repository quality.

Adapters call `eval.Evaluate` from `forge/internal/eval` and return the files,
symbols, and token count present in their selected context. The adapter owns the
token counter so it matches the implementation under test. Evaluation rejects
over-budget selections and emits sorted JSON with a content-derived
`determinism_hash` through `eval.MarshalReport`.

Use `eval.Compare` to run multiple adapters against one normalized corpus:

```go
report, err := eval.Compare(ctx, corpus, []eval.ContextStrategy{
    {Name: "dumped", Retrieve: dumped},
    {Name: "packed", Retrieve: packed},
    {Name: "packed-cards", Retrieve: packedCards},
    {Name: "packed+skill", Retrieve: packedSkill},
    {Name: "react", Retrieve: react},
})
raw, err := eval.MarshalComparison(report)
```

Strategies run in sorted name order. Each receives the same sorted cases and
the same case-specific budget. Reports contain micro-averaged file and symbol
recall, per-case token use and selections, and canonical hashes. Adapters must
freeze the repository revision and use one token-counting method across all
strategies. Do not compare selections produced with different budgets or
tokenizers.

The locked strategy names are `dumped`, `packed`, `packed-cards`,
`packed+skill`, and `react`. `packed-cards` is locate Selection of paths and
symbols at budget. It is not freeze snippet cards. `react` is a synthetic
fixture scan. It is not `executor.yaml` tools.

This hermetic Compare does not assert packed file-recall beats dumped.

The operator hermetic path is `go test -count=1 ./internal/eval`. There is no
`forge eval` CLI.

## Workflow Results

`packed+skill` reserves the skill cost before retrieval and hides expected answers from the retriever.
Compare matching corpus cases with identical budgets. Reject missing labels, inconsistent counts and mismatched run counts.
File recall, symbol recall and workflow completion must each improve over `packed`.
Only reviewed Go evidence for the same role, model profile, provider, model and prompt can enable an extra body.
The shipped runtime has no such evidence. Synthetic test scores never select a production skill.

Real workflow quality requires a model and cannot be a hermetic CI dependency.
`eval.WorkflowResult` is the versioned, provider-neutral result schema for
collecting those runs outside CI and scoring the saved observations later. A
JSON observation has this shape:

```json
{
  "schema_version": 1,
  "id": "normalize-user-contract/ranked/01",
  "strategy": "ranked",
  "completed": true,
  "tool_calls": [
    {"name": "code.search", "advertised": true, "outcome": "valid"}
  ],
  "repair_count": 0,
  "turns": 2,
  "input_tokens": 8120,
  "cached_input_tokens": 3900,
  "duration_ms": 2840,
  "ttft_ms": 146,
  "context_overflow": false
}
```

`completed` is the evaluator's task-success oracle, not merely a process exit.
A tool-call outcome is `invalid` only when the call is malformed or rejected.
A valid call whose implementation fails remains `valid`. `advertised` records
whether the named tool appeared on that call's model request, which matters when
repair turns disable tools. `repair_count` is the number of extra
structured-output attempts. Omit `ttft_ms` when no first token timestamp was
observed. Cached input is a subset of input tokens.

`eval.ScoreWorkflowResults` validates observations, groups them by strategy,
and returns sorted aggregate metrics:

- workflow-completion and context-overflow rates
- invalid and unadvertised call rates over all model-requested tool calls
- total and mean turns, tool calls, repairs, input tokens, cached input tokens,
  duration, and TTFT
- cached-input ratio over provider-reported input tokens

Keep corpus revision, model artifact, prompt, tool schemas, token budget,
sampling parameters, and trial count fixed when comparing results. Check saved
results into a benchmark artifact only when they are reproducible. CI must
exercise parsing/scoring with fixtures and must not call a live model.

Live scores are extra-CI. Call `eval.ScoreLive` on collected observations.

Empty observations, a missing file, or a decode error is `not-run`.
`PackedWins` is false. `SkillAttach` is false.

Missing live work is not a packed win. It does not attach a new skill body.

## Populating From MTPLX

An external MTPLX benchmark harness can subscribe to the event bus before each
run and then serialize `WorkflowResult`:

| Result field | Event or evaluator source |
| --- | --- |
| `completed` | Expected-output checks plus `graph.completed` or an `agent.completed` status of `complete` |
| `turns` | Count `model.request.completed` events for the evaluated run tree |
| `tool_calls` | Deduplicate `model.tool_call` by call ID, or use `tool.started`; classify malformed/rejected calls and compare each with the tools on its matching request |
| `repair_count` | Extra structured-output agent attempts for a node, derived from the workflow specification and run tree |
| token fields | Sum `provider_usage.input_tokens` and `provider_usage.cached_input_tokens` from `model.request.completed` |
| `duration_ms` | Wall time around the workflow, or first start to terminal completion/error event |
| `ttft_ms` | First live `model.text.delta` or `model.reasoning.delta` timestamp minus its `model.request.started` timestamp |
| `context_overflow` | Terminal error classified as Forge `context_overflow` or the equivalent server rejection |

Persisted events intentionally omit text/reasoning deltas, so TTFT collection
requires a live subscriber. Events are observability data rather than a stable
public schema. Keep the conversion in the benchmark harness and store only the
portable result. See [MTPLX Server Tuning](../docs/operations/mtplx-tuning.md)
for controlled server experiments.

The hermetic scaffold performs no network access and uses only the Go standard
library.

## Opt-in local Go pilot

Use a trusted loopback server and Docker with the [pinned test image](../docs/guides/codevium.md).
The following command sends synthetic tasks to the selected model.

```sh
FORGE_PILOT_MODEL="$MODEL" FORGE_PILOT_PORT="$PORT" go test -count=1 -timeout=16m -v ./internal/codevium -run '^TestLocalPilot$'
```

The pilot uses 20 integer functions, three repetitions and two prompts per task.
The file prompt includes an unrelated function. The function prompt contains only the target.
The host applies the same body constraint to both. It adds three hidden assertions after generation.
One Docker run checks separate packages. It has no container network access.
The report counts invalid edits as misses. Latency covers inference only.
A successful test command means the campaign completed. Read the reported pass counts.
These synthetic exercises cannot measure full repository localization, repair, publication or acceptance.

## Paired repository pilot

Run this opt-in test with a trusted loopback server and the same pinned Docker image.
Only synthetic source and goals reach the model.

```sh
FORGE_REPO_MODEL="$MODEL" FORGE_REPO_PORT="$PORT" go test -count=1 -timeout=16m -v ./internal/codevium -run '^TestRepositoryPilot$'
```

Six fixed tasks each contain two Go files. The target uses a rule from the other file.
Each strategy gets the same 60 estimated source tokens, at four bytes per token.
The file prompt includes both files. The graph prompt uses the production declaration locator.
It includes the target and rule and omits two unrelated functions.
The goals name the rule. This pilot measures context presentation with known targets.

Each pair alternates order across tasks and rounds. Three rounds permit 36 requests within 15 minutes.
One request can change only the body of `Solve`. Each valid edit runs once in a fresh offline container.
The program receives four inputs. The answer key stays on the host.
A false pass matches the first output but fails a later comparison.
Missing outputs, malformed edits and unchanged bodies cannot pass.
A local acceptance requires all four outputs. The revision digest identifies the candidate source.
This test never submits to Codevium.

Record the checkpoint, server settings, sampled memory, interventions, fees and missing measurements with the results.
Report every attempt, including failures. Total time starts just before inference and ends after grading.
It excludes fixture creation, retrieval and server startup. A completed test alone does not prove any candidate passed.
