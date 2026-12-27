# Concurrency

## Agent Runs

**Current behavior:** One agent run processes model turns sequentially. Model
stream events are consumed in order. Multiple tool calls execute concurrently,
bounded by `runtime.max_tool_parallelism`. Results are appended to conversation
history in provider response order.

## Workflow Runs

At each graph scheduling round, all ready nodes run through an `errgroup` with
`runtime.graph.max_parallel_nodes` as the limit, defaulting to `8`. The first
returned error cancels the group context. Already-running work must observe its
context to stop promptly.

The same context carries a whole-run execution budget through parallel and
nested nodes. `runtime.graph.max_node_executions` defaults to `256`.
`runtime.graph.timeout` defaults to `1h`. Exhausting either bound cancels the
run. A route cycle or stalled model call cannot run forever.

Each node receives a JSON-derived snapshot of state. Successful node output is
merged under a mutex. Object values merge recursively. Other values replace the
existing value. Agent and tool output is always stored under the node ID. A
JSON object found in textual output is also merged at top level.

A `parallel` node independently dispatches its named children under the same
parallel limit and merges their outputs. Those child nodes are dispatched
inside the parent. The outer graph scheduler does not mark them complete on
its own.

Parallel-node child outputs merge in declared child order. Ordinary ready nodes
dispatch concurrently from the same state snapshot. They then commit output,
routes, events, and checkpoints in sorted node-ID order. Workflows must still
prefer disjoint output keys.

When one ordinary ready node fails, successful siblings are still merged and
completion-checkpointed in deterministic node order. If the run context was
canceled, Forge gives those completion checkpoints a bounded detached context.
Resume skips successfully checkpointed siblings and retries unfinished nodes.
Execution and completion-checkpoint errors are joined. A failed checkpoint is
not hidden by a sibling execution failure.

Persisted workflows reject a `parallel` node containing `agent`, `tool`, or
`subgraph` children. Children dispatched inside that node are not independently
checkpointed. Structural `router` and `join` children are allowed.
Use ordinary concurrently ready nodes when effectful work must be recoverable.

**Limitation:** Checkpoints and external effects are not one transaction. A
process crash between an effect and its completion checkpoint can still replay
the node. Resume is at-least-recovery, not transactional exactly-once
execution.

## Shared Runtime State

Tool, model, agent, and sandbox registries use read/write locks. The event bus
uses a lock for subscriptions and an atomic process-wide sequence counter. The
connection store and in-memory store serialize access with mutexes.

Graph identity and session association are context-scoped. Nested graphs retain
session and parent-run identity. Each graph agent invocation receives a private
persisted child session. Independent ready agents can run concurrently without
sharing model history. Direct conversation mutations remain serialized by their
root-session lock.

## Events and Backpressure

Normal subscribers have a 256-event best-effort buffer. Drops are counted.
The persistence subscriber is reliable and applies backpressure. Shutdown
drains it before SQLite closes. Unsubscription cancels blocked reliable sends
without holding the subscription registry lock.

**Hardening contract:** Concurrency limits, cancellation, state isolation, and
deterministic conflict rules belong in Go. YAML can request graph structure and
limit values. YAML must not provide executable scheduling or locking logic.
