# Source log (accessed 2026-11-28 unless noted)
S-01 | Claude Code changelog | https://code.claude.com/docs/en/changelog | release cadence (2.1.3xx, near-daily), fast mode on Vertex (Nov 10)
S-03 | Terminal Trove — Charm Crush | https://terminaltrove.com/ai-coding-agents/charm-cli/ | Go coding agent; license reported inconsistently (FSL-1.1-MIT vs GPL)
S-04 | Terminal Trove — Zero (gitlawb) | https://terminaltrove.com/ai-coding-agents/gitlawb-zero/ | Go agent, MIT, released 2026-05-28, 25+ providers
S-05 | Terminal Trove — Keen Code | https://terminaltrove.com/ai-coding-agents/keen-code/ | Go agent, MIT, first release 2026-02-16, lean tool set
S-06 | The Register 2026-02-20 | https://www.theregister.com/2026/02/20/anthropic_clarifies_ban_third_party_claude_access | subscription OAuth banned for third-party harnesses
S-07 | VentureBeat | https://venturebeat.com/technology/anthropic-cracks-down-on-unauthorized-claude-usage-by-third-party-harnesses | same; API is supported path
S-08 | SSD Nodes (fa) — Claude API from Iran | https://www.ssdnodes.com/learn/lang/fa/claude-api-from-iran-what-works | Iran not on Anthropic supported list (checked 2026-09-30); AvalAI Anthropic-compatible base URL
S-09 | ACP TypeScript SDK | https://github.com/agentclientprotocol/typescript-sdk | npm @agentclientprotocol/sdk, Zod-validated
S-10 | coder/acp-go-sdk | https://github.com/coder/acp-go-sdk | community Go SDK, v0.12.2
S-11 | ACP llms-full | https://agentclientprotocol.com/llms-full.txt | JSON-RPC 2.0; v2 first draft 2026-07-20
S-12 | charmbracelet/fantasy | https://github.com/charmbracelet/fantasy | Go multi-provider agent lib powering Crush; README says preview, API may change
S-13 | Google Dev Blog — ADK Go 2.0 | https://developers.googleblog.com/announcing-adk-go-20 | 2026-06-30; google.golang.org/adk/v2; graph workflows, HITL
S-14 | google/adk-go releases | https://github.com/google/adk-go/releases | authoritative versions
S-15 | cloudwego/eino | https://github.com/cloudwego/eino | Go LLM framework; ADK since v0.5.0 (2025-09-10); v0.8.x in 2026
S-16 | pkg.go.dev docker/cagent v1.25.0 | https://pkg.go.dev/github.com/docker/cagent@v1.25.0 | Apache-2.0, 2026-02-24; YAML agents, MCP
S-17 | Docker Agent docs | https://docs.docker.com/ai/docker-agent/getting-started/introduction.md | multi-agent runtime, YAML/HCL
S-18 | OpenRouter — Claude Code integration (Anthropic Skin) | https://openrouter.ai/docs/guides/coding-agents/claude-code-integration | Anthropic-Messages-compatible endpoint, base URL https://openrouter.ai/api (no /v1), key in ANTHROPIC_AUTH_TOKEN
S-19 | OpenRouter — Prompt caching | https://openrouter.ai/docs/features/prompt-caching | cache_control breakpoints for Anthropic/Google; usage.cached_tokens / cache_write_tokens
S-20 | OpenRouter — Chat completion API reference | https://openrouter.ai/docs/api/api-reference/chat/send-chat-completion-request | tools, tool_choice, reasoning parameter
S-21 | vLLM PR #22627 (/v1/messages) | https://github.com/vllm-project/vllm/pull/22627 | Anthropic Messages endpoint merged 2025-10-22; reuses OpenAI tool-call parsers
S-22 | vLLM docs — Anthropic serving | https://docs.vllm.ai/en/stable/api/vllm/entrypoints/anthropic/serving/ | converts Anthropic requests to OpenAI chat internally
S-23 | Ollama — Anthropic compatibility | https://docs.ollama.com/api/anthropic-compatibility | /v1/messages since v0.14.0 (Jan 2026); tool use; count_tokens and tool_choice unsupported (mirror, verify)
S-24 | HF blog — llama.cpp Anthropic Messages API | https://huggingface.co/blog/ggml-org/anthropic-messages-api-in-llamacpp | llama-server /v1/messages; tool use needs --jinja; PR #17570 merged 2025-11-28
S-25 | Claude Code docs: tools-reference, permissions, permission-modes, hooks, sub-agents, skills, memory, checkpointing, mcp, how-claude-code-works | https://code.claude.com/docs/en/tools-reference.md (+ sibling pages) | feature inventory for the parity matrix
S-26 | Claude Agent SDK TypeScript reference | https://code.claude.com/docs/en/agent-sdk/typescript | query() options, message types, canUseTool, tool()/createSdkMcpServer
S-27 | Go 1.27 release notes | https://go.dev/doc/go1.27 | Go 1.27 released 2026-08-19 (blog https://go.dev/blog/go1.27): generic methods, encoding/json/v2 GA, goroutine-leak profile; 1.28 expected Feb 2027
S-28 | Claude API migration guide 2026-10-21 | https://platform.claude.com/docs/en/api/migration-2026-10-21.md | Go SDK v2.0.0, module github.com/anthropics/anthropic-sdk-go/v2
S-29 | anthropic-sdk-go releases | https://github.com/anthropics/anthropic-sdk-go/releases | authoritative tags (snapshot showed v1.66.0; v2.0.0 per S-28, 2026-10-21, Go >= 1.25)
S-30 | openai-go (official) | https://github.com/openai/openai-go | module github.com/openai/openai-go/v3; >= v3.74.0; newer releases need Go 1.26 (https://developers.openai.com/api/reference/go)
S-31 | MCP go-sdk releases | https://github.com/modelcontextprotocol/go-sdk/releases | v1.7.0 supports MCP 2026-07-28 (+2025-11-25, 2025-06-18, 2025-03-26, 2024-11-05); vulns GO-2026-4569 (v1.3.0), GO-2026-4770 (v1.4.0)
S-32 | golangci-lint changelog | https://golangci-lint.run/docs/product/changelog/ | v2 line; v2.15.0 reported 2026-10-16 (GitLab MR https://gitlab.com/gitlab-org/api/client-go/-/merge_requests/3152) — verify at build
S-33 | Codex App Server docs | https://developers.openai.com/codex/app-server | JSON-RPC 2.0 (no jsonrpc header), stdio JSONL default, WebSocket experimental, typed items with lifecycle, approval requests server->client, schema export
S-34 | OpenAI — Unlocking the Codex harness | https://openai.com/index/unlocking-the-codex-harness | app-server as the harness integration surface
S-35 | OpenRouter — Reasoning tokens guide | https://openrouter.ai/docs/guides/best-practices/reasoning-tokens | reasoning_details array; consecutive reasoning blocks must be passed back unchanged; reasoning param (effort / max_tokens)
S-36 | OpenRouter Vercel AI SDK provider docs | https://docsearch.algolia.com/mcp/docs/repo/openrouterteam/ai-sdk-provider | reasoning_details attached to first parallel tool call; usage {include:true} returns cost
S-37 | OpenRouter Terms of Service | https://openrouter.ai/terms | no Iran-specific clause found; bans illegal use and circumvention (VPN/proxy) for Restricted Models; model terms apply per model
S-38 | Agent Skills specification | https://agentskills.io/specification.md | SKILL.md + YAML frontmatter (name 1-64 lowercase/digits/hyphens, description required; license, compatibility, metadata, allowed-tools experimental); optional scripts/ references/ assets/; repo https://github.com/agentskills/agentskills
S-39 | OWASP Top 10 for Agentic Applications for 2026 | https://genai.owasp.org/resource/owasp-top-10-for-agentic-applications-for-2026/ | released 2025-12-09; ASI01 Agent Goal Hijack ... ASI10
S-40 | OpenRouter — The Open Weight Models that Matter: June 2026 | https://openrouter.ai/blog/insights/the-open-weight-models-that-matter-june-2026/ | open-weight landscape (GLM-5.x, Kimi K2.6/K3, DeepSeek V4, Qwen 3.x) — leads only, vendor claims
S-41 | Go issues — proxy.golang.org 403 for Iranian IPs | https://go.dev/issue/55907 (also https://golang.org/issue/62448, https://golang.org/issue/43852) | historical 2021-2023 reports; current status unknown
S-42 | OWASP Top 10 for Agentic Applications 2026 (list page) | https://genai.owasp.org/top-10-for-agentic-applications-2026/ | ASI01 Agent Goal Hijack, ASI02 Tool Misuse and Exploitation, ASI03 Identity and Privilege Abuse, ASI04 Agentic Supply Chain Vulnerabilities, ASI05 Unexpected Code Execution, ASI06 Memory & Context Poisoning, ASI07 Insecure Inter-Agent Communication, ASI08 Cascading Failures, ASI09 Human-Agent Trust Exploitation, ASI10 Rogue Agents
S-43 | OWASP Top 10 for LLM Applications 2025 | https://genai.owasp.org/llm-top-10/ | LLM01 Prompt Injection … LLM06 Excessive Agency … LLM10 Unbounded Consumption
S-44 | OpenRouter — Structured outputs | https://openrouter.ai/docs/guides/features/structured-outputs.md | response_format json_schema {name, strict, schema}; per-endpoint support (supported_parameters=structured_outputs); require_parameters routing; error if unsupported
S-45 | OpenRouter — Usage accounting | https://openrouter.ai/docs/cookbook/administration/usage-accounting.md | automatic usage incl. cost, cached_tokens, cache_write_tokens, reasoning_tokens; usage:{include:true} deprecated
S-46 | OpenRouter — Tool calling | https://openrouter.ai/docs/guides/features/tool-calling.md | parallel_tool_calls; tool_choice auto/none/forced; tools must be sent on every request; standardized interface across providers
S-47 | Google Open Source Blog — A JSON Schema package for Go | https://opensource.googleblog.com/2026/01/a-json-schema-package-for-go.html | github.com/google/jsonschema-go: construction, validation, inference from Go types; used by MCP Go SDK
S-48 | santhosh-tekuri/jsonschema | https://github.com/santhosh-tekuri/jsonschema | v6.0.x validator, drafts 2020-12 … draft-4 (draft coverage claims vary)
S-49 | uber-go/goleak | https://pkg.go.dev/go.uber.org/goleak | v1.3.0 (2023-10-24) latest
S-50 | dnaeon/go-vcr | https://github.com/dnaeon/go-vcr | v4 (gopkg.in/dnaeon/go-vcr.v4), 4.0.6/4.0.7 in 2026 — verify tag
S-51 | go-gremlins/gremlins | https://github.com/go-gremlins/gremlins | Go mutation testing, 0.x, slow on big modules; maintenance unclear
S-52 | mvdan/sh changelog | https://github.com/mvdan/sh/releases | v3.13.1 (2026-03-09); syntax package parses shell into AST
S-53 | Crush license commit (#318) | https://git.secluded.site/crush/commit/2562b0dc79221a85c5e637d0a003a2b3ba656644 | Crush = FSL-1.1-MIT (non-compete, MIT after 2 years); fantasy license not confirmed
S-54 | Anthropic claude-api skill reference (bundled with Claude Code 2.1.331; model table cached 2026-11-03): go/claude-api/README.md, streaming.md, tool-use.md, shared/models.md, shared/prompt-caching.md, shared/tool-use-concepts.md, shared/agent-design.md, shared/model-migration.md | https://platform.claude.com/docs/en/cli-sdks-libraries/sdks/go.md (live counterpart) | Go SDK v2 API (Messages.New, ToParam, ThinkingConfigAdaptiveParam, CacheControl, Beta ContextManagement/compaction, toolrunner); preserved thinking + history-editing check (accounts created >= 2026-08-31 enforced; append-only replacements; thinking-binding-controls-2026-08-01; drop_block); sampling params 400 on API 2026-10-21; forced tool_choice 400 on Opus 5.5/Sonnet 5.5/Fable 5.2; refusal stop_reason + fallbacks beta; mid-conversation role:system messages; model prices, context and output limits, minimum cacheable prefix (512 on Claude 5.x), mid-conversation system messages (Opus 5.5, Fable 5.2, Sonnet 5.5, Haiku 5.5), strict tool support, forced tool_choice 400s, Go streaming (NewStreaming, Accumulate)
S-55 | Claude docs — refusals and fallback | https://platform.claude.com/docs/en/build-with-claude/refusals-and-fallback | refusal billing and fallback semantics
S-56 | openai-go README (request/response extras) | https://github.com/openai/openai-go | option.WithJSONSet for extra request fields; JSON.ExtraFields()/RawJSON() for unknown response fields
S-57 | OpenTelemetry GenAI agent spans | https://opentelemetry.io/docs/specs/semconv/gen-ai/gen-ai-agent-spans/ | gen_ai.* conventions still Development; moved to semantic-conventions-genai repo (v1.42.0, 2026-06-12)
S-58 | go-arch-lint | https://github.com/fe3dback/go-arch-lint | component/dependency rules in .go-arch-lint.yml; v1.14.0 tag; needs Go >= 1.25 from source
S-59 | Exa pricing | https://exa.ai/docs/reference/pricing | search with contents $7/1k (10 results) per 2026-03-03 changelog; pricing page shows "from $4/1k" — verify
S-60 | agentsdk-go (cexll / stellarlinkco) | https://github.com/cexll/agentsdk-go | MIT; Claude-Code-style runtime in Go (hooks, MCP, sandbox, skills, subagents, auto compact, middleware); Anthropic + OpenAI-compatible adapters; v1.2.1 latest; 162 stars
S-61 | Eino v0.9 migration notes | https://www.cloudwego.io/docs/eino/release_notes_and_migration/eino_v0.9._agentic-runtime/eino_v0.9_migration_notes/ | AgenticMessage path, DeferredTools/ToolSearch, retry config, middleware AfterAgent; breaking changes from v0.8
S-62 | Eino ADK overview | https://cloudwego.io/docs/eino/core_modules/eino_adk/agent_preview | ChatModelAgent, workflow agents, Runner, AgentAsTool, middleware (FileSystem, Skill, Summarization, ToolSearch, PlanTask…), checkpoint/interrupt
S-63 | eino-ext model components | https://github.com/cloudwego/eino-ext | Apache-2.0; claude, openai, openrouter, ollama, deepseek, qwen, gemini… ; claude component thinking config + ResponseFormat
S-64 | ADK docs — Anthropic models | https://adk.dev/agents/models/anthropic/ | ADK Go v2.7.0 anthropicmodel (experimental); OpenAI model package experimental since v2.1.0 (https://adk.dev/agents/models/openai/)
S-65 | GitHub Docs — About billing for GitHub Actions | https://docs.github.com/en/billing/managing-billing-for-your-products/about-billing-for-github-actions | Free org: $12/month included compute; Linux 2-core $0.006/min; macOS $0.062/min
S-66 | pkg.go.dev google/jsonschema-go/jsonschema | https://pkg.go.dev/github.com/google/jsonschema-go/jsonschema | v0.4.3 (2026-04-17); For[T](*ForOptions); (*Schema).Resolve(*ResolveOptions) (*Resolved, error); (*Resolved).Validate(any) error; drafts 2020-12 and 07; tags json + jsonschema description
S-67 | yaml/go-yaml (YAML org) | https://github.com/yaml/go-yaml | go.yaml.in/yaml/v4 stable; v3 frozen; Apache-2.0
S-68 | zapslog | https://pkg.go.dev/go.uber.org/zap/exp/zapslog | slog.New(zapslog.NewHandler(logger.Core()))
S-69 | actions/setup-go | https://github.com/actions/setup-go | v7; go-version-file: go.mod supported
S-70 | golangci-lint-action | https://github.com/golangci/golangci-lint-action | v9 (node24); install-mode binary default
S-71 | golangci-lint local install docs | https://golangci-lint.run/docs/welcome/install/local/ | binary install recommended; go install / go tool not recommended
S-72 | golangci-lint releases | https://github.com/golangci/golangci-lint/releases | v2.15.0 latest (2026-10-16)
S-73 | govulncheck versions | https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck?tab=versions | v1.10.0 (2026-11-17)
S-74 | gitleaks releases | https://github.com/gitleaks/gitleaks/releases | v8.30.1 (2026-03-21)
S-75 | html-to-markdown v2 | https://github.com/JohannesKaufmann/html-to-markdown | htmltomarkdown.ConvertString(input) (string, error); MIT
S-76 | doublestar v4 | https://github.com/bmatcuk/doublestar | github.com/bmatcuk/doublestar/v4; MIT
S-77 | openai-go examples (streaming, accumulator, tool calling) | https://github.com/openai/openai-go/tree/main/examples | Chat.Completions.NewStreaming; ChatCompletionAccumulator; README pins v3.108.0, Go 1.26+
S-78 | MCP go-sdk client docs + pkg.go.dev | https://github.com/modelcontextprotocol/go-sdk/blob/main/docs/client.md | mcp.NewClient(&mcp.Implementation{…}, nil); client.Connect(ctx, &mcp.CommandTransport{Command: exec.Command(…)}, nil); ClientSession.Tools / CallTool(&mcp.CallToolParams{Name, Arguments}); CallToolResult{Content, StructuredContent, IsError}; pkg page shows v1.8.0
S-79 | go-yaml/yaml (archived) | https://github.com/go-yaml/yaml | archived 2025-04-01, unmaintained
S-80 | Claude Code docs — Sandboxing | https://code.claude.com/docs/en/sandboxing | Bash sandbox uses Seatbelt on macOS and bubblewrap on Linux/WSL2; writes default to the working directory; network through a proxy with per-domain approval; Ubuntu 24.04+ AppArmor blocks bubblewrap user namespaces by default; falls back to unsandboxed unless failIfUnavailable
S-81 | anthropic-experimental/sandbox-runtime (GitHub) | https://github.com/anthropic-experimental/sandbox-runtime | macOS: sandbox-exec with dynamically generated Seatbelt profiles; Linux: bubblewrap with network namespace isolation; socat relay for the proxy
S-82 | bwrap(1) manual page (Arch Linux) | https://man.archlinux.org/man/bwrap.1 | --ro-bind, --bind, --dev, --proc, --unshare-net, --unshare-pid, --die-with-parent, --new-session, --chdir
S-83 | Ubuntu Discourse — Understanding AppArmor user namespace restriction | https://discourse.ubuntu.com/t/understanding-apparmor-user-namespace-restriction/58007 | Ubuntu 23.10/24.04 restrict unprivileged user namespaces through AppArmor; affects bubblewrap; sysctl kernel.apparmor_restrict_unprivileged_userns
S-84 | Anthropic Engineering — Claude Code sandboxing | https://www.anthropic.com/engineering/claude-code-sandboxing | sandboxing reduced permission prompts by 84% in internal usage; filesystem and network isolation together
