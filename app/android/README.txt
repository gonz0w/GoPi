Android build uses the same Go GUI as desktop.

  go install gioui.org/cmd/gogio@latest
  gogio -target android -appid dev.forge.app ./cmd/forge-app

Requires Android SDK / NDK. The APK embeds cmd/forge-app, which
loads ~/.forge config when present and opens the YAML-driven GUI.

Themes: ~/.forge/themes and bundled themes
Layouts: ~/.forge/layouts and bundled layouts (codex, compact, zen, wide)
