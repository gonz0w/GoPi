#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd -P)"
SRC="$ROOT/packs"

fail() {
  printf 'deploy: %s\n' "$*" >&2
  exit 1
}

if [[ ${FORGE_HOME+x} ]]; then
  [[ -n "$FORGE_HOME" ]] || fail "FORGE_HOME must not be empty"
  FORGE_ROOT="$FORGE_HOME"
else
  [[ -n "${HOME:-}" ]] || fail "HOME is not set"
  FORGE_ROOT="$HOME/.forge"
fi

case "$FORGE_ROOT" in
  /*) ;;
  *) fail "FORGE_HOME must be an absolute path: $FORGE_ROOT" ;;
esac
case "/${FORGE_ROOT#/}/" in
  *'//'*|*'/./'*|*'/../'*) fail "FORGE_HOME contains an unsafe path component: $FORGE_ROOT" ;;
esac
while [[ "$FORGE_ROOT" != "/" && "$FORGE_ROOT" == */ ]]; do
  FORGE_ROOT="${FORGE_ROOT%/}"
done

case "$FORGE_ROOT" in
  /|"$ROOT"|"${HOME:-}") fail "refusing unsafe FORGE_HOME target: $FORGE_ROOT" ;;
esac
case "$FORGE_ROOT/" in
  "$ROOT/"*) fail "FORGE_HOME may not be inside the source repository: $FORGE_ROOT" ;;
esac
case "$ROOT/" in
  "$FORGE_ROOT/"*) fail "FORGE_HOME may not contain the source repository: $FORGE_ROOT" ;;
esac
if [[ -n "${HOME:-}" ]]; then
  case "$HOME/" in
    "$FORGE_ROOT/"*) fail "FORGE_HOME may not be an ancestor of HOME: $FORGE_ROOT" ;;
  esac
fi

[[ -d "$SRC" && ! -L "$SRC" ]] || fail "stock pack directory is missing or unsafe: $SRC"
[[ ! -e "$FORGE_ROOT" || ( -d "$FORGE_ROOT" && ! -L "$FORGE_ROOT" ) ]] ||
  fail "FORGE_HOME must be a real directory, not a file or symlink: $FORGE_ROOT"

probe="$FORGE_ROOT"
missing=""
while [[ ! -e "$probe" && ! -L "$probe" ]]; do
  missing="/$(basename "$probe")$missing"
  probe="$(dirname "$probe")"
done
[[ -d "$probe" ]] || fail "FORGE_HOME has a non-directory ancestor: $probe"
FORGE_ROOT="$(cd "$probe" && pwd -P)$missing"
HOME_REAL=""
if [[ -n "${HOME:-}" && -d "$HOME" ]]; then
  HOME_REAL="$(cd "$HOME" && pwd -P)"
fi

case "$FORGE_ROOT" in
  /|"$ROOT"|"$HOME_REAL") fail "refusing unsafe FORGE_HOME target: $FORGE_ROOT" ;;
esac
case "$HOME_REAL/" in
  "$FORGE_ROOT/"*) fail "FORGE_HOME may not be an ancestor of HOME: $FORGE_ROOT" ;;
esac
case "$ROOT/" in
  "$FORGE_ROOT/"*) fail "FORGE_HOME may not contain the source repository: $FORGE_ROOT" ;;
esac
case "$FORGE_ROOT/" in
  "$ROOT/"*) fail "FORGE_HOME may not be inside the source repository: $FORGE_ROOT" ;;
esac

mkdir -p "$FORGE_ROOT"
FORGE_ROOT="$(cd "$FORGE_ROOT" && pwd -P)"

PACKS_ROOT="$FORGE_ROOT/packs"
ARCHIVES_ROOT="$FORGE_ROOT/.archives"
STAGING_ROOT="$FORGE_ROOT/.staging"
MANAGED_FILE="$FORGE_ROOT/.managed-stock-packs"
for path in "$PACKS_ROOT" "$ARCHIVES_ROOT" "$STAGING_ROOT" "$MANAGED_FILE"; do
  [[ ! -L "$path" ]] || fail "refusing symlinked managed path: $path"
done
[[ ! -e "$PACKS_ROOT" || -d "$PACKS_ROOT" ]] || fail "packs target is not a directory: $PACKS_ROOT"
[[ ! -e "$ARCHIVES_ROOT" || -d "$ARCHIVES_ROOT" ]] || fail "archive target is not a directory: $ARCHIVES_ROOT"
[[ ! -e "$STAGING_ROOT" || -d "$STAGING_ROOT" ]] || fail "staging target is not a directory: $STAGING_ROOT"
[[ ! -e "$MANAGED_FILE" || -f "$MANAGED_FILE" ]] || fail "managed pack inventory is not a file: $MANAGED_FILE"

mkdir -p "$PACKS_ROOT" "$ARCHIVES_ROOT" "$STAGING_ROOT"

TEST_FAULT="${GOPI_DEPLOY_TEST_FAULT:-}"
TEST_ROLLBACK_FAULTS="${GOPI_DEPLOY_TEST_ROLLBACK_FAULTS:-}"
if [[ -n "$TEST_FAULT" || -n "$TEST_ROLLBACK_FAULTS" ]]; then
	[[ "${GOPI_DEPLOY_TESTING:-}" == "1" ]] ||
		fail "test fault injection requires GOPI_DEPLOY_TESTING=1"
fi
if [[ -n "$TEST_FAULT" ]]; then
	case "$TEST_FAULT" in
		during-archive|after-archive|during-install|after-inventory-replacement) ;;
		*) fail "unknown test fault: $TEST_FAULT" ;;
	esac
fi
if [[ -n "$TEST_ROLLBACK_FAULTS" ]]; then
	IFS=',' read -r -a rollback_faults <<<"$TEST_ROLLBACK_FAULTS"
	for fault in "${rollback_faults[@]}"; do
		case "$fault" in
			remove-installed|restore-pack|restore-inventory|remove-inventory) ;;
			*) fail "unknown rollback test fault: $fault" ;;
		esac
	done
fi

STAGE="$(mktemp -d "$STAGING_ROOT/deploy.XXXXXX")"
STAGED_PACKS="$STAGE/packs"
NEW_MANAGED="$STAGE/managed-stock-packs"
PRIOR_MANAGED="$STAGE/prior-managed-stock-packs"
ARCHIVED="$STAGE/archived-packs"
INSTALLED="$STAGE/installed-packs"
mkdir "$STAGED_PACKS"
: >"$NEW_MANAGED"
: >"$PRIOR_MANAGED"
: >"$ARCHIVED"
: >"$INSTALLED"

ARCHIVE=""
MUTATING=0
INVENTORY_MUTATED=0
OLD_INVENTORY_EXISTS=0
COMMITTED=0
SIGNAL_STATUS=0

rollback_fault_enabled() {
	local operation=$1
	[[ ",$TEST_ROLLBACK_FAULTS," == *",$operation,"* ]]
}

cleanup() {
	status=$?
	trap - EXIT INT TERM
	set +e
	rollback_failed=0
	if [[ $status -ne 0 && $MUTATING -eq 1 && $COMMITTED -eq 0 ]]; then
		printf 'deploy: installation failed; restoring previous packs\n' >&2
		while IFS= read -r name || [[ -n "$name" ]]; do
			[[ -n "$name" ]] || continue
			if rollback_fault_enabled remove-installed || ! rm -rf "${PACKS_ROOT:?}/$name"; then
				printf 'deploy: rollback failed to remove installed pack: %s\n' "$PACKS_ROOT/$name" >&2
				rollback_failed=1
			fi
		done <"$INSTALLED"
		while IFS= read -r name || [[ -n "$name" ]]; do
			[[ -n "$name" ]] || continue
			if [[ -e "$ARCHIVE/packs/$name" || -L "$ARCHIVE/packs/$name" ]]; then
				if rollback_fault_enabled restore-pack || ! mv "$ARCHIVE/packs/$name" "$PACKS_ROOT/$name"; then
					printf 'deploy: rollback failed to restore archived pack: %s\n' "$ARCHIVE/packs/$name" >&2
					rollback_failed=1
				fi
			fi
		done <"$ARCHIVED"
		if [[ $INVENTORY_MUTATED -eq 1 ]]; then
			if [[ $OLD_INVENTORY_EXISTS -eq 1 ]]; then
				restore_tmp=""
				if rollback_fault_enabled restore-inventory; then
					printf 'deploy: rollback failed to restore managed pack inventory: %s\n' "$ARCHIVE/managed-stock-packs" >&2
					rollback_failed=1
				elif ! restore_tmp="$(mktemp "$FORGE_ROOT/.managed-stock-packs.restore.XXXXXX")"; then
					printf 'deploy: rollback failed to create inventory restore file in: %s\n' "$FORGE_ROOT" >&2
					rollback_failed=1
				elif ! cp -p "$ARCHIVE/managed-stock-packs" "$restore_tmp" || ! mv "$restore_tmp" "$MANAGED_FILE"; then
					printf 'deploy: rollback failed to restore managed pack inventory: %s\n' "$ARCHIVE/managed-stock-packs" >&2
					rollback_failed=1
					rm -f "$restore_tmp"
				fi
			else
				if rollback_fault_enabled remove-inventory || ! rm -f "$MANAGED_FILE"; then
					printf 'deploy: rollback failed to remove replacement inventory: %s\n' "$MANAGED_FILE" >&2
					rollback_failed=1
				fi
			fi
		fi
	fi
	if [[ $rollback_failed -eq 1 ]]; then
		printf 'deploy: rollback incomplete; recovery archive retained at %s\n' "$ARCHIVE" >&2
		printf 'deploy: rollback incomplete; recovery staging retained at %s\n' "$STAGE" >&2
	else
		rm -rf "$STAGE"
	fi
	exit "$status"
}
trap cleanup EXIT
trap 'SIGNAL_STATUS=130' INT
trap 'SIGNAL_STATUS=143' TERM

check_signal() {
  if [[ $SIGNAL_STATUS -ne 0 ]]; then
    status=$SIGNAL_STATUS
    SIGNAL_STATUS=0
    exit "$status"
  fi
}

inject_fault() {
  if [[ "$TEST_FAULT" == "$1" ]]; then
    fail "injected test failure at $1"
  fi
}

valid_name() {
  [[ "$1" =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ ]] && [[ "$1" != "." && "$1" != ".." ]]
}

add_unique_name() {
  name=$1
  destination=$2
  if ! grep -Fqx -- "$name" "$destination"; then
    printf '%s\n' "$name" >>"$destination"
  fi
}

manifest_scalar() {
  field=$1
  manifest_path=$2
  awk -v wanted="$field" '
    {
      line = $0
      sub(/\r$/, "", line)
      if (line == "" || line ~ /^[[:space:]]/ || line ~ /^#/) next
      colon = index(line, ":")
      if (colon == 0) next
      key = substr(line, 1, colon - 1)
      sub(/[[:space:]]+$/, "", key)
      if (key != wanted) next
      count++
      value = substr(line, colon + 1)
      sub(/^[[:space:]]+/, "", value)
      sub(/[[:space:]]+$/, "", value)
    }
    END {
      if (count != 1 || value == "") exit 1
      print value
    }
  ' "$manifest_path"
}

manifest_is_safe() {
  manifest_path=$1
  awk '
    function fail() { invalid = 1; exit 1 }
    {
      line = $0
      sub(/\r$/, "", line)
      if (line == "" || line ~ /^[[:space:]]*#/) next
      if (line ~ /\t/) fail()
      if (line ~ /^[[:space:]]/) {
        if (section != "launch" && section != "requires") fail()
        if (line !~ /^  (- )?[A-Za-z_][A-Za-z0-9_-]*:[[:space:]]*[^[:space:]].*$/ &&
            line !~ /^    [A-Za-z_][A-Za-z0-9_-]*:[[:space:]]*[^[:space:]].*$/) fail()
        next
      }
      colon = index(line, ":")
      if (colon == 0) fail()
      key = substr(line, 1, colon - 1)
      sub(/[[:space:]]+$/, "", key)
      if (key != "id" && key != "name" && key != "description" &&
          key != "version" && key != "managed" && key != "launch" &&
          key != "requires") fail()
      if (seen[key]++) fail()
      value = substr(line, colon + 1)
      sub(/^[[:space:]]+/, "", value)
      sub(/[[:space:]]+$/, "", value)
      if (key == "launch" || key == "requires") {
        if (value != "") fail()
        section = key
      } else {
        if (value == "" || value ~ /^[\[\{]/) fail()
        section = ""
      }
    }
    END { if (invalid) exit 1 }
  ' "$manifest_path"
}

if [[ -e "$MANAGED_FILE" ]]; then
  OLD_INVENTORY_EXISTS=1
  while IFS= read -r name || [[ -n "$name" ]]; do
    [[ -n "$name" ]] || continue
    valid_name "$name" || fail "managed pack inventory contains an unsafe name: $name"
    add_unique_name "$name" "$PRIOR_MANAGED"
  done <"$MANAGED_FILE"
fi

shopt -s nullglob dotglob
sources=("$SRC"/*)
[[ ${#sources[@]} -gt 0 ]] || fail "no stock packs found in $SRC"
for source in "${sources[@]}"; do
  name="$(basename "$source")"
  valid_name "$name" || fail "invalid stock pack directory name: $name"
  [[ -d "$source" && ! -L "$source" ]] || fail "stock pack is not a real directory: $source"
  manifest="$source/pack.yaml"
  [[ -f "$manifest" && ! -L "$manifest" ]] || fail "stock pack $name has no safe pack.yaml"
  manifest_is_safe "$manifest" || fail "stock pack $name has a malformed pack.yaml"

  manifest_id="$(manifest_scalar id "$manifest")" ||
    fail "stock pack $name has a malformed or duplicate manifest id"
  [[ "$manifest_id" == "$name" ]] || fail "stock pack $name has mismatched or duplicate manifest id: $manifest_id"
  managed="$(manifest_scalar managed "$manifest")" ||
    fail "stock pack $name must explicitly declare managed: true"
  [[ "$managed" == "true" ]] || fail "stock pack $name must declare managed: true"

  cp -R "$source" "$STAGED_PACKS/$name"
  [[ -z "$(find "$STAGED_PACKS/$name" -type l -print -quit)" ]] || fail "stock pack $name contains a symlink"
  printf '%s\n' "$name" >>"$NEW_MANAGED"
  check_signal
done

while IFS= read -r name || [[ -n "$name" ]]; do
  [[ -n "$name" ]] || continue
  [[ ! -L "$PACKS_ROOT/$name" ]] || fail "refusing symlinked pack target: $PACKS_ROOT/$name"
done <"$PRIOR_MANAGED"

# Inventory owns known destinations. A runtime-installed pack may be adopted only
# when its own manifest proves that it is the same managed stock pack.
while IFS= read -r name || [[ -n "$name" ]]; do
  [[ -n "$name" ]] || continue
  destination="$PACKS_ROOT/$name"
  if [[ -e "$destination" || -L "$destination" ]]; then
    [[ ! -L "$destination" ]] || fail "refusing symlinked pack target: $destination"
    if ! grep -Fqx -- "$name" "$PRIOR_MANAGED"; then
      [[ -d "$destination" ]] || fail "refusing to overwrite unmanaged pack: $destination"
      destination_manifest="$destination/pack.yaml"
      [[ -f "$destination_manifest" && ! -L "$destination_manifest" && -r "$destination_manifest" ]] ||
        fail "refusing to adopt pack with missing, unreadable, or unsafe manifest: $destination"
      manifest_is_safe "$destination_manifest" ||
        fail "refusing to adopt pack with malformed manifest: $destination"
      destination_id="$(manifest_scalar id "$destination_manifest")" ||
        fail "refusing to adopt pack with malformed or duplicate manifest id: $destination"
      [[ "$destination_id" == "$name" ]] ||
        fail "refusing to adopt pack with mismatched manifest id: $destination"
      destination_managed="$(manifest_scalar managed "$destination_manifest")" ||
        fail "refusing to adopt pack without explicit managed: true: $destination"
      [[ "$destination_managed" == "true" ]] ||
        fail "refusing to adopt unmanaged pack: $destination"
      add_unique_name "$name" "$PRIOR_MANAGED"
    fi
  fi
done <"$NEW_MANAGED"

check_signal
timestamp="$(date -u +%Y%m%dT%H%M%SZ)"
ARCHIVE="$(mktemp -d "$ARCHIVES_ROOT/$timestamp.XXXXXX")"
mkdir "$ARCHIVE/packs"
if [[ $OLD_INVENTORY_EXISTS -eq 1 ]]; then
  cp -p "$MANAGED_FILE" "$ARCHIVE/managed-stock-packs"
fi

check_signal
MUTATING=1
while IFS= read -r name || [[ -n "$name" ]]; do
  [[ -n "$name" ]] || continue
  if [[ -e "$PACKS_ROOT/$name" || -L "$PACKS_ROOT/$name" ]]; then
    if mv "$PACKS_ROOT/$name" "$ARCHIVE/packs/$name"; then
      printf '%s\n' "$name" >>"$ARCHIVED"
    else
      fail "could not archive managed pack: $name"
    fi
    check_signal
    inject_fault during-archive
    check_signal
  fi
done <"$PRIOR_MANAGED"

inject_fault after-archive
check_signal

while IFS= read -r name || [[ -n "$name" ]]; do
  [[ -n "$name" ]] || continue
  if mv "$STAGED_PACKS/$name" "$PACKS_ROOT/$name"; then
    printf '%s\n' "$name" >>"$INSTALLED"
  else
    fail "could not install stock pack: $name"
  fi
  check_signal
  inject_fault during-install
  check_signal
done <"$NEW_MANAGED"

INVENTORY_MUTATED=1
mv "$NEW_MANAGED" "$MANAGED_FILE"
check_signal
inject_fault after-inventory-replacement
check_signal
COMMITTED=1

printf 'deployed %s -> %s\n' "$SRC" "$PACKS_ROOT"
printf 'rollback archive retained at %s\n' "$ARCHIVE"
