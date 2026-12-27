# Workflow Specification

A workflow is a YAML graph consumed by `internal/graph`.

```yaml
name: example
state:
  task:
    type: string
nodes:
  work:
    type: agent
    agent: default
    prompt: "{{state.task}}"
    output:
      name: work_result
      repair_attempts: 1
      schema:
        type: object
        additionalProperties: false
        required: [result]
        properties:
          result:
            type: string
edges:
  - from: START
    to: work
  - from: work
    to: END
```

See [workflow-v1.schema.yaml](../schemas/workflow-v1.schema.yaml).

## Top-Level Keys

- `name`: graph name used in events.
- `state`: named declarations with `type` and optional `default`.
- `nodes`: map from node ID to node specification.
- `edges`: unconditional directed edges using reserved `START` and `END` IDs.
- `routes`: conditional outgoing routes keyed by router node ID.

State declarations validate defaults and initial input for `string`, `boolean`,
`number`, `integer`, `object`, `array`, and `any`.

## Nodes

Supported types are:

- `agent`: runs `agent` with a rendered `prompt`.
- `tool`: calls `tool` with rendered `input`. Optional `agent` selects the
  operational role and policy. Without it, direct graph tools preserve human
  identity when present.
- `router`: evaluates routes and emits no state itself.
- `join`: emits no state. Ordinary readiness requires all live predecessors.
- `parallel`: dispatches node IDs in `nodes` concurrently and merges outputs.
- `subgraph`: loads `graph`, overlays rendered `input`, and stores child state
  under the parent node ID.

When `type` is empty, an `agent`, `tool`, or router can be inferred from populated
fields or routes. Explicit types are recommended. Node `timeout` uses Go duration
syntax and bounds execution of that node.

Agent nodes can declare `output.name`, `output.schema`, and zero to two
`output.repair_attempts`. Forge sends the schema through the provider-native
structured-output request. It requires the response to be exactly one JSON value.
It validates the supported JSON Schema constraints before merging it. A repair
attempt receives the validation error and prior response but no tools. It
cannot repeat agent side effects merely to correct the envelope.

Prompt and string input rendering replaces exact `{{state.path}}` references
for keys present in state. Rendering recursively visits maps and arrays. An exact
whole-value placeholder preserves object, array, boolean, and numeric types.
Placeholders embedded in larger strings render as text. There is no
general-purpose template language.

## Routing

Routes are checked in order. The first true `when` route wins. Otherwise the
remembered `otherwise` destination is used. Expressions support truthiness and
`==`, `!=`, `<`, `>`, `<=`, and `>=` between `state.path` and string, quoted
string, boolean, or numeric literals. There are no logical operators or
parentheses.

Use either form:

```yaml
routes:
  decision:
    - when: state.approved == true
      to: END
    - otherwise:
        to: revise
```

An `otherwise` value merely marks the route as fallback. A sibling `to` is also
accepted.

## State and Completion

Agent/tool text is stored at `state.<node-id>`. Agent nodes with `output` merge
only an exact schema-valid JSON object. Legacy agent nodes and tool nodes merge a
JSON object found in their text. Objects merge recursively. Scalars replace.

Ready graph nodes run in parallel up to the configured limit. See
[Concurrency](../concurrency.md) for collision and checkpoint semantics.

## Discovery and Resume

Workflow names resolve from loaded packs and workspace `workflows` or
`.forge/workflows` candidates. Direct relative and absolute paths are also
attempted. Resume reloads the recorded graph path and latest checkpoint.
Graph agent nodes create private child sessions while preserving their parent
graph run relationship. Resume creates a new child invocation for an incomplete
agent node but retains the original graph operational identity. After saving its
final run record, a successful workflow invocation deletes only child sessions
created during that invocation. Children retained by earlier failed or
interrupted invocations remain.

Parsing validates node and route references, supported types, required
type-specific fields, timeout syntax, parallel children, duplicate fallback
routes, and declared state defaults. Reachability, cycles, route exhaustiveness,
and legacy dynamically merged output types are not validated. External effects
can repeat after failure and resume.

**Hardening contract:** Validate graph structure before execution, reject
reserved-ID collisions, require deterministic parallel writes, and preserve
depth, cancellation, policy, and checkpoint invariants in Go.
