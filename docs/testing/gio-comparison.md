# Gio startup and frame timing

All 78 timed renders passed. No regression flag repeated against the freshly
measured baseline in [#99](https://github.com/gonz0w/GoPi/issues/99).
Keep the [existing rule](gio-baseline.md#regression-rule). The sample is too
small to rule out smaller differences or occasional stalls.

## What changed

**macOS.** Cold startup at 720 varied most on the baseline itself, from
216.27 ms to 133.11 ms across passes. Main stayed below the paired startup
threshold at every width. After warmup, compact streaming p95 went from
1.57 to 1.93 ms in the first comparison and from 2.03 to 1.79 ms in the
reverse comparison. The first pass flagged 1120 scroll p50 and 1440 idle
CPU. Neither repeated. The reverse pass flagged 1440 completion. A third
pass at that width reversed the difference.

**Linux.** Startup medians stayed within 2.1 ms of each other. Main had
lower warmed scroll and stream medians at both percentiles for every width
in both orders. At 720, stream p95 fell from 4.70 to 3.48 ms and from
4.73 to 3.17 ms. No metric crossed the paired threshold.

The [published observations](gio-baseline.md#reference-measurements) still
flag both builds in some cases. For example, both Mac builds exceeded the
historical compact scroll p95 limits in both passes. Both Linux builds
exceeded the historical 1440 idle CPU limits. A historical flag alone
cannot identify which change caused a slowdown.

## Reproduce the comparison

Use the [capture procedure](gio-baseline.md#repeat-the-capture) with Go
1.26.12 and Gio 0.10.2. Build once per revision and platform. The
[raw samples](gio-samples.csv) call `c5f3910` base and `b8ac4c2` main.
The former adds only the fixture and docs to `1ed2456`. The latter was
main at assignment. Changes through `3a0ad3b` touch only docs and Codevium
tests. Both binaries use the same [fixture](../../internal/gui/baseline_test.go).

- Use one pixel per dp and sp. Run macOS 27.3 with Metal on an 18-core
  Apple M5 Max with 128 GiB, then Ubuntu 24.04 ARM64 with Mesa software
  rendering on the same Mac under Docker (six CPUs, 6 GiB, no network).
- Before each batch, sample host CPU over two seconds and record the
  one-minute load. Wait for the competing jobs to finish. Use at least
  85% idle, load below five, no probe test and no other process above
  70% of one CPU except WindowServer. The desktop settled below the initial
  90% target. Discard the preliminary batch that overlapped model startup.
  Accepted batches began at 85.86–89.64% idle and load 3.29–4.98.
  The CSV repeats those host readings for every process in the batch.
  Load can change during a batch.
- For each of three batches per platform, run both revisions at 720×480,
  then 1120×740 and 1440×900. Start a new process each time. Run base
  first in pass one and main first in pass two. Repeat just macOS 1440
  with base first in pass three. Keep the passes separate.

## Medians

Each cell gives base / main across three processes. An asterisk marks a
main median above both 120% of the paired base median and the base maximum,
using unrounded values. Times are milliseconds. Startup covers runtime
construction through first render with warm OS caches possible. Idle is
process CPU as a percentage of one core. RSS is peak MiB. The warmed
scroll and stream columns summarize per-process percentiles over 30 frames.
Completion times one frame after text buffering ends.

| Host and width | Pass | Startup | Idle % | RSS | Scroll p50 | Scroll p95 | Stream p50 | Stream p95 | Completion |
|---|---|---|---|---|---|---|---|---|---|
| mac 720 | first | 216.27 / 149.76 | 0.41 / 0.40 | 103.95 / 105.00 | 1.66 / 1.51 | 2.86 / 2.66 | 0.99 / 0.84 | 1.57 / 1.93 | 2.05 / 2.68 |
| mac 720 | second | 133.11 / 126.15 | 0.60 / 0.57 | 104.58 / 104.03 | 2.07 / 1.82 | 3.08 / 3.18 | 1.51 / 1.34 | 2.03 / 1.79 | 2.98 / 3.43 |
| mac 1120 | first | 135.24 / 133.77 | 0.47 / 0.82 | 106.05 / 106.88 | 2.10 / 2.86\* | 2.94 / 3.81 | 1.67 / 1.52 | 3.04 / 2.00 | 3.37 / 3.43 |
| mac 1120 | second | 133.71 / 138.08 | 0.86 / 0.92 | 106.33 / 107.38 | 2.63 / 2.78 | 4.04 / 3.70 | 1.90 / 1.63 | 3.94 / 2.12 | 3.07 / 3.20 |
| mac 1440 | first | 133.81 / 137.77 | 0.93 / 1.16\* | 108.48 / 108.56 | 3.08 / 2.82 | 4.06 / 4.20 | 2.67 / 2.13 | 3.52 / 3.30 | 3.94 / 3.38 |
| mac 1440 | second | 135.70 / 134.64 | 1.11 / 1.21 | 108.53 / 109.55 | 3.07 / 2.89 | 5.26 / 4.52 | 2.81 / 2.55 | 4.10 / 3.28 | 3.43 / 4.23\* |
| mac 1440 | third | 127.49 / 133.14 | 1.24 / 1.17 | 108.25 / 108.23 | 3.04 / 2.90 | 4.42 / 4.29 | 2.70 / 2.22 | 3.13 / 3.07 | 3.91 / 3.19 |
| linux 720 | first | 150.47 / 148.43 | 6.40 / 5.11 | 187.43 / 179.46 | 5.54 / 3.49 | 8.83 / 5.69 | 4.34 / 2.90 | 4.70 / 3.48 | 7.79 / 7.52 |
| linux 720 | second | 145.87 / 146.76 | 6.26 / 5.47 | 186.75 / 176.03 | 5.49 / 3.50 | 8.95 / 6.41 | 4.33 / 2.83 | 4.73 / 3.17 | 7.67 / 7.12 |
| linux 1120 | first | 151.79 / 151.08 | 8.68 / 6.63 | 193.64 / 189.48 | 8.11 / 4.60 | 10.19 / 7.02 | 7.08 / 4.08 | 7.40 / 5.02 | 10.12 / 8.19 |
| linux 1120 | second | 149.75 / 148.61 | 8.15 / 6.32 | 200.04 / 189.41 | 8.04 / 4.50 | 10.30 / 8.21 | 7.13 / 4.29 | 7.75 / 4.86 | 10.25 / 7.97 |
| linux 1440 | first | 151.40 / 151.70 | 10.07 / 9.21 | 216.77 / 207.46 | 9.52 / 6.04 | 11.26 / 7.00 | 9.99 / 6.05 | 10.84 / 7.23 | 13.12 / 9.80 |
| linux 1440 | second | 151.11 / 152.66 | 10.00 / 9.67 | 225.93 / 203.16 | 9.42 / 6.13 | 11.67 / 7.54 | 9.79 / 6.17 | 11.47 / 6.97 | 12.72 / 9.52 |

## CPU profiles and limits

Run one additional 720×480 process per build and platform with
`-test.cpuprofile` and a fresh output path. Inspect with
`go tool pprof -top -cum`. These runs are separate from the timing table.

Linux sampled 420 ms on base and 350 ms on main. Of those totals,
`runtime.cgocall` accounted for 350 and 290 ms. The window frame callback
included 290 and 250 ms respectively. These counts overlap. They point to
native rendering work without identifying a driver operation or a specific
UI change. Mac profiles sampled only 220 and 250 ms, including 30 and
40 ms in PNG encoding outside the frame timer. Neither profile isolates
tail latency. The offscreen fixture includes pixel readback and omits
native input, open review panels, live inference and physical Linux GPU work.
