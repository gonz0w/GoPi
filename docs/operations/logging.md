# Logging

## Current Behavior

Both entrypoints configure Go `slog` from YAML after configuration loading. CLI
flags override the YAML level:

| CLI flags | Minimum level |
| --- | --- |
| none | warning |
| `--verbose` | info |
| `--debug` | debug |

If both flags are present, debug wins. User-facing headless output is not slog.
Model text and selected tool/graph events are rendered to standard output.
Terminal errors are printed to standard error.

`log.format` supports `text` and `json`. `log.output` supports `stderr`,
`stdout`, and `file`. File output requires `log.path`. New log files are created
with requested mode `0600`. Forge does not tighten the mode of an existing log
file. `source`, `timestamps`, and `redact_keys` are configurable. Rotation and
per-component levels are not built in.

## Events Are Separate

Operational events use the in-process event bus and selected events are stored
in SQLite. They have run/session identifiers and structured JSON payloads. slog
records do not. See [Events](events.md).

Model transport and stream-idle failures marked retryable produce `model.retry`
events with request ID, next attempt, retry count, delay, and error. Text and
reasoning deltas remain live-only. Completed model and retry events can be
persisted after sanitization. Retry events are operational events, not slog
records.

## Sensitive Data

Before event persistence, Forge recursively redacts sensitive JSON keys, scans
bounded diagnostic/output text for authorization credentials, credential
assignments, and private-key blocks, strips terminal controls, and fails closed
for malformed or oversized payloads. Slog applies the same sanitizers to
messages and nested values. Configured `redact_keys` add exact,
case-insensitive field names. The headless renderer also sanitizes events before
display. Event persistence redaction still occurs after live bus subscribers
receive data.

**Limitation:** Arbitrary secrets embedded in source, model text, tool output,
or unknown formats cannot be recognized reliably. GUI and other live event
subscribers can observe unsanitized data. Full session message storage is
plaintext. Redaction is defense in depth, not a substitute for credential
revocation or access control.

## Hardening Contract

Logging must use structured fields, honor one documented configuration path,
redact before fan-out and persistence, avoid credentials and full tool payloads
by default, and make sink failures observable without blocking the runtime.
