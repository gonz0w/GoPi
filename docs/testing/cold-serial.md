# Serial assignments with cold prompts

[GoPi #141](https://github.com/gonz0w/GoPi/issues/141) tests 24 distinct Go function edits in 12 pairs.
The [earlier batch](serial-publication.md#twelve-pair-follow-up) repeated the same arithmetic tasks.
These [fixtures](../../internal/codevium/cold_cases_test.go) use synthetic data and common application rules.
They exercise single-function edits in a small service.

## Cold prompt rule

The [trial](../../internal/codevium/cold_test.go) requires positive input tokens and zero cached input tokens from explicit model usage.
The worker checks each attempt before it can claim the task. This includes local corrections.
Missing counts, estimates and cache hits fail the check. Model warmup alone says nothing about prompt reuse.

Each worker gets its own function and goal. The isolated Go check adds three examples only to the sandbox copy.
Codevium checks a fourth example per function through HTTP after it builds the combined service.
The model does not see the expected outputs. Worker B waits for A's proposal.
The operator must verify both committed receipts and the signed composition before the next deployment.

## First stop

At GoPi `0b4986f`, the first pagination edit referenced `math.MaxInt` without an import.
The full isolated check failed. The first call reported 112 input tokens and zero cached tokens.
The correction reported 163 cached tokens out of 192. The cold prompt rule stopped the worker before a claim.
The second worker and the other 11 pairs never started.

The journal showed the baseline import and objective setup only.
There were no task claims, task publications or acceptances. No publication needed recovery.
The operator preserved the deployment and stopped the trial services.

Two identical preflight probes had reported zero cached tokens.
The model used the stable AR profile with SSD session cache off and a 1 MiB session bank limit.
That configuration did not prevent reuse on the correction. Check the actual usage on every call.
