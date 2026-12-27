# Model Context Protocol

Forge exposes MCP through two fixed tools instead of injecting every remote
tool schema into every model request:

- `mcp.discover` lists configured servers or returns a bounded, filtered tool
  catalog from one server.
- `mcp.call` invokes one exact remote tool with JSON arguments.

Discovery scans at most 200 remote tools and returns at most 20 matches.
It applies a 64-KiB budget to the serialized tool summaries.
It omits any individual input schema over 16 KiB.
The final JSON can be slightly larger than 64 KiB because the enclosing object,
array separators, and other wrapper punctuation are added after summary
accounting.
An `mcp.call` result is bounded to 64 KiB.
Oversized content or structured results fail instead of being emitted
partially.

MCP is lazy. Forge does not connect to HTTP servers or start stdio processes at
runtime initialization. Each discover or call operation creates a session and
closes it before returning. This avoids permanent context and process overhead.
Servers that require state across separate calls are not supported.

## Configure Servers

Servers are named under `tools.mcp.servers`:

```yaml
tools:
  mcp:
    discover_limit: 8
    timeout: 30s
    servers:
      context7:
        transport: http
        url: https://mcp.context7.com/mcp
        headers:
          CONTEXT7_API_KEY: ${CONTEXT7_API_KEY}
      local-tools:
        transport: stdio
        command: [npx, -y, example-mcp-server]
        workdir: .
        env:
          API_KEY: ${LOCAL_MCP_API_KEY}
```

`http` accepts `url` and optional static `headers`. `stdio` accepts `command`,
optional `workdir`, and `env`. Main-config environment interpolation applies to
headers and environment values. OAuth, resources, prompts, sampling, automatic
server installation, and persistent MCP sessions are not supported.

## Use Ad Hoc

The stock `mcp` pack contributes a non-always skill, a dedicated agent, and the
`/mcp` command. Ordinary agents do not receive MCP tools.

```text
forge agent mcp --prompt "Use context7 to check the current API"
```

In the GUI, `/mcp <request>` selects the same focused agent. The agent first
uses narrow discovery when it does not already know the remote tool contract.

The stock `mcp` policy denies network access by default. Untrusted project
policies cannot retain network rules. Define a trusted user policy with the
same name, for example under `policies.mcp` in `~/.forge/config.yaml`, to allow
only required hosts:

```yaml
policies:
  mcp:
    tools:
      allow: [mcp.discover, mcp.call]
    filesystem:
      read: [workspace/**]
      write: []
    commands:
      deny: [sudo, mount, shutdown, reboot, ssh]
    network:
      default: deny
      allow: [mcp.context7.com]
    limits:
      runtime_seconds: 120
      memory_mb: 1024
      cpu: 2
```

Custom agents can opt in with `skills: [mcp]`. Their policy must allow both
MCP tools. They must name a sandbox because configured servers can use stdio.

## Workflows

A deterministic workflow can call a known MCP tool directly. No MCP schema is
then added to a model context:

```yaml
nodes:
  lookup:
    type: tool
    tool: mcp.call
    agent: mcp
    input:
      server: context7
      tool: resolve-library-id
      arguments:
        libraryName: gio
```

The tool result is JSON containing the MCP content blocks, structured content,
and `is_error` value.

## Security

HTTP connections check the initial host and every redirect against the selected
agent policy. Forge resolves every approved host before connecting.
It rejects any DNS answer that is private, loopback, link-local, multicast,
unspecified, or otherwise non-public.
It pins the approved addresses into the dialer to prevent DNS rebinding.
Explicit verified loopback endpoints are the only exception and must resolve
exclusively to loopback addresses.
Redirect destinations are resolved and pinned again.
Cross-origin redirects lose configured and authorization headers.
Static headers are never included in tool descriptions.

Stdio servers run through the selected agent sandbox. Command policy, workspace,
runtime, output, network, CPU, and memory settings are applied before launch.
Protocol stdout is streamed without logging. Stderr is bounded for diagnostics.
Closing a call terminates and reaps the process. Container-backed stdio servers
use a named temporary container so cancellation can force removal.

Configuring an MCP server trusts that server with the capabilities supplied by
its headers, environment, sandbox, and network policy. `mcp.call` authorizes the
configured server as a whole. Forge does not currently provide per-remote-tool
allow lists.
