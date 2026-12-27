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
