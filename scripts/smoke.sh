#!/usr/bin/env bash
set -euo pipefail

binary=${1:-dist/forge}
[[ -x "$binary" ]] || {
  printf 'smoke: executable not found: %s\n' "$binary" >&2
  exit 1
}

tmp_root="${TMPDIR:-/tmp}"
tmp="$(mktemp -d "${tmp_root%/}/forge-smoke.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT

HOME="$tmp/home" "$binary" --workspace "$tmp/workspace" --help >"$tmp/help.txt"
grep -Fq 'Usage:' "$tmp/help.txt"
grep -Fq 'forge config validate' "$tmp/help.txt"
