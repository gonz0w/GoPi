# User Interface

Forge's desktop interface is a Gio application. YAML controls visual tokens,
pane geometry, status-bar segments, and command metadata. Go owns focus,
interaction state, animation, validation, persistence, and command execution.

## Start a task

An empty conversation offers Connect model when disconnected. Once connected,
Initialize project creates `.forge` in the current folder if needed. Neither
action runs automatically. Choose Explain code, Plan a feature, Review changes
or Fix a bug to draft a prompt. Edit it before sending. Clear an existing
draft first. Cmd-J (Ctrl-J on Linux) opens the same choices. Use the arrow
keys and Enter to choose one, or Esc to return to the composer.

Continue previous task appears when another saved root session has a title
or a user message. Choose a session to open in the current workspace. The
list comes from the user session store and can include work from other
folders. Opening a session does not change folders or send a prompt.
Use + New to start another task.

## Commands and Composer

Select the mode below the draft or press Cmd-Shift-M (Ctrl-Shift-M on Linux) to cycle through three modes.

- **Execute** starts as the default. The agent can request tools under its existing policy and lifecycle permissions.
- **Ask** requests a text answer without tools.
- **Plan** requests proposed steps, dependencies and checks without tools. It saves no roadmap.

Ask and Plan block pack and workspace slash commands. Choose Execute to run those commands. Modes apply to chat submissions. Separate inspector controls retain their own authorization checks.

Select the provider and model beside the mode to open the model picker. A named profile can work without an active provider connection. **Disconnected** opens connection setup. The label identifies configuration and does not probe network health. Mode and picker changes preserve the draft.

Type `/` in an empty composer to open inline command completion. `Cmd-K` opens
the searchable command palette. Both surfaces use the same catalog of built-in
and pack commands. Descriptions, aliases, shortcuts, and busy-state rules do
not drift. Command names are case-insensitive. Quoted arguments are supported.
A prompt beginning with a literal slash can be sent by prefixing it with `//`.

`Enter` submits. `Shift-Enter` inserts a newline. `Esc` closes the active
top-level completion or dialog. In a nested Help topic or Details drill-down,
`Esc` is Back. It returns to the Help list or originating view. Composer history
preserves the unfinished draft while moving through previous entries. While a
run is active, unsafe commands are disabled. Cancellation and exit remain
available.

### Request context

Open Activity and select a model turn. **Prepared** describes the request after packing. **Sent** means the request completed successfully. Retries stay with that request.

The total uses the provider's reported input when available. Otherwise it shows an exact count from the tokenizer or an estimate. Category counts marked `~` are estimates and may differ from the total. Instructions include skill bodies and menu entries. Conversation includes any retained attachments.

Check **Excluded** for session messages left out of the request. **Truncated** marks history compaction or a repository budget limit. Role context counts retained symbol cards and lifecycle records. When graph text was trimmed, the graph counts describe selection before the final fit. Older sessions may lack a breakdown.

### Inference details

Select the model indicator in the header. The percentage shows the latest request’s input against its input budget. A tilde marks an estimate. Forge uses a provider count when available. A workflow request may use a different model from the current chat.

First-token latency starts when Forge starts the request and ends at the first nonempty text or reasoning delta. Throughput divides reported output tokens by total request time, including retries. Provider peak memory requires a reported byte count. Forge samples its own Go heap when you open the panel. Unknown means the observation was unavailable.

Choose **Select model** or **Connect** while idle. Model and session changes clear the readings.

### Queue a follow-up

During a chat or workflow run, type one plain message. Press Enter or select **Queue follow-up**. The message appears above the composer. **Edit** moves it back to an empty draft. **Cancel** removes it. **Stop** interrupts the active run and pauses the follow-up.

After a successful run, Forge checks the original session, agent, mode, model, permissions, prompt budget and project decisions. A failed check, a stopped run or a pending approval pauses delivery. Return to the original session and resolve any pending decision. Choose **Edit**, review the draft and send it again.

The queue holds one message in memory. It excludes commands, attachments and review feedback. Closing Forge clears the queue.

### Save a draft

Select **Drafts** below the composer or press Cmd-Shift-D (Ctrl-Shift-D on Linux).
Use the shortcut during a chat or workflow run.
Choose **Stash current draft** to save the text and attachment references.
The composer clears. The active run and any queued follow-up continue unchanged.

Use the arrow keys and Enter to select a draft and an action.
Choose **Restore and edit** to put it in the composer.
If the composer already contains text or references, they take the selected draft’s place.
Choose **Move up** or **Move down** to reorder the list.
Choose **Discard draft** to remove it. Press Esc to go back.

Review the restored text, mode, agent and model before you send.
Forge checks references again at send time. A draft grants no permission.
Commands and attachments cannot enter the automatic follow-up queue.
Finish or remove line review feedback before you stash a draft or switch sessions.

Each session holds up to eight drafts. Each window holds up to 32.
Each draft accepts 16 KiB of text and up to four [attachments](#attach-context).
Diagnostic attachments retain only the selected excerpt.
If a limit prevents a stash or swap, the composer stays intact.

When you switch sessions, Forge stashes unfinished text and attachments in the original session.
Return to that session and select the draft to restore it.
Drafts stay in memory and never enter input history through a stash or restore.
Session deletion removes that session’s drafts. Closing the window clears all drafts.
Reconnects and replayed events never send a saved draft.

### Attach context

Type `@` at the start of a prompt or after a space. You can also select **+ Attach**. Type a search term or workspace path. Choose a file, symbol, task or recent file artifact. Compare the path and line when symbols share a name. File and symbol suggestions use the existing project graph. Enter an exact file path if the graph lacks an entry.

The composer shows the count and selected bytes. Open **+** again to inspect or remove selections. Send checks the sources again. If a source changes, remove it and select it again. If access fails, check the agent policy and model. Use a model on a numeric loopback address such as `127.0.0.1`.

Select up to four references. Text files must fit 64 KiB and the configured read limit. A symbol includes up to 20 lines from its declaration. The encoded selection must fit 16 KiB and the prompt budget. Remove a reference if it exceeds either limit.

#### Quote an answer

Open **+ Attach** and choose **Quote an answer**. Enter `. 1` for the first answer in this session.
Use `a1b2c3d4 2 3 6` for lines 3 through 6 of the second answer in session `a1b2c3d4`.
Find the exact ID in the session picker. Count answers from one. Skip tool calls.
Line numbers refer to the text after redaction.

Use new sessions from the same workspace with the same agent and permissions.
Older sessions lack the scope record that Forge checks. Child sessions cannot supply quotes.
If an answer exceeds 4 KiB, select fewer lines.

#### Preview a diagnostic paste

Choose **+ Attach** and **Preview diagnostic paste**. Paste up to 1 MiB of log text in the separate field.
Press Enter to attach the excerpt. A paste into the ordinary composer remains a normal prompt.

Forge groups identical lines after redaction. It selects failure words and locations such as `main.go:42:3`.
The excerpt contains complete rows up to 4 KiB. Other lines stay out.
The preview counts repeated matches and matches that did not fit. Review the text for sensitive data.

Both previews show the source, revision prefix, original and selected bytes, token estimates, omissions and exact excerpt.
Press Esc to return to your draft. Open **+ Attach** to remove a selection.
Choose **Ask** for a question without tools. Send the prompt when ready.
Forge rejects an oversized request without shortening it. The preview does not send a message.

### Ask a side question

Use a side question to inspect one passage or diagnostic without a new turn in the conversation.
Forge keeps the parent draft, attachments and queued follow-up separate.

1. Press Cmd-Shift-Y on macOS or Ctrl-Shift-Y on Linux. When idle, you can also choose **+ Attach** and **Ask a side question**.
2. Select an [answer passage](#quote-an-answer) or [diagnostic](#preview-a-diagnostic-paste). Press Enter to preview the excerpt.
3. Review the source and text. Select **Write question** or repeat the shortcut.
4. Enter a question of up to 2 KiB. If the parent is busy, wait until it finishes. Press Enter to ask once.
5. Review the answer. Select **Append to draft** or press Cmd-Shift-E on macOS or Ctrl-Shift-E on Linux.

Esc discards the side dialog and cancels its request. The parent continues independently.
A busy parent leaves your question in the field. Forge never sends it automatically.
The request requires an authorized local loopback model. Check the model and source if Forge refuses the request.

The model receives the question and one previewed excerpt with a fixed read-only instruction.
It receives no parent transcript, goal, tools or approval. Forge allows one side request per runtime.
The request has a 90-second timeout and a separate limit of 2,048 estimated input tokens with overhead.
The configured context budget also applies. The answer limit is 512 output tokens and 4 KiB of text.
Token estimates cannot guarantee that the model accepts the request.

Append checks the original session, agent, model, source, draft references and budget again.
A command or a draft that exceeds 16 KiB cannot accept the finding.
The finding becomes editable text. Review it before you send the parent draft.
Forge does not save a separate side conversation.

## Conversation

The transcript groups model output into stable user, assistant, reasoning, and
workflow sections. Operational tool work is summarized by the finalized agent
turn and retained in Activity. Completed assistant output renders headings,
paragraphs, lists, block quotes, links, inline code text, and fenced code
blocks. Unsupported Markdown degrades to readable text. Code blocks and
transcript sections expose copy controls.

Use the Activity link on the last completed answer in a turn to expand
the run in the inspector. It shows step and tool counts, status and elapsed
time when available. Failures and denials remain visible in Conversation.

Choose Copy parts on an expanded answer to copy a code block or a recognized
file reference. Cmd-Shift-C (Ctrl-Shift-C on Linux) opens a searchable list
of up to 64 copy choices from the last 32 transcript blocks. Select with
the arrow keys and Enter. Esc returns to the composer. Copy code preserves
indentation. References such as `internal/gui/app.go:42` are plain text.
Forge does not open files or check whether the referenced paths exist.

The renderer colors common keywords, strings and comments in code blocks.
It recognizes up to 96 tokens or file references per part of up to 8 KiB.
Larger parts keep normal text selection. Parsed Markdown stays in memory
for up to 32 messages of at most 64 KiB each. Longer messages still render
and support whole-message and code copy buttons.

Assistant and reasoning sections stay expanded below their configured line
thresholds and can collapse automatically when complete. Bundled layouts use
35 lines for each section type and auto-collapse longer reasoning. `Show more`
and `Show less` change local presentation only. Collapse state is not persisted.

While a model response is streaming, Forge buffers its Markdown and shows one
compact activity row instead of unformatted partial text. The completed response
then appears through the Markdown renderer. Streaming does not force the
viewport to the bottom after the user scrolls away. `Jump to latest` restores
follow mode. The Stop control and activity row animate in full-motion themes.
They remain static in reduced or disabled motion modes.

## Artifacts

A [pack](packs/specification.md#artifact-cards) can add a heading and icon, choose the primary viewer and limit extra card buttons. Check the recorded kind, reference and status below the heading. Grouped file changes keep their review controls.

New runs can add output cards to Conversation. Each card names the source
turn, kind and recorded status. Activity opens the run. Copy copies a
relative file path, planning ID or run ID. A pack result links to the run
that returned it. Older sessions without receipts keep their original view.

- Draft marks file writes, patches, pack results, research and settled attempts.
- Verified applies only to a check report with evidence where every check ran and passed.
- Failed marks a failed check or negative verdict. Older receipts also used Failed for incomplete checks.
- Partial means some checks could not run. Skipped means none ran or none were configured. Missing means no report was available. Cancelled shows any completed counts before cancellation.
- Recorded marks a positive task verdict. Awaiting approval marks a positive milestone validation at that time.

Choose **Details** on a check card to see the run and first failure. **Draft investigation** prepares an editable question in an empty composer. Review it before sending. A retry has its own card.

Decision cards show recorded rationale and up to four evidence references when available. A workflow result lists outputs from its recorded run and known direct children. Select an output to inspect it. Attempt details look up up to 16 evidence and criterion references in the current project. Older cards may lack details.

A check report does not verify a file or grant approval. Project shows current
lifecycle state. Codevium owns acceptance for assigned work.

Recheck compares the current file with the recorded digest. Forge checks
the newest 32 file cards in the background on resume. Older cards start
unchecked. A rename can leave a missing path. A changed file has different
bytes. Inaccessible includes policy denial, symlinks and nonregular files.
Forge reports a different workspace or an oversized file separately.
The read limit is the smaller of `tools.files.max_read_bytes` and 4 MiB.
The card stores no file snapshot. Recheck after external edits.

### Preview a file

Click Open on a file card. Forge checks access and the digest again.
The inspector shows the file as read at open. Drag its divider to resize.
On compact layouts, the preview opens in a drawer. Close or Esc returns
focus to the composer. Recheck refreshes an open preview.

Forge renders Markdown and JSON with native views. Source and YAML use
syntax colors. Unknown UTF-8 formats appear as plain text. Binary data,
malformed images and changed files show an explanation. No preview runs
scripts or loads remote content.

Text previews show at most 32 KiB of input and 400 rows or Markdown parts.
PNG and JPEG files must fit within 4096 pixels per side and four million
pixels total. The file read limit still applies. Forge keeps one preview
and drops it when you switch sessions or close it.

### Review changes from a turn

On the Turn changes card, click Review changes. Select a file.
The inspector shows additions, deletions and three lines of context.
Click a hunk header to fold or expand it. Source shows the file at
review time. Diff returns to the patch.

Use Command on macOS or Ctrl on Linux with Up or Down to select a file.
Use the same modifier with Right for source or Left for the diff.
Press Esc to return to chat.

Turn edits start with the file as Forge found it. The Git columns
show index and worktree status before and after the tool call.
Workspace changes such as a rename or deletion can have uncertain
ownership. See [turn evidence](security/policy-model.md#turn-evidence).

Copy patch checks access and the file digest again. It copies the
selected file's unified diff. Forge withholds the patch for incomplete
turns, conflicts, expired samples, binary files and sensitive text.

Review accepts up to 128 records per turn and 32 writes per file.
Each side has a 32 KiB limit. Both sides together can have up to 4096
lines. For large changes, the comparison stops at 1,048,576 table cells.
Source remains available if only the comparison exceeds its limit.

### Request a revision

In a complete diff, click up to four lines across files or hunks.
A check mark shows each selection. Click a selected line to remove it.
On compact screens, close the drawer to return to the composer.

Write one comment for the selected lines. Next cycles through the
references below the composer. Remove drops the displayed reference.
With the composer active, Esc clears the references and keeps the comment.
A session switch drops pending references.

Send checks access, file digests and hunk positions again. If a file
changed or disappeared, Forge keeps the draft and shows a warning.
Remove stale references before you try again.

The comment and the reference list each have a 4 KiB limit.
The selected agent receives the comment, paths, hunk ranges, line
numbers, sides and revision digests in a normal prompt. The attachment
omits source text. Send does not post a review or apply a patch.

### Restore a reviewed file

For an eligible edit, select Restore file… in the diff.
Check the path and all hunks. Confirm restore replaces that file with
its text before the edit. Cancel leaves the file alone.

Forge offers this action for one complete edit to an existing text
file in the original agent session. It requires a live checkpoint.
It preserves prior edits and leaves the Git index intact.
If the file changes after the edit, Forge refuses the whole restore.
It does not merge later changes or remove new files.

After a warning, check the file before you retry. See
[restore limits](security/policy-model.md#restore-limits).

## Sessions

The sidebar lists root sessions with pinned sessions first, then most recently
updated sessions grouped by local calendar day. The selected row says Current. Search matches session titles and conversation-derived
fallback titles. A session action menu supports rename, pin or unpin, and
deletion. Deletion requires the exact displayed title and recursively removes
child sessions and their persisted data.

The same actions are available through `/rename`, `/pin`, `/unpin`, and
`/delete`. If the active session is deleted, Forge selects the first remaining
ordered session or creates a new one.

### Check session activity

Press Cmd-Shift-J (Ctrl-Shift-J on Linux) to inspect the next visible session that needs attention.
Repeat to cycle through search results in sidebar order. Press Esc to return to your previous focus.
You can also choose **Activity details** from a session’s menu.
During a run, the menu button opens details directly.

The row shows the highest priority observation. **Child** identifies a child agent’s status on its parent.
Details show the reason, local time and run ID when available. Child drafts stay private.
Use the existing approval flow to decide a request.

| Label | What Forge observed |
| --- | --- |
| Decision | A local validation requested approval. |
| Blocked | A tool was denied or a check, verification or validation failed. |
| Failed | A run failed or reported an error, including interruption. |
| Waiting | A model retry was scheduled. |
| Unread | Another session finished while this window was open. Open its details or session to mark it read. |
| Stale | History shows activity without a final result. |
| Running | A run started or a model request ended without a run result. |
| Complete | An agent or graph reported success. |
| Unknown | No matching recent observation is available. |
| Disconnected | Forge could not read local history or lost its local event feed. |

The shortcut skips running, complete, unknown, disconnected and snoozed rows.
Choose **Snooze for 15 minutes** to skip a session in this window.
A new decision, block or failure ends the snooze early. You can also choose **End snooze**.
Snoozing never pauses a worker or renews a lease. Closing the window clears unread and snooze markers.

## Themes, Layouts, and Motion

Themes define semantic colors, radii, spacing, density, and motion. Layouts
define panes and conversation, sidebar, and responsive options. Invalid custom
files are skipped with source-aware diagnostics while bundled defaults remain
available. `/reload-ui` reloads themes, layouts, and the status bar without
restarting Forge. If the active custom theme or layout becomes invalid, its
last valid in-memory value remains active. The refreshed catalog is still
made available.

The status bar is layout-controlled and renders inside the space assigned to its
YAML node. Its configurable left, center, and right segments can show stable
context, current activity, and transient notices. Theme, layout, model,
connection, session, copy, cancellation, and other interface feedback stays out
of the conversation transcript. Notice colors use the theme's info, success,
warning, and error awareness tokens.

Graph lifecycle events update current activity without occupying conversation
space. Meaningful workflow outcomes remain in Conversation. Low-level graph,
policy, model, sandbox, and tool phases remain in Activity.

## Inspector

The inspector opens on Work. It shows the latest request, recent steps,
session outputs and recorded verification. The next project action comes
from the local planning service. It does not authorize execution.
Refresh reloads project state.

Project lists milestones, backlog items, phases, tasks and requirements.
It shows blockers, recorded decisions and evidence references.
An empty workspace needs no lifecycle database for this view.

Activity groups operations by run and agent. Check the row status and
duration, then open the row to inspect retries, errors and policy decisions.
A historical “last seen running” status means no completion was recorded.
Activity presents one logical row per operation. Graph-node, policy, tool, and sandbox phases are correlated into
the same item. Selecting a row opens its Details drill-down. Back to activity
returns to the previous list position.

Details shows identity and timing once, meaningful output when present, the
operation timeline, and remaining structured fields without repeating output or
metadata. Complete JSON uses the active theme's code surface, monospace
indentation, syntax colors, and a dedicated Copy JSON action.

In Work, open the versioned plan and expand a step to see its description, tasks and dependencies. During local review, choose **Request changes…**, edit the description and select **Save proposal**. This creates a new version for review. To approve the whole roadmap, choose **Approve roadmap…** and confirm the version. Cancel or press Escape to leave an unfinished edit or confirmation. Forge refreshes after a decision. If the proposal changed, review the latest version before trying again. Approval leaves execution stopped.

The Codex layout uses drawers for Sessions and Inspector below 760 dp.
At 760 dp Sessions docks beside the conversation. At 1180 dp Inspector can
dock too. Other layouts use their own `responsive.compact_breakpoint` and
`responsive.wide_breakpoint`. A panel without a layout node opens as a drawer.

Use Sessions (Cmd-B) or Inspector (Cmd-I) to toggle a panel. Esc closes a
drawer and returns focus to the composer. Use Ctrl on Linux. Drag a divider
to change the panel width. Forge remembers dock visibility and preferred
widths in `~/.forge/ui.yaml` under `ui.panels`. Narrower windows can limit
the displayed width without changing the preference. Settings (Cmd-comma
or `/settings`) offers Reset panels, Theme and Layout. The command palette
also includes `/theme` and `/layout`.

The header shows the workspace folder and the branch read at launch from
a local `.git/HEAD` when available. Click the folder or press Cmd-O, enter
an absolute directory and confirm to restart Forge there. Finish the current
run and clear any draft first. Forge opens a new session with default launch
options. The folder selector does not start `/project`. Click Connect to
set up a provider or click the active model to change it.

Bundled themes use short opacity and offset transitions for newly opened overlays and
new transcript sections. `motion.mode: reduced` and `motion.mode: none` bypass
those transitions.

See `themes/README.txt`, `layouts/README.txt`, and the schemas under
`docs/schemas/` for the customization fields and search paths.

## Current Limits

- The desktop interface is optimized for macOS keyboard conventions.
- Tables, images, and executable HTML are not rich-rendered.
- Per-section collapse state is not persisted between launches.
