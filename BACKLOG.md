# Forge work

[GitHub Issues](https://github.com/gonz0w/GoPi/issues) own all work on Forge.
[Milestones](https://github.com/gonz0w/GoPi/milestones) define delivery order and exit conditions.
See [project policy](PROJECT.md) for selection and verification.

[Product boundaries](docs/codevium-console.md) guide issue selection.
[06 · Codevium console and workers](https://github.com/gonz0w/GoPi/milestone/12)
closed with [project access](https://github.com/gonz0w/GoPi/issues/31),
[worker proposals](https://github.com/gonz0w/GoPi/issues/32) and
[recovery evidence](https://github.com/gonz0w/GoPi/issues/33).

For [headless work (#8)](https://github.com/gonz0w/GoPi/issues/8),
[Forge #186](https://github.com/gonz0w/GoPi/issues/186) covers model routing and pool isolation.
[Codevium O01](https://github.com/gonz0w/codevium/issues/22) must verify
[pool independence](docs/codevium-console.md#independent-server-side-model-pools) across hosts.

Deferred milestones depend on Codevium contracts for
[v1.4 ship checks](https://github.com/gonz0w/GoPi/issues/8),
[v1.6 work lanes](https://github.com/gonz0w/GoPi/issues/10) and
[v1.7 source operations](https://github.com/gonz0w/GoPi/issues/11).

## Suite service reuse

Apply these boundaries when the corresponding deferred milestone opens. Preserve
existing client contracts and milestone order.

- [#10](https://github.com/gonz0w/GoPi/issues/10) Use Codevium as the authority for project scope, revisions and durable receipts. Forge projects authorized state and submits bounded proposals. Verify revoked access and stale revisions without introducing a second work queue.
- [#8](https://github.com/gonz0w/GoPi/issues/8) Recover interrupted work through Codevium receipts before resubmission. Keep ship checks advisory. Do not grant workers cloud, network or storage administration. Preserve the standalone preview.

## Optional MCP compatibility

During [work lanes](https://github.com/gonz0w/GoPi/issues/10), evaluate the
[MCP client path](docs/codevium-console.md#optional-mcp-client-path) against
a local fixture. Check discovery limits, changed schemas, oversized results
and revoked assignments. During [ship checks](https://github.com/gonz0w/GoPi/issues/8),
interrupt a lookup and recover the same receipt in a fresh session.
Confirm the direct workflow still works with MCP off. Keep remote authorization
and any effectful tools separately scoped. A2A remains deferred.
