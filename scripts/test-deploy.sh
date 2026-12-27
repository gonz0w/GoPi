#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd -P)"
DEPLOY="$ROOT/deploy.sh"
tmp_root="${TMPDIR:-/tmp}"
tmp="$(mktemp -d "${tmp_root%/}/forge-deploy-test.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT

home="$tmp/home"
mkdir -p "$home"

setup_forge() {
  forge_home=$1
  mkdir -p "$forge_home/packs/custom" "$forge_home/packs/mcp" \
    "$forge_home/packs/retired-stock" "$forge_home/.archives/keep" \
    "$forge_home/.staging"
  printf 'custom\n' >"$forge_home/packs/custom/content"
  printf 'old mcp\n' >"$forge_home/packs/mcp/content"
  printf 'retired\n' >"$forge_home/packs/retired-stock/content"
  printf 'mcp\nretired-stock' >"$forge_home/.managed-stock-packs"
  printf 'keep\n' >"$forge_home/.archives/keep/sentinel"
}

assert_failed_state_restored() {
  forge_home=$1
  before=$2
  fault=$3
  diff -r "$before/packs" "$forge_home/packs"
  cmp "$before/.managed-stock-packs" "$forge_home/.managed-stock-packs"
  [[ "$(<"$forge_home/packs/custom/content")" == "custom" ]]
  [[ "$(<"$forge_home/.archives/keep/sentinel")" == "keep" ]]
  [[ -z "$(find "$forge_home/.staging" -mindepth 1 -print -quit)" ]]
  grep -Fq "injected test failure at $fault" "$tmp/$fault.err"
}

forge_home="$tmp/runtime/success"
setup_forge "$forge_home"

HOME="$home" FORGE_HOME="$forge_home" bash "$DEPLOY" >"$tmp/deploy.out"

[[ "$(<"$forge_home/packs/custom/content")" == "custom" ]]
[[ -f "$forge_home/packs/mcp/pack.yaml" ]]
[[ ! -e "$forge_home/packs/retired-stock" ]]
[[ "$(<"$forge_home/.archives/keep/sentinel")" == "keep" ]]
grep -Fqx 'mcp' "$forge_home/.managed-stock-packs"
grep -Fqx 'prime-directive' "$forge_home/.managed-stock-packs"
grep -Fqx 'setup' "$forge_home/.managed-stock-packs"
[[ "$(wc -l <"$forge_home/.managed-stock-packs" | tr -d ' ')" == "3" ]]

archive_count=0
for archive in "$forge_home/.archives"/*; do
  [[ -d "$archive/packs" ]] || continue
  archive_count=$((archive_count + 1))
  [[ "$(<"$archive/packs/mcp/content")" == "old mcp" ]]
  [[ "$(<"$archive/packs/retired-stock/content")" == "retired" ]]
done
[[ $archive_count -eq 1 ]]

forge_home="$tmp/runtime/adopt-runtime-managed"
setup_forge "$forge_home"
mkdir -p "$forge_home/packs/prime-directive"
printf 'id: prime-directive\nmanaged: true\nversion: 1\n' >"$forge_home/packs/prime-directive/pack.yaml"
printf 'runtime-installed\n' >"$forge_home/packs/prime-directive/content"

HOME="$home" FORGE_HOME="$forge_home" bash "$DEPLOY" >"$tmp/adopt-runtime-managed.out"

[[ -f "$forge_home/packs/prime-directive/commands/status.yaml" ]]
[[ ! -e "$forge_home/packs/prime-directive/content" ]]
grep -Fqx 'prime-directive' "$forge_home/.managed-stock-packs"
adopted_archive_count=0
for archive in "$forge_home/.archives"/*; do
  [[ -f "$archive/packs/prime-directive/content" ]] || continue
  adopted_archive_count=$((adopted_archive_count + 1))
  [[ "$(<"$archive/packs/prime-directive/content")" == "runtime-installed" ]]
done
[[ $adopted_archive_count -eq 1 ]]

for fault in during-archive after-archive during-install after-inventory-replacement; do
  forge_home="$tmp/runtime/$fault"
  before="$tmp/before-$fault"
  setup_forge "$forge_home"
  mkdir -p "$before"
  cp -R "$forge_home/packs" "$before/packs"
  cp "$forge_home/.managed-stock-packs" "$before/.managed-stock-packs"

  if HOME="$home" FORGE_HOME="$forge_home" GOPI_DEPLOY_TESTING=1 \
    GOPI_DEPLOY_TEST_FAULT="$fault" bash "$DEPLOY" \
    >"$tmp/$fault.out" 2>"$tmp/$fault.err"; then
    printf 'test-deploy: injected fault succeeded: %s\n' "$fault" >&2
    exit 1
  fi
  assert_failed_state_restored "$forge_home" "$before" "$fault"
done

forge_home="$tmp/runtime/rollback-failures"
setup_forge "$forge_home"
if HOME="$home" FORGE_HOME="$forge_home" GOPI_DEPLOY_TESTING=1 \
	GOPI_DEPLOY_TEST_FAULT=after-inventory-replacement \
	GOPI_DEPLOY_TEST_ROLLBACK_FAULTS=remove-installed,restore-pack,restore-inventory \
	bash "$DEPLOY" >"$tmp/rollback-failures.out" 2>"$tmp/rollback-failures.err"; then
	printf 'test-deploy: rollback faults succeeded\n' >&2
	exit 1
fi
grep -Fq 'rollback failed to remove installed pack' "$tmp/rollback-failures.err"
grep -Fq 'rollback failed to restore archived pack' "$tmp/rollback-failures.err"
grep -Fq 'rollback failed to restore managed pack inventory' "$tmp/rollback-failures.err"
grep -Fq 'rollback incomplete; recovery archive retained at' "$tmp/rollback-failures.err"
grep -Fq 'rollback incomplete; recovery staging retained at' "$tmp/rollback-failures.err"
rollback_archive="$(awk '/recovery archive retained at/ { print $NF }' "$tmp/rollback-failures.err")"
rollback_staging="$(awk '/recovery staging retained at/ { print $NF }' "$tmp/rollback-failures.err")"
[[ -d "$rollback_archive/packs" ]]
[[ -f "$rollback_archive/managed-stock-packs" ]]
[[ -s "$rollback_staging/installed-packs" ]]
[[ -s "$rollback_staging/archived-packs" ]]

forge_home="$tmp/runtime/rollback-inventory-removal"
mkdir -p "$forge_home/packs/custom" "$forge_home/.archives" "$forge_home/.staging"
printf 'custom\n' >"$forge_home/packs/custom/content"
if HOME="$home" FORGE_HOME="$forge_home" GOPI_DEPLOY_TESTING=1 \
	GOPI_DEPLOY_TEST_FAULT=after-inventory-replacement \
	GOPI_DEPLOY_TEST_ROLLBACK_FAULTS=remove-inventory \
	bash "$DEPLOY" >"$tmp/rollback-inventory-removal.out" 2>"$tmp/rollback-inventory-removal.err"; then
	printf 'test-deploy: inventory-removal rollback fault succeeded\n' >&2
	exit 1
fi
grep -Fq 'rollback failed to remove replacement inventory' "$tmp/rollback-inventory-removal.err"
grep -Fq 'rollback incomplete; recovery staging retained at' "$tmp/rollback-inventory-removal.err"
inventory_staging="$(awk '/recovery staging retained at/ { print $NF }' "$tmp/rollback-inventory-removal.err")"
[[ -f "$forge_home/.managed-stock-packs" ]]
[[ -d "$inventory_staging" ]]

forge_home="$tmp/runtime/collision"
before="$tmp/before-collision"
setup_forge "$forge_home"
mkdir -p "$forge_home/packs/prime-directive" "$before"
printf 'unmanaged collision\n' >"$forge_home/packs/prime-directive/content"
cp -R "$forge_home/." "$before/"
if HOME="$home" FORGE_HOME="$forge_home" bash "$DEPLOY" \
  >"$tmp/collision.out" 2>"$tmp/collision.err"; then
  printf 'test-deploy: unmanaged collision was overwritten\n' >&2
  exit 1
fi
diff -r "$before" "$forge_home"
grep -Fq 'refusing to adopt pack with missing, unreadable, or unsafe manifest' "$tmp/collision.err"

for collision in unmanaged malformed mismatched; do
  forge_home="$tmp/runtime/collision-$collision"
  before="$tmp/before-collision-$collision"
  setup_forge "$forge_home"
  mkdir -p "$forge_home/packs/prime-directive" "$before"
  case "$collision" in
    unmanaged)
      printf 'id: prime-directive\nmanaged: false\n' >"$forge_home/packs/prime-directive/pack.yaml"
      expected='refusing to adopt unmanaged pack'
      ;;
    malformed)
      printf 'id: prime-directive\nmanaged: true\nbroken: [\n' >"$forge_home/packs/prime-directive/pack.yaml"
      expected='refusing to adopt pack with malformed manifest'
      ;;
    mismatched)
      printf 'id: another-pack\nmanaged: true\n' >"$forge_home/packs/prime-directive/pack.yaml"
      expected='refusing to adopt pack with mismatched manifest id'
      ;;
  esac
  printf 'collision\n' >"$forge_home/packs/prime-directive/content"
  cp -R "$forge_home/." "$before/"
  if HOME="$home" FORGE_HOME="$forge_home" bash "$DEPLOY" \
    >"$tmp/collision-$collision.out" 2>"$tmp/collision-$collision.err"; then
    printf 'test-deploy: %s collision was adopted\n' "$collision" >&2
    exit 1
  fi
  diff -r "$before" "$forge_home"
  grep -Fq "$expected" "$tmp/collision-$collision.err"
done

for unsafe in "" relative / "$home" "$ROOT" "$tmp"; do
  if HOME="$home" FORGE_HOME="$unsafe" bash "$DEPLOY" >"$tmp/unsafe.out" 2>&1; then
    printf 'test-deploy: unsafe FORGE_HOME accepted: %q\n' "$unsafe" >&2
    exit 1
  fi
done

if HOME="$home" FORGE_HOME="$tmp/runtime/inert-hook" \
	GOPI_DEPLOY_TEST_ROLLBACK_FAULTS=remove-installed bash "$DEPLOY" \
	>"$tmp/inert-hook.out" 2>"$tmp/inert-hook.err"; then
	printf 'test-deploy: rollback fault hook accepted without test mode\n' >&2
	exit 1
fi
grep -Fq 'test fault injection requires GOPI_DEPLOY_TESTING=1' "$tmp/inert-hook.err"

printf 'deploy tests passed\n'
