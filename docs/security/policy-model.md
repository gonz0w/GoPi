# Policy Model

## Decision Path

Every model-requested tool call follows this path:

1. The agent's tool patterns determine which tool specifications the model sees.
2. The runtime publishes `tool.started`.
3. The policy engine checks tool deny patterns, then the allow list.
4. The selected tool performs operation-specific path or command checks.
5. Command execution uses the selected sandbox.

Tool matching supports exact names, `*`, namespace patterns such as `files.*`,
and trailing prefix wildcards.

For a known policy, deny wins and the allow list is authoritative. An empty
allow list denies every tool. Missing and unknown policies fail closed.

## Interview context

Go checks the interviewer read policy for the workspace and each visible path.
It visits up to 4,096 entries and skips hidden paths, index exclusions and symlinks.
It reads only the root `Makefile` for literal target names, up to 64 KiB.
It sends counts and recognized target names. It never runs recipes or outline commands.
No filesystem tools reach the interviewer. The workflow retains the project lifecycle tool.

## Filesystem

File tools call `CheckPath` with `read` or `write`. Missing policies and empty
operation allow lists deny access. `workspace` in a configured pattern is
replaced with the effective workspace. A trailing `/**` allows descendants;
other patterns use `filepath.Match`.

Configured filesystem lists are allow lists. There is no filesystem deny list.

Path resolution rejects traversal that resolves outside the workspace, absolute
paths outside the workspace, symlink components, and non-directory ancestors,
including for not-yet-created targets. A path containing `..` is accepted when
cleaning it still leaves the target inside the workspace. The returned path
still has the usual check/open TOCTOU limitation.

## Commands

`shell.exec` checks the command string and then runs it through `sh -c` on Unix
or `cmd /C` on Windows. Command-deny tokenization is regex-substring-based:
Forge extracts matches of `[A-Za-z0-9_./-]+`, then compares each complete match
and its basename against `commands.deny`.

**Limitation:** This is not shell parsing. Quoting, expansion, aliases,
interpreters, scripts, alternate binaries, and shell syntax can bypass semantic
intent. Command deny lists are defense in depth, not a complete command policy.

## Prime Directive Lifecycle Authority

`policy.Engine` applies the security checks above. It does not decide which
Prime Directive transition is current. `planning.DirectiveEngine` derives that
transition from `.forge/workflow.db` and the caller's run, session, agent, and
role identity. Both engines must authorize an operation.

For an agent declaring `lifecycle_gated: true`, Runtime Go applies lifecycle
authorization to tools registered with `EffectMutation` or `EffectCommand`.
Mutations require a caller-owned unsettled task claim. Command-effect tools are
allowed during claimed execution or authorized task or milestone verification;
other effect classes do not trigger this lifecycle gate. Authorization does not
depend on an agent-name prefix.

Prime Directive verification authority is read-only with respect to product
files. The stock verifier exposes no model tools. It receives a bounded
check summary and current snippets for the claim. Go checks the role's read
policy for each source path. It rereads bounded regular files inside the workspace
and skips missing files and symlinks. It withholds verifier context when the report
does not match the current task or milestone. The graph runs checks and records verdicts.
The verifier has no product write permission.

The workflow database reserves each loop once for the current claim owner.
The executor must have current authority to resolve a span ID.
Only executor cards that survive context fitting can register IDs for the attempt.
Resolution checks the caller, active task and attempt, executor tool access, and read and write policy.
Forge rereads the bounded workspace file and reparses the declaration with tree-sitter.
Unknown, ambiguous, stale and cross-attempt references fail closed.
The host retains byte offsets. Resolution grants no additional access and performs no write.

A diagnostic can select a declaration only through the executor read policy.
Repair compares each candidate with the fitted declaration’s path, line, name, syntax type, header and enclosing context.
Snippet evidence alone cannot grant edit access.
A failed tool batch cannot settle the claim.
The harness binds each pass to the attempt, check name, command, allowed hosts and evidence.
Only the Go process holds that proof. Tool JSON and stored evidence cannot supply it.
The planning service checks the complete set inside the settlement transaction before it writes any evidence.

The stock executor can write, patch, format and diagnose files.
It has no shell, read or navigation tools. The graph retains the lifecycle
operations that claim work and run named checks.
The locator skips declarations that exceed 16 KiB or trigger the diagnostic
credential filter or URL user information check. These filters can miss
secrets. Source cards enter child session context and reach the selected
model provider. Keep secrets outside the indexed workspace.

Read-only code-intelligence tools are a separate case. A tool such as
`code.outline` remains `EffectReadOnly` even when a configured outline parser or
ctags fallback invokes a command. The command-backed parser still runs through
the scoped runtime's command policy and sandbox, but the outer read-only tool
does not acquire the lifecycle command-effect gate.

Prime Directive lifecycle mutations used around model work are graph tool nodes
with an explicit operational role. The role selects policy and creates a
non-human operational principal bound to the graph run and root session. Child
agent runs keep separate runtime/session identities for context isolation.
Their model-requested tools use that graph-bound operational principal for
lifecycle authorization. Transactional review states are advanced by bounded,
role-specific tool nodes rather than inherited human authority.

## Sandboxes and Limits

`local` runs as the Forge OS user in a new process group. Timeout cancellation
kills the Unix process group. It does not isolate filesystem, network, CPU, or
memory.

`container` invokes Docker with `--rm -i`, mounts the work directory at
`/workspace`, disables network by default, and applies configured memory and CPU
flags when non-zero. Additional execution mounts and environment values are
passed to Docker by Go code.

Policy runtime, memory, CPU, and default network values flow into execution.
Docker enforces those limits. Local execution enforces runtime and bounded
output but cannot isolate network, CPU, or memory. Domain-specific
`network.allow` entries are not enforced.

Every model-scoped runner performs a final command-policy check before sandbox
selection, even when the calling tool already checked its configured command.
Sandbox-start events record command size and SHA-256 metadata rather than the
raw argument vector.

The built-in local sandbox is named `trusted-local` to make that limitation
explicit. Command-capable agents must name a sandbox, and an empty sandbox name
is rejected rather than resolving to the first registered backend.

## MCP

MCP tools are opt-in agent capabilities. The two stable Forge schemas remain
small; remote tool schemas enter conversation history only through a bounded
`mcp.discover` result. Direct workflow calls add no MCP schema to model context.

HTTP MCP checks the configured host and redirect hosts through `CheckNetwork`.
Stdio MCP performs the final command-policy check and starts the configured
command through the agent-selected sandbox. The bidirectional process retains
only bounded stderr; protocol stdout is not copied into events. Cancellation
terminates and reaps local process groups. Container cancellation also removes
the invocation's named Docker container.

Each operation opens and closes its own MCP session. No MCP process remains
active between calls. Allowing `mcp.call` authorizes all tools exposed by the
selected configured server; per-remote-tool policy is not implemented.

## Other Executable Configuration

Provider authentication of type `command` and background hooks run outside
model tool policy. Provider commands can run arbitrary text. Hooks triggered by
model writes reuse that call's command policy and sandbox. Built-in hooks have
fixed run names. Custom hook `run` values cannot run arbitrary text.

Only the operator can approve an install through the GUI. Setup checks the
embedded plan again and invokes the resolved Go manager directly outside the
workspace. This operation uses the operator's host permissions and can download
packages. Local recipes cannot supply commands or change the approved versions.

Project `.forge/codeintel.yaml` executable settings are disabled by default.
They load only when `security.trust_project_commands: true` is explicitly set.

Project `.forge/checks.yaml` is ignored with a warning unless
`security.trust_project_commands` is already on. A present trusted malformed
checks catalog must stop activation, matching the hardening rule that
security-relevant YAML errors must stop activation and produce diagnostics.
Only the effective trusted `produce` or `both` row can assign a quality failure budget.
Task names, model output and diagnostic text cannot assign a class.
The class affects the repair limit for distinct failures and grants no execution or settlement authority.

Only a trusted catalog can bind a coverage command to a task and its files.
Both samples use the normal command, host and sandbox checks.
Use an operator-controlled collector that measures the current workspace each time.
Forge validates counts and scope. It cannot attest to a collector or detect fabricated counts from a compromised test suite.
The receipt binds both samples to the attempt, command, hosts, task and file list.
Neither ordinary command success nor submitted evidence text proves a gain.

## Hardening Contract

The current private-preview threat model, supported-version policy, and
accepted-risk register are maintained in the root [Security
Policy](../../SECURITY.md#threat-and-accepted-risk-register).

- Missing or unknown policies must fail closed for all operation checks.
- Agents that expose tools must name a policy whose allow list covers every
  exposed tool pattern.
- Canonical path checks must account for symlinks and enforce a workspace or
  explicitly approved root even when patterns are configured.
- Command authorization must operate on the actual execution specification, not
  only a shell string.
- Network and resource policy must be enforced or rejected as unsupported.
- Local execution must be labeled `trusted-local`, never represented as
  isolation.
- Security-relevant YAML errors must stop activation and produce diagnostics.
- Safety algorithms and invariants remain Go code; YAML only supplies policy
  data.

## Codevium commands

The operator runs the [local adapter](../guides/codevium.md) directly.
It does not load project configuration or expose a client tool to models.
A current grant and explicit target permit only a change within one Go function.
The adapter rejects links, scope violations and changed task versions.
It verifies the local source tree against the work file before inference.
The trusted client verifies the baseline and the server enforces authority at submission.

Tests run on a separate writable copy inside a network-disabled Docker container.
This protects the proposed tree from test writes. Local test success cannot establish independent acceptance.
Keep client binaries, profiles, temporary directories and Docker access under operator control.
A missing or failed check cannot authorize a proposal.

The trusted builder can bind a [prepared image](../testing/offline-worker.md) to the worker at link time.
Forge accepts only a full local SHA-256 image ID for this override. Docker cannot pull a replacement.
The candidate cannot supply an image, module cache, build recipe or host credential through this option.
Tests can read the image. Include only dependencies and build inputs safe to disclose to the candidate.

The [worker pools](../guides/codevium.md#use-worker-model-pools) option requires an explicit `--worker-pools` submission and a private profile.
The profile binds local disclosure at zero spend to one project, server incarnation, task, baseline, target and expiry.
Forge checks the current grant before each role. The profile cannot extend that grant.
Project files and model replies cannot select routes or credentials.

Trust each loopback service with the selected source and its own optional bearer token.
Forge disables redirects and proxies. It cannot verify whether a service forwards data or incurs charges.
Use only unmetered services that keep data local. The directory lock covers one worker directory on one host.
An unavailable role stops the run before a claim. Forge never switches to another role or the desktop.
The advisers receive the proposed body after local checks pass. Their labels cannot change source or grant acceptance.

Remote advice requires a private user approval and explicit invocation.
The provider receives a fixed prompt and a topic from a closed list.
The model cannot set the endpoint, spend limit or request scope.
Only the operator can configure the profile. Keep the one-use marker after a lost reply.

## Evidence details

Forge counts runner outcomes before encoding the tool result. The inspector reads validated receipts and never derives a pass from notes or model text. It limits decision notes to 240 bytes, redacts credential assignments and omits notes containing URL delimiters. Check details include only counts, a failure position and an optional identifier. The investigation draft uses fixed text and a numeric position. Attempt lookups require a matching workspace and attempt ID. Evidence references grant no access.

## Artifact access

A receipt conveys no authority. For a file check, the current agent and
the producer must both advertise `files.read`. Their current policies must
allow that tool and the path. Forge binds the receipt to the workspace
path and rejects traversal, symlink components and nonregular files.
It opens the file under the workspace root and checks file identity.
The GUI receives current bytes only when the bounded read matches the
recorded digest. Forge never follows evidence URIs. The same-user trust
limits above still apply.

Only structured Go tool results supply receipt metadata. A positive
task verdict does not establish a successful check run. The session store
contains historical references and statuses. The planning database retains
authority over the current state.

Preview requests repeat the file checks. The viewer decodes local PNG
and JPEG data only after it checks dimensions. It treats unknown text
as inert and never resolves Markdown links. The preview has no model
or provider path. Closing the preview releases its content and selection
state. See [preview limits](../user-interface.md#preview-a-file).

## Turn evidence

Forge checks producer read access before it samples a file for review.
It compares the file before and after it stages the replacement, then
checks the committed digest after hooks. These checks can detect a
conflict. They cannot exclude a race between a check and the rename.

Each tool call records up to 32 paths and a summary if evidence is
incomplete. Events retain metadata and digests only. The runtime keeps
up to 32 prior text samples of at most 32 KiB each in memory.
It skips binary data and text that the event sanitizer would change.
A restart or eviction leaves the metadata intact. Review requires
current read access for both agents and a matching file digest.

For trusted project commands, Forge can sample Git status before and
after `files.write`, `files.patch`, `shell.exec` and `code.format`.
It requires a local `.git` directory, `git.status` access, command
permission and the agent sandbox. It disables optional Git locks.
Each sample has a two-second timeout and limits of 64 KiB and 256 entries.
Forge discards incomplete samples and never publishes raw status output
from these probes.

The two Git columns describe the index and worktree, in that order.
`??` means untracked. An unlisted path may be ignored.
Git can report a rename as a deletion and an addition.
An unchanged status code can hide edits. Only a successful file
commit supplies a receipt. A command or external edit has uncertain
attribution even if Git reports a change.

[Turn review](../user-interface.md#review-changes-from-a-turn) rechecks
file access and the final digest before it copies a patch. For repeated
writes, each sample must match the previous receipt. A different session,
run, graph owner, workspace, agent or path breaks the chain. The clipboard
belongs to the operating system after a copy.

[Review feedback](../user-interface.md#request-a-revision) checks the
same permissions and reconstructs the selected lines before submission.
The prompt includes file paths and digests. They enter session history
and the configured model context. Normal provider rules still apply.
The feedback action grants no new tool or publication permissions.

## Restore limits

Only explicit confirmation in [file review](../user-interface.md#restore-a-reviewed-file)
can request a restore. A persisted event alone cannot authorize one.
The original runtime must still hold the prior text and checkpoint.
Restore excludes additions, repeated writes, linked files, workspace
observations, incomplete reviews and paths under `.git` or `.forge`.

Forge requires the original agent and session, current `files.read`
and `files.write` access and both path checks. For a lifecycle agent,
the same run must own the same open attempt. Forge checks the digest,
file identity, mode and modification time again after it stages
the prior text. It uses a temporary file in the same directory.
It does not run hooks or Git commands.

The last check and rename are separate operations. Avoid concurrent
writers. A cancellation or sync error after replacement can leave the
new content in place. Forge reports uncertainty and never retries
automatically. The replacement preserves ordinary permission bits.
It does not restore extended attributes or timestamps.

## Artifact presentation

Pack mappings select built-in viewers and optional card buttons. They cannot run scripts, define permissions or change a receipt. File previews and rechecks still use the active viewer’s read policy. Hiding a button does not revoke access elsewhere.

## Request context

The budget event carries source counts and flags. Activity groups them by session, run and request within the active conversation. The request view uses typed fields and discards unknown payload fields, prompts, file paths and retry error text. It adds no prompt archive and grants no access to source content.

## Queued chat

A queued message carries no permissions. Forge binds it to the active run, session, mode, model registry revision and agent. After success, Forge resolves the agent and checks policy, context limits and project decisions again. Each tool still requires authorization at dispatch. Replacing a model under the same profile also changes the registry revision.

## Explicit context

The picker queries the existing graph without a rebuild. Files require agent access to `files.read` and path permission. Artifact producers need the same access. Task context requires `lifecycle.status` and the current task record. Send rechecks the workspace, contents, access and size. Forge excludes hidden paths and several key and database extensions. It sanitizes selected text before it builds the request.

Only numeric loopback endpoints with a direct transport can receive attachments. The transport disables proxies and redirects. Forge never adds the selected bytes to the stored user message. Model replies and normal tool results can still repeat source data. Review the conversation before switching providers.

New sessions store a digest of the resolved workspace path, agent name, policy name, policy rules and tool list in session metadata.
An agent run under a different scope clears that digest. Forge requires a current match for the destination and any quoted session.
The quote picker accepts an exact session ID. It exposes no history in attachment search.
Only assistant text without tool calls qualifies. Forge checks the entire answer revision again before it sends the selected lines.

The dedicated paste field accepts up to 1 MiB. Forge strips terminal controls and redacts known credential patterns before it selects lines.
Only the excerpt stays in the attachment. Redaction cannot identify every secret.
Forge treats excerpts as untrusted data. The request summary records a count. It excludes source IDs and excerpt text.

## Composer modes

Ask and Plan omit tool schemas and the executor for that prompt. Forge rejects unexpected tool calls before it adds an assistant message to history. The GUI also rejects pack and workspace commands in these modes. Execute adds no permission. It retains agent policy, sandbox and lifecycle checks. Mode changes never select a provider or initiate fallback.

## Local roadmap review

The Work panel offers decisions only for a readable local proposal with an approval action. It hides controls when a phase title or description needs redaction or exceeds the review limits. The planning service requires a human actor with a session, checks the next action and verifies the active milestone, review state and latest unapproved version inside the write transaction. A revision must target a phase in that version. These controls cannot start execution or accept external work.
