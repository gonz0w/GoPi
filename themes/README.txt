Drop YAML themes here or in ~/.forge/themes/.

A theme is color. A layout is pane geometry (see layouts/).

Copy internal/theme/bundled/default.yaml as a starting point.
Required field: id
Style roles: title, meta, status, error_bar, prompt, help,
user, assistant, thinking, tool, tool_output, error, system, graph,
window, sidebar, header, composer, divider

Each style may set: prefix, fg, bg, prefix_fg, border, bold, italic, faint
Modal roles: modal, modal_title, modal_selected, modal_item, modal_muted
Status bar: statusbar, statusbar_sep
Status bar tokens: ~/.forge/statusbar.yaml  (segments with {{model}} {{provider}} …)
Semantic tokens are under semantic:
  surfaces             base, sunken, raised, overlay, border
  text                 primary, secondary, muted, accent, inverse
  focus                ring
  selection            fg, bg
  code, tool           fg, bg, border
  awareness            info, success, warning, error
  radii                small, medium, large (logical pixels)
  spacing              xs, small, medium, large, xl (logical pixels)
  density              mode, control_height, row_height

Density mode is compact, comfortable, or spacious.
Motion tokens are under motion: mode, fast_ms, normal_ms, easing.
Motion mode is full, reduced, or none. Easing is linear, ease, ease-in,
ease-out, or ease-in-out.
Full mode animates new overlays and transcript sections. Reduced and none
bypass those transitions.

Statusbar segment styles may use notice_info, notice_success, notice_warning,
and notice_error. The default
bar uses {{notice.style}} to color transient feedback with awareness tokens.

Colors may be #RGB, #RRGGBB, #RRGGBBAA, or a supported basic color name.
Malformed custom themes are skipped and reported by Catalog.Diagnostics;
bundled themes remain available.

Select with the Theme dropdown or /theme. Reload edited files with /reload-ui.
