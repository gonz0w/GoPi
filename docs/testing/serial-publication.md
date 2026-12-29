# Serial publication with the updated Codevium client and server

[GoPi #137](https://github.com/gonz0w/GoPi/issues/137) uses the
[Codevium diagnostics](https://github.com/gonz0w/codevium/blob/a7713e0cec35e8c7e4d491bd3f1cc7ce5bbfc98c/docs/implementation/publication-diagnostics.md).
Keep dispatch serial. Leave all earlier assignments and journals untouched.
The [earlier receipt](receipt-disposition.md) remains `unknown`.

## Prepare the deployment

Use a short, private path without spaces for deployment state.
The first setup stopped before it created a work file or request journal.
PostgreSQL used a literal space in its socket path. The installer tried a plus sign there.
The operator preserved the failed setup and confirmed shutdown.

Use GoPi `da773d8` with Go 1.26.12 and Codevium `a7713e0` with Go 1.27.5.
Verify modules before `make local-build`. Keep the installer, server and client together in a new directory.
Check the [VM inputs](publication-controls.md#reproduce-on-a-dedicated-host) against the trusted manifest.
The rebuilt Linux ARM64 initializer matched the previous binary byte for byte.

## Select serial work only

Use the [paired fixture](../../internal/codevium/overlap_test.go) with the
[dedicated tools](codevium-overlap.md#reproduce) and [local model](holdout-baseline.md).
Set `FORGE_PAIR_ROOT` to a fresh private directory with mode `0700`.
The unfiltered fixture also runs overlap modes. Select one serial subtest per invocation.

```sh
go test -c -o "$PRIVATE/pairs.test" ./internal/codevium
"$PRIVATE/pairs.test" -test.v -test.timeout 120s -test.run '^TestWorkerOverlap$/^0$' >"$PRIVATE/first.log" 2>&1
```

Keep logs private. Check for an actual serial verification result. A skipped test earns no credit.
Use the [receipt audit](publication-controls.md#what-the-evidence-establishes) on that new deployment.
Stop on any failure or uncertainty. Never repeat a publication.
Only after the audit passes, select `^TestWorkerOverlap$/^5$` with a separate log.
Audit that deployment separately.
