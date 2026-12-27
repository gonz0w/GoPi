# GoPi as a Codevium coding agent

Historical review on 2026-12-27 before the public import. See the [current operator guide](../guides/codevium.md) for implemented behavior.
This assessment proposes changes. It grants no deployment or model access.

## Decision

Keep Forge as a local editor and test harness.
Start with one Codevium agent identity, an isolated copy of a Go module and one proposal.
Keep the controller, VM validation, acceptance and release outside the editor.
Use the [operator guide](../guides/codevium.md) until a native adapter passes recovery tests.

## Findings in priority order

1. **Reproduce the source first.** Git lists 205 untracked Go files under `internal/` and 39 tracked there.
   The module file, Makefile and CLI entry point also lack tracked copies.
   Preserve this tree. Review the source inventory and exclude private state before a baseline commit.
   Require a clean checkout to pass the same tests before a pilot.
2. **A failed executor can settle.** [Coordinator.Run](../../internal/specloop/loop.go) ignores both executor results.
   A temporary Go test used a fake executor with a provider error and one check with exit zero.
   The coordinator returned `passed`, settled once and returned no error.
   This reproduces local settlement only. It does not demonstrate external acceptance.
   Add a regression to [loop_test.go](../../internal/specloop/loop_test.go). Require zero settlements on executor failure or cancellation.
   Preserve a sanitized failure reason. Distinguish an already satisfied task from a new patch.
3. **A check name can mask a required check.** [Union](../../internal/specloop/catalog.go) lets the task replace a catalog row by name.
   For external work, reserve required checks outside task control.
   Test a conflicting command under the same name. Reject the conflict before execution.
   Require independent acceptance tests against the exact candidate. Never infer success from formatting alone.
4. **The current executor assumes trusted code.** The [executor](../../packs/prime-directive/agents/executor.yaml) permits shell access under `trusted-local`.
   [Security policy](../../SECURITY.md#trusted-local) describes this boundary.
   Keep client credentials, the original baseline and verifier inputs outside the sandbox.
   Test denied paths, network denial and an attempted write outside the assigned copy.
5. **The model evidence is incomplete.** Phase 9 verifies scoring behavior.
   The [fixture](../../eval/README.md) compares retrieval strategies on a tiny corpus.
   Neither establishes successful edits on the requested local checkpoints.
   The [roadmap](https://github.com/gonz0w/GoPi/issues/4) still places snippet cards and repair context in v1.2.
   Move settlement safeguards ahead of unattended proposals, even if other v1.3 work stays parked.

## First integration test

Add a Go adapter at [runtime assembly](../../internal/runtime/runtime.go).
Use the documented client boundary. Keep database access and private request files out of model tools.
Start with a read-only task inspection. Return a typed assignment with the baseline, role, scope, checks and remaining budget.
Treat Codevium authority and Forge tool policy as independent gates. Deny if either fails.
Do not feed an external assignment through the existing coordinator unchanged.
It requires a Prime Directive claim and calls its planner to settle or block.
Extract the edit and check steps. Keep settlement with the owning system.

Use a disposable two-package Go fixture. Change one file and declare an unchanged dependency.
Have a second agent change that dependency. Require the verifier to detect the stale read and request repair.
Check each recovery case against the [local client](https://github.com/gonz0w/codevium/blob/8308f38d8e5ff2a64dee6cc0ecdfbb5b4917bc42/cmd/codevium-client/local_workflow.go).

| Fault | Required observation |
| --- | --- |
| Long inference | No use of an expired claim. Measure latency before choosing an ownership strategy. |
| New owner or baseline | The stale agent cannot publish. |
| Lost claim reply | Inspect the original request and current ownership before use. |
| Lost proposal reply | Recover the same revision from the original request. Zero duplicate submissions. |
| Missing receipt | Report unresolved. Preserve request identity and private state. |
| Replaced candidate or skipped check | No acceptance claim without matching independent evidence. |

A local pass says nothing about production activation.
Check [production client limits](https://github.com/gonz0w/codevium/blob/8308f38d8e5ff2a64dee6cc0ecdfbb5b4917bc42/docs/implementation/production-client.md) separately.

## Local models and escalation

Treat Muse Shimmer 1.5 and Qwen 1.5 as operator labels until the endpoint reports exact checkpoints.
Record model ID, quantization, template, usable context, tool format and serving version for each run.
Test structured tool calls, patch fidelity, stop behavior and token counts before task trials.
Keep model names out of workflow logic.

Start with a graph-selected snippet, acceptance criteria and a small tool set.
On a failed check, add the failing location and a short diagnostic.
Allow one targeted local repair in the pilot. Compare this with the current two-repair default.
If the same failure persists, consider one frontier diagnosis under a trusted, explicit data and cost policy.
Send only approved excerpts, a minimal diff and sanitized diagnostics.
Apply and verify any suggested change locally under the original permissions.
If remote access is forbidden, stop with local evidence.
Never escalate policy denials, stale authority, unavailable checks or unknown publication outcomes.
Count elapsed time across all calls. A model switch grants no extra lease or budget.

## What to measure

Start with 20 held-out tasks across small fixes, cross-package changes, regressions and recovery.
Run each three times per checkpoint and strategy against identical snapshots and budgets.
Compare the current executor, snippet cards with one repair, and authorized escalation.
Keep acceptance tests outside writable inputs. Include already-green and impossible tasks.
Report first-attempt success, all-three success, false passes, stale proposals, median and p95 time,
tokens, peak memory, remote bytes and cost per independently accepted change.
Report missing runs separately. Record operator repair time.
Block unattended use on any false acceptance, scope violation or duplicate publication.
This pilot can reveal failures. It cannot prove safety or rank models universally.

## Research behind the choices

- [SWE-agent](https://arxiv.org/abs/2405.15793) studies purpose-built interfaces.
  [Agentless](https://arxiv.org/abs/2407.01489) separates localization, repair and validation.
  Compare both approaches before removing every navigation tool.
- [Evaluating AGENTS.md](https://arxiv.org/abs/2602.11988) reports extra cost and mixed benefits from repository instructions.
  [HarnessTax](https://arxiv.org/abs/2612.05657) compares Claude Code, Codex and Pi.
  Measure repeated prompt and tool costs. Route readers to detailed policy only when relevant.
- [Timeout cascades](https://arxiv.org/abs/2611.24324) test small-first escalation.
  Their GPU-hour results do not predict Mac latency, privacy costs or short-lease success.
- [Aider's polyglot benchmark](https://aider.chat/2024/12/21/polyglot.html) provides a useful edit test across languages.
  [SWE-rebench](https://arxiv.org/abs/2505.20411) motivates fresh repository tasks.
  Add Go-specific recovery cases because neither substitutes for this integration.
- [OpenAI's benchmark audit](https://openai.com/index/why-we-no-longer-evaluate-swe-bench-verified/) identified faulty tests and contamination.
  [METR's field study update](https://metr.org/blog/2026-02-24-uplift-update/) describes selection bias in productivity estimates.
  Review disputed failures and count human time alongside automated scores.
