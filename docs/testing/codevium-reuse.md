# Measure prompt reuse on loopback

Use a trusted local server. Set `MODEL` to its served identifier and `PORT` to its numeric port.

```sh
FORGE_REPLAY_MODEL="$MODEL" FORGE_REPLAY_PORT="$PORT" \
  go test -v -count=1 ./internal/codevium -run '^TestWorkerReuse$'
```

The [worker measurement](../guides/codevium.md#measure-the-worker) uses a synthetic Go function.
The second request repeats the first. The third changes the intent before the source.
The replay calls no Codevium client or sandbox. It cannot measure proposal quality or acceptance.

## Local observation

On 2026-12-27, MTPLX served `mtplx-qwen4-35b-a3b-optimized-quality` on a 128 GiB ARM64 Mac.
The worker used temperature zero and a 2,048 token output limit.
One replay ran serially. Other server load was unknown.
The macOS `memory_pressure -Q` free percentage was 87% before and 54% after.
The experiment did not reset the server cache. The first result records a reported miss.

| Request | Input | Cached input | Output | Context µs | First token ms | Generation ms | Total ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| First | 806 | 0 | 74 | 224 | 920.0 | 649.6 | 1569.8 |
| Repeat | 806 | 806 | 74 | 63 | 35.9 | 809.8 | 845.7 |
| Changed intent | 807 | 0 | 7 | 221 | 603.0 | 10.5 | 615.1 |

All three streams completed. Standard usage supplied every token count.
Only the exact repeat reported cached input in this sample.
Output length differed on the control. Total times cannot isolate the effect of reuse.
The sample excludes independent acceptance and cannot justify a model or routing change.
