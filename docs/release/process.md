<!-- generated-by: gsd-doc-writer -->
# Private-preview release process

## Overview

This runbook produces private-preview artifacts for the Forge CLI, the macOS
GUI, and the Linux GUI from one clean, tracked Git revision. Builds are native:
the Gio-based executables use CGO. The repository has no cross-compilation,
universal-binary, packaging, signing, notarization, or release-upload
automation. A local build is therefore evidence only for the host OS and
architecture on which it ran.

The release owner must retain the source commit, commands, logs, checksums, and
manual smoke-test results together. Do not distribute an artifact merely
because `make build` succeeds.

## Release inputs and surfaces

| Surface | Source/build interface | Raw output | Additional release work |
| --- | --- | --- | --- |
| CLI | `make build-cli` / `cmd/forge` | `dist/forge` | Run the CLI smoke test and package stock packs with `deploy.sh`. |
| macOS GUI | `make build-gui` / `cmd/forge-app` | `dist/forge-app` | Assemble `Forge.app`, set its plist marketing/build versions, launch-smoke, sign, notarize, staple, and package it. |
| Linux GUI | `make build-gui` / `cmd/forge-app` | `dist/forge-app` | Build against the native Gio dependencies, inspect runtime linkage, and launch-smoke the packaged binary on the declared display baseline. |

`deploy.sh` and `packs/` belong in preview distributions that promise the stock
commands and workflows. The runtime loads packs from `~/.forge/packs`; they are
not embedded in either executable. `deploy.sh` expects `packs/` beside the
script and installs only manifests marked `managed: true`.

Neither `deploy.sh` nor the runtime stock-pack installer uses an inter-process
lock. Before invoking `deploy.sh` against a Forge home, stop every `forge` and
`forge-app` process and every other deployment targeting that same home. Do
not start one until deployment exits. Runtime startup also installs stock packs.
Launching Forge during deployment is unsafe.

## Release metadata and version injection

The Makefile defaults (`VERSION=dev`, `COMMIT=unknown`, and
`BUILD_DATE=unknown`) are not release values. It supplies linker `-X` flags for
`internal/buildinfo` and builds with `-trimpath` and `-buildvcs=false`. Only the
CLI imports that package and exposes the values through `--version`; the
standalone GUI does not use this as its version mechanism. Because VCS stamping
is disabled, passing the exact commit for the CLI is mandatory.

The repository-defined release tools are Go `1.26.12` (the exact `go.mod`
directive) with `GOTOOLCHAIN=local`, and `govulncheck` `v1.1.4`. Do not release
with an automatically substituted Go toolchain. Before starting, the release
owner must choose one native compiler/SDK toolchain per operating system, record
its exact version or image digest in the release record, and use that same
toolchain for every architecture of that operating system. On macOS record
`xcodebuild -version`, `xcrun clang --version`, `xcrun --show-sdk-version`, and
`sw_vers`; on Linux record the immutable builder image digest, `cc --version`,
and distribution release. A toolchain change requires rebuilding and rerunning
all affected gates.

Set every release-specific value explicitly and reuse it on every build host.
These are operator inputs: this runbook intentionally does not supply a version,
tag, Git remote, signing identity, architecture, or build number.

```bash
export GOTOOLCHAIN=local
RELEASE_GO_VERSION=go1.26.12
: "${VERSION:?set the approved artifact version}"
: "${RELEASE_TAG:?set the approved signed annotated tag}"
: "${RELEASE_REMOTE:?set the approved Git remote name or URL}"
: "${BUILD_DATE:?set the shared UTC build timestamp}"
: "${MACOS_VERSION:?set the approved three-part numeric macOS marketing version}"
: "${BUILD_NUMBER:?set the approved monotonically increasing numeric macOS build number}"
: "${CLI_GOOS:?set the CLI target operating system}"
: "${CLI_GOARCH:?set the CLI target architecture}"
: "${MACOS_GOARCH:?set the macOS GUI target architecture}"
: "${LINUX_GOARCH:?set the Linux GUI target architecture}"
MACOS_MIN_VERSION="${MACOS_MIN_VERSION:-12.0}"
export VERSION RELEASE_TAG RELEASE_REMOTE BUILD_DATE MACOS_VERSION BUILD_NUMBER
export CLI_GOOS CLI_GOARCH MACOS_GOARCH LINUX_GOARCH MACOS_MIN_VERSION
test "$(go env GOVERSION)" = "$RELEASE_GO_VERSION"
```

Record the exact mapping among `VERSION`, `RELEASE_TAG`, and `BUILD_NUMBER` in
the release record. Do not infer a tag naming convention from `VERSION`.

`dist/forge --version` exposes all three values. The standalone GUI has no
version command and does not import `internal/buildinfo`; its user-visible
macOS version comes from `Info.plist`. The checked-in plist is static
(`CFBundleShortVersionString=0.1.0`, `CFBundleVersion=1`), so it must be updated
in the staged bundle without modifying the source checkout. Use a three-part
numeric macOS marketing version such as `0.1.0` and a monotonically increasing
numeric `BUILD_NUMBER`; the preview suffix can remain in the CLI and
artifact version.

## Start from a clean tracked revision

Run this before tests or builds. It requires a signed annotated tag, verifies
that the approved remote serves the same signed tag and commit, and rejects a
repository with no commit, modified tracked files, or untracked files. A
successful `git verify-tag` also requires the release operator's trust store to
recognize the signer; retain its output. Do not substitute `git rev-parse` alone
for signature and remote verification.

```bash
git rev-parse --verify HEAD
git cat-file -e "${RELEASE_TAG}^{tag}"
git verify-tag "$RELEASE_TAG"
LOCAL_TAG_COMMIT=$(git rev-parse "${RELEASE_TAG}^{commit}")
git fetch --no-tags "$RELEASE_REMOTE" "refs/tags/$RELEASE_TAG"
git cat-file -e 'FETCH_HEAD^{tag}'
git verify-tag FETCH_HEAD
REMOTE_TAG_COMMIT=$(git rev-parse 'FETCH_HEAD^{commit}')
test "$LOCAL_TAG_COMMIT" = "$REMOTE_TAG_COMMIT"
SOURCE_COMMIT="$LOCAL_TAG_COMMIT"
test "$(git rev-parse HEAD)" = "$SOURCE_COMMIT"
test -z "$(git status --porcelain=v1 --untracked-files=all)"
test -n "$SOURCE_COMMIT"
export SOURCE_COMMIT
```

For stronger isolation, create a detached worktree from that commit and perform
the release there:

```bash
RELEASE_ROOT=$(mktemp -d "${TMPDIR:-/tmp}/forge-release.XXXXXX")
git worktree add --detach "$RELEASE_ROOT/source" "$SOURCE_COMMIT"
cd "$RELEASE_ROOT/source"
test -z "$(git status --porcelain=v1 --untracked-files=all)"
```

Record `go version`, `go env GOVERSION GOHOSTOS GOHOSTARCH GOOS GOARCH
CGO_ENABLED`, the selected native toolchain details above, and the commit before
building. The release requires exactly Go 1.26.12, not merely Go 1.26 or newer.

## Source and release gates

Run the following from the isolated checkout:

```bash
make check
make test
make race
bash -n deploy.sh
bash -n scripts/smoke.sh
bash -n scripts/test-deploy.sh
```

These commands currently mean:

- `make check`: `gofmt` check, `go mod verify`, `go mod tidy`, a tracked
  `go.mod`/`go.sum` diff check, and `go vet ./...`.
- `make test`: the stock-pack deployment test followed by
  `go test -count=1 ./...`. The deployment test injects deterministic failures
  at four mutation points and compares the restored packs and managed inventory
  with their pre-deployment state. It separately injects failures in rollback
  operations and verifies diagnostics plus retained recovery material.
- `make race`: `go test -race -count=1 ./...`.

Run the vulnerability scanner as a blocking release gate using the version
pinned by CI:

```bash
TOOLS_DIR=$(mktemp -d "${TMPDIR:-/tmp}/forge-release-tools.XXXXXX")
GOBIN="$TOOLS_DIR" go install golang.org/x/vuln/cmd/govulncheck@v1.1.4
"$TOOLS_DIR/govulncheck" ./...
```

The GitHub Actions `security` job is blocking, but workflow configuration is not
run evidence. The configured workflow runs on `ubuntu-24.04`; it has no macOS
job and does not launch the Linux GUI. A release needs a successful hosted test
and security run for the exact commit **and** the native/manual platform evidence
below. <!-- VERIFY: successful hosted CI run for the exact release commit -->

Review `docs/release/PRODUCTION-REVIEW.md` as a historical finding list, then
produce or approve a fresh review for the release commit. Its recorded
disposition is NO-GO and cannot be treated as approval even where the current
source now contains regression tests for previously reported findings.

## Build and verify the CLI

Build natively for every CLI OS/architecture that will be distributed:

```bash
test "$(go env GOHOSTOS)" = "$CLI_GOOS"
test "$(go env GOHOSTARCH)" = "$CLI_GOARCH"
test "$(go env GOOS)" = "$CLI_GOOS"
test "$(go env GOARCH)" = "$CLI_GOARCH"
make build-cli \
  VERSION="$VERSION" \
  COMMIT="$SOURCE_COMMIT" \
  BUILD_DATE="$BUILD_DATE"
make smoke \
  VERSION="$VERSION" \
  COMMIT="$SOURCE_COMMIT" \
  BUILD_DATE="$BUILD_DATE"
./dist/forge --version
go version -m ./dist/forge
```

The reported version must exactly equal:

```text
forge <VERSION> (commit <SOURCE_COMMIT>, date <BUILD_DATE>)
```

`make smoke` rebuilds the CLI and then runs `scripts/smoke.sh`, which checks
`--help` in isolated `HOME` and workspace directories. Also extract the final
CLI archive into a new temporary directory and rerun `scripts/smoke.sh` against
the extracted executable; this catches packaging errors that a pre-package
smoke cannot.

## Assemble, sign, and notarize the macOS GUI

`app/macos/Info.plist` declares the executable as
`Forge.app/Contents/MacOS/forge`, bundle identifier `dev.forge.app`, and minimum
macOS version `12.0`. The Makefile sets `MACOSX_DEPLOYMENT_TARGET=12.0` by
default only for native Darwin builds; an explicit value overrides it. The
plist declaration is not proof of binary compatibility: inspect the Mach-O load
commands and require their `minos` (or legacy minimum-version command) to equal
the staged plist value. Build and assemble on macOS:

```bash
test "$(go env GOHOSTOS)" = darwin
test "$(go env GOHOSTARCH)" = "$MACOS_GOARCH"
test "$(go env GOOS)" = darwin
test "$(go env GOARCH)" = "$MACOS_GOARCH"
export MACOSX_DEPLOYMENT_TARGET="$MACOS_MIN_VERSION"
make build-gui \
  VERSION="$VERSION" \
  COMMIT="$SOURCE_COMMIT" \
  BUILD_DATE="$BUILD_DATE"

APP="$PWD/dist/Forge.app"
mkdir -p "$APP/Contents/MacOS"
cp app/macos/Info.plist "$APP/Contents/Info.plist"
cp dist/forge-app "$APP/Contents/MacOS/forge"
chmod 0755 "$APP/Contents/MacOS/forge"
/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString $MACOS_VERSION" "$APP/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleVersion $BUILD_NUMBER" "$APP/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :LSMinimumSystemVersion $MACOS_MIN_VERSION" "$APP/Contents/Info.plist"
plutil -lint "$APP/Contents/Info.plist"
/usr/libexec/PlistBuddy -c 'Print :CFBundleExecutable' "$APP/Contents/Info.plist"
/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$APP/Contents/Info.plist"
/usr/libexec/PlistBuddy -c 'Print :CFBundleVersion' "$APP/Contents/Info.plist"
/usr/libexec/PlistBuddy -c 'Print :LSMinimumSystemVersion' "$APP/Contents/Info.plist"
if xcrun --find vtool >/dev/null 2>&1; then
  xcrun vtool -show-build "$APP/Contents/MacOS/forge"
else
  otool -l "$APP/Contents/MacOS/forge"
fi
```

In the `vtool` output, inspect every architecture's `LC_BUILD_VERSION` and
confirm `platform MACOS` and `minos "$MACOS_MIN_VERSION"`. If the selected Xcode
does not provide `vtool`, retain `otool -l "$APP/Contents/MacOS/forge"` output
and inspect `LC_BUILD_VERSION`/`minos` or `LC_VERSION_MIN_MACOSX`/`version`.
Checking only `LSMinimumSystemVersion` is insufficient. A linker warning that
an input object was built for a newer macOS version also fails this gate even if
the final load command says `minos 12.0`; select a compatible recorded toolchain
and rebuild rather than suppressing the warning.

No entitlements file, signing identity, notary credentials, or signing script is
stored in this repository. Provision those outside the checkout and never put
credentials in artifacts or logs. <!-- VERIFY: Apple Developer ID Application identity and notary keychain profile are provisioned for the release operator -->

For an outside-the-development-team preview, require hardened-runtime signing,
notarization, and stapling. For the current bundle, which contains one
executable and no nested frameworks, the release sequence is:

```bash
: "${MACOS_SIGN_IDENTITY:?set the provisioned release signing identity}"
: "${NOTARY_PROFILE:?set the provisioned notarytool keychain profile}"
codesign --force --options runtime --timestamp \
  --sign "$MACOS_SIGN_IDENTITY" "$APP"
codesign --verify --deep --strict --verbose=2 "$APP"

NOTARY_ZIP="$PWD/dist/Forge-notary.zip"
ditto -c -k --sequesterRsrc --keepParent "$APP" "$NOTARY_ZIP"
xcrun notarytool submit "$NOTARY_ZIP" \
  --keychain-profile "$NOTARY_PROFILE" --wait
xcrun stapler staple "$APP"
xcrun stapler validate "$APP"
spctl --assess --type execute --verbose=2 "$APP"
```

Save the successful command output or notarization submission identifier as
release evidence. If nested code or entitlements are added later, sign and
verify each nested code object before signing the outer bundle; do not use this
simple sequence unchanged.

Create the distributable archive only **after** stapling, then extract that exact
archive into a new directory. Gatekeeper assessment, signature and staple
validation, Mach-O minimum-version inspection, and launch smoke must use the
extracted final artifact rather than the pre-archive staging bundle.

```bash
MACOS_STAGE=$(mktemp -d "${TMPDIR:-/tmp}/forge-macos-stage.XXXXXX")
cp -R "$APP" "$MACOS_STAGE/Forge.app"
cp -R packs "$MACOS_STAGE/packs"
cp deploy.sh "$MACOS_STAGE/deploy.sh"
FINAL_MACOS_ZIP="$PWD/dist/Forge_${VERSION}_macOS_${MACOS_GOARCH}.zip"
rm -f "$FINAL_MACOS_ZIP"
ditto -c -k --sequesterRsrc "$MACOS_STAGE" "$FINAL_MACOS_ZIP"

FINAL_TEST_ROOT=$(mktemp -d "${TMPDIR:-/tmp}/forge-macos-final.XXXXXX")
ditto -x -k "$FINAL_MACOS_ZIP" "$FINAL_TEST_ROOT"
FINAL_APP="$FINAL_TEST_ROOT/Forge.app"
codesign --verify --deep --strict --verbose=2 "$FINAL_APP"
xcrun stapler validate "$FINAL_APP"
spctl --assess --type execute --verbose=2 "$FINAL_APP"
if xcrun --find vtool >/dev/null 2>&1; then
  xcrun vtool -show-build "$FINAL_APP/Contents/MacOS/forge"
else
  otool -l "$FINAL_APP/Contents/MacOS/forge"
fi
```

Apply the same Mach-O interpretation and `otool` fallback described above to
the extracted executable. On a clean test account on each shipped architecture,
quarantine the extracted archive as a downloaded artifact if the transfer path
did not preserve quarantine, open `FINAL_APP` through Finder or `open`, and
record Gatekeeper acceptance, window creation, basic navigation, stock-pack
installation from the extracted `deploy.sh`, and clean exit. Repeat on macOS 12
or the approved `MACOS_MIN_VERSION`. Directly running the inner executable does
not satisfy this final-archive Gatekeeper/launch gate.

## Build and package the Linux GUI

The configured Ubuntu build installs these Gio build dependencies:

```bash
sudo apt-get update
sudo apt-get install --no-install-recommends -y \
  gcc pkg-config libwayland-dev libx11-xcb-dev libxkbcommon-x11-dev \
  libgles2-mesa-dev libegl1-mesa-dev libffi-dev
pkg-config --exists \
  wayland-client wayland-egl xkbcommon xkbcommon-x11 egl glesv2
```

Build on the oldest Linux distribution/architecture the preview will support,
not by copying a macOS build:

```bash
test "$(go env GOHOSTOS)" = linux
test "$(go env GOHOSTARCH)" = "$LINUX_GOARCH"
test "$(go env GOOS)" = linux
test "$(go env GOARCH)" = "$LINUX_GOARCH"
make build-gui \
  VERSION="$VERSION" \
  COMMIT="$SOURCE_COMMIT" \
  BUILD_DATE="$BUILD_DATE"
go version -m ./dist/forge-app
ldd ./dist/forge-app
```

`ldd` must contain no `not found` entries. The repository does not define a
minimum Linux distribution, runtime package list, or supported Wayland/X11
matrix. Record those choices before release. <!-- VERIFY: private-preview Linux distribution, architecture, and Wayland/X11 support baseline -->

Extract the final archive on a clean machine or container based on that
baseline, install only the documented runtime packages, run the packaged
`deploy.sh` against a temporary `FORGE_HOME`, and launch the extracted GUI under
at least one declared Wayland or X11 session. Verify window creation, basic
navigation, stock-pack discovery, and clean exit. Compilation and `ldd` alone
are not a GUI smoke test. There is currently no repository command that
automates this launch smoke.

## Artifact contract and naming

Use the actual build `GOARCH`; do not label a single-architecture build
“universal.” Recommended names are:

```text
forge_<VERSION>_<GOOS>_<GOARCH>.tar.gz       CLI, packs/, deploy.sh
Forge_<VERSION>_macOS_<GOARCH>.zip           Forge.app, packs/, deploy.sh
Forge_<VERSION>_linux_<GOARCH>.tar.gz        forge-app, packs/, deploy.sh
Forge_<VERSION>_SBOM.cdx.json                release SBOM
SHA256SUMS                                   checksums for final artifacts
```

Each archive must also contain a short preview README with the exact commit,
build date, prerequisites, pack-install step, known limitations, and private
feedback/security contact. Archive only staged copies; never package the source
tree, `.git`, `.forge`, local databases, credentials, release tools, or
unstaged `dist/` leftovers.

The Makefile creates raw binaries only. Artifact staging, archive creation, and
naming are non-automated and require a second-person content review until a
packaging target is added.

## Checksums, dependency evidence, and SBOM

Generate checksums only after signing, notarization, stapling, and final archive
creation. Run the following with Bash on the checksum host after transferring
all final artifacts there. The platform and architecture values are the required
release inputs defined above; verify each archive name against the build-host
records before checksumming. List every final file explicitly and extend the
array when shipping more targets:

```bash
ARTIFACTS=(
  "forge_${VERSION}_${CLI_GOOS}_${CLI_GOARCH}.tar.gz"
  "Forge_${VERSION}_macOS_${MACOS_GOARCH}.zip"
  "Forge_${VERSION}_linux_${LINUX_GOARCH}.tar.gz"
)

SBOM_FILE="Forge_${VERSION}_SBOM.cdx.json"
if test -f "$SBOM_FILE"; then
  ARTIFACTS+=("$SBOM_FILE")
else
  : "${SBOM_WAIVER_FILE:?set the approved SBOM waiver record when no SBOM is produced}"
  test -f "$SBOM_WAIVER_FILE"
  ARTIFACTS+=("$SBOM_WAIVER_FILE")
fi

sha256sum "${ARTIFACTS[@]}" > SHA256SUMS
sha256sum --check SHA256SUMS
```

On macOS, `shasum -a 256` can generate equivalent SHA-256 values; verify the
published file on a second machine. Never reuse a checksum after changing or
repacking an artifact.

The repository has no SBOM generator or SBOM CI gate. Before expanding beyond
private preview, pin a generator and produce CycloneDX JSON or SPDX JSON from
the final binaries/archives. For this preview, an SBOM is strongly recommended.
If it is waived, `SBOM_WAIVER_FILE` must identify the release/tag, approver,
decision date, and rationale, and the file must be included in `SHA256SUMS` as
shown above. Retain at minimum `go.sum`, `go version -m` output for every
executable, and `go list -m -json all` output with the waiver. Review
`docs/attribution.md` and dependency licenses as part of that check. The
repository currently has no root `LICENSE` file, so distribution terms require
an explicit owner/legal decision rather than inference from dependency
licenses.

## Rollback

### Before distribution

Delete rejected staged artifacts and rebuild from the same clean commit after
fixing the failed gate. Never patch a released archive in place, and never
publish checksums for an artifact that did not pass all applicable gates.

### After distribution

1. Stop access to the affected private artifact and mark the version withdrawn.
2. Preserve the rejected artifact, checksum, logs, and reason in restricted
   release records for investigation; do not silently replace it under the same
   name.
3. Notify all preview recipients with impact and removal instructions.
4. Re-offer the prior known-good, checksum-verified version, or issue a new
   version from a new clean commit.
5. Revoke signing/notary credentials only if compromise is suspected; artifact
   withdrawal by itself is not evidence of credential compromise.

No release host or automated publication/rollback workflow is configured in
the repository. <!-- VERIFY: private artifact host, access-removal procedure, retention policy, and recipient notification channel -->

`deploy.sh` has a separate pack rollback boundary. Before commit, its exit trap
restores packs moved during a failed installation. After success, it prints and
retains an archive below `$FORGE_HOME/.archives/`, but there is no automated
post-commit restore command. A manual restore must stop Forge, preserve the
current state, replace only names listed by the managed inventories, restore
the archived `managed-stock-packs` file when present, and leave custom packs
untouched.

`scripts/test-deploy.sh`, run by `make test`, now automates deterministic
pre-commit rollback coverage at `during-archive`, `after-archive`,
`during-install`, and `after-inventory-replacement`. It verifies exact pack and
managed-inventory restoration, custom-pack preservation, and staging cleanup.
Separate rollback-operation faults cover removal of installed packs,
restoration of archived packs and the prior inventory, and removal of a new
inventory. Those cases verify explicit errors and retained archive/staging
material for manual recovery; they do not make an incomplete rollback succeed.
The script does not deliver `INT`/`TERM` or run concurrent deployment/runtime
installers. Those paths remain unverified, and there is no inter-process pack
lock; quiescing all Forge and deployment processes is mandatory for deployment
and manual restoration.

## Known non-automated gates

- macOS bundle assembly, plist version setting, launch smoke, signing,
  notarization, stapling, and Gatekeeper assessment.
- Linux final-package extraction, runtime dependency validation, and GUI launch
  under the declared Wayland/X11 baseline.
- Artifact staging, stock-pack inclusion, archive naming/content review,
  checksums, and SBOM production.
- Successful blocking `govulncheck` execution for the exact release commit;
  blocking workflow configuration alone is not run evidence.
- Successful hosted CI evidence for the exact tracked commit; workflow YAML is
  not run evidence.
- Deployment interruption by `INT`/`TERM` and concurrent-installer behavior.
  Deterministic mutation failures and rollback-operation failure diagnostics are
  automated, but an incomplete rollback still requires manual recovery from the
  retained material.
- Fresh production/security review replacing the existing NO-GO review.
- Distribution terms, private artifact hosting/access controls, tester list,
  support contact, and rollback communications.

## GO / NO-GO decision

Declare **GO** only when all of the following are true:

- The source has a real commit, the isolated checkout is clean, and the release
  record maps every artifact to that exact full commit, approved version, and
  shared UTC build date.
- `make check`, `make test`, `make race`, script syntax checks, and blocking
  `govulncheck` all pass for the release revision.
- Hosted Ubuntu CI is successful for the exact commit; its Linux GUI build is
  supplemented by final-package launch evidence.
- CLI metadata and extracted-package smoke checks pass for every shipped
  OS/architecture.
- The macOS plist values agree with the approved release metadata (the GUI has
  no user-visible binary version command), and the assembled final bundle
  passes native launch, signing, notarization, stapling, Gatekeeper, and
  minimum-macOS checks.
- The Linux GUI passes clean-package dependency and launch smoke on every
  declared baseline.
- Final archive contents have been reviewed, SHA-256 checksums verified on a
  second machine, and SBOM evidence is attached or an explicit preview waiver
  is recorded.
- Deployment rollback fault injection passes, no release-blocking finding is
  open, and a fresh production/security review explicitly approves preview.
- Distribution ownership, access, recipient notification, and rollback steps
  have named operators and have been exercised or reviewed.

Any failed, missing, stale, or unverifiable item above is **NO-GO**. Do not
weaken a gate by relabeling local output as hosted CI, a compile as a GUI launch,
an unsigned bundle as a signed one, or workflow configuration as execution
evidence.

### Current repository status

As inspected on 2026-08-30, the working repository has no `HEAD`; all project
files are untracked. A local macOS/arm64 pass with Go 1.27.0 was reported for
`make check`, `make test`, `make race`, script syntax checks, plist lint,
release-metadata CLI build/smoke, and GUI compilation, but no retained log
verifies those historical executions. They are not evidence from a clean
tracked revision. No hosted CI run, macOS app launch/signing/notarization, Linux
GUI package launch, final checksums, or SBOM was evidenced. The current decision
is therefore **NO-GO**.
