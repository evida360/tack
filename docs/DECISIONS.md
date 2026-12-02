# DECISIONS — tack

> The single place to look for *why*. DR-01…DR-24 are copied from `docs/BLUEPRINT.md` §4.2 as approved on 2026-11-28.
> New decisions are appended by the coordinator only (BLUEPRINT §18.1), newest last, with the same fields: Status, Drivers, Context, Decision, Alternatives, Consequences, Compliance, Reversibility.
> A decision changed later keeps its number; the old text is kept under a "Superseded" note with the date and the amendment ID.

## DR-01 — Go ≥ 1.26 as the language, tested on 1.26.x and 1.27.x
**Status** Accepted — 2026-11-28 · **Drivers** AD-4, AD-6
**Context** The owner asked for Go [STATED]. Both target hosts pin `go 1.26.0` with `toolchain go1.26.11` [OBSERVED]. Go 1.27 was released on 2026-08-19 [VERIFIED — S-27, 2026-11-28].
**Options** (a) `go 1.26.0`; (b) `go 1.27.0` to use generic methods and `encoding/json/v2`.
**Decision** (a). The go.mod declares `go 1.26.0`. CI runs on 1.26.x and 1.27.x. Language features newer than 1.26 are banned.
**Consequences** Hosts can adopt tack without a toolchain bump. Cost: no generic methods and no json/v2 until hosts move to 1.27.
**Compliance** CI matrix job `test-go1.26`; `go.mod` line checked by `internal/archtest.TestGoDirective`.
**Reversibility** Cheap.

## DR-02 — One Go module: an in-process library plus a CLI
**Status** Accepted — 2026-11-28 · **Drivers** AD-1, AD-4, AD-6
**Context** The hosts call the agent inside request handlers and Temporal activities [OBSERVED]. The POCs paid for a subprocess per run.
**Options** (a) In-process library + CLI in one module; (b) sidecar daemon with a JSON-RPC protocol; (c) TypeScript library.
**Decision** (a). Scoring in §12.1.
**Consequences** No IPC, no second deploy unit, native cancellation through `context.Context`. Cost: a tool panic could crash the host, so the loop recovers panics in tool and hook calls. A non-Go host needs a future protocol layer (Parking lot).
**Compliance** `internal/archtest.TestNoProcessBoundaryInCore` (no `os/exec` outside `tools/coding`, `hook/command`, `sandbox`, `mcpclient`).
**Reversibility** Medium.

## DR-03 — Two wire protocols: Anthropic Messages and OpenAI Chat Completions
**Status** Accepted — 2026-11-28 · **Drivers** AD-2
**Context** The owner wants Anthropic- and OpenAI-compatible models, especially through OpenRouter and self-hosted servers [STATED]. OpenRouter, vLLM, llama.cpp and Ollama expose both protocols [VERIFIED — S-18, S-21, S-23, S-24, 2026-11-28].
**Options** (a) both; (b) OpenAI-compatible only, reaching Claude through OpenRouter; (c) add the OpenAI Responses API.
**Decision** (a). The Responses API is out of scope for v1.
**Consequences** Claude features (thinking replay, explicit caching, effort, refusals, server tools) work at full fidelity through the Anthropic path. Cost: two adapters to maintain. Responses-only OpenAI features (encrypted reasoning items) are unavailable until a third adapter.
**Compliance** Provider conformance suite `llm/providertest` must pass for both adapters (E02-S05, E03-S05).
**Reversibility** Cheap to add a third adapter.

## DR-04 — Anthropic adapter on the official Go SDK; OpenAI-compatible adapter on our own HTTP/SSE client
**Status** Accepted — 2026-11-28 · **Drivers** AD-2, AD-1, AD-4
**Context** `anthropic-sdk-go` v2 is the official, current SDK [VERIFIED — S-28, 2026-11-28]. Thinking signatures, cache control and betas need exact wire fidelity. OpenAI-compatible servers need extension fields in nested positions (`cache_control` on content parts, `reasoning_details` on assistant messages, OpenRouter routing, `openrouter:web_search` tool objects) and tolerance for quirks (HTTP 200 error bodies, SSE comments, HTTP/2 resets) [OBSERVED — evida-desk providers/openai.go].
**Options** (a) SDK for Anthropic + own client for OpenAI-compatible; (b) official SDKs for both (`openai-go/v3`); (c) Charm `fantasy`.
**Decision** (a). The SDK's own retries are disabled (`option.WithMaxRetries(0)`); the loop owns retries (DR-07).
**Consequences** Full control of the OpenAI-compatible wire. Cost: about 600 lines of wire structs and SSE parsing that we own. The runner-up `openai-go/v3` would have bought typed requests and automatic tracking of new OpenAI parameters. `fantasy` would have bought ready provider breadth but is a preview API.
**Compliance** `internal/archtest.TestSDKImportsConfined`: `github.com/anthropics/anthropic-sdk-go` only in `provider/anthropicmsg`; `github.com/openai/openai-go` imported nowhere.
**Reversibility** Medium.

## DR-05 — Append-only transcript with frozen segments
**Status** Accepted — 2026-11-28 · **Drivers** AD-2, AD-5, AD-1
**Context** Claude 5.x thinking blocks are bound to the exact prefix (system, tools, earlier messages). Editing history invalidates them and returns 400 on accounts created on or after 2026-08-31 [VERIFIED — S-54, 2026-11-28]. OpenRouter requires `reasoning_details` to be replayed unchanged [VERIFIED — S-35, 2026-11-28]. Prefix caching rewards the same discipline.
**Options** (a) append-only segments; (b) truncate and rewrite history like the current Evida loops.
**Decision** (a):
- A session is a sequence of entries. A segment freezes the system prompt and the tool names.
- Reminders and hook context are appended, never inserted.
- Compaction opens a new segment that starts from a summary.
- Reasoning and provider blocks are replayed byte-for-byte to the same provider and model and dropped for others.
- Consecutive same-role messages are merged deterministically by adapters.

**Consequences** Thinking stays valid and cache hit rates go up. Cost: a system-prompt change mid-session forces a compaction (segment reason `system_changed`).
**Compliance** Property test `internal/loop.TestRequestsAreAppendOnly`: within one segment, every request's message list is a prefix-extension of the previous request's list, byte for byte.
**Reversibility** One-way once stores hold data (entry format is a public contract).

## DR-06 — Structured output through a submit tool
**Status** Accepted — 2026-11-28 · **Drivers** AD-3, AD-2
**Context** Forced `tool_choice` returns 400 on Claude Opus 5.5, Sonnet 5.5 and Fable 5.2 [VERIFIED — S-54, 2026-11-28]. `response_format` support varies per OpenRouter endpoint [VERIFIED — S-44, 2026-11-28]. Both Evida backends already use a submit tool with one corrective reminder [OBSERVED].
**Options** (a) submit tool with schema validation and corrective retries; (b) provider-native JSON-schema output.
**Decision** (a). Tool name `submit_result` (configurable). Up to `OutputRetries` (default 2) corrective turns. Failure code `agent_output_invalid`.
**Consequences** Works on every provider with tools. Cost: one extra tool definition and occasionally an extra turn. The runner-up (b) would have bought token-level enforcement on supporting endpoints.
**Compliance** Tests `internal/loop.TestSubmit*` (E04-S04).
**Reversibility** Cheap.

## DR-07 — Retries and fallbacks live in the loop, not in SDKs
**Status** Accepted — 2026-11-28 · **Drivers** AD-1, AD-3
**Context** The Evida loops retry once without backoff [OBSERVED]. SDK retries would be invisible to events and double up with ours.
**Decision**
- A call is retried only when it failed before any stream event was delivered (`llm.Error.Retryable()`).
- Defaults: 3 attempts in total. Delay = random in [0, min(MaxDelay, BaseDelay·2^(attempt-1))], with BaseDelay 1 s and MaxDelay 30 s. A provider's `Retry-After` hint wins when it is larger.
- Each retry emits an `EventRetry`.
- Configured fallbacks are tried on refusal (`OnRefusal`) or after exhausted retries (`OnUnavailable`). Reasoning blocks are dropped when the provider or model changes.

**Consequences** Predictable, observable recovery. Cost: a stream cut after partial output fails the run (`agent_unavailable`) instead of duplicating text in the host UI.
**Compliance** Tests `internal/loop.TestRetry*`, `TestFallback*` (E04-S07).
**Reversibility** Cheap.

## DR-08 — JSON Schema via `github.com/google/jsonschema-go`
**Status** Accepted — 2026-11-28 · **Drivers** AD-3, AD-4
**Context** Tool inputs must be validated against exactly the schema the model saw. The package infers schemas from Go types, resolves them and validates draft 2020-12 and draft-07; the official MCP Go SDK uses it [VERIFIED — S-47, S-66, 2026-11-28].
**Options** (a) google/jsonschema-go; (b) santhosh-tekuri/jsonschema v6 (validation only) [VERIFIED — S-48, 2026-11-28].
**Decision** (a). Only package `schema` imports it.
**Consequences** One library for inference and validation, shared with the MCP SDK. Cost: v0.x API. The runner-up (b) would have bought more drafts.
**Compliance** `internal/archtest.TestSDKImportsConfined`.
**Reversibility** Cheap (one package).

## DR-09 — YAML front matter via `go.yaml.in/yaml/v4`
**Status** Accepted — 2026-11-28 · **Drivers** AD-8
**Context** `gopkg.in/yaml.v3` was archived on 2025-04-01. The YAML organisation maintains `go.yaml.in/yaml/v4` as the stable successor [VERIFIED — S-67, 2026-11-28].
**Decision** v4, imported only by `internal/frontmatter`.
**Consequences** One parser for `SKILL.md`, prompt profiles and subagent files. Cost: none known. The runner-up, a hand-written subset parser (CORE has 395 lines of one), would have bought zero dependencies.
**Compliance** `internal/archtest.TestSDKImportsConfined`; `gopkg.in/yaml.v3` is forbidden by depguard.
**Reversibility** Cheap.

## DR-10 — `log/slog` for logging; no payloads in logs
**Status** Accepted — 2026-11-28 · **Drivers** AD-4, AD-7
**Context** Hosts use zap. zap's `zapslog.NewHandler(core)` bridges slog to zap [VERIFIED — S-68, 2026-11-28]. Both hosts forbid logging prompts, replies, keys and queries [OBSERVED].
**Decision**
- tack logs through `*slog.Logger` (default discard).
- Event names are dotted, for example `tack.model_call`.
- Prompt text, tool input, tool output, reasoning and secrets are never logged. Allowed attributes are listed in §13.9.

**Consequences** No logging dependency. Cost: hosts write one line of bridge code.
**Compliance** forbidigo bans `fmt.Print*` and `log.*` in library packages; `internal/archtest.TestNoPayloadLogging` scans `slog` calls for banned attribute keys.
**Reversibility** Cheap.

## DR-11 — Metrics through an interface; no Prometheus or OpenTelemetry dependency in the core
**Status** Accepted — 2026-11-28 · **Drivers** AD-4
**Decision** `observe.Metrics` (Add/Observe) with fixed metric names (Appendix C). Hosts bridge it to Prometheus. OpenTelemetry GenAI conventions are still in Development status [VERIFIED — S-57, 2026-11-28], so no OTel adapter in v1.
**Compliance** `internal/archtest.TestSDKImportsConfined` forbids `prometheus` and `go.opentelemetry.io` imports.
**Reversibility** Cheap.

## DR-12 — Testing: stdlib `testing`, go-cmp for diffs, own cassettes, goleak
**Status** Accepted — 2026-11-28 · **Drivers** AD-1
**Context** The hosts use stdlib tests with hand fakes [OBSERVED]. Provider adapters need recorded HTTP/SSE exchanges replayed byte-exactly.
**Decision**
- Stdlib `testing`, with `github.com/google/go-cmp/cmp` for structural diffs (test-only).
- `go.uber.org/goleak` v1.3.0 in every package `TestMain` [VERIFIED — S-49, 2026-11-28].
- An internal cassette recorder (`internal/cassette`, E01-S07) instead of go-vcr.
- The scripted fake provider `tacktest.ScriptedProvider` is public, so hosts can test with it.

**Consequences** Deterministic tests with exact SSE bytes. Cost: about 200 lines of cassette code. The runner-up go-vcr v4 [VERIFIED — S-50, 2026-11-28] would have bought a mature matcher.
**Compliance** `internal/archtest.TestEveryPackageHasLeakCheck`.
**Reversibility** Cheap.

## DR-13 — Capabilities come from data profiles, never from guessing
**Status** Accepted — 2026-11-28 · **Drivers** AD-2, AD-3
**Decision**
- `models/profiles.json` (embedded) maps wire kind (`llm.KindOf(provider)`: `anthropicmsg`, `openaichat` or `*`) + model pattern to capabilities, pricing and effort mapping.
- Unknown models get the conservative `models.Generic()`: 32,768-token context, 4,096 output tokens, no parallel tools, no caching, effort not sent.
- Hosts can add profiles with `Registry.With`.

**Compliance** `models.TestEmbeddedProfilesValid`; adapters read capabilities only through the registry (`internal/archtest.TestNoHardcodedModelIDs` forbids model-ID string literals outside `models/` and tests).
**Reversibility** Cheap.

## DR-14 — CLI on stdlib `flag`
**Status** Accepted — 2026-11-28 · **Drivers** AD-4
**Context** Every dependency of the module enters every host's build graph. Cobra would add a framework dependency for six subcommands.
**Decision** `cmd/tack` dispatches subcommands with `flag.FlagSet` per command.
**Consequences** Zero CLI dependencies. Cost: hand-written help text (from copy tables).
**Reversibility** Cheap.

## DR-15 — GitHub repository, GitHub Actions, trunk + story branches
**Status** Accepted — 2026-11-28 · **Drivers** AD-1
**Context** The owner created `git@github.com:evida360/tack.git` [STATED]. GitHub Actions supports `actions/setup-go@v7` with `go-version-file` and `golangci-lint-action@v9` [VERIFIED — S-69, S-70, 2026-11-28].
**Decision**
- Trunk `main`.
- One branch per story: `story/E04-S03-parallel-tools`.
- One PR per story, squash-merged after green CI and the review checklist.
- Every commit and every push needs the owner's explicit approval at that moment [STATED — owner's global rule].

**Consequences** Clean history per story. Cost: on a private repository under the Free plan, branch protection may be unavailable (OQ-04), so the coordinator enforces "green before merge" by protocol.
**Reversibility** Cheap.

## DR-16 — Parallel-development protocol
**Status** Accepted — 2026-11-28 · **Drivers** AD-1
**Context** The owner wants several agents at once and wants medium agents not to drift [STATED].
**Decision**
- Contracts (Appendix C) are frozen in E01. Changes after that go only through a Contract Change Request handled by the coordinator.
- Every story lists owned paths. Shared files (`go.mod`, `go.sum`, `Makefile`, `docs/*`) follow §18.4.
- Builders write `docs/handoffs/<STORY>.md`. Only the coordinator edits `docs/PROGRESS.md`, `docs/DECISIONS.md` and this blueprint.
- Each parallel story runs in its own git worktree.

**Consequences** Merge conflicts become rare and mechanical. Cost: a coordinator session per wave.
**Compliance** Manual: review checklist item "only owned paths changed", plus `go run ./internal/tools/ownedpaths <STORY-ID>` (E00-S05) comparing the PR diff with the story's owned paths.
**Reversibility** Cheap.

## DR-17 — No subscription login; API keys and bearer tokens only
**Status** Accepted — 2026-11-28 · **Drivers** AD-7
**Context** Anthropic bans third-party harnesses from using Claude subscription OAuth [VERIFIED — S-06, S-07, 2026-11-28].
**Decision** Providers take an API key (`x-api-key`) or a bearer token (`Authorization: Bearer`, used by OpenRouter and gateways). tack never reads Claude Code credentials, never sends Claude Code client-identity headers and never imitates another client.
**Compliance** `internal/archtest.TestNoClientImpersonation` forbids the strings `claude-code`, `CLAUDE_CODE_OAUTH_TOKEN` and `anthropic-beta: claude-code` in non-test code.
**Reversibility** One-way by policy.

## DR-18 — Host integration out of scope; examples prove the seams
**Status** Accepted — 2026-11-28 · **Drivers** AD-4
**Context** The owner asked to focus on tack only [STATED, 2026-11-28]. The two hosts' seams are known [OBSERVED]: a `Runner.Run(ctx, run, emit) (Outcome, error)` shape in CORE, and an `AgentProvider.RunTurn(ctx, req, hooks)` shape in DESK where every tool call goes through a host callback that can stop the turn.
**Decision** E08 ships `examples/runner-seam` and `examples/callback-seam`, compiled and tested inside tack. Neither touches the Evida repositories.
**Compliance** `go test ./examples/...` is part of `make check`.
**Reversibility** Cheap.

## DR-19 — No global mutable state; injectable time and IDs
**Status** Accepted — 2026-11-28 · **Drivers** AD-1, AD-4
**Decision**
- Package-level variables are limited to sentinel errors, compiled regexps and embedded files.
- Time comes from `Config.Now` and IDs from `Config.NewID`.
- `time.Now`, `rand` and `context.Background` are banned in library code outside `internal/clock`, `internal/ids` and `cmd/`.

**Compliance** golangci-lint `gochecknoglobals` plus forbidigo rules (Appendix B).
**Reversibility** Cheap.

## DR-20 — Operator reminders are appended messages
**Status** Accepted — 2026-11-28 · **Drivers** AD-2, AD-5
**Context** Mid-conversation `role: "system"` messages are supported on Claude Opus 5.5, Sonnet 5.5, Haiku 5.5 and Fable 5.2, and preserve the cache [VERIFIED — S-54, 2026-11-28]. Other models accept a reminder only inside a user message.
**Decision**
- `RunRequest.Reminder` and hook `AdditionalContext` are appended as an `llm.RoleSystem` message when the profile has `MidSystemMessages`.
- Otherwise they become a text block `<system-reminder>…</system-reminder>` appended to the latest user message being built.
- Earlier reminders are never removed.

**Compliance** `internal/loop.TestReminderIsAppendOnly`.
**Reversibility** Cheap.

## DR-21 — tack never rewrites model or user text
**Status** Accepted — 2026-11-28 · **Drivers** AD-3
**Decision** No Unicode normalisation, filtering or translation of text in either direction. Persian handling (Arabic versus Persian yeh and kaf, ZWNJ, digits) is the host's job. The CLI prints model text unchanged.
**Reversibility** Cheap.

## DR-22 — Scripted fake provider as the default in tests, demos and examples
**Status** Accepted — 2026-11-28 · **Drivers** AD-1, AD-6
**Decision** Every demo (`make demo-eNN`) and example runs on `tacktest.ScriptedProvider` unless `TACK_LIVE=1` and a provider is configured. Live runs print their cost.
**Reversibility** Cheap.

## DR-23 — The repository is English-only
**Status** Accepted — 2026-11-28 · **Drivers** AD-6, AD-8
**Context** The owner asked that all documentation and comments be in English, with only the owner's chat with the assistant in Persian [STATED, 2026-11-28]. Builders are coding agents and future contributors may not read Persian.
**Decision** Every file in the repository is written in English: documents (this blueprint, PROGRESS, DECISIONS, handoffs, READMEs, the owner guide), code, comments, Go doc comments, test names, log messages, commit messages and PR descriptions. Persian appears only in (a) the CLI copy catalogue (`internal/cli/copy.go`) and its specification in this blueprint (§10, the `fa` column of §11 and the Persian column of the glossary), which are product localisation, and (b) Persian strings used as test data or fixtures. Model-facing copy (CP-SCR10) is English.
**Alternatives considered** Persian prose with English machine-facing text (the skill's default split): rejected by the owner. All Persian: unreadable for agents and contributors.
**Consequences** Easier: one language for every agent and reviewer; search works on one vocabulary. Harder: the owner reads documents in English; `docs/owner/README.md` keeps that guide short and plain.
**Compliance** Review checklist item "Language" (§14.4); reviewers reject Persian outside the two allowed places.
**Reversibility** Cheap.

## DR-24 — Sandbox v1: write confinement and all-or-nothing network
**Status** Accepted — 2026-11-28 · **Drivers** AD-7, AD-6
**Context** Claude Code sandboxes Bash with Seatbelt on macOS and bubblewrap on Linux, confines writes to the working directory, and filters network access per domain through a proxy outside the sandbox [VERIFIED — S-80, S-81, 2026-11-28]. A filtering proxy is a large component: HTTP and SOCKS servers, plus a socat relay on Linux.
**Decision**
- tack's sandbox (E15-S03) uses the same OS primitives.
- **Writes** are allowed only inside the workspace directories, the temporary directory and the user cache directory.
- **Network** access is all or nothing: off by default, on through the `sandbox.network` setting.
- **Auto-allow:** while the sandbox is active, unmatched Bash commands run without a prompt in `default` and `accept_edits` modes (`sandbox.autoAllow`, default on). Deny and ask rules still apply.
- **No sandbox:** when none can start, commands run unsandboxed and every Bash call asks, unless `sandbox.failIfUnavailable` makes `tack code` exit.
**Alternatives considered**
- Per-domain proxy (Claude Code's approach): better usability, but about 1,000 more lines plus socat on Linux. Parking lot.
- Containers (Docker): heavy, needs a daemon, poor fit on macOS.
- No sandbox: auto-allow would be unsafe.
**Consequences**
- Easier: small and testable, with no extra processes.
- Harder: commands that need the network (module downloads, package installs) fail until the user enables it. The CP-SCR10-97 hint tells the model why.
**Compliance** E15-S03 AC-1…AC-4 prove the confinement on each OS; E16-S03 AC-4/AC-5 prove the fallback and auto-allow behaviour.
**Reversibility** Cheap. A proxy can be added behind the same `sandbox.Config`.

## DR-25 — Accept OpenTelemetry as a transitive dependency of the Anthropic SDK (amends DR-04, AD-4)
**Date** 2026-11-29 · **Status** Accepted (owner) · **Story** E03-S01
**Context** `github.com/anthropics/anthropic-sdk-go/v2` v2.0.0 imports `go.opentelemetry.io/otel` (v1.33.0) transitively, which AD-4 ("0 imports of … otel") and §13.2 rule out. FF-03 and FF-11 check only tack's own imports and direct requires, so the gate does not catch it. govulncheck reported GO-2026-6975 in otel v1.33.0 (not reached by tack's code).
**Decision** Keep the SDK (DR-04). tack never imports otel itself, and `anthropicmsg.New` passes `option.WithoutOpenTelemetry()`. `go.mod` raises the indirect otel modules to v1.47.0, which fixes GO-2026-6975 (`go get go.opentelemetry.io/otel@v1.47.0`, then `go mod tidy`).
**Consequences** Hosts that import `provider/anthropicmsg` compile otel in. AD-4's otel rule now reads "no otel import in tack's code"; R3/FF-03 still forbid a direct import.
**Reversibility** Moderate: replacing the SDK means re-doing E03 on our own client.


## DR-26 — Bash deny rules are a best-effort guard; the OS sandbox is the boundary
**Status** Accepted — 2026-12-02 · **Drivers** AD-7
**Context** The review of the Bash checks (A-R33, A-R67…A-R69) taught the deny check to read wrappers, shells, find, xargs, eval, command runners and their option tables, and to give Unproven where it cannot read a command. Some forms stay out of reach of any per-command check:
- interpreters running their own code: python -c, perl -e, node -e, awk's system(), make, npm scripts, git aliases and gdb -ex;
- a script file written first and run later, in the same command or after an earlier tool call, as in `echo 'rm x' > s.sh; bash s.sh`.
**Decision**
- Deny patterns for Bash are a guard against mistakes and simple misuse, not a security boundary.
- The check reads every form it knows exactly. Where it cannot read a command it gives Unproven: ask, or deny where the mode cannot ask. It never guesses Allow.
- The OS sandbox (DR-24) confines writes. WritePaths makes a command ask when its targets lie outside the workspace or are unknown.
**Alternatives considered**
- Reading interpreter code or files on disk: unbounded, and still possible to get around.
- Unproven for every command that is not known: safe, but most build and test commands would ask.
**Consequences** A host that needs a hard guarantee keeps the sandbox on, which is the default. Deny rules add a prompt or a denial on top of it.
**Compliance** The permission tests and the nightly mutation job. PROGRESS lists the known limits.
**Reversibility** Cheap. More forms can be read later behind the same verdicts.

## DR-27 — Model-call hooks wrap every provider call
**Status** Proposed — 2026-12-02 (coordinator draft; owner approval pending) · **Drivers** evida-core CORE-24 gaps (A-55)
**Context** The hooks `pre_model_call` and `post_model_call` ran once per turn around the answered call. Retries, fallbacks, refusal redos and compaction summary calls were not guarded, and a refused call got no `post_model_call`. A spend ledger that reads these hooks therefore missed calls.
**Decision**
- `PreModelCall` runs before every provider call: each attempt, retry, fallback, refusal redo and summary call. All calls of one turn carry the same `Input.Turn`.
- `PostModelCall` runs after every provider call that returns: answered, refused (usage counted), failed (`Input.ErrorCode` set, zero usage) and summary call.
- A `PostModelCall` block fails the run after the call's usage is counted, with `Output.Cause` as the failure's `Err`.
**Alternatives considered** Keep the hooks once per turn and add usage to events only (rejected: hosts cannot block retries, fallbacks or refusal redos).
**Consequences** This changes what hosts see: a ledger gets more rows, and a host that counts calls per `Turn` must expect several calls for one turn.
**Compliance** E30-S02 tests; §12.5.1 step 11d and 11h.
**Reversibility** Additive fields; the behaviour change is documented in CHANGELOG.

## DR-28 — Upstream error text in llm.Error.Message
**Status** Proposed — 2026-12-02 (coordinator draft; owner approval pending) · **Drivers** evida-core CORE-24 gaps (A-55); EC-SEC-01
**Context** OpenRouter wraps an upstream 400 as "Provider returned error", and the reason is only in `metadata.raw`. Hosts cannot see the reason, so they cannot tell a context or binding error from others.
**Decision** `openaichat` (E30-S06) and `anthropicmsg` (E30-S07) read the inner message of a wrapped error into `llm.Error.Message`. Only the inner message is read, it is redacted as EC-SEC-01 requires, and it is at most 500 runes.
**Alternatives considered** Keep the raw response body (rejected: EC-SEC-01 leakage). Drop the inner text (rejected: hides actionable errors).
**Consequences** Upstream error text can reach host logs and users. The redaction in EC-SEC-01 is the only guard.
**Compliance** E30-S06 and E30-S07 tests; EC-SEC-01.
**Reversibility** Reversible: the inner-text read can be removed without changing the error codes.
