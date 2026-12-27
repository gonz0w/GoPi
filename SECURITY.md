<!-- generated-by: gsd-doc-writer -->
# Security Policy

Forge is a command-capable AI agent harness. This policy applies to its private
preview and documents the trust assumptions operators must accept before running
it. The preview is not a hardened multi-tenant service or a security boundary
against code already running as the same operating-system user.

## Supported Preview Versions

| Version | Security support |
| --- | --- |
| Latest build or source snapshot distributed through the private-preview program | Supported until it is replaced or the preview ends |
| Earlier private-preview builds | Unsupported after a replacement build is distributed; reproduce findings on the latest build when practical |
| Locally modified or default `dev` builds | Best effort; reports are welcome, but fixes are validated against the current preview snapshot |
| Public releases | None currently covered by this private-preview policy |

Run `forge version` (or `forge --version`) and include the complete output in a
report. Build metadata may contain a version, commit, and build date; the
repository's default Makefile version is `dev` unless a release builder overrides
it.

## Reporting a Vulnerability

Use [private vulnerability reporting](https://github.com/gonz0w/GoPi/security/advisories/new).
Keep uncoordinated reports out of public issues.

Include:

- `forge version` output and operating system;
- whether the CLI, desktop GUI, or another entrypoint was used;
- minimal reproduction steps and the expected versus actual security boundary;
- relevant configuration with credentials removed;
- impact, affected files or services, and whether exploitation has occurred.

Do not include live provider keys, MCP credentials, private workspace content, or
unencrypted database files. Preserve evidence locally until a safe transfer path
is agreed.

### Response expectations

These are private-preview targets, not a service-level agreement:

- acknowledgment within 3 business days;
- an initial severity and scope assessment within 7 business days;
- a progress update at least every 7 business days while remediation is active;
- coordinated disclosure timing agreed with the reporter before publication.

The project may ask the reporter to validate a preview fix. Immediate revocation
of exposed credentials and containment of an affected host remain the operator's
responsibility.

## Trust Model

Forge assumes one human operator controls the process, its user configuration,
the selected provider, approved MCP servers, and any Docker daemon used for
container execution. It does not make these parties mutually distrustful.

| Boundary | Trust assumption |
| --- | --- |
| Operating-system account | Forge and `trusted-local` commands have the current user's authority. Other processes with that user's authority can read or alter Forge data. |
| Workspace | Repository files, project configuration, prompts, workflows, packs, and source text are potentially hostile input. Trusting a workspace to supply commands is a separate, explicit operator decision. |
| Model provider | Content sent in prompts, repository context, messages, and tool results is disclosed to the configured provider under that provider's controls. |
| MCP server | Configuring and allowing a server delegates the capabilities and data made available to that server. Forge does not establish per-remote-tool trust boundaries. |
| Sandbox | `trusted-local` is process execution, not isolation. A container delegates isolation to Docker and the selected image. |
| Local persistence | User-only file permissions reduce accidental cross-user access but do not provide encryption or protection from the same user, administrators, malware, snapshots, or backups. |

Policies, tool allow lists, command deny lists, path checks, network checks, timeouts,
and output bounds are defense in depth. They do not turn a command-capable agent
into an untrusted-code sandbox.

## Safely Handling Hostile Workspaces

Treat every cloned repository as capable of prompt injection and of supplying
misleading configuration or executable content.

1. Use a dedicated, non-administrator OS account or disposable VM with only the
   files and credentials needed for the task. Keep unrelated home-directory data
   unavailable to that account.
2. Start with no sensitive environment variables. Forge does not load `.env`
   files, but inherited process variables and variables referenced by trusted
   configuration can become credentials or configuration values.
3. Inspect `.forge/`, `agents/`, `policies/`, `providers/`, `workflows/`, `packs/`,
   setup recipes, and hooks before selecting or running project-defined behavior.
4. Leave `security.trust_project_commands` disabled. Without this opt-in, project
    configuration cannot define providers, models, sandboxes, MCP servers, host
    store/log/index paths, session retention, network rules, or executable agents
    and policies; it also does not expand project `${...}` expressions. Enabling
    the flag makes executable project configuration a user-approved trust
    decision.
5. Run `forge config validate`, then inspect `forge config effective` before a
   model request. Review warnings about ignored project overlays. Do not treat a
   successfully parsed configuration as proof that the workspace is benign.
6. Use a restrictive user-owned policy and, where appropriate, a reviewed
   container image. Avoid command-capable tools when read-only inspection is
   sufficient.
7. Assume repository text can instruct the model to disclose data or misuse
   tools. Confirm consequential writes, commands, network calls, and MCP
   delegation independently.
8. Work from version control or a disposable copy, keep recoverable backups, and
   inspect the diff after agent activity. Do not rely on Forge as the backup or
   rollback system.

An explicit `--config` file is a trusted overlay and can contain executable or
credential-bearing settings. Review it like user configuration, not like an
untrusted project file.

## Provider and MCP Transport Rules

### Providers

- Provider and model endpoints must use HTTPS. Plain HTTP is accepted only for a
  verified loopback host and only without credentials. URL user information and
  any non-empty URL query are credential-bearing for this exception; URL user
  information is rejected even over HTTPS.
- Selecting a provider authorizes transmission of the model request to that
  endpoint. Provider traffic is not governed by an agent's MCP network allow
  list.
- API-key and environment authentication read credentials in the Forge process.
  File-token authentication reads the configured local file. Provider
  authentication of type `command` runs a configured command as the current OS
  user outside the model tool-policy path.
- User provider plugins are trusted configuration. Workspace provider plugins
  cannot replace an existing provider or use command authentication, but the
  operator must still review any new endpoint before connecting.

### MCP

- MCP is opt-in through `mcp.discover` and `mcp.call`; ordinary agents do not
  receive those tools unless configured to do so.
- HTTP MCP endpoints require HTTPS except for verified loopback endpoints without
  credentials. URL user information and any non-empty URL query are treated as
  credentials. The selected policy checks the initial host and redirects. Forge
  resolves and pins approved public addresses (or verified loopback addresses),
  requires TLS 1.2 or newer for TLS connections, and removes configured and
  authorization headers on cross-origin redirects.
- Stdio MCP launches the configured command through the agent-selected sandbox
  after command-policy and work-directory checks. Each operation creates and
  closes its own session; persistent MCP sessions are not supported.
- Headers and environment values supplied to a server are capabilities. Approve
  only the minimum credentials, filesystem mounts, environment, and network
  access required.
- Allowing `mcp.call` authorizes all tools exposed by the selected approved server.
  Forge does not currently enforce a per-remote-tool allow list. Treat a server
  update as a capability change and review it before reuse.

## Secrets and Effective Configuration

Prefer process environment interpolation or `/connect` over placing an `api_key`
directly in YAML. `/connect` writes connection metadata to
`~/.forge/connections.yaml` and provider secrets to `~/.forge/secrets.yaml`.
These files are plaintext and are written with mode `0600` on Unix-like systems;
their directory is created with mode `0700`. File permissions are not encryption.

`forge config effective` prints the merged configuration after recursively
redacting sensitive fields. Provider API keys, MCP header and environment values,
URL user information, and URL query values are replaced with `***`. This output
can still reveal endpoints, paths, model names, policy structure, and other
operational details. Review it manually before sharing it; redaction is defense in
depth, not a guarantee that every application-specific secret shape is known.

Never commit secrets, pass them in prompts, paste them into issue trackers, or
make them available to an untrusted workspace process. If a secret may have
appeared in model content, live events, logs, shell output, configuration, or a
database, revoke it at the issuing service rather than relying on deletion or
redaction alone.

## Sandbox and Policy Boundaries

### `trusted-local`

The built-in local sandbox starts a process in the workspace as the current OS
user. It enforces timeout cancellation, process-group termination, command-policy
checks, and bounded captured output. It does **not** isolate the filesystem,
network, CPU, memory, credentials, environment, or other processes available to
that user. Command deny matching is token based rather than complete shell
parsing, so interpreters, scripts, expansion, quoting, or alternate binaries can
defeat semantic intent.

### Docker containers

The container sandbox invokes `docker run --rm -i`, mounts the selected work
directory at `/workspace` read-write, disables container networking by default,
and applies configured memory and CPU flags when set. Additional mounts,
environment values, or enabled networking expand the boundary. Isolation inherits
the security of the Docker daemon, host configuration, and image; a malicious or
compromised daemon or image is outside Forge's control.

### Filesystem checks

Filesystem tools reject paths outside the workspace, parent traversal, symlink
components, and non-directory ancestors before opening or creating a target.
There remains a time-of-check/time-of-use race between validation and filesystem
operation. Do not run Forge against a workspace concurrently modified by an
untrusted same-user process.

Command-capable agents must name a sandbox, and unknown or empty sandbox names
fail validation. Some executable configuration—including provider authentication
commands, setup installation commands, and background hooks—does not originate
from a model tool call and is not made safe merely by an agent tool policy.

## Data at Rest and Observability

Forge does not provide an OS-keychain integration or encryption at rest.

- `~/.forge/forge.db` stores sessions, complete messages, runs, graph inputs,
  checkpoints, selected events, and tool results in plaintext.
- `.forge/workflow.db` stores project lifecycle state, evidence, approvals, and
  related records in plaintext.
- `.forge/knowledge.db` stores plaintext labels and relationship ids (no source
  file bodies, no evidence blobs). Mode `0600` on the database plus existing WAL
  and SHM files, like planning. Backup-critical source of truth remains
  `workflow.db`.
- The code-intelligence SQLite database stores indexed workspace source text in
  plaintext unless code intelligence is disabled.
- The main runtime SQLite database, WAL, and SHM files are set to mode `0600`;
  dedicated directories are tightened to `0700` where safe. Custom shared
  directories may not be tightened.
- The lifecycle store requires mode `0600` on its main database but applies that
  mode to WAL/SHM sidecars on a best-effort basis. The code-intelligence store
  best-effort chmods only its main database to `0600` and does not chmod its
  WAL/SHM sidecars.
- `secrets.yaml` and connection/configuration YAML are plaintext. User-only modes
  do not protect copies made by backups, snapshots, sync tools, crash collection,
  or an administrator.
- Persisted event data applies bounded credential redaction, but full session
  messages remain plaintext and live event subscribers receive data before
  persistence redaction. Logs and user-facing output can also contain sensitive
  model or tool content.
- Built-in backup, restore, database encryption, integrity checking, and
  retention-by-age are not provided. Operators must define their own retention
  and secure-deletion procedures, including handling WAL/SHM files and backups.

## Threat and Accepted-Risk Register

The following risks are explicitly accepted **only for the private preview**.
Acceptance was recorded on **2026-08-30**. Every item expires before any public
release: it must be removed, materially mitigated, or re-reviewed and documented
as part of a public-release security decision.

| ID | Accepted risk | Existing controls | Required operator mitigation | Accepted | Expiry/review |
| --- | --- | --- | --- | --- | --- |
| AR-01 | Command-capable agents using `trusted-local` run as the current OS user without hard filesystem or network isolation. | Explicit sandbox selection, policy allow lists, token-based command deny rules, path checks, timeouts, process-group cancellation, and output bounds. | Use a dedicated least-privilege account or disposable VM; expose minimal files and credentials; disable command tools when unnecessary; review commands and resulting diffs. | 2026-08-30 | Before public release |
| AR-02 | Provider `secrets.yaml` and Forge SQLite stores contain plaintext protected only by user-oriented file permissions. | Secret files and the main runtime database files use `0600`; lifecycle and code-intelligence permission limitations are disclosed above; dedicated directories use or are tightened to `0700` where safe; selected persisted events are redacted. | Encrypt the host volume; restrict account access; exclude or encrypt backups and sync; minimize retention; revoke any credential suspected of disclosure. | 2026-08-30 | Before public release |
| AR-03 | Same-user malware, administrators, forensic tooling, snapshots, and backups can bypass file permissions and are outside the preview threat model. | No product control claims to defend against these actors. | Use a clean dedicated host/VM and account; apply OS hardening; control admin access, backup destinations, crash reports, and endpoint security. | 2026-08-30 | Before public release |
| AR-04 | MCP server configuration delegates all capabilities exposed by that approved server; `mcp.call` has no per-remote-tool authorization. | MCP is opt-in, server names are configured, agent policy gates MCP tools, HTTP destinations are checked, and stdio uses the selected sandbox. | Approve and pin reviewed servers; provide least-privilege credentials, mounts, environment, and network; rediscover and review tools after server updates; remove unused servers. | 2026-08-30 | Before public release |
| AR-05 | Filesystem path validation retains a TOCTOU race before open, create, rename, or execution. | Canonical workspace checks reject traversal and symlink components at validation time. | Prevent untrusted concurrent same-user mutation; use a private disposable workspace; inspect output and restore from version control if a race is suspected. | 2026-08-30 | Before public release |
| AR-06 | Docker isolation inherits trust in the Docker daemon, host configuration, and selected image. | Network defaults off; optional CPU/memory limits; ephemeral `--rm` containers; explicit mounts and image configuration. | Use a dedicated/rootless or otherwise hardened daemon where available; use reviewed pinned images; do not mount the Docker socket or unrelated host paths; keep mounts and environment minimal. | 2026-08-30 | Before public release |
| AR-07 | A process crash after an external effect succeeds but before its completion checkpoint is durable can cause resume to repeat the effect. Forge does not provide exactly-once execution across this window. | Pre-dispatch and completion checkpoints bound the replay window; completed checkpointed nodes are not replayed. | Use idempotent operations or stable idempotency keys; before resuming an interrupted effectful workflow, reconcile the external system and lifecycle evidence, then repair or suppress duplicates using that system's controls. | 2026-08-30 | Must be removed, materially mitigated, or explicitly re-reviewed as part of the public-release security decision before any public release |

## Preview Exit Criteria

Before any public release, the project must review this threat model and every
accepted-risk entry, publish a supported-version policy and real private reporting
channel, and decide which boundaries are product guarantees. At minimum, the
review must address local-command isolation, encrypted secret and persistence
options, MCP capability granularity, race-resistant filesystem operations, Docker
trust guidance, external-effect replay recovery, data retention/backup handling,
and security testing of hostile workspace inputs. Private-preview acceptance must
not silently carry forward into a public release.

## Codevium adapter

Treat the installed client, operator directory, Docker daemon and local inference server as trusted.
Never run the client or model server from the source export.
Use an isolated host for hostile code. Docker receives only the disposable test copy.
Keep the state directory private. The model has no shell or client access.
Use [advice approval](docs/guides/codevium.md#optional-frontier-advice) only with an authorized provider.
Advice uses direct HTTPS without redirects. Keep credentials outside source and approval files.
