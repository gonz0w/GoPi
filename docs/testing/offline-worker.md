# Check GoPi with an offline worker

Use this procedure for [#146](https://github.com/gonz0w/GoPi/issues/146).
The standard Alpine worker lacks the Go modules and native libraries for a clean GoPi export.
The [dedicated image](../../build/worker/Dockerfile) includes both. The default worker stays unchanged.

The [first ARM64 run](https://github.com/gonz0w/GoPi/actions/runs/52616813119) tested the PR checkout for `d98f741`.
Both clean copies passed in about 24 seconds each. The worker rejected the broken edit before claim.
The runner found no remaining check container. The job log records the local image ID.

## Prepare trusted inputs

Start from a clean, reviewed GoPi commit on Linux arm64 or a Mac with Linux arm64 Docker.
Use Go 1.26.12, Docker with BuildKit and a private directory outside the checkout.
Use a trusted builder. Review the Dockerfile, module paths and checksums before network access.
Never prepare the image from a proposed change or the model workspace.

The Dockerfile pins Go 1.26.12 on Debian Bookworm by manifest digest.
It uses the signed Debian archive at `20261220T000000Z`.
Only that snapshot permits expired metadata. Apt still checks signatures and package hashes.
The builder downloads modules through the public Go proxy and verifies them against the reviewed manifests.
It compiles dependencies offline. It does not run GoPi tests or import a host cache.

```sh
set -eu
test -z "$(git status --porcelain)"
work=$(mktemp -d)
mkdir "$work/inputs" "$work/source"
cp go.mod go.sum "$work/inputs/"
docker build --iidfile "$work/image" -f build/worker/Dockerfile "$work/inputs"
image=$(docker image inspect --format '{{.Id}}' "$(cat "$work/image")")
test -n "$image"
printf '%s\n' "$image"
```

Keep the image ID with the reviewed commit and platform. Image IDs can differ between builds.
Rebuild and recheck after a change to dependencies, native packages or the toolchain.
Keep credentials, unrelated files and private Go configuration outside the build context.

## Verify the image before assignment

The host needs its own verified build dependencies. Use the normal [development setup](../guides/development.md).
The [workflow](../../.github/workflows/offline-worker.yml) uses a fresh GitHub Linux arm64 runner.
Use the same shell as above. Export the exact commit with standard file modes.

```sh
git -c tar.umask=0022 archive HEAD > "$work/source.tar"
tar -xf "$work/source.tar" -C "$work/source"
pin="-X forge/internal/codevium.offlineImageID=$image"
go test -c -o "$work/check" -ldflags="$pin" ./internal/codevium
FORGE_TEST_OFFLINE_EXPORT="$work/source" "$work/check" -test.v -test.run '^TestOfflineWorker$' -test.timeout 6m
docker ps -a --filter 'name=^/forge-'
```

Require two complete clean checks, a passing `TestOfflineWorker` and no leftover check container.
The [negative control](../../internal/codevium/offline_test.go) proposes a function that ignores the image pin.
A real regression must fail before the client double records a claim or publication.
A skip, missing image, timeout or incomplete output cannot qualify a worker.

## Build the dedicated worker

After verification, bind the same local image to a separate executable.

```sh
go build -trimpath -buildvcs=false -ldflags="$pin" -o "$work/forge" ./cmd/forge
```

## Test the pooled CLI

Use the same image pin for the test executable and the CLI.
The [pooled submission test](../../internal/codevium/offline_pools_test.go) runs the built CLI with `codevium submit --worker-pools`.
It uses the real Docker check, three loopback HTTP fixtures and a synthetic repair assignment.
The test executable acts as the Codevium client. No live service, model or operator token is required.

```sh
FORGE_TEST_POOL_CLI="$work/forge" "$work/check" -test.v -test.run '^TestOfflinePoolCLI$' -test.timeout 6m
docker ps -a --filter 'name=^/forge-'
```

Require all three cases to pass. A skipped test supplies no evidence.
The fixture asks the worker to double an integer. Its `TestDouble` requires 14 for input 7.

| Case | Expected observation |
| --- | --- |
| Correct body | Both advisers respond. The client records one claim, one checkpoint and one proposal with the exact expected tree. |
| Wrong body | The candidate adds two. The isolated test fails before either adviser or any mutation. |
| Unavailable review | The local check passes. The review endpoint returns HTTP 503. The worker stops before claim. |

The test verifies the call order, role credentials, proposal output and fixed diagnostics.
It checks that each run leaves the checkout parent and temporary directory empty.
The workflow also checks for leftover containers. Keep only the compact test result and image identity after cleanup.
These checks do not measure model quality or prove independent acceptance.

## Use the verified worker

Use that executable for [Codevium work](../guides/codevium.md) with the same Docker daemon.
The pin is a full `sha256:` image ID. Docker cannot pull it or fall back to another image.
Each check uses a separate writable source copy, no network, two CPUs and 2048 MiB.
The [worker](../../internal/codevium/agent.go) runs `go test -json -count=1 -timeout=45s ./...` with a 90-second outer limit.
The output limit is 1 MiB per stream. The module proxy and toolchain downloads stay off.
Local success does not prove [independent Codevium acceptance](https://github.com/gonz0w/GoPi/issues/147).
