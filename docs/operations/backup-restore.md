<!-- generated-by: gsd-doc-writer -->
# Backup, Restore, Migration, and Rollback

## Overview

Forge has two authoritative SQLite stores plus YAML and pack files that must be
handled separately:

- `~/.forge/forge.db` is the default global runtime store for sessions,
  messages, runs, events, and checkpoints. `store.path` can relocate it.
- `<workspace>/.forge/workflow.db` is the project lifecycle store. It is opened
  lazily when a planning-backed view or tool is first used.
- `<workspace>/.forge/knowledge.db` is optional reconstructible project-graph
  data, not a third authority. Omit it from backup if Rebuild from codeintel
  definitions plus `workflow.db` is acceptable.
- User and project configuration, connection metadata, secrets, UI settings,
  sidecars, and packs are files, not rows in either database.

Forge does not provide a backup, restore, compaction, or integrity-check
command. Use the `sqlite3` CLI and filesystem tools while Forge is quiesced.
The procedures below preserve the current installation before every destructive
cutover. Do not skip the quarantine step.

## Persistence and Schema Behavior

Both authoritative stores use SQLite WAL mode, foreign keys, and a five-second
busy timeout. The project store also begins write transactions with an immediate
lock. Forge sets database, WAL, and SHM files to mode `0600`. The global runtime
store tightens a dedicated parent directory to `0700` where safe. The project
store does not tighten an existing parent directory. Normal project
initialization creates `<workspace>/.forge` with requested mode `0755`.

On open, Forge creates `schema_migrations`, reads its highest version, and runs
each missing numbered migration. Each numbered migration and its migration
record commit in the same transaction. The current source defines global-store
versions 1 through 3 and project-store versions 1 through 2. Reopening an old
supported database upgrades it in place. A database whose recorded version is
newer than the running binary supports is rejected rather than downgraded.

This has several operational consequences:

- Make a pre-upgrade backup before first launch with a new Forge binary.
- Use the same or a newer Forge version at the migration destination.
- A binary rollback normally requires restoring the matching pre-upgrade
  database, config, and packs. Do not edit or decrement `schema_migrations`.
- Opening the wrong `store.path` or workspace can create a new empty database,
  which may look like data loss. Confirm all resolved paths before backup or
  restore.
- There is no supported operation for merging two Forge databases or importing
  lifecycle rows from YAML.

Inspect the recorded versions without changing them:

```bash
sqlite3 -noinit -readonly "$HOME/.forge/forge.db" \
  "SELECT version, name, applied_at FROM schema_migrations ORDER BY version;"

sqlite3 -noinit -readonly "$WORKSPACE/.forge/workflow.db" \
  "SELECT version, name, applied_at FROM schema_migrations ORDER BY version;"
```

Set the first path to the effective `store.path` when it is customized. `forge
config effective` prints the merged, redacted configuration without opening
SQLite.

## Backup Inventory

Record and back up the following as one recovery set:

| Scope | Data |
| --- | --- |
| Global database | Effective `store.path`; default `~/.forge/forge.db` |
| Project database | `<workspace>/.forge/workflow.db`, if the project has initialized lifecycle state |
| User files | `~/.forge/config.yaml`, `ui.yaml`, `tui.yaml`, `connections.yaml`, `secrets.yaml`, and user catalogs such as `packs/`, `providers/`, `themes/`, `layouts/`, `help/`, `statusbar.yaml`, `hooks.yaml`, `codeintel.yaml`, and `setup/` |
| Project files | `.forge/project.yaml`, `.forge/config.yaml`, project sidecars/catalogs, and the repository's visible `agents/`, `policies/`, `workflows/`, `providers/`, `themes/`, `layouts/`, `help/`, and `packs/` trees |
| Environment | Names and deployment source for required environment variables; their process values are not captured automatically |
| Release identity | `forge --version`, binary/package provenance, operating system, workspace path, and effective global database path |

The platform cache database under `<user-cache>/forge/codeintel/` is
reconstructible and normally does not need backup. It contains indexed source
text in plaintext if retained.

## Quiesce Forge

1. Finish or cancel active prompts, workflows, and lifecycle operations.
2. Exit every `forge` and `forge-app` process using the global store, including
   processes opened in other workspaces. Stop every `deploy.sh` invocation
   targeting the same Forge home, and do not start Forge or another deployment
   during backup, restore, or pack recovery. Also close any `sqlite3` sessions
   on the target databases.
3. Prefer a normal application exit, `Ctrl-C`, or `SIGTERM`. Both entrypoints
   handle interrupt and termination signals. Runtime shutdown stops new event
   persistence, waits for its persistence worker, then closes the planning,
   code-index, and global-store connections.
4. Verify that no relevant process remains. For example:

   ```bash
   pgrep -fl 'forge|forge-app|deploy.sh'
   ```

Do not use `kill -9` unless graceful shutdown is impossible. If Forge crashed,
preserve the database, `-wal`, and `-shm` files together before attempting
recovery.

## Create a Backup

The following example assumes one workspace and the default global store. Set
`GLOBAL_DB` to the effective `store.path` when customized.

```bash
set -eu
umask 077
STAMP=$(date -u +%Y%m%dT%H%M%SZ)
BACKUP_DIR="$HOME/forge-backups/$STAMP"
WORKSPACE="/absolute/path/to/project"
GLOBAL_DB="$HOME/.forge/forge.db"
PROJECT_DB="$WORKSPACE/.forge/workflow.db"

mkdir -p "$HOME/forge-backups"
mkdir -m 700 "$BACKUP_DIR"
mkdir -m 700 "$BACKUP_DIR/databases" "$BACKUP_DIR/user-files" \
  "$BACKUP_DIR/project-files"
forge --version > "$BACKUP_DIR/forge-version.txt"
forge config effective > "$BACKUP_DIR/effective-config.redacted.yaml"
printf '%s\n' "$GLOBAL_DB" > "$BACKUP_DIR/global-db-path.txt"
printf '%s\n' "$WORKSPACE" > "$BACKUP_DIR/workspace-path.txt"
```

Use SQLite's online backup API through `.backup`, even after quiescing. It
produces a self-contained database and includes committed content that may still
reside in the WAL:

```bash
[ -f "$GLOBAL_DB" ] || { printf 'global database not found: %s\n' "$GLOBAL_DB" >&2; exit 1; }
sqlite3 -noinit "$GLOBAL_DB" ".timeout 5000" \
  ".backup '$BACKUP_DIR/databases/forge.db'"

if [ -f "$PROJECT_DB" ]; then
  sqlite3 -noinit "$PROJECT_DB" ".timeout 5000" \
    ".backup '$BACKUP_DIR/databases/workflow.db'"
fi

chmod 600 "$BACKUP_DIR/databases/forge.db"
[ ! -f "$BACKUP_DIR/databases/workflow.db" ] || \
  chmod 600 "$BACKUP_DIR/databases/workflow.db"
```

Copy the non-database user files without accidentally treating a raw database
copy as the backup:

```bash
for name in config.yaml ui.yaml tui.yaml connections.yaml secrets.yaml \
  packs providers themes layouts help statusbar.yaml hooks.yaml codeintel.yaml setup
do
  [ ! -e "$HOME/.forge/$name" ] || \
    cp -Rp "$HOME/.forge/$name" "$BACKUP_DIR/user-files/"
done

for name in project.yaml config.yaml agents policies workflows providers themes \
  layouts help statusbar.yaml hooks.yaml codeintel.yaml setup
do
  [ ! -e "$WORKSPACE/.forge/$name" ] || \
    cp -Rp "$WORKSPACE/.forge/$name" "$BACKUP_DIR/project-files/"
done
```

Back up the repository itself through its normal version-control or filesystem
process. This captures visible project catalogs and pack sources that are not
under `.forge/`.

### WAL and SHM safety

Never copy only `forge.db` or `workflow.db` while a writer may be active. In WAL
mode, committed transactions can be present in `*-wal`; the `*-shm` file
coordinates WAL access. A raw filesystem backup must capture the database and
both sidecars as one quiesced set, but `.backup` is preferred.

After an unclean shutdown, do not delete, rename, or separate sidecars before
recovery. First make a forensic copy of all three files, then let SQLite open the
original family and create a clean backup:

```bash
mkdir -p "$BACKUP_DIR/crash-copy"
for file in "$GLOBAL_DB" "$GLOBAL_DB-wal" "$GLOBAL_DB-shm"; do
  [ ! -e "$file" ] || cp -p "$file" "$BACKUP_DIR/crash-copy/"
done

sqlite3 -noinit "$GLOBAL_DB" ".timeout 5000" \
  ".backup '$BACKUP_DIR/databases/forge-recovered.db'"
```

Repeat with `workflow.db` when recovering project lifecycle state. If SQLite
cannot open the family or the integrity checks fail, retain the forensic copy
and avoid making further changes to the only source.

## Verify a Backup

Run checks against the backup files, not only the live stores:

```bash
sqlite3 -noinit -readonly "$BACKUP_DIR/databases/forge.db" "PRAGMA integrity_check;"
sqlite3 -noinit -readonly "$BACKUP_DIR/databases/forge.db" "PRAGMA foreign_key_check;"

if [ -f "$BACKUP_DIR/databases/workflow.db" ]; then
  sqlite3 -noinit -readonly "$BACKUP_DIR/databases/workflow.db" "PRAGMA integrity_check;"
  sqlite3 -noinit -readonly "$BACKUP_DIR/databases/workflow.db" "PRAGMA foreign_key_check;"
fi
```

`PRAGMA integrity_check` must return exactly `ok`. `PRAGMA foreign_key_check`
must return no rows. `PRAGMA quick_check` is a faster preliminary check, not a
replacement for the full pre-restore integrity check. Also confirm that
`schema_migrations` contains the expected contiguous versions and that a few
known records exist:

```bash
sqlite3 -noinit -readonly "$BACKUP_DIR/databases/forge.db" \
  "SELECT 'sessions', count(*) FROM sessions UNION ALL SELECT 'runs', count(*) FROM runs;"

sqlite3 -noinit -readonly "$BACKUP_DIR/databases/workflow.db" \
  "SELECT 'projects', count(*) FROM projects UNION ALL SELECT 'milestones', count(*) FROM milestones;"
```

Skip the second command if no project database was backed up. Store the check
output with the backup manifest.

## Restore

> **Warning:** Restore replaces current runtime or lifecycle state. Quiesce all
> Forge processes, verify the backup, and quarantine the current files first.
> Never restore over an open database and never leave old WAL/SHM files beside a
> restored database.

### Restore a database safely

For each database, install the self-contained backup into a staging file in the
target directory, validate it, then move the old database family into a dated
quarantine directory. This example restores the global database:

```bash
set -eu
umask 077
STAMP=$(date -u +%Y%m%dT%H%M%SZ)
GLOBAL_DB="$HOME/.forge/forge.db"
DB_DIR=$(dirname "$GLOBAL_DB")
QUARANTINE="$DB_DIR/restore-quarantine-$STAMP"
STAGED="$DB_DIR/.forge.db.restore-$STAMP"

mkdir -p "$DB_DIR"
mkdir -m 700 "$QUARANTINE"
install -m 600 "$BACKUP_DIR/databases/forge.db" "$STAGED"
sqlite3 -noinit -readonly "$STAGED" "PRAGMA integrity_check;"
sqlite3 -noinit -readonly "$STAGED" "PRAGMA foreign_key_check;"
```

Stop here and inspect the output. Do not perform the cutover unless integrity
output is exactly `ok` and foreign-key output is empty. After confirming it,
run:

```bash
set -eu
for file in "$GLOBAL_DB" "$GLOBAL_DB-wal" "$GLOBAL_DB-shm"; do
  [ ! -e "$file" ] || mv "$file" "$QUARANTINE/"
done
mv "$STAGED" "$GLOBAL_DB"
chmod 600 "$GLOBAL_DB"
```

Restore the project database with the same procedure, substituting
`$WORKSPACE/.forge/workflow.db` and the verified `workflow.db` backup.

Keep the quarantine directory until application-level validation succeeds. It
contains sensitive data and must be protected like the active database.

### Restore config, secrets, and catalogs

Stage file backups and compare them before cutover. Avoid extracting or copying
directly over active files:

```bash
USER_STAGE="$HOME/.forge-files.restore-$STAMP"
mkdir -m 700 "$USER_STAGE"
cp -Rp "$BACKUP_DIR/user-files/." "$USER_STAGE/"
diff -rq "$HOME/.forge" "$USER_STAGE"
```

The comparison will also show live database files because they were
intentionally excluded from `user-files`; review differences item by item.
After confirming the staged content, the following cutover quarantines every
replaced item rather than overwriting it:

```bash
set -eu
FILE_QUARANTINE="$HOME/.forge/file-restore-quarantine-$STAMP"
mkdir -m 700 "$FILE_QUARANTINE"

for name in config.yaml ui.yaml tui.yaml connections.yaml secrets.yaml \
  packs providers themes layouts help statusbar.yaml hooks.yaml codeintel.yaml setup
do
  [ -e "$USER_STAGE/$name" ] || continue
  [ ! -e "$HOME/.forge/$name" ] || \
    mv "$HOME/.forge/$name" "$FILE_QUARANTINE/"
  cp -Rp "$USER_STAGE/$name" "$HOME/.forge/"
done
for name in config.yaml connections.yaml secrets.yaml; do
  [ ! -e "$HOME/.forge/$name" ] || chmod 600 "$HOME/.forge/$name"
done
```

Apply the project-file backup to the matching workspace in the same staged
manner, excluding `workflow.db` because it is restored separately. Preserve
restrictive permissions and keep all quarantine copies until validation is
complete.

Do not assume environment-provided credentials are in the backup. Restore them
through the original secret manager or deployment configuration, then run:

```bash
forge config validate
forge config effective
```

The effective output redacts provider API keys, but still treat it as sensitive
configuration metadata.

## Machine or Workspace Migration

1. On the source machine, quiesce Forge, create and verify one complete recovery
   set, and record the source Forge version and effective paths.
2. Transfer the set over an authenticated, encrypted channel. Preserve file
   permissions and verify an out-of-band checksum after transfer.
3. Install the same Forge version on the destination for the first validation.
4. Restore user files and the global database to the destination user's actual
   home. If `store.path` is absolute, either recreate that path or update config
   deliberately before launch.
5. Restore the repository and its `.forge/workflow.db` together. Point
   `--workspace` at the restored repository; the project store is resolved from
   that workspace.
6. Restore environment variables separately. Review absolute paths in config,
   policies, sandboxes, workflows, and setup recipes.
7. Validate with the same version. Only then make another backup and launch a
   newer version to apply migrations.

SQLite databases are portable across operating systems, but external command
paths, filesystem policies, provider endpoints, and environment setup may not
be. Migration moves a complete authority; it does not merge source and
destination histories.

## Upgrade Rollback

1. Before upgrade, back up both databases and all related files.
2. Record the old binary version and preserve its installer or artifact.
3. After upgrade, do not start the old binary against a migrated database. It
   will reject a schema newer than it supports.
4. To roll back, quiesce Forge, quarantine the post-upgrade database families
   and file trees, reinstall the old binary, and restore the complete
   pre-upgrade recovery set.
5. Run SQLite checks, config validation, and application-level validation before
   resuming writes.

There is no supported down-migration. A SQL dump made after upgrade is not a
substitute for a pre-upgrade backup because tables, triggers, and row shapes may
no longer match an older binary.

## Managed Pack Replacement and Recovery

At runtime startup, Forge installs stock packs into `~/.forge/packs`. A stock
source whose manifest has `managed: true` replaces the corresponding installed
directory only when the destination manifest also marks it managed; replacement
is not conditional on a higher manifest version. Files added locally inside
such a managed directory can therefore disappear on the next startup. Forge
preflights every source and existing destination manifest before replacing any
pack. An unmanaged or malformed destination is preserved and reported as a
source-qualified collision, so it cannot leave earlier stock packs updated.

Replacement first copies the new pack into a sibling staging directory. If a
destination exists, Forge moves it under a uniquely named sibling backup
directory, moves the staged pack into place, and removes that backup after
success. The generated `.PACK.backup-*` directory is a transient rollback aid,
not a retained archive:

- A failed final rename attempts to put the backup back automatically.
- A failed rollback retains the original in the reported unique backup path.
- A crash can leave a generated staging or backup directory.
- A later replacement does not delete stale backup paths or unrelated entries.

Runtime startup installation and `deploy.sh` do not share an inter-process pack
lock. They must not run concurrently with each other, another instance of
themselves, backup, restore, or manual pack recovery against the same Forge
home. Stop all Forge and deployment processes first; otherwise destination,
backup, archive, and `.managed-stock-packs` changes can interleave and neither
rollback procedure is guaranteed.

Before restarting after an interrupted pack upgrade, quiesce Forge and copy any
`.PACK.backup-*` directory into the recovery set. The original pack is inside
that directory under its normal pack name. If the normal destination is missing,
move the preserved pack back to its original path. If both exist, compare them
and quarantine one before selecting which to activate. Keep durable custom packs
unmanaged and outside managed stock directories.

## Recovery Validation

Perform validation in this order:

1. Confirm ownership and modes: sensitive directories should be accessible only
   to the account running Forge, and databases and secret-bearing files should
   be `0600`.
2. Run `integrity_check`, `foreign_key_check`, and migration-version queries on
   both restored databases.
3. Run `forge config validate` and inspect `forge config effective` for the
   expected workspace, store path, providers, model, and catalogs.
4. Start the same Forge version with the explicit restored workspace. Opening
   the global store applies any missing supported migrations; opening a
   planning-backed project view does the same for `workflow.db`.
5. Before issuing a mutating command, verify known session titles/history and
   known project, milestone, phase, task, evidence, approval, and UAT state.
6. Exit normally, rerun the SQLite checks, and inspect logs for migration,
   persistence, pack-installation, or close errors.
7. Retain the pre-restore quarantine and backup until normal writes, restart,
   and a fresh post-recovery backup have all succeeded.

## Plaintext and Backup Security

Forge does not encrypt its persistent data at rest:

- `forge.db` contains conversation text, model output, tool results, graph
  inputs, events, and checkpoints in plaintext.
- `workflow.db` contains project plans, claims, evidence, approvals,
  verification, and UAT state in plaintext.
- `secrets.yaml` stores provider secrets in plaintext. File mode `0600` is
  permission protection, not encryption.
- Config, connection metadata, headers, sidecars, packs, logs, and the code
  index may also contain credentials or sensitive project content.

Backups and quarantine copies inherit these limitations. Use `umask 077`,
restrict ownership and permissions, encrypt backup media or archives with an
independently managed key, and avoid consumer cloud-sync or shared directories.
Do not print secrets in manifests or checksums. If a backup is exposed, treat
all contained credentials as compromised and rotate them.
