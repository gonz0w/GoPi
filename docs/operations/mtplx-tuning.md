# MTPLX Server Tuning

This guide describes experiments for an MTPLX deployment used by Forge. Prefix
cache policy, multi-token prediction (MTP), n-gram speculation, KV-cache
quantization, draft models, and hierarchical caches are **server-side MTPLX
settings**. They are not Forge request fields, provider YAML options, or
`dialect: mtplx` settings. Exact option names and supported combinations depend
on the MTPLX server version and model backend. Use that version's server
documentation when applying them.

Forge's MTPLX dialect currently sends stable session/request headers, uses the
server token-count endpoint, requests structured output where applicable, and
records returned usage/cache statistics. It does not enable or tune speculative
decoding, cache layout, or quantization.

## Quality Gate

Create a locked baseline before tuning:

- Pin the model/tokenizer artifacts, MTPLX build, hardware allocation, workflow
  revision, prompts, tool schemas, repository commit, context budgets, sampling
  parameters, concurrency, and trial order.
- Record cold-cache and warm-cache runs separately. Do not mix them into one
  latency distribution.
- Use the same workflow cases and repetitions for baseline and candidate.
- Save `eval.WorkflowResult` observations and score them with
  `eval.ScoreWorkflowResults`. Retain server-side acceptance, throughput, memory,
  and cache-tier telemetry alongside the portable report.

Apply a strict quality-parity gate before considering speed or capacity:

- Every required case must retain its expected workflow completion result.
- Invalid and unadvertised tool calls, structured-output repairs, and context
  overflows must not increase.
- Deterministic output checks and required file/symbol assertions must remain
  identical. For sampled workloads, use enough paired trials to enforce the
  predeclared pass threshold. Do not excuse a quality loss as latency noise.
- Token accounting must remain internally consistent: cached input is no larger
  than input, and changes caused by prompt drift invalidate the comparison.

Reject a candidate that fails parity even if TTFT, duration, throughput, or
memory improves.

## Measurement Order

Change one mechanism at a time in this order, returning to the accepted best
configuration after each rejected candidate:

1. Establish decoding-off cold and warm baselines, including completion,
   invalid calls, repairs, turns, tool calls, input/cached tokens, TTFT, total
   duration, throughput, peak memory, and context overflow.
2. Tune prefix caching and session affinity. This has the clearest interaction
    with Forge's stable repository-context prefix and must be understood before
    speculative decoding changes generation timing.
3. Enable model-native MTP, if the exact model artifact includes compatible MTP
   heads. Sweep conservative server settings and record accepted-token rate.
4. Evaluate n-gram speculation independently, then with the accepted MTP
   configuration if MTPLX supports their composition. Record proposal and
   acceptance rates rather than assuming speculation is active.
5. Evaluate KV-cache quantization one format at a time. Re-run long-context and
   tool-call cases because memory savings can alter numerical quality and cache
   capacity.
6. Only then evaluate an optional draft model and hierarchical cache. These add
   artifact compatibility, scheduling, storage, and cold/warm-state variables
   that make regressions harder to isolate.
7. Run a final combined soak at production concurrency, followed by a clean
   baseline replay to detect server drift or thermal/load bias.

Report medians and tail percentiles for TTFT and duration, not only averages.
Also report request rate, generated-token throughput, cache hit/tier rates,
speculation acceptance, peak accelerator memory, and failures by category.

## Prefix Cache

Forge keeps the repository snapshot unchanged across a child session and puts it
in the system-message prefix. The MTPLX dialect also sends a stable
`X-MTPLX-Session-ID`. Preserve those properties during a warm-cache test:

- Keep system instructions, repository context, tool schemas, model identity,
  tokenizer, and serialization byte-for-byte stable across turns.
- Size server cache capacity and eviction policy for the expected concurrent
  working set. A high single-session hit rate can hide cross-session thrashing.
- Measure first-turn cold behavior separately from later-turn warm behavior.
- Verify provider-reported cached tokens rise only on eligible repeated prefixes
  and remain a subset of input tokens.

A hierarchical RAM/SSD cache may increase the reusable working set, but it adds
promotion, eviction, storage bandwidth, and tail-latency effects. Evaluate tier
hit rates and warm-up time before claiming a benefit.

## Speculative Decoding

MTP uses predictions from compatible model-native heads to propose multiple
future tokens. Enable it only when MTPLX confirms model support. A
server accepting a flag is not evidence that proposals are being used. Gate on
accepted-token telemetry and the full quality suite.

N-gram speculation proposes continuations from repeated token sequences. It can
help workloads with repetitive code or prompt content without loading another
model, but gains vary with repetition and can disappear on short or diverse
outputs. Sweep proposal length conservatively and measure acceptance, TTFT,
duration, and wasted verification work.

An optional draft model can improve decode throughput when its tokenizer,
vocabulary, target model, and MTPLX backend are compatible. It also consumes
memory and scheduling capacity and may worsen TTFT or contention. Pin the draft
artifact exactly and test it only after MTP and n-gram baselines are understood.

## KV Quantization

KV-cache quantization trades cache memory and potential context capacity for
extra conversion work and numerical error. Test supported precisions from the
least aggressive reduction downward. For each candidate:

- Hold the model weights and decoding settings fixed.
- Include longest-context cases, exact structured output, tool arguments, and
  repeated-prefix cases in the parity gate.
- Measure peak memory, maximum sustainable concurrency, TTFT, decode rate, total
  duration, and context-overflow frequency.
- Rebuild cold and warm measurements because a larger effective cache can change
  eviction behavior independently of quantization speed.

Do not infer quality parity from token counts or aggregate throughput alone.
