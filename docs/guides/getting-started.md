<!-- generated-by: gsd-doc-writer -->
# Getting Started

This guide takes a source checkout from build to a verified CLI, a provider
connection, and a first prompt. Forge supports macOS and Linux. Prompts can run
headlessly. The interactive connection picker is part of the desktop GUI.

## Prerequisites

- **Go >= 1.26.12.** The repository declares `go 1.26.12` in `go.mod`. Check with `go version`.
- **Git** and **GNU Make**.
- One model provider:
  - a hosted OpenAI-compatible provider and its API key, or
  - a local OpenAI-compatible server listening on loopback, such as Ollama.

`make build` compiles both the CLI and the Gio desktop application. The GUI's
native build dependencies are also required:

- **macOS:** Xcode is required for Gio builds.
- **Ubuntu 24.04:** install the same packages used by the repository's CI workflow:

  ```bash
  sudo apt-get update
  sudo apt-get install --no-install-recommends -y \
    gcc pkg-config libwayland-dev libx11-xcb-dev libxkbcommon-x11-dev \
    libgles2-mesa-dev libegl1-mesa-dev libffi-dev libvulkan-dev libxcursor-dev libxfixes-dev
  ```

If you only need the headless CLI and cannot install GUI dependencies, use
`make build-cli` instead of `make build`.

## Installation Steps

No Git remote is configured in this checkout. Substitute the repository URL
supplied by the project owner.

1. Clone and enter the repository:

   ```bash
   git clone <repository-url> GoPi
   cd GoPi
   ```

2. Download Go modules:

   ```bash
   go mod download
   ```

3. Build the CLI and GUI:

   ```bash
   make build
   ```

   The outputs are `dist/forge` and `dist/forge-app`.

4. Run the repository's isolated CLI smoke test:

   ```bash
   make smoke
   ```

   The smoke target rebuilds `dist/forge`.
   It runs its help command with temporary home and workspace directories.
   It checks that the expected usage text is present.

## First Run

Confirm that the CLI starts before configuring a provider:

```bash
./dist/forge version
```

A local development build reports output in the form `forge dev (commit unknown, date unknown)`. You can also verify that the current layered configuration parses successfully:

```bash
./dist/forge config validate
```

Configuration validation does not make a model request. It can succeed before a
provider is configured.

## Connect a Provider and Send the First Prompt

Choose either a hosted provider or a local loopback model. Do not combine the
hosted-provider key instructions with the local HTTP setup.

### Fast path: hosted OpenAI

Forge automatically creates an `openai` provider and `default` model profile when
`OPENAI_API_KEY` or `OPENAI_BASE_URL` is set and no provider is already
configured. Environment variables must be exported in the shell that launches
Forge. Forge does not read `.env` files.

1. Export the key:

   ```bash
   export OPENAI_API_KEY="your-api-key"
   ```

2. Validate the resulting configuration:

   ```bash
   ./dist/forge config validate
   ```

3. Send the first prompt:

   ```bash
   ./dist/forge prompt "Reply with exactly: Forge is ready"
   ```

Without `OPENAI_MODEL`, the automatic profile uses `gpt-4o-mini`. Override it by
exporting `OPENAI_MODEL` to a model ID available to the account.

For a persisted interactive connection instead, launch `./dist/forge`, enter
`/connect`, choose **OpenAI**, provide the key when prompted, and select a
model. `/connect` stores connection metadata in `~/.forge/connections.yaml` and
the secret in `~/.forge/secrets.yaml`. Both files use mode `0600` on Unix-like
systems. The secrets file is not encrypted.

### Local loopback path: Ollama

Forge's bundled Ollama provider targets `http://127.0.0.1:11434/v1` and requires
no API key. Install Ollama separately. Then make a model available and ensure
its service is running. The bundled provider offers `llama3.2` as a fallback
model choice:

```bash
ollama pull llama3.2
ollama serve
```

If the Ollama desktop application already runs the service, a separate
`ollama serve` process is unnecessary. In another terminal, send a prompt
through the local endpoint:

```bash
OPENAI_BASE_URL="http://127.0.0.1:11434/v1" \
OPENAI_MODEL="llama3.2" \
./dist/forge prompt "Reply with exactly: local Forge is ready"
```

The `OPENAI_*` names select Forge's generic OpenAI-compatible transport here.
The request remains on the loopback endpoint. Leave `OPENAI_API_KEY` unset for
this plain-HTTP local connection.

To connect through the GUI instead, launch `./dist/forge`, enter `/connect`, and
choose **Ollama**. Or choose **Discover local OpenAI APIs** and select the
`127.0.0.1` endpoint and model. Once connected, type a prompt in the composer.
Forge permits plain HTTP only for verified loopback endpoints without
credentials. Hosted providers must use HTTPS.

## Common Setup Issues

### The Go toolchain is too old

Run `go version` and confirm it is at least `go1.26.12`. Install or select a newer Go toolchain, then rerun `go mod download` and `make build`.

### Linux GUI compilation reports missing Wayland, EGL, GLES, or xkbcommon packages

Install the Ubuntu packages listed under [Prerequisites](#prerequisites), then rerun `make build`. For a headless-only setup, run `make build-cli` and use `prompt`, `run`, or `resume` commands.

### `missing api key` or no usable model is available

For a hosted provider, export its key in the same terminal that runs Forge. For the automatic OpenAI setup, use `OPENAI_API_KEY`. For the GUI's bundled xAI provider, use `XAI_API_KEY` or enter the key in `/connect`. Run `./dist/forge config effective` to inspect the merged configuration with secrets redacted.

### A local server is not found or refuses the request

Confirm that the server is running, that the selected model has been downloaded, and that its OpenAI-compatible API exposes `/v1/models`. For Ollama, use `http://127.0.0.1:11434/v1`. Do not attach a key or authorization header to a plain-HTTP loopback endpoint. Forge rejects credentials over HTTP.

### `configuration valid` includes project trust warnings

Warnings about ignored executable project agents do not mean the base configuration failed. Project-provided executable configuration is untrusted by default. Review [Configuration Overview](../configuration/overview.md) before enabling `security.trust_project_commands` in user-level configuration.

### Running `./dist/forge` fails on a headless machine

With no command, Forge opens the GUI and needs a desktop display. Use `./dist/forge prompt "..."` for a headless model request or `./dist/forge --help` to verify the CLI without opening a window.

## Next Steps

- Read [Configuration Overview](../configuration/overview.md) for YAML, environment variables, defaults, and provider security rules.
- Read the [CLI Reference](../reference/cli.md) for agents, workflows, sessions, and global flags.
- Read [Architecture](../architecture.md) to understand the runtime, configuration, tools, persistence, and UI boundaries.
- Use the root `Makefile` as the development and testing command reference: `make check`, `make test`, `make race`, and `make all` are the main quality targets.
