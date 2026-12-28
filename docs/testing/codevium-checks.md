# Compare isolated Go checks

With Docker and the pinned Go image available, run the offline comparison.

```sh
FORGE_GO_PLAN_TRIAL=1 go test -count=1 -v ./internal/codevium -run '^TestGoPlanTrial$'
```

The [fixture](../../internal/codevium/plan_trial_test.go) changes a private
function used through an exported wrapper. One regression affects the local
test. Another affects only the consumer. Both strategies always run the
required full check. The staged strategy first runs the same command on
`./calc`. Each command gets a separate copy and a fresh container.

One ARM64 Mac run used Go 1.26.12. Times include copying and container
startup. First feedback means a confirmed failure or the final clean result.
Order alternated across fixtures. Each cell represents one sample.

| Case | Full only, first and total | Staged first | Staged total |
|---|---|---|---|
| Package failure | 5.620 s | 5.179 s | 10.317 s |
| Consumer failure | 6.425 s | 11.551 s | 11.551 s |
| Clean | 5.835 s | 12.471 s | 12.471 s |

The package probe saved 441 ms on the local failure and missed the consumer
failure. It added at least 4.6 seconds overall on each fixture. Keep the full
gate and extract package feedback from that run. These samples do not predict
times for larger modules or other hosts.
