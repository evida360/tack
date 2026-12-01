# Changelog

## Unreleased

The M1 scope (BLUEPRINT §1: a library usable in services) is complete; the `v0.1.0` tag waits for the owner.

### Added
- `tack.Agent`: the agent loop with parallel tool calls, retries with backoff, model fallbacks, budgets, structured output through a submit tool with corrective retries, hooks around model and tool calls, and an append-only transcript that keeps each provider's caching and reasoning exact (E04).
- `provider/openaichat`: OpenAI-compatible chat completions for OpenRouter, vLLM, llama.cpp and Ollama, with dialect quirks, reasoning replay, prompt caching, reported cost and OpenRouter web search (E02).
- `provider/anthropicmsg`: Anthropic Messages on `anthropic-sdk-go/v2`, with byte-exact thinking replay, error mapping and key redaction, auth tokens for OpenRouter and gateways, beta omission, server web search and fetch, and OpenRouter's reported cost (E03).
- `models`: a profile registry for capabilities and pricing per wire and model, with `Registry.Profiles` (E01, CCR-03).
- Tool schemas from Go types and validation of every tool input against the exact schema the model saw (E05).
- Sessions with a file store and a memory store, resume, and threshold compaction with a summary (E06).
- Skills loaded from Markdown with front matter (E07).
- `llm/providertest`: the 27-case provider conformance suite, with cassettes for eight endpoint families; `llamacpp-qwen`, `llamacpp-messages` and `openrouter-gemini` are partly recorded live (E01, E02, E03).
- The `tack` CLI: `doctor`, `run`, `chat`, `eval` (suite v1, 20 scenarios, worst of three, cost cap, JSON and Markdown reports) and `models`, with Persian and English output (E08).
- `examples/runner-seam` and `examples/callback-seam`: the two host integration shapes (E08).

### Measured (live, 2026-11-29)
- `tack eval` suite v1, worst of 3: Claude Sonnet 5.5 95%, Gemini 3.8 Flash 85%, self-hosted Qwen 3.8 27B 75%; structured output 100% on Claude and Gemini.

### Known limitations
- Five cassette families are hand-written: vllm-qwen, ollama-qwen, ollama-messages, openrouter-claude and openrouter-anthropic-sonnet55.
- llamacpp-qwen, llamacpp-messages and openrouter-gemini are partly recorded live.
- Three openrouter-gemini C.12 cases are unresolved.
- The `v0.1.0` tag is not created yet.
