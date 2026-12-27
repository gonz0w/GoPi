Drop YAML provider plugins here or in ~/.forge/providers/.

See internal/connect/bundled/ for the built-in examples (openai, mtplx, xai, grok-cli, ollama, custom).
A plugin is a YAML file with id, protocol, base_url, auth methods, and optional default models.
Auth types: api_key, env, file_token, command.
Protocols include openai (OpenAI-compatible /v1) and mtplx.
MTPLX cache, MTP, speculation, and quantization tuning is server-side; see docs/operations/mtplx-tuning.md.
