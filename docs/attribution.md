# Attribution

Forge's repository-map design is documented as being informed by Aider's public
repository-map architecture: tree-sitter tag extraction, a
definition/reference graph, personalized PageRank, caching, and token-budgeted
rendering. Forge contains an independent Go implementation and does not embed
Aider's Python execution engine. The Aider design provenance and Apache License
2.0 metadata come from this external upstream reference and are not independently
verified by Forge's local source or history: <https://github.com/Aider-AI/aider>.

The parser integration uses `go-tree-sitter` and grammar modules maintained by
the tree-sitter project and language communities. `go.mod`/`go.sum` record
module paths, versions, replacements, and checksums, not dependency license
metadata; each dependency remains subject to the license terms in its upstream
source or module distribution. The Elixir grammar is sourced from
<https://github.com/elixir-lang/tree-sitter-elixir> through its declared module
path.

Model Context Protocol client support uses the official Go SDK maintained by
the Model Context Protocol project. The SDK is distributed under MIT and Apache
2.0 terms: <https://github.com/modelcontextprotocol/go-sdk>.
