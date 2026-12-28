# Evaluate isolated Go navigation

Keep the index and Go CLI authoritative. The optional [trial](../../internal/codeintel/gopls_trial_test.go)
runs only on a synthetic module. It changes no service, catalog or worker prompt.
It sends zero bytes to a model.

## Reproduce

Run from the repository root with Go 1.26.12. The first command exercises
the index and simulated protocol failures without starting Docker.

```sh
go test -count=1 -v ./internal/codeintel -run '^TestTrial(Index|Fallback|Responses)$'
FORGE_TRIAL_CLI=1 go test -count=1 -v ./internal/codeintel -run '^TestTrialCLI$'
FORGE_TRIAL_GOPLS="$APPROVED_LINUX_BINARY" go test -count=1 -v ./internal/codeintel -run '^TestTrialGopls$'
```

The last two commands require Docker and the local Go 1.26.12 Alpine image
pinned by digest in the test. Select a trusted, absolute Linux gopls v0.21.1
executable matching the image architecture. Check its provenance separately.
The harness checks Go build metadata. It neither installs tools nor pulls images.
A skipped test supplies no live evidence.

The fixture mounts read-only. No network, project checkout, model, host
Go cache or client profile is available in the container. Go uses local
scratch space. The CLI gets a separate executable temporary build directory.
The server gets two CPUs, a 768 MiB hard limit, 128 processes and a 45 second
session deadline. A failed isolation or cleanup check stops the trial.

## Score

The [decision criteria](https://github.com/gonz0w/GoPi/issues/42#issuecomment-8135593340)
require two more correct locations without additional wrong locations or
20% lower warm p95 without lost accuracy. Cold p95 must stay within five
seconds, warm p95 within 500 ms and peak container memory within 512 MiB.
Require zero scope violations and zero stale results.

Each round checks a duplicate definition, an interface implementation, a
Linux build constraint, references and a cross-package rename preview.
Score distinct file and line pairs per request. Index searches use declarations
and text hits as candidate locations. Rename edits never reach disk.
The separate diagnostic case changes a call on line three in an unsaved
overlay. The CLI comparison saves the same change to a disposable copy.

Cold latency includes setup and one navigation round. Warm latency covers
one round in the same session. Use nearest-rank percentiles from three cold
and fifteen warm rounds. Read peak memory from the container cgroup before
shutdown. These small samples describe the fixture only.

The protocol tests simulate cancellation, changed grants, stale versions,
late IDs, a missing binary and a server closing its stream. The harness
rejects server requests and discards responses outside the approved file
list. Fall back to index search and Go checks after an error.

## Observation

On an ARM64 Mac the index found seven expected locations and four extra
locations. Cold p50 and p95 were 49.65 ms and 51.92 ms. Warm p50 and p95
were 0.194 ms and 0.369 ms. The isolated CLI passed the original module in
6.87 seconds and located the saved regression in 6.96 seconds.

Live server measurements are pending an approved Linux binary. Do not
enable a language server based on simulated responses.
