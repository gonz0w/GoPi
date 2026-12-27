# Code Intelligence

## Persistent Index

Forge maintains a reconstructible SQLite index for the active workspace. The
default database is `<user-cache>/forge/codeintel/<workspace-hash>.db`. A custom
`tools.codeintel.path` is resolved relative to the workspace. The index stores
source text, definitions, references, file hashes, and an FTS5 table. Files are
reparsed only when size or modification time changes and the content hash then
differs. Adds, edits, deletes, tool writes, patches, and formatter output are
reconciled without rebuilding unchanged files.

Managed file writes enter an in-memory dirty queue and are refreshed before the
next indexed read. This avoids walking the workspace for every query. Shell or
external-editor changes are discovered by an on-demand full sweep no more than
once every five seconds. `Catalog.Refresh` remains an immediate forced sweep.

The built-in tree-sitter extractors cover Go, TypeScript/TSX, JavaScript/JSX,
Rust, Elixir, C, and Python. Configured outline commands and ctags remain
fallbacks. Zig currently uses the ctags fallback because the available Zig Go
grammar module omits its generated parser from the published module archive.

Directories `.git`, `.forge`, `node_modules`, `vendor`, `dist`, `build`, and
`target` are not indexed. Files larger than `tools.codeintel.max_file_bytes`
and binary files are skipped.

## Source evidence in the project graph

The code index now uses schema version 3. The first refresh reparses unchanged files once.
The next repository context rebuilds older graphs from the index and workflow records.
For a downgrade, use a fresh code index. The previous binary rejects schema version 3.

Tree-sitter records named calls and simple imports for the seven languages above.
The graph links a named caller or file to a symbol or reference.
Imports link files to module names. Reference and module names include the language.
Files without a grammar retain full-text search and contribute no call or import edges.

Pack cites the source path, line and confidence for each call or import.
For example, `[main.go:3 INFERRED]` identifies the call site.
Repeated calls on separate lines share one edge and keep both citations.
Lifecycle edges cite source record IDs. The graph grants no permissions.

| Confidence | Evidence |
| --- | --- |
| `EXTRACTED` | An import or a direct call name from syntax. The name alone identifies no definition. |
| `INFERRED` | A direct call matches one definition in the same file by name. |
| `AMBIGUOUS` | A selector or multiple same-file definitions leave the target uncertain. |

Pack drops ambiguous edges first, then inferred edges, then extracted edges.
Within each tier, Pack favors edges that touch seeds and retains the longest prefix that fits.
It omits paths that depend on removed edges. Explicit seeds remain.
Forge skips URL imports, unsupported expressions and caller or target names over 256 bytes.
It retains up to 4,096 facts per file and the first 16 distinct sites per edge.
If an upgrade fails, Forge omits the graph context and retries on the next turn.
It does not resolve runtime dispatch, cross-file bindings or shadowed names.

## Tools

- `code.outline` returns definitions from one file.
- `code.symbol` performs an exact indexed definition lookup.
- `code.search` searches indexed source text and returns `path:line:text`.
- `code.map` ranks files through the definition/reference graph. Its optional
  `query` personalizes ranking and `token_budget` bounds output.
- `code.context` combines a task-ranked map with relevant excerpts under one
  token budget.

Repository-map ranking uses deterministic personalized PageRank. References
transfer weight to files that define the referenced names. Same-language and
same-directory definitions receive higher confidence. Ambiguous bare-name
references retain unresolved rank rather than creating full-strength false
edges. Task terms boost matching paths, definitions, and references. Ties use
normalized path order.

## Session Context

Graph agent invocations receive a `code.context` snapshot generated from their
task. The snapshot is persisted in child-session metadata and combined with the
agent instructions as one system-message prefix. It remains unchanged for all
turns in that child session. This preserves provider prefix-cache stability.
Tool results continue to append normally.

The snapshot is only an initial navigation aid. `code.*` queries and file reads
are authoritative after edits. Metadata records a content hash, deterministic
index-generation hash, selected paths, estimated token count, and exact
model-specific count when the model implements `TokenCounter`. Exact counts are
cached by request fingerprint. Observability events contain hashes and counts,
never snapshot text.

The default, coder, and architect agents expose the read-only index tools. Write
and command-backed code tools still require explicit agent configuration and
policy permission.

Disable the index with `tools.codeintel.enabled: false`. This also disables
automatic child-session repository snapshots. Legacy direct outline/map
fallbacks remain available.
