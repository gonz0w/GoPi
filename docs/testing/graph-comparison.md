# Graph selection on frozen Go edits

Keep both files for these small tasks. They passed 48 of 60 attempts.
The declaration graph passed 33. Adding a prior decision and a rejected alternative passed 30.
The experiment changed no worker defaults.

[Protocol and baseline](holdout-baseline.md) · [Selections](graph-selections.csv) · [120 attempts](graph-scores.csv) · [Go fixture](../../internal/codevium/graph_trial_test.go)

## Selection

The fixture builds a Go syntax and type graph from the two approved files.
It starts with the edit target and declarations named in the goal.
It follows resolved references and ranks whole excerpts under 512 bytes, about 128 estimated tokens.
Priority runs from target to named symbol, dependency, type, caller, test, diagnostic and decision.
Each source entry includes its reason, file, line and column.
No holdout supplied an approved caller, test, diagnostic or additional type. The hidden driver never participates.

The second strategy appends a fixed synthetic convention and rejected alternative for the task class.
The selection export describes graph-only context. The evidence column adds decision v1 to that same selection.
Both omit `Previous` and `LegacyLimit`. The refund goal names `Group` but omits `Price`.
No starting declaration connects them. Both selectors missed `Price` and neither solved that task.
The selector receives no grade history or answer key.

## Results by class

Each cell shows passes out of 12 and total fragment bytes for the four distinct tasks.
The last column gives the smallest tested input matching the highest pass count in that class.

| Class | Files | Graph | Graph with decision | Smallest at best score |
|---|---:|---:|---:|---|
| Capacity | 9 / 755 | 6 / 431 | 6 / 843 | Files |
| Ledger | 9 / 787 | 6 / 455 | 3 / 879 | Files |
| Schedule | 12 / 794 | 6 / 510 | 3 / 886 | Files |
| Encoding | 6 / 733 | 6 / 409 | 6 / 801 | Graph |
| Signal | 12 / 762 | 9 / 458 | 12 / 914 | Files |

Encoding ties by count only. With decisions, checksum passed and mask regressed compared with files.
All three rounds repeated the same grade on every task within each strategy.
Three repetitions do not establish independent generalization.

| Strategy | Pass | False pass | Other failure | Invalid | Calls | Uncached input | Output |
|---|---:|---:|---:|---:|---:|---:|---:|
| Files | 48 | 3 | 9 | 0 | 60 | 7,320 | 2,769 |
| Graph | 33 | 0 | 12 | 15 | 60 | 4,263 | 2,943 |
| Graph with decision | 30 | 9 | 6 | 15 | 60 | 4,722 | 3,006 |

Graph-only avoided no calls. It lost buffer, refund, window, week and fold compared with files.
The evidence arm passed the initial example but failed independent checks on spill, cash and window in all rounds.
Every arm had zero repairs and zero operator interventions. No attempt published an edit.

## Time and cache

| Strategy | Selection ms | Model s | Sandbox s | Host grading µs | Total s | Server peak footprint GiB |
|---|---:|---:|---:|---:|---:|---:|
| Files | Included in attempt | 52.37 | 162.97 | 230 | 215.36 | 44.01 |
| Graph | 8.97 | 68.51 | 146.65 | 189 | 215.18 | 44.01 |
| Graph with decision | 9.18 | 51.75 | 86.23 | 128 | 137.99 | 44.03 |

The totals include failures. Invalid edits bypassed Docker, so a shorter run need not mean faster valid edits.
These were separate runs under variable host load. The file results come from the earlier baseline.
Server peak includes warmup and shutdown, measured by macOS `/usr/bin/time -l`. Accelerator peak and energy cost remain unknown.
There were no external inference fees.

| Strategy | First exposure, uncached tokens | Second round | Third round | Reported cached tokens |
|---|---:|---:|---:|---:|
| Files | 3,173 | 3,173 | 974 | Unknown |
| Graph | 2,740 | 1,503 | 20 | 3,957 |
| Graph with decision | 3,132 | 20 | 1,570 | 4,674 |

Each server warmed up before the first task. Both new arms reported zero cached tokens across the first 20 different prompts, despite common instructions.
On repeat, 29 graph requests and 30 evidence requests reported all but one token cached.
Do not assume a common prefix guarantees reuse on a changed task.

## Calibration and access

Two separate ledger and signal fixtures each held eight facts.
Removing each category in turn excluded exactly one entry in each of 16 comparisons.
Replacing the exact diagnostic with its location and failure status saved 23 and 24 bytes respectively.
It removed the actual and expected values from the diagnostic. The test still contained the expected value.
These are deterministic coverage checks. They used zero model calls and cannot estimate accuracy after each removal.

Both fixtures reject ambiguous symbols, stale versions, changed dependencies, project mismatches, revoked or narrowed access, unapproved paths and unscoped diagnostics.
The checks run before inference and return no derived facts on denial.
The decisions are synthetic. They do not establish live Codevium authority.

## Repeat

Use the [baseline setup](holdout-baseline.md#repeat-the-baseline), including the same checkpoint, 56G memory limit, Docker image and toolchain.
Run the checks before starting either local trial.

```sh
go test -race -count=1 ./internal/codevium -run '^Test(GraphSelections|GraphCalibration|GraphScoreTable|HoldoutManifest)$'
```

Set `ARM=graph` and run the following command after warmup.
Restart the server with an empty session cache before repeating with `ARM=evidence`.

```sh
FORGE_GRAPH_MODEL=mtplx-qwen4-35b-a3b-optimized-quality FORGE_GRAPH_PORT=49283 \
FORGE_GRAPH_ARM="$ARM" go test -v -count=1 -timeout 31m ./internal/codevium -run '^TestGraphTrial$'
```

Use three rounds in manifest order and one request per attempt.
Each arm has a 30-minute limit. Reserve 1 GiB beyond the installed checkpoint, image and build caches.
Stop the trial server after each arm. Keep only the redacted score and selection records.
To withdraw the experiment, revert its tests, exports and documentation.
