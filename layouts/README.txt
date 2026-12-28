Drop YAML layouts here or in ~/.forge/layouts/.

A layout is pane geometry. A theme is color.

Copy internal/layout/bundled/codex.yaml as a starting point.
Required fields: id, root

Pane types:
  column, row          flex containers
  header               top chrome (sessions, project, connection, inspector, settings)
  sidebar              session list
  conversation         transcript
  composer             prompt
  statusbar            YAML segments
  inspector            connection + pack commands
  spacer

Node fields:
  type, id
  width, height        logical pixels (Dp)
  min, max             clamp for resizable panes
  grow                 flex weight (1 = take leftover space)
  split                resizable divider before a trailing inspector or after other panes
  children

Top-level conversation defaults:
  max_width, padding, message_gap
  show_graph_events
  auto_collapse_reasoning, auto_collapse_tools
  assistant_line_threshold, tool_line_threshold, reasoning_line_threshold
  preview_lines

Top-level responsive options:
  compact_breakpoint, wide_breakpoint

Top-level sidebar options:
  default_width, min_width, max_width
  collapsible, default_open, overlay_on_compact

All dimensions and breakpoints are logical pixels (Dp). Unknown node types
are rejected. Malformed custom layouts are skipped and reported by
Catalog.Diagnostics; bundled layouts remain available.
Below compact_breakpoint, both panels open as drawers. At that breakpoint
the sidebar can dock. At wide_breakpoint the inspector can dock too.
Settings > Reset panels restores the layout widths and visibility.
Status bars render within the exact space assigned by their node, so placing one
inside a content column centers its middle segments in that column. Placing one
at the root makes it span the complete layout.

Bundled: codex | compact | zen | wide
Select with the Settings menu or /layout. Reload edited files with /reload-ui.
