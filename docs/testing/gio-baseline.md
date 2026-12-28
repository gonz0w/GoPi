# Gio comparison baseline

Use this fixture before and after each [UX phase](https://github.com/gonz0w/GoPi/issues/49).
Revision `1ed2456` supplies the unchanged UI. The [opt-in test](../../internal/gui/baseline_test.go)
renders the real Forge layout with synthetic data. It uses Go 1.26.12 and Gio
0.10.2. No provider, model, previous sessions or desktop screenshots are needed.

## Repeat the capture

Use the [native build dependencies](testing.md#test-framework-and-setup).
On Ubuntu add Mesa EGL and software drivers (`libegl-mesa0`, `libgl1-mesa-dri`).
For software rendering set `EGL_PLATFORM=surfaceless` and `LIBGL_ALWAYS_SOFTWARE=1`.
On macOS use Metal. Run the commands on each platform from the repository root.

```sh
set -e
OUT="$(mktemp -d)"
OUT="$(cd "$OUT" && pwd -P)"
echo "$OUT"
go test -tags giobaseline -c -o "$OUT/gui.test" ./internal/gui
for run in 1 2 3; do
  mkdir "$OUT/run$run"
  for size in 720x480 1120x740 1440x900; do
    FORGE_GIO_CAPTURE="$OUT/run$run" "$OUT/gui.test" -test.v \
      -test.run "^TestGioBaseline$/^$size$" > "$OUT/run$run-$size.log" 2>&1
  done
done
grep 'width=' "$OUT"/*.log
```

Use a fresh process per size. Keep the scale at one pixel per dp and sp.
Each run writes four private PNGs per size. Check the first-launch actions,
the end of a 400-message session, the active tool and stop control, then
the failed tool with its inline error. Compare the same platform, scenario
and dimensions. Review clipped controls, missing text and stale state even
if timings improve. Preserve only sanitized evidence outside the repository.

## What the test measures

- Startup runs from configuration and runtime construction through the first
  rendered image. The process and OS compositor are outside the timer.
- Idle CPU is process user plus system time as a percentage of one CPU over
  one second. The fixture honors requested Gio wakeups. RSS is peak resident
  memory through capture, including image buffers.
- Scroll uses 30 one-row steps back from the last message. The stream sends
  30 synthetic model deltas after a tool starts. Each step includes layout,
  rendering and pixel readback. The UI buffers incomplete assistant text.
  Delta time covers activity feedback. Completion measures a separate frame
  after the buffered text becomes eligible for display.
- Values below are medians across three processes with observed ranges in
  parentheses. Per-process scroll and delta percentiles use sorted samples
  15 and 29 of 30. Use milliseconds except where marked.

## Reference measurements

Both runs used an Apple M5 Max with 128 GiB RAM. macOS 27.3 used Metal.
Linux used Ubuntu 24.04 ARM64 under Docker with six CPUs, 6 GiB RAM and
Mesa software rendering. These are offscreen results. Window-manager startup,
native input delivery, display refresh and physical Linux GPU latency remain
unmeasured. Compare changes within each platform.

| Platform and width | Startup | Idle CPU % | Peak RSS MiB |
|---|---|---|---|
| macOS 720 | 126.70 (121.83–136.76) | 0.23 (0.20–0.25) | 105.0 (103.6–105.4) |
| macOS 1120 | 140.07 (137.22–141.07) | 0.34 (0.31–0.37) | 107.0 (106.5–107.8) |
| macOS 1440 | 140.36 (139.95–140.40) | 0.40 (0.39–0.46) | 110.2 (109.3–110.3) |
| Linux 720 | 177.57 (175.32–184.12) | 4.52 (4.04–4.78) | 184.4 (182.2–185.5) |
| Linux 1120 | 176.62 (152.77–182.19) | 6.06 (5.74–6.60) | 204.7 (192.2–208.0) |
| Linux 1440 | 176.76 (156.49–179.44) | 6.10 (5.64–6.64) | 215.8 (213.1–223.2) |

| Platform and width | Scroll p50 | Scroll p95 | Delta p50 | Delta p95 | Completion |
|---|---|---|---|---|---|
| macOS 720 | 1.44 (1.44–1.45) | 1.94 (1.72–2.02) | 0.94 (0.93–0.94) | 1.01 (0.99–1.02) | 2.49 (2.42–2.55) |
| macOS 1120 | 1.73 (1.71–1.75) | 2.12 (2.05–2.29) | 1.61 (1.61–1.66) | 1.82 (1.68–2.15) | 3.41 (3.39–3.41) |
| macOS 1440 | 2.50 (2.46–2.65) | 2.91 (2.86–3.19) | 2.15 (2.12–2.16) | 2.75 (2.20–3.00) | 3.93 (3.89–4.01) |
| Linux 720 | 7.43 (7.31–7.49) | 8.16 (7.85–8.40) | 6.11 (5.87–6.44) | 6.98 (6.60–7.13) | 9.02 (8.99–9.52) |
| Linux 1120 | 10.70 (10.53–10.71) | 11.55 (11.39–12.16) | 10.02 (10.01–10.04) | 11.12 (10.45–15.65) | 12.98 (12.95–13.49) |
| Linux 1440 | 13.10 (12.98–13.19) | 14.02 (13.97–14.07) | 12.65 (10.07–13.23) | 14.34 (12.79–14.93) | 15.03 (12.55–16.29) |

## Regression rule

Flag a failed render or a new median that exceeds both 120% of its baseline
median and the previous maximum for that metric. Apply this rule to the
per-process p95 values too. Repeat flagged cases under similar load and
record both runs, revision, scale, renderer and host. Three repetitions can
reveal noise but cannot establish statistical significance. Revisit the
comparison if a phase intentionally changes buffering or transcript structure.
