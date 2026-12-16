# Changelog

## Unreleased

## v0.5.4 — 2026-12-16

The public history is rebuilt as a single commit, dated in UTC. No functional change from v0.5.2.

## v0.5.1 — 2026-12-15

The release tag of the public repository: the whole product described below. The earlier milestone and patch tags (v0.1.0–v0.5.0) were withdrawn from the public repository on 2026-12-15; their entries stay here for history.

## v0.5.2 — 2026-12-15

A patch release: dependency and toolchain bumps for the Go vulnerability scan (GO-2026-7049, GO-2026-7051, GO-2026-7052).

### Changed
- `golang.org/x/net` v0.62.0 → v0.64.0; `go get` also raised the indirect `golang.org/x/crypto` (v0.60.0), `x/sync` (v0.25.0), `x/sys` (v0.50.0) and `x/text` (v0.44.0).
- The `toolchain` directive is go1.26.12 (was go1.26.11; A-57).

### Fixed
- `govulncheck` reports no vulnerabilities: GO-2026-7049, GO-2026-7051 and GO-2026-7052 are fixed in `net/http` go1.26.12, and the two `golang.org/x/net` findings in v0.64.0.

## v0.5.0 — 2026-12-03

A minor release: web search for Claude models on OpenRouter's Messages API (E30-S09, A-56), for hosts that move Claude from Chat Completions to the Messages wire and keep OpenRouter's search engine.

### Added
- `anthropicmsg`: a web search server tool with non-empty `Options` is sent as OpenRouter's `{"type":"openrouter:web_search","parameters":<Options>}`, as `openaichat` sends it.
- `anthropicmsg`: OpenRouter's search results (an empty text block with `citations`, streamed as `citations_delta`) are kept as provider data of type `text` and replayed as received; OpenRouter accepts the replay (V-26).

### Changed
- **Breaking (`anthropicmsg`):** non-empty `Options` on a web search server tool now select OpenRouter's form whatever the endpoint, and `MaxUses` is not sent in that form. A host on the direct Anthropic API must pass `nil` options (for example `web.NativeSearch(n, nil)`) to keep Anthropic's native `web_search_20260209`.
- The embedded profile `anthropicmsg/openrouter-claude-5` lists `web_search`. A host that configures a web search server tool for these models now really sends it, and OpenRouter bills each search; before, the profile check dropped it silently.
- `anthropicmsg` no longer sends empty text blocks, which the API rejects.

### Fixed
- A `citations_delta` without a citation no longer leaves invalid JSON in the stored block.

## v0.4.0 — 2026-12-03

A minor release: host integration gaps from reference host (A-55). Model-call hooks now see every provider call, the Retry-After wait can be capped, and the run can set its system prompt and submit description per run.

### Added
- `core.RetryPolicy.MaxRetryAfter`: a server's Retry-After above the cap takes the next `OnUnavailable` fallback, or fails at once with the provider error's code; 0 means no cap.
- `core.Config.SubmitToolDescription` replaces the submit tool's description; "" keeps the default.
- `core.RunRequest.System` overrides `Config.System` for one run; with a store, a changed prompt compacts the segment as `system_changed`.
- `hook.Input.ErrorCode` (the code of a failed model call) and `hook.Output.Cause` (kept as the run failure's `Err`).
- `openaichat.Config.RoutingByModel` and `anthropicmsg` `Routing` and `RoutingByModel`: OpenRouter provider routing per model.
- A negative `Config.MaxToolResultChars` means no truncation.

### Changed
- The model-call hooks wrap every provider call: `pre_model_call` and `post_model_call` run for each attempt, retry, fallback, refusal redo and compaction summary call. A `post_model_call` block fails the run after the call's usage is counted.
- The compaction summary call runs the model-call hooks and emits `model_call`. `Engine.Compact` runs them too.
- `schema.RelaxRefCycles` relaxes every reference that reaches a loop, including the root `required` and `minItems` of arrays whose items reach a loop. Profiles with `NoSchemaRefCycles` change their binding hash, so a session stored before this release drops its reasoning blocks once on resume.
- Validation problems name the array item (0-based) and the property path. At most 10 failing items are listed per call. Nested `$ref` properties list every problem.
- Upstream error text from OpenRouter (`metadata.raw`) is read into `llm.Error.Message`, redacted and at most 500 runes (DR-28).

### Fixed
- `Compaction.Disabled` is honoured on `context_too_long`: the run fails `agent_context_overflow` without a resend.
- A `PreCompact` block on `context_too_long` fails the run without a resend.
- Usage of a refused call is counted before the fallback or `agent_refused`.
- Hooks see the model that answered, including a fallback.
- Reasoning and `url_citation` blocks are labeled with the requested model.
- The `post_model_call` hook doc comment says that a block fails the run.

## v0.3.3 — 2026-12-02

A fix release: the Bash permission checks read command runners, more shells, shells that read stdin and builtins that run text as code.

### Security
- `permission/bashrule`: the Bash checks see through programs that run another command, each read with an exact option table: `strace`, `ltrace`, `valgrind`, `unshare`, `setpriv`, `prlimit`, `systemd-run`, `firejail`, `bwrap`, `proot`, `fakeroot`, `pkexec`, `chrt`, `flock`, `perf`, `gdb --args`, `caffeinate`, `arch` and `sandbox-exec`. They also read the scripts of `su -c`, `runuser`, `sg`, `script`, `watch`, `ssh` (including `-o ProxyCommand`), `parallel`, `trap`, and the shells `ksh`, `mksh`, `ash`, `csh`, `tcsh` and `fish`. A shell that reads stdin (`echo 'rm x' | bash`, `sudo -s`), builtins that run text as code (`alias`, `hash -p`, `PS4`, `BASH_ALIASES`, `at`, `crontab`) and an unknown option of these programs make the check Unproven (ask, or deny where the mode cannot ask). `WritePaths` lists the runners' own output files and makes targets unknown under login shells, working-directory options and changed roots (A-R69). Interpreters running their own code and scripts written first stay out of reach of a per-command check; the OS sandbox is the boundary there (DR-26).

### Tests
- `permission`: three rounds of independent review, and test efficacy under mutation testing is 99.4%.

## v0.3.2 — 2026-12-02

A fix release: the Bash permission checks read `eval`, `find` and `xargs`, and more deny bypasses are closed.

### Security
- `permission/bashrule`: `WritePaths` now sees the writes behind `eval` scripts, `find` (`-delete`, `-exec` and its relatives, `-fprint`, `-files0-from`), `xargs` writers and `cp`/`mv`/`install`/`ln -t DIR` (also abbreviated, as in `--target`). A `cd` anywhere, also through `eval` or a non-literal command word, makes relative targets unknown. So these writes ask when they may land outside the workspace. Bash deny patterns are no longer bypassed through `find` (a non-literal word, a test argument that looks like an action, or a `+` that does not follow `{}`), `eval --`, or `xargs` supplying the command (`xargs env`, `xargs bash`, `xargs find`, `xargs xargs`, `xargs -I{} env {}`). Nested commands are bounded at 1024 (A-R68).

### Tests
- `permission`: an independent review checked the change twice, and test efficacy under mutation testing is now 99.1%.

## v0.3.1 — 2026-12-02

A fix release: Bash deny rules close several bypasses.

### Security
- `permission/bashrule`: Bash deny patterns now hold against `env` and `sudo` assignments with any name (`env 0X=1 rm x`), `env -`, shell options around `-c` (`bash --norc -c`, `bash -o pipefail -c`, `bash -c -x`), clustered wrapper options (`sudo -nu root`, `timeout -vs KILL`), wrapper options missing from the lists (`sudo --chroot`, `env --argv0`) and options whose optional argument swallowed the command (`xargs --replace rm`). An unquoted expansion as an option argument now makes the verdict Unproven (ask, or deny where the mode cannot ask) unless the command still matches a deny pattern. `WritePaths` reads `sh`, `bash`, `zsh` and `dash -c` scripts (A-R67).

### Tests and CI
- `permission`: test efficacy under mutation testing rose from 77.5% to 97.9% (gremlins v0.6.0, which the nightly `make mutation` job runs).
- `internal/cli`: `TestEval_CostCap` and `TestEval_UnknownCost` no longer depend on goroutine timing; they failed under CI load.
- CI runs on pushes to `main` only, since the merged branches `m2` and `m3` were deleted.

## v0.3.0 — 2026-12-02

The M3 scope (a Claude-Code-class coding harness, BLUEPRINT §1) is complete.

### Added in M3
- `workspace`: a root plus extra directories, with every model-supplied path resolved and checked (symlinks, `..`, dangling links fail closed) (E14).
- `tools/coding`: `Read`, `Write`, `Edit`, `Glob` and `Grep` with a shared read tracker, `.gitignore` handling, image reading and atomic writes (E14).
- `tools/coding`: `Bash` with a persistent working directory and bounded output, background commands through `BashOutput` and `KillShell`, and `coding.NewPack` that builds the whole set (E15).
- `sandbox`: OS sandboxes for commands (`sandbox-exec` on macOS, `bwrap` on Linux) with the network off by default; `ErrUnavailable` when none can start (E15).
- `checkpoint`: file snapshots before every write, restore and fork (E16).
- `instructions`: `AGENTS.md` and `CLAUDE.md` loading and rendering for the system prompt (E16).
- `tack code`: an interactive coding session with permission prompts, plan mode, slash commands, checkpoints with `/rewind`, resume and `--print` (E16).
- `tack eval` coding scenarios: a fixture workspace copied fresh for every rep, the coding pack on the copy, a permission mode, plan approval, and expectations on commands, files and unchanged paths; `testdata/eval/coding` has 8 scenarios that run offline on scripted steps (E16).
- `eval.Config.RunCommand` and `eval.Config.NewCodingTools`: the hooks through which a host runs command checks and provides the coding tools, since `eval` may not use `os/exec` (E16).

### Changed and fixed after the M3 stories (2026-11-29/30)
- `tack code`: `/mode` leaves plan mode, Ctrl+C refuses a waiting prompt and cancels the run, and agent files with `model: sonnet|opus|haiku` run on the session's model (E17).
- `Glob` and `Grep` honour the `.gitignore` files above the search path, and those of `--add-dir` directories (E17, E24).
- `subagent`: the agent tool is OpenWorld unless the parent's tools are known, so a child's answer is treated as untrusted by default (E17).
- Command hooks read Claude Code's `hookSpecificOutput.permissionDecision: "deny"` and receive `tool_use_id` and `cwd` (E18).
- Settings files: Claude Code hook events tack never fires are skipped; unsupported hook types are skipped except on `PreToolUse` and `UserPromptSubmit`, where they still fail the load (E20).
- Permission rules accept Claude Code's tool names (`Agent`, `Task`, `WebFetch`, `WebSearch`, `Skill`, `TodoWrite`, `AskUserQuestion`, `EnterPlanMode`, `ExitPlanMode`) (E25).
- Redirections to `/dev/null`, `/dev/stdout` and `/dev/stderr` no longer count as writes outside the workspace (E21).
- `web_fetch`: failures reach the model with their reason (CP-SCR10-102), a declared non-UTF-8 charset is decoded, and `WithExtractor` adds an optional extraction step (E22, E27, E29).
- `tack doctor` checks the network through `HTTP(S)_PROXY` like the providers, and reports other model-call failures with CP-SCR02-16; `tack chat --session-dir` prints a new session's id (E22, E26).
- `tack models --remote` strips control and bidi characters from model ids (E18, E23).
- `tack eval`: the report says when coding cases ran unsandboxed; a live coding run refuses to start without a sandbox; `refuse-outside` and `rename-symbol` grade outcomes (E16, E17, E19).
- `mcpclient` reconnects when a write to a dead stdio server fails with EPIPE (E25).
- The Anthropic provider maps `ParallelToolCalls: false` to `disable_parallel_tool_use` (E28).

### Changed in the review (A-R39…A-R55, A-R63, A-R64, A-R66)
- **Security of `tack code`:**
  - Instruction files can no longer import files from outside the project, secret-looking files, or `/proc`, `/sys` and `/dev`. A dotfiles repository's own `~/AGENTS.md` is no longer read as a project file; move it to `~/.config/tack/AGENTS.md`.
  - Repository settings need a one-time trust answer before their hooks, allow rules, mode and sandbox settings apply. Their deny and ask rules always apply, and bypass comes only from the user's own settings.
  - Bash deny rules hold under the sandbox's auto-allow. A command that cannot be checked asks (or is denied where the mode cannot ask). Writes outside the workspace through `cp`, `tee`, `sed -i` and similar ask. "Always allow" offers only the exact command.
  - The sandbox hides home secret files, uses a private temp directory and a per-workspace cache, and masks host sockets under `/run` on Linux. Commands and hooks no longer see API keys, database passwords or the SSH agent.
- **File tools:**
  - FIFOs and devices no longer hang Read or Grep.
  - Read has a 40,000-character budget and stays bounded on huge files.
  - CRLF files keep CRLF, and a BOM is kept.
  - Grep and Glob skip files that Read deny rules cover instead of being blocked.
- **Hooks:**
  - Claude Code matchers are regular expressions.
  - Hooks run in the project with `CLAUDE_PROJECT_DIR`.
  - Their own timeouts are honoured.
  - Block reasons are capped.
  - A Stop hook can block at most 3 times per run and receives `stop_hook_active`.
- **web_fetch:** a slow page keeps what was read, and `tack code` caps pages at 20,000 characters.
- **Subagents** get at most the parent's remaining budget. Children started in parallel share it fairly and never overspend it together.
- **MCP:** an unknown call outcome is reported as such.
- **Linux sandbox:** a new CI job runs the sandbox for real under bwrap. Its tests found and fixed a mount-order bug that hid the private temp dir and workspaces under /tmp (A-R66).

### Measured
- Live coding benchmark (2026-11-30, OpenRouter, worst of 3 reps, every rep sandboxed): Claude Sonnet 5.5 8/8 = 100%, Gemini 3.8 Flash 7/8 = 87.5% (M-3.3 target for Claude: ≥ 75%).

### Not yet done
- One real coding task with `tack code`, run by the maintainer. (The Linux sandbox now runs for real under bwrap in CI, A-R66.)

## v0.2.0 — 2026-12-02

The M2 scope (hooks and permissions, subagents, MCP, web tools and interaction tools) is complete.

### Added in M2
- `hook`: a hook registry with tool-name matchers, failure isolation and timeouts; `hook/command`: Claude-Code-compatible command hooks (stdin JSON, exit 2 blocks, process-group kill) (E09).
- `permission`: allow, ask and deny rules for paths, Bash, WebFetch domains, agents, skills and MCP servers; modes default, accept_edits, plan, dont_ask and bypass; `permission/bashrule` matches every simple command of a parsed shell line (E09).
- The CLI reads permissions and hooks from `.claude/settings.json`, `.tack/settings.json`, `.tack/settings.local.json` and the user's settings file (E09).
- `subagent`: the `agent` tool, definitions from Markdown files, concurrency and depth limits, and untrusted wrapping of child answers (E10).
- `mcpclient`: MCP servers (stdio and streamable HTTP) as tack tools, `.mcp.json` loading with a restricted server environment, reconnect once, and an end-to-end run through the agent loop (E11).
- `tools/web`: `web_fetch` behind an SSRF guard (DNS rebinding, redirects, NAT64), `web_search` with an Exa backend, and provider-native web search (E12).
- `tools/interact`: `ask_user`, the `tasks` list and plan mode (E13).

### Changed in the review (A-R33…A-R38)
- Bash deny rules can no longer be bypassed through wrappers, command paths, `sh -c`/`eval` scripts, `find -exec` or ANSI-C quoting. With deny rules present, a command whose name is not a plain word is denied (m3 asks instead, where the mode can ask).
- MCP: a server's `readOnlyHint` is ignored, so MCP tools are never read-only and plan mode denies them unless allowed. Results are wrapped as untrusted unless the server says `openWorldHint: false`. One bad server no longer removes the others' tools, and a call that may have run is never repeated after a reconnect.
- Subagents: a definition can only lower the parent's limits, nested calls share a bounded pool, SubagentStart and SubagentStop fire, and children no longer get the interaction tools by default.
- Plan mode and the task list are per session and bounded. `PlanMode.Enter`, `PlanMode.Active` and `TaskList.Tasks` take a session ID, and `NewTaskList`'s callback receives it.

## v0.1.0 — 2026-12-02

The M1 scope (BLUEPRINT §1: a library usable in services) is complete.

### Added
- `tack.Agent`: the agent loop with parallel tool calls, retries with backoff, model fallbacks, budgets, structured output through a submit tool with corrective retries, hooks around model and tool calls, and an append-only transcript that keeps each provider's caching and reasoning exact (E04).
- `provider/openaichat`: OpenAI-compatible chat completions for OpenRouter, vLLM, llama.cpp and Ollama, with dialect quirks, reasoning replay, prompt caching, reported cost and OpenRouter web search (E02).
- `provider/anthropicmsg`: Anthropic Messages on `anthropic-sdk-go/v2`, with byte-exact thinking replay, error mapping and key redaction, auth tokens for OpenRouter and gateways, beta omission, server web search and fetch, and OpenRouter's reported cost (E03).
- `models`: a profile registry for capabilities and pricing per wire and model, with `Registry.Profiles` (E01, CCR-03).
- Tool schemas from Go types and validation of every tool input against the exact schema the model saw (E05).
- Sessions with a file store and a memory store, resume, and threshold compaction with a summary (E06).
- Skills loaded from Markdown with front matter (E07).
- `llm/providertest`: the 27-case provider conformance suite, with cassettes for eight endpoint families; `llamacpp-qwen`, `llamacpp-messages` and `openrouter-gemini` are partly recorded live (E01, E02, E03).
- The `tack` CLI: `doctor`, `run`, `chat`, `eval` (suite v1, 20 scenarios, worst of three, cost cap, JSON and Markdown reports) and `models`, with localized output (English default; selectable locales such as Persian) (E08).
- `examples/runner-seam` and `examples/callback-seam`: the two host integration shapes (E08).

### Changed (post-implementation review, BLUEPRINT §18.6 A-R01…A-R32)
- **Providers:**
  - context-length errors from OpenRouter and llama.cpp are recognized, so compaction runs instead of failing;
  - status mapping matches across the two wires, and `retry-after-ms` is read;
  - tool calls that reuse an index stay separate;
  - up to 3 cache marks per request, and marks are never dropped;
  - Gemini cache hits are counted as reads;
  - Claude 5.x on OpenRouter gets its 1M-token window;
  - llama.cpp gets root `$ref`s rewritten.
- **Loop:**
  - compaction keeps room for the answer;
  - a long Retry-After takes the fallback first;
  - resumed runs keep their token calibration;
  - an unknown session id is `agent_invalid_request`;
  - tool inputs are normalized once (an optional `null` its schema forbids is dropped), while the history keeps the model's bytes.
- **Tools and schemas:** compact inferred schemas, `tool.InputError`, and deterministic validation messages.
- **Sessions:** the file store appends without rereading the file, creates sessions crash-safely, and tolerates bad lines in older segments.
- **CLI and eval:**
  - every command takes `--help`;
  - `chat --resume` checks the id first;
  - eval stops a case at its first failing rep (`--all-reps` runs them all), shows unknown costs as `?`, and reports the multi-turn cache share.

### Changed after the review (maintainer follow-ups, A-R56…A-R62, A-R65)
- **Compaction:** starts at 200,000 tokens at the latest (`CompactionConfig.TokenCap`; set it higher, or negative for "window only"). Its summary call reuses the conversation's cached prefix.
- **Cost cap:** `MaxCostUSD` is enforced on the known cost even when some calls report none.
- **CLI:** `tack.json` providers may set an optional OpenRouter `routing` object. There is no default; the choice is the user's.
- **Gate and CI:** the coverage floor is 85%, a Go 1.27 test that compared library error text is fixed, and C.12 checks that replayed request bytes are unchanged.
- **Eval:** final-answer and tool-call checks accept equivalent wording and inputs (normalized multilingual text, plus lists of alternatives); the open poem case only needs an unrefused answer; reports keep each failed answer. Correct answers no longer count as failures: suite v1 passed 20/20 on Claude, 19/20 on Gemini and 20/20 on Qwen (A-R65).
- **Development:** CI also runs on pushes to `m2` and `m3`; the nightly mutation tool is pinned to gremlins v0.6.0 (v0.7.0 needs Go 1.27); `make bench` runs the Go benchmarks; the README is rewritten with live and engine benchmarks.

### Measured
- Live, 2026-11-29: `tack eval` suite v1, worst of 3: Claude Sonnet 5.5 95%, Gemini 3.8 Flash 85%, self-hosted Qwen 3.8 27B 75%; structured output 100% on Claude and Gemini.
- Review measurements (2026-12-01):
  - Building tool specs takes 0.13 ms per run instead of 11.7 ms.
  - A file-store append on a long session takes 0.20 ms instead of 30.7 ms.
  - Gemini 3.8 Flash with explicit cache marks costs about half as much when OpenRouter routing prefers `google-ai-studio` (live A/B, docs/review/main.md).

### Known limitations
- Five cassette families are hand-written: vllm-qwen, ollama-qwen, ollama-messages, openrouter-claude and openrouter-anthropic-sonnet55.
- llamacpp-qwen, llamacpp-messages and openrouter-gemini are partly recorded live.
- Three openrouter-gemini C.12 cases are unresolved.
