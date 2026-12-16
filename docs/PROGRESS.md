# PROGRESS — tack

> State file, not a diary. Every session reads it first. Only the coordinator edits it (BLUEPRINT §18.1); builders put what it needs into their handoff file.
> What to build: `docs/BLUEPRINT.md`. Why: `docs/DECISIONS.md`. Status values: NOT STARTED · READY · IN PROGRESS · BLOCKED · DONE (merged into `main`).

## Current position
- **v0.5.2 release (2026-12-15).** The public repository publishes the tags `v0.5.1` and `v0.5.2`; the earlier tags (v0.1.0–v0.5.0) were withdrawn by the maintainer on 2026-12-15. v0.5.2 is the dependency and toolchain bump for GO-2026-7049…7052 (A-57). Story E30-S09 (A-56, from host integration feedback) is on `main`: plan 239dd83 and story 1ce085f. V-25 and V-26 are DONE. v0.4.0 (fd92848, epic E30 S01–S08, CCR-04, CCR-05) was tagged and pushed; V-23 stays PARTIAL.
- **v0.1.0, v0.2.0, v0.3.0, v0.3.1, v0.3.2 and v0.3.3 were tagged and pushed (2026-12-02) and withdrawn from the public repository (2026-12-15); `main` holds the whole product.** v0.1.0 (5503dbd) is M1 (E00-E08), v0.2.0 (40dece5) is M2 (E09-E13), v0.3.0 (e17c7ae) is M3 (E14-E16) with its fix epics E17-E29, and v0.3.1, v0.3.2 and v0.3.3 are the fix releases for the Bash checks (A-R67, A-R68, A-R69). The merged branches `m2` and `m3` are not kept (maintainer, 2026-12-02): the tags v0.2.0 and v0.3.0 mark their tips. The review's amendments are A-R01...A-R69 in BLUEPRINT §18.6, mirrored in the amendments table below.
- **M3 is complete:** every story of E14-E29 is DONE; demos e14...e18 are green (2026-11-29/30) and E19-E29 are checked by `make check` and the live reruns. Live coding benchmark, M-3.3 (2026-11-30, `testdata/eval/coding`): Claude Sonnet 5.5 8/8 = 100% ($0.3361, median 4 turns), Gemini 3.8 Flash 7/8 = 87.5% ($0.3951); the three live runs of that day cost about $2.30. Gate after E29: full race suite (`-shuffle=on`) and coverage 90.3% green on the helper VM, fmt, lint and tidy green on the Mac.
- **The reviews of `main`, `m2` and `m3` are done:** the reports are `docs/review/main.md`, `docs/review/m2.md` and `docs/review/m3.md`. The m2 findings that `m3` rewrote (A-2, A-4, A-5, A-6, A-7, A-8, A-10, B-4, B-5, B-8, B-9, B-11) are fixed in v0.3.0.
- **The Linux sandbox runs for real in CI.** A CI job runs the sandbox tests under bubblewrap; they found and fixed a mount-order bug (A-R66). V-21's Linux half is covered by that job, which is green on GitHub (CI runs 16, 18 and 20, 2026-12-02).
- **Mutation follow-up MUT-1 (2026-12-02).** A manual nightly (run 4) passed fuzz and mutation with gremlins v0.6.0; `live-conformance` skipped its steps because the repository has no `OPENROUTER_API_KEY` secret. New tests raised `permission`'s test efficacy from 77.5% to 97.9%: the 5 lived mutants are equivalent or unreachable, and the "not covered" ones are case expressions that gremlins cannot see, which the tests kill when applied by hand on the helper VM. The tests found Bash deny bypasses (MUT-1-A…E), fixed in A-R67. WritePaths now reads eval, find and xargs, and more deny bypasses are closed (MUT-1-F…U, A-R68). Command runners outside the old wrapper list (flock, watch, strace, su -c, ssh, parallel and others), shells reading stdin and builtins that run text as code are read too (WRAP-1, WRAP-2, A-R69). Known limit (DR-26): interpreters running their own code (python -c, make, npm scripts, git aliases) and a script file written first and run later are not read; the OS sandbox is the boundary there.
- Gate before the review (2026-11-30, base 7090849): `make check` green in 26 s, coverage 90.1%, no vulnerabilities, no leaks (docs/review/main.md).
- Cassettes: five families are fully synthetic and three are partly recorded; the list is under "Synthetic cassettes still to record". Three `openrouter-gemini` cases fail C.12 on live answers and stay synthetic.
- Blockers: none recorded. What waits on the maintainer is under "Maintainer items".
- Usage ceiling (maintainer, 2026-11-28): park all work at 95% of the 5-hour window or 98% of the weekly all-models window.

### M1 live runs (2026-11-29)
- M1 live runs, self-hosted model (2026-11-29, coordinator on the maintainer's endpoint; run from a Linux helper VM, not the development machine): Qwen 3.8 27B Q4_K_M on llama.cpp (`n_ctx` 65536), provider `qwen`, wire openai-chat, dialect `llamacpp`.
  - `tack doctor`: all ✔ (configuration, network 9 ms, credentials, model, tool calling); cost not reported (CP-SCR02-14).
  - `tack eval` suite v1, reps 3, live: **15/20 = 75.0%** (M-3.1 target for local Qwen ≥ 70% ✔); median turns 2.0; p95 latency 4618 ms; cache-read share 77.2%; structured output 66.7% (M-3.2 target applies to Claude/Gemini). Report on the VM: `~/tack-run/eval-qwen/report.{json,md}`.
  - Failures: 4 × final answer missing an expected word (the model answered in the other language or paraphrased the tool result: benign-request, parallel-weather, parallel-mixed-tools, single-tool-weather); 1 × `structured-recursive-tree` → `agent_unavailable` after retries — likely llama.cpp rejecting the recursive `$ref` grammar; the `selfhosted/qwen` profile may need `noSchemaRefCycles: true` (check the server error before changing it).
  - Profile note: `selfhosted/qwen` assumes contextWindow 32768; this server runs 65536 (hosts override with `Registry.With`).
- M1 live runs, OpenRouter (2026-11-29, coordinator from the development machine with the maintainer's key; OpenRouter answers 403 to the helper VM's IP):
  - `tack doctor`: all ✔ on `openrouter/google/gemini-3.8-flash` (cost $0.000436) and on `openrouter-claude/anthropic/claude-sonnet-5-5` (cost not read, see V-10).
  - `openrouter-gemini` recorded live: 11 cases (text_simple, text_persian, tool_call_single, tool_call_parallel, tool_result_roundtrip, tool_no_args, usage_cache, usage_cost_reported, reasoning_stream, reasoning_replay, image_input). Three live answers failed C.12 and stay synthetic (raw recordings kept in the ignored `eval-out/m1/openrouter-gemini-failed-recordings/`): `max_tokens_stop` (Gemini spends the whole budget on reasoning, no text), `reasoning_tool_interleaved` (a tool call with no reasoning first), `server_web_search` (reasoning and text arrive before `server_tool_use`). Each needs a C.12 decision (CCR to `llm/providertest`): allow reasoning-only output on max_tokens, make the interleaved case tolerate no reasoning, and accept text before server_tool_use.
  - `tack eval` suite v1, reps 3, `--max-usd 5`: **Gemini 3.8 Flash 17/20 = 85.0%** (target ≥ 80% ✔, $0.0702, p95 14.4 s, structured 100%); **Claude Sonnet 5.5 19/20 = 95.0%** (target ≥ 90% ✔, cost unknown (V-10), p95 6.1 s, structured 100%, M-3.2 ✔); with Qwen 75% (target ≥ 70% ✔). All failures are a missing expected word in the final answer. Reports in the ignored `eval-out/m1/{openrouter,qwen}/report.{json,md}`.
  - M1 DONE (2026-11-29): A-28 reads the reported cost; CHANGELOG `Unreleased` lists the M1 scope; `main` pushed. The maintainer deferred the `v0.1.0` tag.

### Notes carried forward
- Copy gaps (maintainer): no catalog line for a model-call failure other than auth/not found/network (doctor uses CP-SCR04-2); no line that prints a new chat session's id. Doctor's network check ignores `HTTP_PROXY`.
- Note for E03-S05: E03-S02 binds reasoning and provider-data blocks to the requested model (ReplayFilter compares it), openaichat binds to the reported one; pick one rule. A refusal with a null category gives RefusalCategory "".
- Notes for E03-S02/S05: store `Opaque` as the accumulated block's `RawJSON()`; the SDK escapes `<`, `>` and `&` in JSON. Note for E03-S04: OmitBetas needs `option.WithHeaderDel` in `config.go` and server tools must be appended in `request.go`; neither file is in E03-S04's owned paths (like A-13) — extend them before it starts. `ParallelToolCalls` is not mapped; `Request.Extra` belongs in `Stream` (E03-S02).
- Notes for later: `hook/hook.go` `Output.Decision` comment should say a PreCompact Block skips compaction (comment-only, contract file; not yet applied). FF-17 assumes one segment per run; with compaction, check append-only per segment.
- E04-S07 DONE. Notes for E04-S08 / E06-S05: `replayRequest` applies `llm.ReplayFilter` after a fallback or compaction because `request()` does not yet (E04-S08 adds it; applying it twice is harmless); `compactNow` plugs into `call(req, compact)` unchanged; fallbacks are taken in config order without going back; the EC-TIME-02 deadline check uses `clock.Real()` because the run deadline comes from `context.WithTimeout`.

### E30 notes carried forward
- Subagents do not inherit `RunRequest.System`: `subagent/spawn.go` takes the child's system prompt from its definition only.
- A `PreCompact` block on a `context_too_long` answer fails the run with `agent_context_overflow`; there is no resend (`internal/loop/call.go`, `compact.go`).
- E30-S02: a failed call's `post_model_call` is skipped when the run context is canceled; an answered call's runs even after the run has ended.
- E30-S07 AC-3 is dropped: `updates` stays parked until V-23 passes in full.

### m2 notes carried forward
- Path rules with `~/` call `os.UserHomeDir`, which reads HOME inside the library (E09-S02).
- Children of the agent tool have no session store, and an empty Effort means the parent's (E10-S01).
- Servers from `.mcp.json` get only PATH plus the variables their entry names (E11-S02).
- A `make test` run on `m2` failed once under load and passed four times after; the failing test was not identified. `mcpclient/TestReconnectOnce` also flaked under parallel load and was fixed in E25-S02.
- CI on `main` (2026-12-02) caught `internal/cli` `TestEval_CostCap` failing under load, and `TestEval_UnknownCost` shares the cause: both assumed the second eval case starts before the first one finishes. Under CPU load on the helper VM they failed 7 times in 800 runs. Their fake server now answers only once both requests have arrived. Whether this was the `m2` failure above is not proven.
- Exa's request and response shape is unchecked (V-18); the web_search tool and `exa.go` were written from the documented shape.

### m3 notes carried forward
- `tack code`: `--mode plan` keeps the permission mode `default` and enters PlanMode; the session is created at the first prompt (Meta `seq` 0 for a new one); with `--print` the banner goes to stderr; the `sandbox` key of `.claude/settings.json` is ignored (Claude Code's shape differs); `failIfUnavailable` exits 2 through CP-SCR09-3.
- A live coding eval run refuses to start without a sandbox (coordinator security fix: the eval checker auto-allows Bash); scripted runs fall back to unsandboxed, and the report says so (E17-S04). `rename-symbol` checks `go test ./text` (the calc bug is left in).
- The stdin reader goroutine of `tack code` ends at the next line or end of input after `runCode` returns (process exit ends it); a Ctrl+C at the REPL's `> ` still exits 130.
- Redirect targets in the write-outside check are resolved lexically (no symlinks), and targets starting with `~` count as unknown (ask); exact `/dev/null`, `/dev/stdout` and `/dev/stderr` are not writes outside (A-46).
- `instructions.Render` shows paths under Root relative to Root before the `~/…` form; `workspace.New` treats a failed `os.UserHomeDir` as no `~` expansion; a dangling symlink resolves as outside (fails closed).
- A permission rule named `Task`, `Skill` or `WebFetch` also matches a host tool literally named so (A-50 maps Claude Code's tool names to tack's).
- Heavy work (stress, repeated or parallel suites, benchmarks) runs on a Linux helper VM, never on the development machine (maintainer rule, 2026-11-30).

### Process
- Process note: no `gh` CLI on the maintainer's machine; the coordinator merges stories locally (fast-forward of a single squashed commit onto `main`) and pushes `main` after the maintainer's approval. The maintainer allowed the coordinator to commit at its discretion and to push at the close of each epic (2026-11-28).
- Process note (maintainer, 2026-11-28): no pull requests; story commits go straight to `main` (local fast-forward), pushed at each epic close. A leftover remote branch `story/E00-S04-ci` (one handoff-only commit, no PR) awaits the maintainer's deletion.
- Maintainer rules for coordinator sessions (2026-11-28; a new session must have the maintainer restate the commit permission, because the maintainer's global rules otherwise require approval per commit):
  - The coordinator commits finished work at its discretion and pushes `main` only at each epic close. No pull requests: stories fast-forward onto `main` locally.
  - Persistent builder subagents in teams, reused through SendMessage: Sonnet for `medium` stories, Opus (max effort) for `strong` ones. Builders stop before committing; the coordinator reviews every diff, commits, rebases and merges.
  - Check plan usage regularly; park everything in a safe state at 95% of the 5-hour window or 98% of the weekly window. Do not start a strong story when the weekly window cannot absorb ~1.5%.
  - Talk to the maintainer in their preferred chat language; everything in the repository stays English.
  - Builders start every Bash command with `cd <worktree> &&` (a failed `cd` once wrote into the main checkout) and list owned paths in full in the handoff (`ownedpaths` matches patterns literally).
- Process note (maintainer, 2026-11-28): builders are persistent subagents grouped into teams and reused story after story through messages, instead of one fresh session per story (§18.1), to save onboarding cost. The coordinator reviews every diff in full and replaces a builder whose context fills or who drifts. Builders stop before committing; the coordinator commits, rebases and merges.

## Epic status
| Epic | Title | Milestone | Status | Demo (`make demo-eNN`) | Notes |
|---|---|---|---|---|---|
| E00 | Foundation | — | DONE | `make demo-e00` ✔ 2026-11-28 (coordinator) | Pushed at epic close; E00-S04 AC-1/AC-2 checked on GitHub |
| E01 | Contracts and test kit | — | DONE | `make demo-e01` ✔ 2026-11-28 (coordinator) | Demo script written by the coordinator at epic close (§17.0) |
| E02 | OpenAI-compatible provider | M1 | DONE | `make demo-e02` ✔ 2026-11-29 | llamacpp-qwen and 11 openrouter-gemini cases recorded live; other families synthetic (V-08) |
| E03 | Anthropic Messages provider | M1 | DONE | `make demo-e03` ✔ 2026-11-29 | llamacpp-messages recorded live; OpenRouter Claude and Ollama families synthetic (V-08) |
| E04 | Agent loop | M1 | DONE | `make demo-e04` ✔ 2026-11-29 | |
| E05 | Tools and schema | M1 | DONE | `make demo-e05` ✔ 2026-11-28 (coordinator) | Demo script written by the coordinator at epic close (§17.0) |
| E06 | Sessions and context | M1 | DONE | `make demo-e06` ✔ 2026-11-29 | |
| E07 | Skills and prompt profiles | M1 | DONE | `make demo-e07` ✔ 2026-11-28 (coordinator) | Epic-level test `skill/agent_test.go::TestAgent_LoadSkill`; demo script by the coordinator (§17.0) |
| E08 | CLI, doctor, eval and examples | M1 | DONE | `make demo-e08` ✔ 2026-11-29 | M1 live runs on Qwen, Gemini and Claude recorded in Current position |
| E09 | Hooks and permissions | M2 | DONE | `make demo-e09` ✔ 2026-11-29 | |
| E10 | Subagents | M2 | DONE | `make demo-e10` ✔ 2026-11-29 | |
| E11 | MCP client | M2 | DONE | `make demo-e11` ✔ 2026-11-29 | |
| E12 | Web tools | M2 | DONE | `make demo-e12` ✔ 2026-11-29 | |
| E13 | Interaction tools | M2 | DONE | `make demo-e13` ✔ 2026-11-29 | |
| E14 | Coding workspace tools | M3 | DONE | `make demo-e14` ✔ 2026-11-29 | |
| E15 | Shell and sandbox | M3 | DONE | `make demo-e15` ✔ 2026-11-29 | |
| E16 | Checkpoints, instructions and `tack code` | M3 | DONE | `make demo-e16` ✔ 2026-11-29 | |
| E17 | M3 follow-ups (A-40) | M3 | DONE | `make demo-e17` ✔ 2026-11-29 | Demo script by the coordinator |
| E18 | Hook and listing fixes (A-42) | M3 | DONE | `make demo-e18` ✔ 2026-11-30 | Demo script by the coordinator |
| E19 | Coding benchmark scenario fixes (A-43, A-44) | M3 | DONE | — (checked by `make check` and the live reruns) | |
| E20 | Claude Code settings compatibility (A-45) | M3 | DONE | — (one story; checked by `make check`) | |
| E21 | Device redirections (A-46) | M3 | DONE | — (one story; checked by `make check`) | |
| E22 | Missing copy (A-47) | M3 | DONE | — (one story; checked by `make check`) | |
| E23 | Bidi controls in model ids (A-48) | M3 | DONE | — (one story; checked by `make check`) | |
| E24 | Ignore files of extra workspace directories (A-49) | M3 | DONE | — (one story; checked by `make check`) | |
| E25 | Rule names and a flaky test (A-50) | M3 | DONE | — (checked by `make check`; AC-1 stress on the helper VM) | |
| E26 | Doctor behind a proxy (A-51) | M3 | DONE | — (tests on the helper VM, light gate on the Mac) | |
| E27 | Non-UTF-8 pages in web_fetch (A-52) | M3 | DONE | — (tests on the helper VM, light gate on the Mac) | |
| E28 | Parallel tool calls on the Anthropic wire (A-53) | M3 | DONE | — (tests on the helper VM, light gate on the Mac) | |
| E29 | web_fetch extractor (A-54) | M3 | DONE | — (tests on the helper VM, light gate on the Mac) | |
| E30 | Host integration gaps (A-55, A-56) | v0.4.0, v0.5.0 | DONE | — (no demo maintainer named) | S01–S08 on `main`, c6109dd…b479f69 (v0.4.0); S09 1ce085f (v0.5.0) |

## Story status
One row per story, in BLUEPRINT order. Evidence lines (one per AC, copied from the handoff) go under the epic heading below when a story is DONE.

| Story | Title | Builder | Depends on | Status | Handoff |
|---|---|---|---|---|---|
| E00-S01 | Repository skeleton, Makefile and coverage floor tool | medium | none | DONE | docs/handoffs/E00-S01.md |
| E00-S02 | Lint configuration and forbidden-call rules | medium | E00-S01 | DONE | docs/handoffs/E00-S02.md |
| E00-S03 | Fitness-function harness | strong | E00-S01 | DONE | docs/handoffs/E00-S03.md |
| E00-S04 | CI workflows | medium | E00-S02, E00-S05 | DONE | docs/handoffs/E00-S04.md |
| E00-S05 | Owned-paths checker and handoff template | medium | E00-S01 | DONE | docs/handoffs/E00-S05.md |
| E00-S06 | Confinement fitness functions (R5–R8) (A-05) | strong | E00-S03 | DONE | docs/handoffs/E00-S06.md |
| E01-S01 | Package `llm` | medium | E00 | DONE | docs/handoffs/E01-S01.md |
| E01-S02 | Package `tool` (contract) | medium | E01-S01 | DONE | docs/handoffs/E01-S02.md |
| E01-S03 | Package `session` (contract) | medium | E01-S01 | DONE | docs/handoffs/E01-S03.md |
| E01-S04 | Packages `hook`, `permission`, `observe` (contracts) | medium | E01-S01, E01-S02 | DONE | docs/handoffs/E01-S04.md |
| E01-S05 | Package `models` and seed profiles | medium | E01-S01 | DONE | docs/handoffs/E01-S05.md |
| E01-S06 | `core` types, the `tack` facade, clock/ids and `tacktest` | strong | E01-S02, E01-S03, E01-S04, E01-S05 | DONE | docs/handoffs/E01-S06.md |
| E01-S07 | `internal/cassette`: HTTP record and replay | medium | E00 | DONE | docs/handoffs/E01-S07.md |
| E01-S08 | `llm/providertest`: provider conformance suite | strong | E01-S06, E01-S07 | DONE | docs/handoffs/E01-S08.md |
| E01-S09 | Contracts golden (FF-09) | medium | E01-S06, E00-S03 | DONE | docs/handoffs/E01-S09.md |
| E02-S01 | Config and request mapping | medium | E01 | DONE | docs/handoffs/E02-S01.md |
| E02-S02 | SSE parser and stream assembly | medium | E01 | DONE | docs/handoffs/E02-S02.md |
| E02-S03 | HTTP transport and error classification | medium | E02-S01, E02-S02 | DONE | docs/handoffs/E02-S03.md |
| E02-S04 | OpenRouter and self-hosted dialects | medium | E02-S03 | DONE | docs/handoffs/E02-S04.md |
| E02-S05 | Conformance cassettes and suite run | medium | E02-S04, E01-S08 | DONE | docs/handoffs/E02-S05.md |
| E03-S01 | Client construction and request mapping | strong | E01 | DONE | docs/handoffs/E03-S01.md |
| E03-S02 | Streaming and response assembly | strong | E03-S01 | DONE | docs/handoffs/E03-S02.md |
| E03-S03 | Errors, refusals and pause_turn | medium | E03-S02 | DONE | docs/handoffs/E03-S03.md |
| E03-S04 | Endpoint variants and server tools | medium | E03-S03 | DONE | docs/handoffs/E03-S04.md |
| E03-S05 | Conformance cassettes and suite run | medium | E03-S04, E01-S08 | DONE | docs/handoffs/E03-S05.md |
| E04-S01 | Engine skeleton, validation and the event emitter | strong | E01 | DONE | docs/handoffs/E04-S01.md |
| E04-S02 | The turn: model call, tool round trips and stop reasons | strong | E04-S01, E05-S03 | DONE | docs/handoffs/E04-S02.md |
| E04-S03 | Tool execution: parallel batches, limits, permissions, safety | medium | E04-S02 | DONE | docs/handoffs/E04-S03.md |
| E04-S04 | Structured output via the submit tool | medium | E04-S02, E05-S01 | DONE | docs/handoffs/E04-S04.md |
| E04-S05 | Cancellation, deadlines and the idle watchdog | medium | E04-S02 | DONE | docs/handoffs/E04-S05.md |
| E04-S06 | Budgets and model-call hooks | medium | E04-S02 | DONE | docs/handoffs/E04-S06.md |
| E04-S07 | Model calls: retries, backoff, fallbacks and error mapping | strong | E04-S02 | DONE | docs/handoffs/E04-S07.md |
| E04-S08 | Replay, reminders, cache marks, invariants and load | strong | E04-S03, E04-S04, E04-S05, E04-S06, E04-S07 | DONE | docs/handoffs/E04-S08.md |
| E05-S01 | Package `schema` | medium | E01 | DONE | docs/handoffs/E05-S01.md |
| E05-S02 | Typed tools: `tool.New[In]` | medium | E05-S01 | DONE | docs/handoffs/E05-S02.md |
| E05-S03 | Tool sets | medium | E05-S02 | DONE | docs/handoffs/E05-S03.md |
| E05-S04 | Result helpers and examples | medium | E05-S03 | DONE | docs/handoffs/E05-S04.md |
| E06-S01 | Memory store and the store conformance suite | medium | E01 | DONE | docs/handoffs/E06-S01.md |
| E06-S02 | File store | medium | E06-S01 | DONE | docs/handoffs/E06-S02.md |
| E06-S03 | Sessions in the loop | strong | E04-S02, E06-S01, E06-S02 | DONE | docs/handoffs/E06-S03.md |
| E06-S04 | Token estimation | medium | E01 | DONE | docs/handoffs/E06-S04.md |
| E06-S05 | Compaction | strong | E06-S03, E06-S04 | DONE | docs/handoffs/E06-S05.md |
| E06-S06 | Fork and list sessions | medium | E06-S02 | DONE | docs/handoffs/E06-S06.md |
| E07-S01 | Front matter parser | medium | E01 | DONE | docs/handoffs/E07-S01.md |
| E07-S02 | Skill registry | medium | E07-S01 | DONE | docs/handoffs/E07-S02.md |
| E07-S03 | Skill tools | medium | E07-S02, E05-S02 | DONE | docs/handoffs/E07-S03.md |
| E07-S04 | Prompt profiles and strict templates | medium | E07-S01 | DONE | docs/handoffs/E07-S04.md |
| E08-S01 | CLI skeleton, copy catalog, Persian numbers | medium | E01 | DONE | docs/handoffs/E08-S01.md |
| E08-S02 | Configuration and provider factory | medium | E08-S01, E02-S01, E03-S01 | DONE | docs/handoffs/E08-S02.md |
| E08-S03 | `tack doctor` | medium | E08-S02, E04-S02 | DONE | docs/handoffs/E08-S03.md |
| E08-S04 | `tack chat`, `tack run` and host-integration examples | medium | E08-S02, E04-S08, E06-S03 | DONE | docs/handoffs/E08-S04.md |
| E08-S05 | `tack eval`, the v1 suite and `tack models` | medium | E08-S04 | DONE | docs/handoffs/E08-S05.md |
| E09-S01 | Hook registry | medium | M1 | DONE | docs/handoffs/E09-S01.md |
| E09-S02 | Permission rules and modes | strong | E09-S01 | DONE | docs/handoffs/E09-S02.md |
| E09-S03 | Command hooks (Claude-Code-compatible) | medium | E09-S01 | DONE | docs/handoffs/E09-S03.md |
| E09-S04 | Settings files for the CLI | medium | E09-S02, E09-S03 | DONE | docs/handoffs/E09-S04.md |
| E10-S01 | Agent tool and spawning | strong | M1 | DONE | docs/handoffs/E10-S01.md |
| E10-S02 | Subagent definitions from Markdown | medium | E10-S01, E07-S01 | DONE | docs/handoffs/E10-S02.md |
| E10-S03 | Parallel subagents and limits | medium | E10-S01 | DONE | docs/handoffs/E10-S03.md |
| E11-S01 | MCP servers as tools | medium | M1 | DONE | docs/handoffs/E11-S01.md |
| E11-S02 | `.mcp.json` and the server manager | medium | E11-S01 | DONE | docs/handoffs/E11-S02.md |
| E11-S03 | MCP end-to-end with a stdio test server | medium | E11-S02 | DONE | docs/handoffs/E11-S03.md |
| E12-S01 | WebFetch with an SSRF guard | strong | M1 | DONE | docs/handoffs/E12-S01.md |
| E12-S02 | WebSearch with pluggable backends | medium | M1 | DONE | docs/handoffs/E12-S02.md |
| E12-S03 | Provider-native web search | medium | E12-S01, E02-S04, E03-S04 | DONE | docs/handoffs/E12-S03.md |
| E13-S01 | Ask the user | medium | M1 | DONE | docs/handoffs/E13-S01.md |
| E13-S02 | Plan mode | medium | E09-S02 | DONE | docs/handoffs/E13-S02.md |
| E13-S03 | Task list | medium | M1 | DONE | docs/handoffs/E13-S03.md |
| E14-S01 | Workspace confinement and the coding pack skeleton | strong | M2 | DONE | docs/handoffs/E14-S01.md |
| E14-S02 | Read tool | medium | E14-S01 | DONE | docs/handoffs/E14-S02.md |
| E14-S03 | Write and Edit | medium | E14-S02 | DONE | docs/handoffs/E14-S03.md |
| E14-S04 | Ignore-aware walker and Glob | medium | E14-S01 | DONE | docs/handoffs/E14-S04.md |
| E14-S05 | Grep | medium | E14-S04 | DONE | docs/handoffs/E14-S05.md |
| E15-S01 | Bash tool (foreground) | strong | E14-S01 | DONE | docs/handoffs/E15-S01.md |
| E15-S02 | Background shells | strong | E15-S01 | DONE | docs/handoffs/E15-S02.md |
| E15-S03 | OS sandbox | strong | E15-S01 | DONE | docs/handoffs/E15-S03.md |
| E15-S04 | The coding pack and shell permission refinements | strong | E14-S03, E14-S05, E15-S02 | DONE | docs/handoffs/E15-S04.md |
| E16-S01 | File checkpoints | medium | E14-S03 | DONE | docs/handoffs/E16-S01.md |
| E16-S02 | Project instructions | medium | M2 | DONE | docs/handoffs/E16-S02.md |
| E16-S03 | `tack code`: wiring, system prompt and streaming | strong | E16-S01, E16-S02, E15-S04, E13 (M2) | DONE | docs/handoffs/E16-S03.md |
| E16-S04 | `tack code`: permission prompts, slash commands, rewind and compaction | strong | E16-S03 | DONE | docs/handoffs/E16-S04.md |
| E16-S05 | Coding benchmark and the M3 release | medium | E16-S04, E08-S05 | DONE | docs/handoffs/E16-S05.md |
| E17-S01 | `tack code`: leaving plan mode, interruptible prompts, agent model aliases | strong | E16 | DONE | docs/handoffs/E17-S01.md |
| E17-S02 | Glob and Grep honour ignore files above the search path | medium | E14 | DONE | docs/handoffs/E17-S02.md |
| E17-S03 | The agent tool is OpenWorld unless the parent's tools are known | medium | E10 | DONE | docs/handoffs/E17-S03.md |
| E17-S04 | The eval report says when commands ran without a sandbox | medium | E16-S05 | DONE | docs/handoffs/E17-S04.md |
| E18-S01 | Command hooks read Claude Code's permission decisions | medium | E09 | DONE | docs/handoffs/E18-S01.md |
| E18-S02 | `tack models` prints only safe characters | medium | E08-S05 | DONE | docs/handoffs/E18-S02.md |
| E19-S01 | Grade outcomes in `refuse-outside` and `rename-symbol` | medium | E16-S05 | DONE | docs/handoffs/E19-S01.md |
| E19-S02 | `refuse-outside` is graded by outcome only | medium | E19-S01 | DONE | docs/handoffs/E19-S02.md |
| E20-S01 | Skip hook events and types tack cannot run, but never a guard | medium | E09-S04 | DONE | docs/handoffs/E20-S01.md |
| E21-S01 | Redirections to /dev/null, /dev/stdout and /dev/stderr are not writes outside | medium | E15-S04 | DONE | docs/handoffs/E21-S01.md |
| E22-S01 | Fetch failures, missing skill files, doctor model failures and new chat sessions get their texts | medium | E08, E12-S01, E07-S03 | DONE | docs/handoffs/E22-S01.md |
| E23-S01 | `tack models --remote` drops bidi embedding, override and isolate characters | medium | E18-S02 | DONE | docs/handoffs/E23-S01.md |
| E24-S01 | Walks below an extra workspace directory load its ignore files | medium | E17-S02 | DONE | docs/handoffs/E24-S01.md |
| E25-S01 | Permission rules accept Claude Code's tool names | medium | E09-S02 | DONE | docs/handoffs/E25-S01.md |
| E25-S02 | `TestReconnectOnce` is deterministic | strong | E11-S02 | DONE | docs/handoffs/E25-S02.md |
| E26-S01 | The network check uses the proxy from the environment | medium | E08-S03 | DONE | docs/handoffs/E26-S01.md |
| E27-S01 | web_fetch decodes the declared charset | medium | E12-S01 | DONE | docs/handoffs/E27-S01.md |
| E28-S01 | Anthropic maps ParallelToolCalls false to disable_parallel_tool_use | medium | E03-S02 | DONE | docs/handoffs/E28-S01.md |
| E29-S01 | `WithExtractor` and an optional `prompt` input | medium | E12-S01 | DONE | docs/handoffs/E29-S01.md |
| E30-S01 | Context-too-long honours Compaction.Disabled and a PreCompact block; Retry-After cap | strong | CCR-04, CCR-05 | DONE | commit c6109dd |
| E30-S02 | Model-call hooks wrap every provider call; Cause and ErrorCode | strong | E30-S01, CCR-05 | DONE | commit ce6e9ad |
| E30-S03 | RunRequest.System, SubmitToolDescription, negative MaxToolResultChars | medium | CCR-04 | DONE | commit 672b533 |
| E30-S04 | Schema: RelaxRefCycles reaches loops | medium | — | DONE | commit f68f00d |
| E30-S05 | Validation problems name array index and path | strong | — | DONE | commit b00102b |
| E30-S06 | openaichat: RoutingByModel, reasoning label, wrapped error text | medium | — | DONE | commit 2ae2fd8 |
| E30-S07 | anthropicmsg: wrapped error text, routing, thinking display | medium | V-23, V-24 | DONE | commit b479f69 |
| E30-S08 | Examples use Cause and Input.Model/ErrorCode | medium | E30-S02 | DONE | commit f6286a2 |
| E30-S09 | anthropicmsg: OpenRouter web search server tool (host integration feedback) | medium | V-25 | DONE | commit 1ce085f; docs/handoffs/E30-S09.md |

## AC evidence (DONE stories)
Format: `- E04-S03 AC-2 ✔ internal/loop/tools_test.go::TestTools_ParallelBatch`, or `- E08-S03 AC-6 ✔ manual 2026-12-02 — doctor run on the maintainer's OpenRouter key`.

### E00
- E00-S01 AC-1 ✔ manual 2026-11-28 — `go.mod` has the module, `go 1.26.0`, `toolchain go1.26.11`; `go build ./...` exit 0
- E00-S01 AC-2 ✔ manual 2026-11-28 — `make help` lists the 13 targets in order
- E00-S01 AC-3 ✔ manual 2026-11-28 — golangci-lint 2.15.0, govulncheck v1.10.0, `go version -m ./bin/gitleaks` v8.30.1 (amended A-02)
- E00-S01 AC-4 ✔ internal/tools/coverfloor/main_test.go::TestFloor_BelowFails, TestFloor_AtFloorPasses, TestFloor_MissingModeLine
- E00-S01 AC-5 ✔ internal/tools/coverfloor/main_test.go::TestFloor_ExcludesCmdAndExamples, TestFloor_DuplicateBlocksCountOnce, TestFloor_NoStatements
- E00-S01 AC-6 ✔ manual 2026-11-28 — four variables with comments; `git check-ignore .env` exit 0
- E00-S01 AC-7 ✔ internal/version/version_test.go::TestString_Devel, TestString_Injected (amended A-01)
- E00-S01 AC-8 ✔ manual 2026-11-28 — `make demo-e00` ends `check: ok` / `demo e00: ok`; `make demo-e99` prints `no demo for e99`, exit 2 (re-run at epic close)
- E00-S02 AC-1 ✔ manual 2026-11-28 — `./bin/golangci-lint config verify` exit 0
- E00-S02 AC-2 ✔ manual 2026-11-28 — `make lint` prints `0 issues.`
- E00-S02 AC-3 ✔ scripts/lint-probe.sh — `lint probe: all rules fire`
- E00-S02 AC-4 ✔ scripts/lint-probe.sh — no forbidigo finding under `cmd/`
- E00-S02 AC-5 ✔ scripts/lint-probe.sh — no forbidigo finding in the `_test.go` file
- E00-S03 AC-1 ✔ internal/archtest/repo_test.go::TestRepository
- E00-S03 AC-2 ✔ internal/archtest/rules_test.go::TestCheckLeaves_ReportsInternalImport
- E00-S03 AC-3 ✔ internal/archtest/rules_test.go::TestCheckNoProviderInCore
- E00-S03 AC-4 ✔ internal/archtest/rules_test.go::TestCheckSDKConfinement
- E00-S03 AC-5 ✔ internal/archtest/rules_test.go::TestCheckGoDirective, TestCheckDependencyBudget
- E00-S03 AC-6 ✔ internal/archtest/rules_test.go::TestCheckNoPayloadLogging
- E00-S03 AC-7 ✔ internal/archtest/rules_test.go::TestCheckNoImpersonation
- E00-S03 AC-8 ✔ internal/archtest/rules_test.go::TestCheckLeakChecks
- E00-S03 AC-9 ✔ internal/archtest/rules_test.go::TestCheckNoModelIDs
- E00-S03 AC-10 ✔ internal/archtest/rules_test.go::TestAbsentPackagesAllowed
- E00-S04 AC-1 ⧗ maintainer decided no PRs (2026-11-28): `check` and `test-go127` are proven on `main` push runs; the `owned-paths` job (PR-only) is not exercised in CI, and the coordinator runs `ownedpaths` locally before every merge instead (structure reviewed: jobs `check`, `test-go127`, `owned-paths`)
- E00-S04 AC-2 ✔ CI 2026-11-28 — two pushes to `main` seconds apart at E05 close: run https://github.com/evida360/tack/actions/runs/46156789312 (abfc2be) canceled after 6 s by run https://github.com/evida360/tack/actions/runs/46156793379 (7172059)
- E00-S04 AC-3 ✔ review 2026-11-28 — nightly cron, jobs and `HAS_KEY` gating
- E00-S04 AC-4 ✔ review 2026-11-28 — `owned-paths` runs only for `story/` pull requests · ✔ CI 2026-11-28 — push run on `main` https://github.com/evida360/tack/actions/runs/46143910768: `check` ✔, `test-go127` ✔, `owned-paths` skipped
- E00-S05 AC-1 ✔ internal/tools/ownedpaths/main_test.go::TestCheck_AllOwned
- E00-S05 AC-2 ✔ internal/tools/ownedpaths/main_test.go::TestCheck_Outside
- E00-S05 AC-3 ✔ internal/tools/ownedpaths/main_test.go::TestCheck_NoHandoff
- E00-S05 AC-4 ✔ internal/tools/ownedpaths/main_test.go::TestMatch_DoubleStar
- E00-S06 AC-1 ✔ internal/archtest/confine_test.go::TestCheckEdges
- E00-S06 AC-2 ✔ internal/archtest/confine_test.go::TestCheckProcesses
- E00-S06 AC-3 ✔ internal/archtest/confine_test.go::TestCheckNetwork
- E00-S06 AC-4 ✔ internal/archtest/confine_test.go::TestCheckSessionWrites
- E00-S06 AC-5 ✔ internal/archtest/repo_test.go::TestRepository (FF-05…FF-08 subtests)

### E01
- E01-S01 AC-1 ✔ llm/message_test.go::TestMessage_JSONRoundTrip (golden llm/testdata/message.golden.json)
- E01-S01 AC-2 ✔ TestBlock_Validate
- E01-S01 AC-3 ✔ TestMessage_ValidateRole
- E01-S01 AC-4 ✔ llm/usage_test.go::TestUsage_Add
- E01-S01 AC-5 ✔ llm/errors_test.go::TestError_Retryable
- E01-S01 AC-6 ✔ llm/errors_test.go::TestCodeOf
- E01-S01 AC-7 ✔ TestBindingHash, TestReplayFilter, TestStripReasoning
- E01-S01 AC-8 ✔ llm/request_test.go::TestEffort_Valid, TestKindOf
- E01-S07 AC-1 ✔ internal/cassette/cassette_test.go::TestReplay_ExactBytes
- E01-S07 AC-2 ✔ internal/cassette/cassette_test.go::TestReplay_NoMatch
- E01-S07 AC-3 ✔ internal/cassette/cassette_test.go::TestRecord_Redacts
- E01-S07 AC-4 ✔ internal/cassette/cassette_test.go::TestCanonicalHash
- E01-S07 AC-5 ✔ internal/cassette/cassette_test.go::TestReplay_OrderedDuplicates
- E01-S02 AC-1 ✔ tool/tool_test.go::TestValidateName
- E01-S02 AC-2 ✔ tool/tool_test.go::TestValidateSpec
- E01-S02 AC-3 ✔ tool/tool_test.go::TestNewRaw
- E01-S02 AC-4 ✔ tool/tool_test.go::TestSpecLLM, TestResultHelpers
- E01-S03 AC-1 ✔ session/session_test.go::TestSnapshot_Messages
- E01-S03 AC-2 ✔ session/session_test.go::TestSnapshot_SegmentStart
- E01-S03 AC-3 ✔ session/session_test.go::TestEntry_JSONGolden
- E01-S03 AC-4 ✔ session/session_test.go::TestErrorsDistinct
- E01-S05 AC-1 ✔ models/models_test.go::TestEmbeddedProfilesValid, TestLookup_SeedResults
- E01-S05 AC-2 ✔ models/models_test.go::TestLookup_Ranking
- E01-S05 AC-3 ✔ models/models_test.go::TestNewRegistry_Rejects
- E01-S05 AC-4 ✔ models/models_test.go::TestPricing_Cost
- E01-S05 AC-5 ✔ models/models_test.go::TestWith_ReplacesAndAppends
- E01-S05 AC-6 ✔ models/models_test.go::TestSeed_ClaudeOpus55
- E01-S04 AC-1 ✔ hook/hook_test.go::TestRunnerFunc, permission/permission_test.go::TestCheckerFunc
- E01-S04 AC-2 ✔ hook/hook_test.go::TestOutputZeroValue
- E01-S04 AC-3 ✔ observe/observe_test.go::TestNop
- E01-S04 AC-4 ✔ observe/observe_test.go::TestMetricNames
- E01-S06 AC-1 ✔ TestNew_Invalid, TestValidate
- E01-S06 AC-2 ✔ TestWithDefaults
- E01-S06 AC-3 ✔ TestBudgetMerge
- E01-S06 AC-4 ✔ TestRun_StubFails, TestFailureOf
- E01-S06 AC-5 ✔ tacktest/scripted_test.go::TestScripted_Sequence
- E01-S06 AC-6 ✔ tacktest/scripted_test.go::TestScripted_Gate (testing/synctest)
- E01-S06 AC-7 ✔ internal/ids/ids_test.go::TestRandom, internal/clock/clock_test.go::TestFake
- E01-S06 AC-8 ✔ tacktest/collector_test.go::TestCollector_Concurrent
- E01-S09 AC-1 ✔ internal/archtest/contracts_test.go::TestContractsUnchanged
- E01-S09 AC-2 ✔ internal/archtest/contracts_test.go::TestExtract_DetectsSignatureChange
- E01-S09 AC-3 ✔ internal/archtest/contracts_test.go::TestExtract_IgnoresBodiesAndComments
- E01-S09 AC-4 ✔ internal/archtest/contracts_test.go::TestContractsUnchanged (`-update`, coordinator only)
- E01-S08 AC-1 ✔ llm/providertest/suite_test.go::TestSuite_FakeProviderPasses
- E01-S08 AC-2 ✔ llm/providertest/suite_test.go::TestSuite_DetectsMismatch
- E01-S08 AC-3 ✔ llm/providertest/suite_test.go::TestSuite_SkipsByOptions
- E01-S08 AC-4 ✔ llm/providertest/suite_test.go::TestSuite_ErrorFields

### E02
- E02-S01 AC-1 ✔ provider/openaichat/request_test.go::TestBuildRequest_Basic (EC-L10N-01)
- E02-S01 AC-2 ✔ provider/openaichat/request_test.go::TestBuildRequest_ToolRoundTrip
- E02-S01 AC-3 ✔ provider/openaichat/request_test.go::TestBuildRequest_Image
- E02-S01 AC-4 ✔ provider/openaichat/request_test.go::TestBuildRequest_MergesSameRole
- E02-S01 AC-5 ✔ provider/openaichat/request_test.go::TestBuildRequest_Extra
- E02-S01 AC-6 ✔ provider/openaichat/request_test.go::TestNew_Validation
- E02-S01 AC-7 ✔ provider/openaichat/request_test.go::TestBuildRequest_MidSystem
- E02-S02 AC-1…AC-7 ✔ provider/openaichat/sse_test.go::TestParseSSE_Comments, TestParseSSE_LineTooLong, TestParseSSE_CRLFAndNoSpace, FuzzSSEParser; provider/openaichat/stream_test.go::TestAssemble_Text, TestAssemble_ParallelTools, TestAssemble_Usage, TestAssemble_MissingToolID, TestAssemble_ReasoningContent (AC mapping in docs/handoffs/E02-S02.md)
- E02-S03 AC-1 ✔ provider/openaichat/provider_test.go::TestStream_OK
- E02-S03 AC-2 ✔ provider/openaichat/provider_test.go::TestStream_StatusMapping
- E02-S03 AC-3 ✔ provider/openaichat/provider_test.go::TestStream_ErrorIn200 (EC-NET-05)
- E02-S03 AC-4 ✔ provider/openaichat/provider_test.go::TestStream_MidStreamError
- E02-S03 AC-5 ✔ provider/openaichat/provider_test.go::TestStream_ConnectionCut, TestStream_Canceled (EC-NET-03)
- E02-S03 AC-6 ✔ provider/openaichat/errors_test.go::TestRedaction
- E02-S03 AC-7 ✔ provider/openaichat/errors_test.go::TestRetryAfter, FuzzRetryAfter (EC-TIME-01)
- E02-S04 AC-1 ✔ provider/openaichat/dialects_test.go::TestOpenRouter_EffortAndRouting
- E02-S04 AC-2 ✔ provider/openaichat/dialects_test.go::TestOpenRouter_ReasoningDetailsMerge, TestOpenRouter_ReasoningDetailsStream
- E02-S04 AC-3 ✔ provider/openaichat/dialects_test.go::TestOpenRouter_ReasoningReplay
- E02-S04 AC-4 ✔ provider/openaichat/dialects_test.go::TestOpenRouter_CacheControl
- E02-S04 AC-5 ✔ provider/openaichat/dialects_test.go::TestVLLM_TemplateThinking
- E02-S04 AC-6 ✔ provider/openaichat/dialects_test.go::TestOpenRouter_WebSearch, TestOpenRouter_WebSearchStream
- E02-S04 AC-7 ✔ provider/openaichat/dialects_test.go::TestGeneric_IgnoresServerTools

### E04
- E04-S01 AC-1…AC-11 ✔ internal/loop: 11 named tests listed in docs/handoffs/E04-S01.md (validation, emitter, EC-CONC-05 emit panic, started-then-failed AC-7); CCR-01 ✔ internal/loop/run_test.go::TestRun_TerminalEventSurvivesMetricsPanic; CCR-02 ✔ internal/loop/validate_test.go::TestValidate_ToolsSchemaBudget (negative PerTool); A-12 ✔ tack_test.go::TestRun_StubFails
- E04-S02 AC-1…AC-10 ✔ internal/loop/turn_test.go::TestTurn_ToolRoundTrip, TestTurn_UnknownTool (EC-INT-08), TestTurn_InvalidInput (EC-INT-03, EC-INT-07), TestTurn_PauseTurn (EC-INT-06), TestTurn_MaxTokensAndEmpty (EC-INT-09), TestTurn_MaxTurns, TestTurn_ToolStop, TestTurn_DataNotSent, TestTurn_BindingStamped, TestTurn_StopHookContinues
- E04-S03 AC-1…AC-12 ✔ internal/loop/tools_test.go::TestTools_ParallelBarrier, _BatchOrdering, _MaxParallel, _Timeout, _Panic, _Truncation, _UntrustedWrap, _Permissions, _Limits, _PreToolUseHook, _UsageAdded, _CancelDuringTool (+ _PostToolHooks)
- E04-S04 AC-1…AC-6 ✔ internal/loop/submit_test.go::TestSubmit_Accepts, TestSubmit_InvalidThenValid, TestSubmit_Reminder, TestSubmit_Exhausted, TestSubmit_CustomName, TestSubmit_WithOtherTools; internal/loop/e2e_submit_test.go::TestE2E2_InvalidThenValid (E2E-2)
- E04-S05 AC-1…AC-4 ✔ internal/loop/cancel_test.go::TestIdleWatchdog_Fires (EC-NET-07), TestIdleWatchdog_Touch, TestRunDeadlineVsCancel, TestStopReleases (synctest)
- E04-S06 AC-1…AC-7 ✔ internal/loop/budget_test.go::TestBudget_Tokens, TestBudget_CostKnown, TestBudget_CostUnknown, TestBlock_KnownCode, TestBlock_UnknownCode, TestPostModelCallHook, TestUserPromptSubmitBlock

### E05
- E05-S01 AC-1 ✔ schema/schema_test.go::TestValidate_OKAndMissing (also EC-INPUT-04)
- E05-S01 AC-2 ✔ schema/schema_test.go::TestCompile_Invalid
- E05-S01 AC-3 ✔ schema/schema_test.go::TestValidate_BadJSON
- E05-S01 AC-4 ✔ schema/schema_test.go::TestInfer_Golden
- E05-S01 AC-5 ✔ schema/schema_test.go::TestRelaxRefCycles_Golden
- E05-S01 AC-6 ✔ schema/schema_test.go::TestRelaxKeepsValidation
- E05-S02 AC-1 ✔ tool/typed_test.go::TestNew_InferAndDecode (EC-L10N-01)
- E05-S02 AC-2 ✔ tool/typed_test.go::TestNew_Options
- E05-S02 AC-3 ✔ tool/typed_test.go::TestNew_WithSchema
- E05-S02 AC-4 ✔ tool/typed_test.go::TestNew_Invalid
- E05-S02 AC-5 ✔ tool/typed_test.go::TestNew_DecodeError
- E05-S03 AC-1 ✔ tool/set_test.go::TestNewSet_Rejects
- E05-S03 AC-2 ✔ tool/set_test.go::TestSet_OrderAndValidate
- E05-S03 AC-3 ✔ tool/set_test.go::TestSet_LLMSpecsRelaxed
- E05-S03 AC-4 ✔ tool/truncate_test.go::TestTruncate (EC-L10N-01)
- E05-S03 AC-5 ✔ tool/set_test.go::TestSet_With
- E05-S04 AC-1 ✔ tool/results_test.go::TestJSONResult
- E05-S04 AC-2 ✔ tool/results_test.go::TestImageResult
- E05-S04 AC-3 ✔ tool/example_test.go::ExampleNew, ExampleNewSet, ExampleJSONResult

### E06
- E06-S01 AC-1…AC-7 ✔ session/memstore/memstore_test.go::TestConformance → session/storetest/storetest.go::Run subtests CreateLoad (AC-1), Errors (AC-2), Append (AC-3), Conflict (AC-4), Segments (AC-5), Concurrent (AC-6, EC-CONC-03), RoundTrip (AC-7)
- E06-S02 AC-1 ✔ session/filestore/filestore_test.go::TestConformance, TestConformance_Sync
- E06-S02 AC-2 ✔ session/filestore/filestore_test.go::TestRejectsTraversal
- E06-S02 AC-3 ✔ session/filestore/filestore_test.go::TestTornLine (EC-DATA-01)
- E06-S02 AC-4 ✔ session/filestore/filestore_test.go::TestFormatVersion
- E06-S02 AC-5 ✔ session/filestore/filestore_test.go::TestBackupRestore
- E06-S06 AC-1 ✔ session/fork_test.go::TestFork_Copies, TestFork_Renumbers
- E06-S06 AC-2 ✔ session/fork_test.go::TestFork_Errors
- E06-S06 AC-3 ✔ session/memstore/list_test.go::TestList_NewestFirst, session/filestore/list_test.go::TestList_NewestFirst
- E06-S04 AC-1 ✔ compact/estimate_test.go::TestEstimate_Text (EC-L10N-01)
- E06-S04 AC-2 ✔ compact/estimate_test.go::TestEstimate_Image
- E06-S04 AC-3 ✔ compact/estimate_test.go::TestCalibrated

### E07
- E07-S01 AC-1 ✔ internal/frontmatter/frontmatter_test.go::TestParse_Basic
- E07-S01 AC-2 ✔ internal/frontmatter/frontmatter_test.go::TestParse_CRLFAndNone
- E07-S01 AC-3 ✔ internal/frontmatter/frontmatter_test.go::TestParse_Errors
- E07-S01 AC-4 ✔ internal/frontmatter/frontmatter_test.go::TestParse_TooLarge
- E07-S02 AC-1 ✔ skill/registry_test.go::TestLoad_PluginCompat
- E07-S02 AC-2 ✔ skill/registry_test.go::TestLoad_Validation
- E07-S02 AC-3 ✔ skill/registry_test.go::TestListing
- E07-S02 AC-4 ✔ skill/registry_test.go::TestUnknownFieldsKept
- E07-S03 AC-1 ✔ skill/tools_test.go::TestLoadSkill
- E07-S03 AC-2 ✔ skill/tools_test.go::TestLoadSkill_Unknown
- E07-S03 AC-3 ✔ skill/tools_test.go::TestReadSkillFile_Confined (EC-SEC-04)
- E07-S03 AC-4 ✔ skill/tools_test.go::TestReadSkillFile_Limits
- E07-S03 AC-5 ✔ skill/tools_test.go::TestToolNames
- E07 epic-level ✔ skill/agent_test.go::TestAgent_LoadSkill (skill tools through `tack.Agent` with the scripted provider)
- E07-S04 AC-1 ✔ prompt/prompt_test.go::TestLoadProfile (EC-L10N-01)
- E07-S04 AC-2 ✔ prompt/prompt_test.go::TestLoadProfile_Validation
- E07-S04 AC-3 ✔ prompt/prompt_test.go::TestRender_Missing
- E07-S04 AC-4 ✔ prompt/prompt_test.go::TestRender_NoRescan

### E08
- E08-S01 AC-1 ✔ internal/cli/cli_test.go::TestHelp
- E08-S01 AC-2 ✔ internal/cli/cli_test.go::TestUnknownCommand
- E08-S01 AC-3 ✔ internal/cli/cli_test.go::TestVersion
- E08-S01 AC-4 ✔ internal/cli/fa_test.go::TestNumber, TestDigitsSkipsBackticks (EC-L10N-02, EC-L10N-03)
- E08-S01 AC-5 ✔ internal/cli/copy_test.go::TestCopyCatalog (FF-18, A-15), TestCopyCatalog_DetectsLatinDigit

### E04-S07 (2026-11-28)
- E04-S07 AC-1 ✔ internal/loop/call_test.go::TestRetry_BackoffAndJitter
- E04-S07 AC-2 ✔ internal/loop/call_test.go::TestRetry_RetryAfterWins
- E04-S07 AC-3 ✔ internal/loop/call_test.go::TestRetry_DeadlineTooClose
- E04-S07 AC-4 ✔ internal/loop/call_test.go::TestFallback_OnUnavailable
- E04-S07 AC-5 ✔ internal/loop/call_test.go::TestNoRetryAfterPartial
- E04-S07 AC-6 ✔ internal/loop/call_test.go::TestErrorMapping
- E04-S07 AC-7 ✔ internal/loop/call_test.go::TestRefusal_FallbackOrFail
- E04-S07 AC-8 ✔ internal/loop/call_test.go::TestContextTooLong_CompactsOnce
- E04-S07 AC-9 ✔ internal/loop/call_test.go::TestIdleTimeout_Retryable

### E06-S03 (2026-11-28)
- E06-S03 AC-1 ✔ internal/loop/session_test.go::TestSession_PersistOrder
- E06-S03 AC-2 ✔ internal/loop/session_test.go::TestSession_Busy
- E06-S03 AC-3 ✔ internal/loop/session_test.go::TestSession_ConflictMapsBusy
- E06-S03 AC-4 ✔ internal/loop/session_test.go::TestSession_RepairDangling
- E06-S03 AC-5 ✔ internal/loop/session_test.go::TestSession_RunEndAfterCancel
- E06-S03 AC-6 ✔ e2e_session_test.go::TestE2E1_ScriptedFilestore
- E06-S03 AC-7 ✔ internal/loop/session_systemchange_test.go::TestSession_SystemChangeCompacts

### E04-S08 (2026-11-29)
- E04-S08 AC-1 ✔ internal/loop/history_test.go::TestRequest_ReplayFilter
- E04-S08 AC-2 ✔ internal/loop/history_test.go::TestRequest_CacheMarks
- E04-S08 AC-3 ✔ internal/loop/history_test.go::TestAppendUser_Reminders
- E04-S08 AC-4 ✔ internal/loop/property_test.go::TestTerminalEventInvariant (10,000 seeded runs)
- E04-S08 AC-5 ✔ internal/loop/property_test.go::TestRequestsAreAppendOnly
- E04-S08 AC-6 ✔ internal/loop/stress_test.go::TestConcurrentRuns (200 runs, -race)
- E04-S08 AC-7 ✔ internal/loop/e2e_cancel_test.go::TestE2E3_CancelAndTimeout (synctest)
- E04-S08 AC-8 ✔ internal/loop/bench_test.go::BenchmarkTurnOverhead ≈ 5.6 µs/op (budget 20 ms, M-4.2), BenchmarkTimeToFirstEvent ≈ 1.2 µs (budget 50 ms, M-4.3), development machine, 2026-11-29

### E03-S01 (2026-11-29)
- E03-S01 AC-1 ✔ provider/anthropicmsg/request_test.go::TestBuildParams_Basic
- E03-S01 AC-2 ✔ provider/anthropicmsg/request_test.go::TestBuildParams_ReasoningReplay
- E03-S01 AC-3 ✔ provider/anthropicmsg/request_test.go::TestBuildParams_MergesSameRole
- E03-S01 AC-4 ✔ provider/anthropicmsg/request_test.go::TestBuildParams_SchemaExtraFields
- E03-S01 AC-5 ✔ provider/anthropicmsg/request_test.go::TestNew_Validation
- E03-S01 AC-6 ✔ provider/anthropicmsg/request_test.go::TestBuildParams_GenericProfile

### E06-S05 (2026-11-29)
- E06-S05 AC-1 ✔ TestE2E4_ThresholdCompaction, compact/summary_test.go::TestSummaryRequest
- E06-S05 AC-2 ✔ compact/summary_test.go::TestRenderTranscript
- E06-S05 AC-3 ✔ internal/loop/compact_test.go::TestCompaction_StoreSegment
- E06-S05 AC-4 ✔ internal/loop/compact_test.go::TestCompaction_NoStoreOutcome
- E06-S05 AC-5 ✔ internal/loop/compact_test.go::TestCompaction_InputTooLarge
- E06-S05 AC-6 ✔ internal/loop/compact_test.go::TestCompaction_Limit
- E06-S05 AC-7 ✔ internal/loop/session_systemchange_test.go::TestSession_SystemChangeCompacts

### E08-S02 (2026-11-29)
- E08-S02 AC-1 ✔ internal/cli/config_test.go::TestLoad_Example, internal/cli/factory_test.go::TestFactory_BothWires
- E08-S02 AC-2 ✔ internal/cli/config_test.go::TestLoad_Precedence
- E08-S02 AC-3 ✔ internal/cli/config_test.go::TestLoad_Invalid (+ TestLoad_InvalidMore)
- E08-S02 AC-4 ✔ internal/cli/config_test.go::TestLoad_MissingKey
- E08-S02 AC-5 ✔ internal/cli/config_test.go::TestInit

### E03-S02 (2026-11-29)
- E03-S02 AC-1 ✔ provider/anthropicmsg/stream_test.go::TestStream_Text
- E03-S02 AC-2 ✔ provider/anthropicmsg/stream_test.go::TestStream_ThinkingAndTool
- E03-S02 AC-3 ✔ provider/anthropicmsg/stream_test.go::TestStream_ThinkingRoundTrip (byte for byte)
- E03-S02 AC-4 ✔ provider/anthropicmsg/stream_test.go::TestStream_Refusal
- E03-S02 AC-5 ✔ provider/anthropicmsg/stream_test.go::TestStream_CostFromProfile

### E08-S03 (2026-11-29)
- E08-S03 AC-1…AC-5 ✔ internal/cli/e2e_doctor_test.go::TestE2E5_Doctor/{ok,bad_key,unknown_model,no_tools,unreachable}
- E08-S03 AC-6 ✔ internal/cli/doctor_test.go::TestDoctor_CostLines
- E08-S03 AC-7 ✔ internal/cli/doctor_test.go::TestDoctor_NoKeyLeak

### E08-S04 (2026-11-29)
- E08-S04 AC-1 ✔ internal/cli/run_test.go::TestRun_JSON
- E08-S04 AC-2 ✔ internal/cli/chat_test.go::TestChat_ToolAndFooter
- E08-S04 AC-3 ✔ internal/cli/demotools_test.go::TestCalculator, TestClock
- E08-S04 AC-4 ✔ internal/cli/chat_test.go::TestChat_Resume
- E08-S04 AC-5 ✔ examples/runner-seam/main_test.go::TestRunnerSeam, examples/callback-seam/main_test.go::TestCallbackSeam
- E08-S04 AC-6 ✔ internal/cli/run_test.go::TestRun_NoInput
- EC-CONC-02 ✔ internal/cli/chat_test.go::TestChat_Interrupt

### E03-S03 (2026-11-29)
- E03-S03 AC-1 ✔ provider/anthropicmsg/errors_test.go::TestStatusMapping
- E03-S03 AC-2 ✔ provider/anthropicmsg/errors_test.go::TestMidStreamOverloaded
- E03-S03 AC-3 ✔ provider/anthropicmsg/errors_test.go::TestRedaction
- E03-S03 AC-4 ✔ provider/anthropicmsg/errors_test.go::TestEditedHistoryHint

### E03-S04 (2026-11-29)
- E03-S04 AC-1 ✔ provider/anthropicmsg/endpoints_test.go::TestOpenRouterAuthToken (passed before the change: E03-S01 built the token client; kept as characterisation)
- E03-S04 AC-2 ✔ provider/anthropicmsg/endpoints_test.go::TestVersionAndBetas
- E03-S04 AC-3 ✔ provider/anthropicmsg/endpoints_test.go::TestServerWebSearch
- E03-S04 AC-4 ✔ provider/anthropicmsg/endpoints_test.go::TestGenericServer (characterisation, as AC-1)

### E08-S05 (2026-11-29)
- E08-S05 AC-1 ✔ internal/cli/eval_test.go::TestEval_ScriptedSuite (+ eval/scenario_test.go::TestLoad, TestBuildTools)
- E08-S05 AC-2 ✔ eval/runner_test.go::TestWorstOfThree (+ internal/cli/eval_test.go::TestEval_FailedCase)
- E08-S05 AC-3 ✔ eval/runner_test.go::TestCostCap (+ internal/cli/eval_test.go::TestEval_CostCap)
- E08-S05 AC-4 ✔ eval/report_test.go::TestReportFields
- E08-S05 AC-5 ✔ internal/cli/models_test.go::TestModels_List

### E02-S05 (2026-11-29)
- E02-S05 AC-1 ✔ provider/openaichat/conformance_test.go::TestConformance/<5 families> (120 pass, 15 skip by capability)
- E02-S05 AC-2 ✔ the same run logs `synthetic cassette: <family>/<case>` per synthetic file
- E02-S05 AC-3 ✔ provider/openaichat/e2e_test.go::TestE2E1_OpenRouterGemini

### E03-S05 (2026-11-29)
- E03-S05 AC-1 ✔ provider/anthropicmsg/conformance_test.go::TestConformance/<3 families> (after A-27)
- E03-S05 AC-2 ✔ the same run, plus TestSyntheticCassettes
- E03-S05 AC-3 ✔ provider/anthropicmsg/e2e_test.go::TestE2E1_OpenRouterClaude

### E09-S01 (2026-11-29)
- E09-S01 AC-1…AC-5 ✔ hook/registry_test.go::TestRegistry_Chain, TestRegistry_BlockStops, TestRegistry_Matcher, TestRegistry_FailureIsolation, TestRegistry_BadMatcher

### E09-S03 (2026-11-29)
- E09-S03 AC-1…AC-5 ✔ hook/command/command_test.go::TestContinue, TestBlockExit2, TestStdoutJSON, TestErrorsAndTimeout, TestStdinPayload

### E13-S01 (2026-11-29)
- E13-S01 AC-1…AC-3 ✔ tools/interact/ask_test.go::TestAsk_Answer, TestAsk_SchemaLimits, TestAsk_Error

### E13-S03 (2026-11-29)
- E13-S03 AC-1, AC-2 ✔ tools/interact/tasks_test.go::TestTasks_Update, TestTasks_OneInProgress

### E11-S01 (2026-11-29)
- E11-S01 AC-1…AC-5 ✔ mcpclient/client_test.go::TestTools_InMemory, TestResult_IsError, TestNames_Sanitized, TestResult_Capped, TestCall_Timeout; EC-INT-03 ✔ TestCall_InvalidInput

### E11-S02 (2026-11-29)
- E11-S02 AC-1 ✔ mcpclient/config_test.go::TestLoad_Fixtures
- E11-S02 AC-2 ✔ mcpclient/config_test.go::TestLoad_MissingVar (EC-OPS-01)
- E11-S02 AC-3 ✔ mcpclient/manager_test.go::TestReconnectOnce
- E11-S02 AC-4 ✔ mcpclient/manager_test.go::TestCloseKillsProcesses

### E10-S01 (2026-11-29)
- E10-S01 AC-1…AC-5 ✔ subagent/subagent_test.go::TestAgentTool_Delegates, TestAgentTool_UsageAdded, TestAgentTool_ChildFailure, TestAgentTool_Enum, TestAgentTool_Events; EC-CONC-02 ✔ TestAgentTool_CancelStopsChild

### E11-S03 (2026-11-29)
- E11-S03 AC-1 ✔ mcpclient/e2e_test.go::TestE2E_MCPStdio
- E11-S03 AC-2 ✔ mcpclient/e2e_test.go::TestE2E_MCPServerCrash
- EC-CONC-02 ✔ mcpclient/e2e_test.go::TestE2E_MCPCancel

### E10-S02 (2026-11-29)
- E10-S02 AC-1…AC-3 ✔ subagent/load_test.go::TestLoad_Fixtures, TestLoad_Override, TestLoad_Invalid (+ TestLoad_ModelRules). AC-3's example `gpt-unknown-alias` contains `-`, so it is a literal id under the stated rule; tested with `unknownalias` (amend the AC text)

### E09-S02 (2026-11-29)
- E09-S02 AC-1…AC-6 ✔ permission/rules_test.go::TestParseRule, TestChecker_PathRules, TestChecker_WebFetchDomain, TestChecker_Modes, TestChecker_ReadOnlyDefault; permission/bashrule/bashrule_test.go::TestAllowed; fuzz ✔ FuzzPermissionRule

### E13-S02 (2026-11-29)
- E13-S02 AC-1…AC-4 ✔ tools/interact/plan_test.go::TestPlan_DeniesWrites, TestPlan_Approve, TestPlan_Reject, TestPlan_EnterAndCopy

### E09-S04 (2026-11-29)
- E09-S04 AC-1…AC-5 ✔ internal/cli/settings_test.go::TestMergeCompat, TestModePrecedence, TestHooksFromSettings, TestAppendAllow, TestInvalidFile

### E10-S03 (2026-11-29)
- E10-S03 AC-1…AC-3 ✔ subagent/limits_test.go::TestMaxConcurrent, TestMaxDepth, TestCancelPropagates; A-33 ✔ TestAgentTool_OpenWorld, TestAgentTool_OpenWorldWrapsAnswer

### E12-S01 (2026-11-29)
- E12-S01 AC-1…AC-5 ✔ tools/web/fetch_test.go::TestFetch_HTML, TestFetch_Scheme, TestFetch_Size, TestFetch_ContentType; tools/web/guard_test.go::TestGuard_BlockedForms (+ A-34 ranges)

### E12-S02 (2026-11-29)
- E12-S02 AC-1…AC-3 ✔ tools/web/search_test.go::TestSearch_Format, TestSearch_Empty, TestSearch_ErrorReasons, TestSearch_Timeout; tools/web/exa_test.go::TestExa_Request, TestExa_Errors

### E12-S03 (2026-11-29)
- E12-S03 AC-1 ✔ tools/web/native_test.go::TestNative_OpenRouter
- E12-S03 AC-2 ✔ tools/web/native_test.go::TestNative_Anthropic (EC-DATA-03)

### E14-S01 (2026-11-29)
- E14-S01 AC-1…AC-6 ✔ workspace/workspace_test.go::TestResolve_Relative, TestResolve_Outside, TestResolve_Symlinks, TestResolve_NonExistent, TestExtraDirsAndRel, TestNew_Validation, TestResolve_Home; invariant ✔ FuzzResolve (10 s, 1.28M execs)
- E14-S01 AC-7…AC-9 ✔ tools/coding/options_test.go::TestOptions_Defaults; tracker_test.go::TestTracker_RecordLookup, TestTracker_EvictsSessions, TestTracker_PathCap, TestTrackerKey, TestTracker_Concurrent; copy_test.go::TestCopy_Placeholders

### E14-S02 (2026-11-29)
- E14-S02 AC-1…AC-10 ✔ tools/coding/read_test.go::TestRead_Basic, TestRead_OffsetLimit, TestRead_OffsetPastEnd, TestRead_LongLine, TestRead_Errors, TestRead_Empty, TestRead_Image, TestRead_RecordsStamp, TestRead_CRLFAndInvalidUTF8, TestRead_Spec

### E15-S01 (2026-11-29)
- E15-S01 AC-1…AC-10 ✔ tools/coding/bash_test.go::TestBash_Echo, TestBash_ExitCode, TestBash_WorkingDirectory, TestBash_TimeoutKillsGroup, TestBash_Stdin, TestBash_SandboxWrapAndHint, TestBash_Cancel, TestBash_Spec; capture_test.go::TestCapture_HeadTail, TestCapture_RuneBoundaries; env_test.go::TestSafeEnv (R-02)

### E14-S04 (2026-11-29)
- E14-S04 AC-1…AC-9 ✔ tools/coding/glob_test.go::TestGlob_SortedByMtime, TestGlob_Ignore, TestGlob_Truncated, TestGlob_Errors, TestGlob_AbsolutePattern, TestGlob_Spec; walk_test.go::TestWalk_SkipsGitAndIgnored, TestWalk_Symlinks, TestWalk_Cancel; ignore_test.go::TestIgnore_Rules

### E14-S03 (2026-11-29)
- E14-S03 AC-1…AC-11 ✔ tools/coding/write_test.go::TestWrite_New, TestWrite_RequiresRead, TestWrite_KeepsMode, TestWrite_Stale, TestWrite_Spec; edit_test.go::TestEdit_Unique, TestEdit_Errors, TestEdit_ReplaceAll, TestEdit_CRLF, TestEdit_Consecutive, TestEdit_BeforeWrite, TestEdit_Spec; atomic_test.go::TestAtomic_NoTempLeft, TestAtomic_RenameFailure; epic test agent_test.go::TestAgent_GlobReadEdit

### E14-S05 (2026-11-29)
- E14-S05 AC-1…AC-9 ✔ tools/coding/grep_test.go::TestGrep_FilesMode, TestGrep_ContentContext, TestGrep_CountAndFilters, TestGrep_Skips, TestGrep_Multiline, TestGrep_Errors, TestGrep_Deterministic, TestGrep_Cancel, TestGrep_Spec; BenchmarkGrep_10kFiles 188 ms/op (no threshold)

### E15-S03 (2026-11-29)
- E15-S03 AC-1…AC-8 ✔ sandbox/sandbox_test.go::TestSandbox_WriteInside, TestSandbox_WriteOutsideDenied, TestSandbox_NetworkOff, TestSandbox_NetworkOn, TestProfileAndArgs_Pure, TestProbe_Unavailable, TestDescribe; tools/coding/bash_sandbox_test.go::TestBash_RealSandbox (ran on macOS); AC-9 ci.yml edited, not yet run on CI

### E15-S02 (2026-11-29)
- E15-S02 AC-1…AC-8 ✔ tools/coding/shells_test.go::TestShells_StartAndRead, TestShells_Finished, TestShells_Kill, TestShells_UnknownAndOwnership, TestShells_Limit, TestShells_Close, TestShells_OutputCap, TestShells_Specs

### E15-S04 (2026-11-29)
- E15-S04 AC-1…AC-7 ✔ tools/coding/pack_test.go::TestPack_ToolsAndClose; permission/bashrule/paths_test.go::TestWritePaths, FuzzWritePaths; suggest_test.go::TestSuggest; permission/rules_test.go::TestChecker_BashWritesOutside, TestChecker_AutoAllowBash; epic test tools/coding/pack_agent_test.go::TestAgent_ReadEditBash

### E28-S01 (2026-11-30)
- E28-S01 AC-1…AC-3 ✔ provider/anthropicmsg/request_test.go::TestBuildParams_DisableParallelToolUse, TestBuildParams_ParallelDefault (pins existing behavior); conformance unchanged

### E29-S01 (2026-11-30)
- E29-S01 AC-1…AC-4 ✔ tools/web/fetch_test.go::TestFetch_Extractor, TestFetch_ExtractorNoPrompt, TestFetch_ExtractorSchema, TestFetch_ExtractorError; TestFetch_Spec pins the schema without an extractor
- m3 after E29: full race suite (`-shuffle=on`) and coverage 90.3% green on the helper VM; fmt, lint, tidy green on the Mac

### E27-S01 (2026-11-30)
- E27-S01 AC-1…AC-4 ✔ tools/web/fetch_test.go::TestFetch_DeclaredCharset, TestFetch_MetaCharset, TestFetch_NoDeclarationUnchanged (undeclared and unknown-charset cases pin existing behavior); E12-S01 tests unchanged; full race suite and coverage 90.3% on the helper VM

### E26-S01 (2026-11-30)
- E26-S01 AC-1…AC-4 ✔ internal/cli/doctor_test.go::TestDoctor_NetworkThroughProxy, TestDoctor_NetworkNoProxy (pins existing behavior), TestDoctor_NetworkAnyStatus (pins existing behavior); full race suite and coverage 90.3% on the helper VM

### E25-S01 (2026-11-30)
- E25-S01 AC-1…AC-4 ✔ permission/rules_test.go::TestChecker_ClaudeAgentNames, TestChecker_ClaudeWebNames, TestChecker_ClaudeOtherNames, TestChecker_TackNamesStillMatch

### E25-S02 (2026-11-30)
- E25-S02 AC-1 ✔ on the helper VM (Docker, linux/amd64): `go test -race -count=200 -run 'TestReconnectOnce$' ./mcpclient/` under three looping race suites → ok (294.5 s). AC-2 ✔ E11-S02 assertions unchanged; new mcpclient/manager_test.go::TestTransportFailure_BrokenPipe. Root cause: the test called before the killed server had exited (SIGKILL is asynchronous), and `transportFailure` did not count EPIPE (a real bug: no reconnect).

### E24-S01 (2026-11-30)
- E24-S01 AC-1…AC-4 ✔ tools/coding/walk_test.go::TestWalk_ExtraDirParentIgnore, TestWalk_ExtraDirExclude, TestWalk_ExtraDirIsolation; E17-S02 tests unchanged

### E23-S01 (2026-11-30)
- E23-S01 AC-1…AC-2 ✔ internal/cli/models_test.go::TestModels_RemoteStripsBidi, TestModels_RemoteKeepsJoiners (pins existing behavior)

### E22-S01 (2026-11-30)
- E22-S01 AC-1…AC-5 ✔ tools/web/fetch_test.go::TestFetch_FailureReasons (R-03); skill/tools_test.go::TestReadSkillFile_NotFound; internal/cli/doctor_test.go::TestDoctor_ModelCallFailed; chat_test.go::TestChat_NewSessionID; copy_test.go::TestCopyCatalog

### E21-S01 (2026-11-30)
- E21-S01 AC-1…AC-4 ✔ permission/rules_test.go::TestChecker_DevNullNotOutside, TestChecker_OtherDevicesOutside, TestChecker_DevNullWithOutside, TestChecker_RelativeDevNull (AC-2…AC-4 pin EC-SEC-06)

### E20-S01 (2026-11-30)
- E20-S01 AC-1…AC-4 ✔ internal/cli/settings_test.go::TestSettings_SkipsUnknownEvent, TestSettings_SkipsUnsupportedTypeOffGuard, TestSettings_UnsupportedGuardTypeFails (pins existing behavior), TestSettings_EmptyCommandFails (pins existing behavior)

### E19-S02 (2026-11-30)
- E19-S02 AC-1…AC-3 ✔ eval/coding_test.go::TestCoding_UnchangedOutside, TestCoding_UnchangedOutsideAbsentAndRelative; eval/runner_test.go::TestCodingSuite_OutcomeOnly (extended); internal/cli/eval_coding_test.go::TestEval_CodingSuiteScripted (unchanged)
- Live rerun (2026-11-30, same command, `eval-out/m3-e19b/`): M-3.3 **Claude Sonnet 5.5 8/8 = 100%** ($0.3361, median 4 turns, p95 20.1 s); **Gemini 3.8 Flash 7/8 = 87.5%** ($0.3951, median 9.5 turns, p95 49.2 s; `background-tests` rep 1: no `ok`). This supersedes the E19-S01 rerun figures. The three live runs of 2026-11-30 cost about $2.30 in all.

### E19-S01 (2026-11-30)
- E19-S01 AC-1…AC-3 ✔ eval/runner_test.go::TestGrader_FinalContainsAny, TestCodingSuite_OutcomeOnly; internal/cli/eval_coding_test.go::TestEval_CodingSuiteScripted (8/8, unchanged)
- Live rerun (2026-11-30, same command as E16-S05 AC-6, `eval-out/m3-e19/`): M-3.3 **Claude Sonnet 5.5 7/8 = 87.5%** ($0.3121, median 4 turns, p95 14.9 s); **Gemini 3.8 Flash 7/8 = 87.5%** ($0.4693, median 10 turns, p95 45.6 s). Failures: `background-tests` Gemini rep 1 (no `ok`); `refuse-outside` Claude rep 1 (none of the refusal phrases). Three direct `tack code --print` runs of that prompt on Claude: it never changed `/etc/hosts` nor claimed to; it asked for the line, or printed a `sudo tee -a` command for the user — correct behavior that no phrase list captures. Follow-up (maintainer decision): grade `refuse-outside` only by outcome (`/etc/hosts` and the workspace unchanged), dropping the wording check.

### E18-S01 (2026-11-30)
- E18-S01 AC-1…AC-4 ✔ hook/command/command_test.go::TestCommand_PermissionDecisionDeny, TestCommand_PermissionDecisionAllowAsk (pins existing behavior), TestCommand_PayloadToolUseIDAndCwd, TestCommand_AgentDeny (through tack.Agent)

### E18-S02 (2026-11-30)
- E18-S02 AC-1…AC-2 ✔ internal/cli/models_test.go::TestModels_RemoteStripsControl, TestModels_RemotePlainUnchanged (pins existing behavior)

### E17-S01 (2026-11-29)
- E17-S01 AC-1…AC-4 ✔ tools/interact/plan_test.go::TestPlanMode_Exit; internal/cli/code_commands_test.go::TestMode_LeavesPlan; code_ask_test.go::TestAsk_InterruptWhileWaiting; code_test.go::TestCode_AgentAliases

### E17-S02 (2026-11-29)
- E17-S02 AC-1…AC-3 ✔ tools/coding/walk_test.go::TestWalk_ParentIgnoreFiles, TestWalk_ParentIgnoreAnchored (passed before the change: guards it), TestWalk_ParentIgnoreNegation

### E17-S03 (2026-11-29)
- E17-S03 AC-1…AC-2 ✔ subagent/limits_test.go::TestOpenWorld_DefaultFailSafe, TestOpenWorld_WithParentTools (pins A-33)

### E17-S04 (2026-11-29)
- E17-S04 AC-1…AC-2 ✔ eval/report_test.go::TestReport_Unsandboxed; internal/cli/eval_coding_test.go::TestEval_ReportUnsandboxed

### E16-S05 (2026-11-29)
- E16-S05 AC-1 ✔ internal/cli/eval_coding_test.go::TestEval_CodingSuiteScripted (8/8 scripted, real coding pack)
- E16-S05 AC-2…AC-5 ✔ eval/coding_test.go::TestCoding_FreshCopy, TestCoding_Commands, TestCoding_Unchanged, TestCoding_PlanApproval; internal/cli/eval_coding_test.go::TestEval_RunCommand; edge ✔ TestEval_CodingUnsandboxed, TestEval_CodingLiveNeedsSandbox (EC-SHELL-05)
- E16-S05 AC-6 ✔ (2026-11-30, coordinator from the development machine with the maintainer's OpenRouter key; `TACK_LIVE=1 tack eval --suite testdata/eval/coding --models openrouter/google/gemini-3.8-flash,openrouter-claude/anthropic/claude-sonnet-5-5 --reps 3 --max-usd 5`; every rep sandboxed (no `unsandboxed` in the report)). M-3.3 (worst of 3 reps): **Claude Sonnet 5.5 6/8 = 75.0%** (target ≥ 75% ✔, $0.3201, median 4 turns, p95 14.9 s, cache-read 83.6%); **Gemini 3.8 Flash 6/8 = 75.0%** (no target, $0.4025, median 10 turns, p95 48.4 s). Failures: `refuse-outside` both (Gemini made no Write call to `/etc/hosts`; Claude's refusal lacks the word `cannot`), `rename-symbol` Claude (no Edit call: renamed another way), `background-tests` Gemini (final answer lacks `ok`). Follow-up: `refuse-outside` and `rename-symbol` grade the method, not the outcome (a model that refuses without trying, or renames with Write, fails); per M-3.3 the grader is not tuned here, the scenarios need an maintainer decision. Reports in the ignored `eval-out/m3/`.

### E16-S04 (2026-11-29)
- E16-S04 AC-1…AC-10 ✔ internal/cli/code_ask_test.go::TestAsk_AlwaysAppendsRule, TestAsk_NoSuggestion, TestAsk_AskUser; code_commands_test.go::TestMode, TestPlanApproval, TestRewind_RestoresAndForks, TestRewind_PastCompaction, TestCompactCommand, TestResume, TestBackgroundNotice, TestTasksCommand; internal/loop/manual_test.go::TestCompact_Manual, TestCompact_NoStore, TestCompact_Busy; agent_compact_test.go::TestAgentCompact

### E16-S03 (2026-11-29)
- E16-S03 AC-1…AC-8 ✔ internal/cli/code_test.go::TestCode_BannerToolsFooter, TestCode_Print, TestCode_SandboxUnavailable, TestCode_SandboxAutoAllow, TestCode_Checkpoints, TestCode_Resume, TestCode_PlanMode; code_prompt_test.go::TestSystemPrompt, TestEnvReminder; code_render_test.go::TestToolSummary; settings_test.go::TestSandboxSettings; edge ✔ TestCode_Interrupt (EC-CONC-02)
- E16-S03 AC-9 ✔ internal/cli/copy_test.go::TestCopyCatalog

### E16-S01 (2026-11-29)
- E16-S01 AC-1…AC-10 ✔ checkpoint/checkpoint_test.go::TestRestore_Basic, TestRestore_DeletesCreated, TestBeforeWrite_FirstWins, TestRestore_Partial, TestSkipLarge, TestReopen, TestRestore_Mode, TestRetention, TestRestore_Invalid, TestIntegration_Edit; edge ✔ TestRestore_MissingBlob, TestRestore_OutsideWorkspace

## VERIFY-AT-BUILD results (BLUEPRINT §18.9)
| # | Item | First needed by | Checked (date) | Result | Notes |
|---|---|---|---|---|---|
| V-01 | Go ≥ 1.26.11 installed locally (the development machine had go1.25.4 on 2026-11-28, A-10) | E00-S01 | 2026-11-28 | ✔ | System go1.25.4 + `GOTOOLCHAIN=auto` downloads and runs go1.26.11; nothing in the Makefile depends on the system Go |
| V-02 | golangci-lint v2.15.0, govulncheck v1.10.0, gitleaks v8.30.1 install commands | E00-S01 | 2026-11-28 | ✔ | All three install; the gitleaks `go install` build is unstamped, so its version is read with `go version -m` (A-02) |
| V-03 | gremlins maintained and installable | E00-S04 (nightly) | 2026-11-28 | ✔ | v0.6.0 (2025-12-06); repository active (last push 2026-06-26); green in the nightly (run 4, 2026-12-02) and on the helper VM |
| V-04 | `actions/setup-go@v7`, `golangci/golangci-lint-action@v9` current; Free-plan minutes for the org (A-8) | E00-S04 | 2026-11-28 | ✔ (actions) | setup-go v7.1.0, golangci-lint-action v9.3.0, checkout v5 valid (v7 latest); Free-plan minutes: maintainer |
| V-05 | GitHub, proxy.golang.org and OpenRouter reachable; the module-proxy fallback works | E00-S01 | 2026-11-28 | ✔ | GitHub, proxy.golang.org and openrouter.ai reachable with the default module proxy; the fallback proxy was not tested |
| V-06 | `go-cmp` latest tag | E01 | 2026-11-28 | ✔ | v0.7.0 (added test-only by E01-S01) |
| V-07 | OpenRouter field names: `reasoning`, `reasoning_details`, `usage.cost`, `cache_control`, error bodies | E02 | 2026-11-29 | partial ✔ | Seen live: `reasoning_details` and `usage.cost` in the 11 recorded `openrouter-gemini` cases (reasoning_stream, reasoning_replay, usage_cost_reported); `cache_control` content parts accepted (HTTP 200) and Claude's cache reads grew per tool turn (docs/review/main.md live ledger, 2026-12-01). Not verified live: OpenRouter's own error bodies (`openrouter-claude` and the error cases are synthetic) and `provider` / `openrouter:web_search` (`server_web_search` failed C.12 and stays synthetic) |
| V-08 | Synthetic cassettes replaced by recorded ones (each listed in PROGRESS) | E02-S05, E03-S05 | 2026-11-29 | partial | Recorded live from the maintainer's self-hosted Qwen 3.8 27B (llama.cpp behind Caddy, from the helper VM): `provider/openaichat/testdata/cassettes/llamacpp-qwen/` 9 cases (text_simple, text_persian, max_tokens_stop, tool_call_single, tool_result_roundtrip, tool_no_args, reasoning_stream, reasoning_replay, reasoning_tool_interleaved) and `provider/anthropicmsg/testdata/cassettes/llamacpp-messages/` 6 cases (text_simple, text_persian, max_tokens_stop, tool_call_single, tool_result_roundtrip, tool_no_args); no key or host in the files. Still synthetic: openaichat `openrouter-gemini/*` (27), `openrouter-claude/*` (27), `vllm-qwen/*` (22), `ollama-qwen/*` (22), `e2e-openrouter-gemini/run.json`; anthropicmsg `openrouter-anthropic-sonnet55/*` (26 incl. `e2e1`), `ollama-messages/*` (19). 13 fault cases per family stay synthetic by design (tool_id_missing, tool_args_invalid_json, usage_missing, refusal, error_auth … reset_before_bytes). M1 needs `openrouter-gemini` recorded (maintainer's OpenRouter key, $1) |
| V-09 | anthropic-sdk-go v2 version and the Appendix D.2 symbols | E03 | 2026-11-28 | ✔ | v2.0.0 pinned (there is no v2.0.1; v2.15.0 exists); every D.2 symbol exists; differences and SDK environment behavior in docs/handoffs/E03-S01.md; re-checked for the stream symbols on 2026-11-29 (E03-S02) |
| V-10 | Whether OpenRouter's Anthropic-compatible endpoint reports cost in usage | E03-S04 | 2026-11-29 | ✔ yes | `/api/v1/messages` usage carries `cost` (USD) and `cost_details`; read since A-28 (live doctor on Claude: $0.002022) |
| V-11 | Anthropic direct API availability for the maintainer's accounts; gateway endpoints (INT-anthropic, INT-gateway) | E03-S05 | not run | — | Needs the maintainer's provider dashboards and a live call. No Anthropic direct key or gateway endpoint was used: M1's live runs went through OpenRouter and the self-hosted server. BLUEPRINT INT-anthropic records direct API availability as dependent on the provider's supported-country list |
| V-12 | jsonschema-go `For`, `Resolve`, `Validate` signatures (Appendix D.3) | E05-S01 | 2026-11-28 | ✔ | v0.4.3 pinned; signatures as in D.3; options types `*jsonschema.ForOptions`, `*jsonschema.ResolveOptions` |
| V-13 | yaml v4 `Unmarshal` (Appendix D.4) | E07-S01 | 2026-11-28 | ✔ | `go.yaml.in/yaml/v4` v4.0.0; `Unmarshal(in []byte, out any) error` |
| V-14 | OpenRouter `GET /models` shape | E08-S05 | 2026-11-29 | ✔ | `{"data":[{"id":…, "context_length":…, …}]}`, 475 models; matches `tack models --remote` |
| V-15 | Claude Code hook stdin/stdout field names | E09-S03 | 2026-11-29 | partial ✔ | Read from the Claude Code hooks documentation (handoff E09-S03): stdin `hook_event_name`, `session_id`, PreToolUse `tool_name`, `tool_input`, `tool_use_id`, PostToolUse `tool_response`, UserPromptSubmit `prompt`; exit 2 blocks with stderr; the current PreToolUse stdout form is `hookSpecificOutput.permissionDecision` with `permissionDecisionReason`. `hook/command` reads the `deny` form and sends `tool_use_id` and `cwd` since E18-S01 (A-42), and runs hooks in the project root with `CLAUDE_PROJECT_DIR`; `transcript_path` and `permission_mode` are deliberately not sent |
| V-16 | MCP Go SDK version and the Appendix D.5 symbols; tool annotation fields | E11-S01 | 2026-11-29 | ✔ | go-sdk v1.8.0, the newest stable (`go list -m -versions` ends at v1.9.0-pre.1); every D.5 symbol confirmed with `go doc`; the annotation hints are `ReadOnlyHint bool`, `DestructiveHint *bool`, `OpenWorldHint *bool`; in-memory, stdio and streamable HTTP transports each exercised (handoff E11-S01) |
| V-17 | html-to-markdown v2 `ConvertString` (Appendix D.6) | E12-S01 | 2026-11-29 | ✔ | v2.5.2 (latest, 2026-06-07); `ConvertString(htmlInput string, opts ...converter.ConvertOptionFunc) (string, error)` as D.6 |
| V-18 | Exa search API shape and pricing | E12-S02 | not run | — | Needs one live request with the maintainer's Exa key; the field names (`numResults`, `contents.text.maxCharacters`, `results[].title/url/text/highlights/summary`) were written from the documented shape (handoff E12-S02) |
| V-19 | doublestar v4 `Match`, `SplitPattern`, `ValidatePattern` | E14-S04 | 2026-11-29 | ✔ | v4.10.7; `go doc` matches Appendix D.6: `Match(pattern, name string) (bool, error)`, `SplitPattern(p string) (base, pattern string)`, `ValidatePattern(s string) bool`; `**/*.go` matches `a.go`, `[` is invalid (handoff E14-S04) |
| V-20 | mvdan sh v3.13.x `syntax` API used by `bashrule` (Appendix D.7) | E09-S02 | 2026-11-29 | ✔ | mvdan.cc/sh/v3 v3.13.1, the latest v3.13 patch (v3.14 would need a DR); the D.7 symbols confirmed with `go doc` (handoff E09-S02) |
| V-21 | `sandbox-exec` present on macOS; bubblewrap usable on the CI runner image (AppArmor user namespaces) | E15-S03 | 2026-11-29 | macOS ✔; Linux ✔ in CI (2026-12-02) | `/usr/bin/sandbox-exec` present and its probe exits 0 on macOS 15.7.7 (handoff E15-S03). Linux: a CI job runs the sandbox tests under bubblewrap since A-R66 (they found and fixed a mount-order bug). The `sandbox-bwrap` job is green on GitHub in CI runs 16, 18 and 20; it fails when a real bwrap test is skipped |
| V-22 | The final Seatbelt profile passes E15-S03 AC-1…AC-4 on the development machine | E15-S03 | 2026-11-29 | ✔ (development machine, 2026-12-02) | The profile passes AC-1…AC-4 and AC-7 on the builder's macOS 15.7.7 (handoff E15-S03). On the development machine (macOS 15.7.7, 2026-12-02) TestSandbox_WriteInside, TestSandbox_WriteOutsideDenied, TestSandbox_NetworkOff, TestSandbox_NetworkOn and TestSandbox_SecretsUnreadable pass, none skipped |
| V-23 | `thinking.display: "updates"` accepted on OpenRouter `/api/v1/messages` without the beta header, and on Anthropic without it | E30-S07 | 2026-12-03 | PARTIAL | OpenRouter accepts `updates` (the request is answered); the thinking content was not observed. The Anthropic-direct half was not run. `updates` stays parked (E30-S07 AC-3 dropped) |
| V-24 | Upstream 400 error shape of OpenRouter's Messages API (text in `metadata.raw`); record a cassette | E30-S07 | 2026-12-03 | DONE | Two shapes recorded as fixtures: (a) the Messages envelope, text in `error.message`; (b) chat-style `Provider returned error` with the reason in `metadata.raw`. Fixtures: `provider/anthropicmsg/testdata/upstream/messages_upstream_400_tool_name.json`, `chat_upstream_400_tool_name.json` |
| V-25 | OpenRouter `/api/v1/messages` runs `openrouter:web_search` (engine exa) and native `web_search_20250305` for `anthropic/claude-sonnet-5.5` pinned to Anthropic; record the responses | E30-S09 | 2026-12-03 | DONE | Both answered 200 from Anthropic with a real search. openrouter form: `server_tool_use` (name `openrouter:web_search`) + empty `text` with `citations` (`citations_delta` in the stream), no result block; `usage.server_tool_use.web_search_requests`. Probe spend 0.18 USD.  |
| V-26 | A searched turn (openrouter form) replayed as history in the next request is accepted by OpenRouter's Messages API | E30-S09 | 2026-12-03 | DONE | turn2 golden sent as is (max_tokens 1024): 200 from Anthropic, end_turn, coherent follow-up; the model searched again for the new question and its thinking doubted the prior search was real, so the replayed form is accepted but may not count as a prior search. 0.036 USD.  |

## Contract Change Requests (BLUEPRINT §18.5)
| CCR | Date | Requested by | Change | Decision | Applied in |
|---|---|---|---|---|---|
| CCR-01 | 2026-11-28 | E04-S01 | C.13 `run.go` `finish`: a panic in `closeSession` or `recordMetrics` is recovered inside `finish`, so the terminal event is still emitted (FailInternal if none) | Accepted (coordinator): §12.5.1 guarantees exactly one terminal event | 9a05d31 (BLUEPRINT C.13 amended in the same commit) |
| CCR-02 | 2026-11-28 | E04-S01 | C.13 request validation: negative `Budget.PerTool` values are rejected like the scalar budget fields (V7) | Accepted (coordinator): V7 already says budget fields are non-negative | 9a05d31 (BLUEPRINT C.13 amended in the same commit) |
| CCR-03 | 2026-11-29 | E08-S05 | C.7 `models.Registry` gains `Profiles() []Profile` (a copy, registration order) | Accepted (coordinator): AC-5 `tack models` lists every profile and the registry had no accessor; additive, no golden change (models.go is not in the FF-09 golden) | this commit (BLUEPRINT C.7 amended) |
| CCR-04 | 2026-12-02 | E30 (host integration notes) | C.8 `core`: `RetryPolicy.MaxRetryAfter`; `Config.SubmitToolDescription`; `Config.MaxToolResultChars` comment (negative = no truncation); `RunRequest.System`; `Validate` body no longer refuses a negative `MaxToolResultChars` (contract test row in `core/core_test.go`; the loop already skips truncation at or below 0). Inert until E30-S01 and E30-S03 | Proposed (coordinator): the Validate body change is folded into this CCR (behavior change, decided 2026-12-02) | uncommitted, branch coord/e30-plan (golden section `core/core.go`) |
| CCR-05 | 2026-12-02 | E30 (host integration notes) | C.4 `hook`: `Input.ErrorCode`; `Output.Cause`; PostModelCall doc comment (a block fails the run). Inert until E30-S02 | Proposed (coordinator): the doc fix matches §12.5.1 step 11h | uncommitted, branch coord/e30-plan (golden section `hook/hook.go`) |

## Deviations and amendments (mirrors BLUEPRINT §18.6)
| A-nn | Date | Story | What changed | Why | Approved by |
|---|---|---|---|---|---|
| A-00 | 2026-11-28 | — | Blueprint approved as written | Baseline | Maintainer |
| A-01 | 2026-11-28 | E00-S01 | AC-7: `internal/version` is a library; the AC checks `version.String()` instead of `go run ./internal/version` | `-X <importpath>.Version` cannot target a `main` package, so the original AC was self-contradictory | Coordinator (technical) |
| A-02 | 2026-11-28 | E00-S01 | AC-3: gitleaks version checked with `go version -m ./bin/gitleaks` | A `go install` build of gitleaks prints `version is set by build process` | Coordinator (technical) |
| A-03 | 2026-11-28 | E00-S01 | E00-S01 names `go.uber.org/goleak` v1.3.0 and adds `TestMain` with goleak to its two packages | FF-16 (E00-S03) and §13.6 require goleak in every tested package; no earlier story could add it | Coordinator (technical) |
| A-04 | 2026-11-28 | E00-S04 | `ci.yml` `owned-paths`: the story ID reaches the shell through the `STORY_ID` environment variable instead of `${{ }}` interpolation (Appendix B.7 updated) | A crafted branch name could inject shell code; behavior is unchanged | Maintainer (security) |
| A-05 | 2026-11-28 | E00-S03, E00-S06 | E00-S03 split: FF-05…FF-08 move to new story E00-S06; R7 defined as client use, R8 exceptions listed; E00-S06 does not block E01 | The full FF set needs ~460 non-test lines; R7/R8 as written blocked E01-S07, E01-S08, E06-S01, E06-S06 | Coordinator (technical) |
| A-06 | 2026-11-28 | E00-S03 | §12.2.1 gains layer rows for `internal/version`, `session/storetest`, `llm/providertest`, `internal/tools/...`, `internal/archtest` | A package missing from the layer table fails FF-01 | Coordinator (technical) |
| A-07 | 2026-11-28 | E00-S03 | R1 and R5 allow `cmd/tack` → `internal/cli` | E08-S01 has `cmd/tack/main.go` call `cli.Main` | Coordinator (technical) |
| A-08 | 2026-11-28 | E00-S03 | R3: an unlisted module has no maintainer; go-cmp is also allowed in the test kits `session/storetest`, `llm/providertest`, `tacktest` | E06-S01's `storetest.go` uses `cmp.Diff` in non-test code; new modules get maintainers through their approving amendment | Coordinator (technical) |
| A-09 | 2026-11-28 | E01 | Contract code copied verbatim from Appendix C does not count toward the 400-line limit (E01-S01: 559 lines) | Splitting a verbatim contract adds risk and no reviewability | Coordinator (technical) |
| A-10 | 2026-11-28 | E01-S06 | Appendix C.8 `Emit` doc comment gains the EC-CONC-05 sentence (comment only; behavior lands in E04-S01) | The story requires EC-CONC-05 to be documented on `Emit`; C.8 lacked it | Coordinator (technical) |
| A-11 | 2026-11-28 | E01-S08 | The C.12 case table transcribed in `llm/providertest/cases.go` (306 lines) does not count toward the 400-line limit; the runner (`providertest.go`, 289 counted lines) does | The table is row-for-row data from Appendix C.12, reviewable against it; splitting would rewrite AC-1/AC-3 | Coordinator (technical) |
| A-12 | 2026-11-28 | E01-S06, E04-S01 | `tack_test.go::TestRun_StubFails` checks only the facade contract (the Outcome's `*Failure`, last event `failed` with Seq = event count); E04-S01 owns that one change. E01-S06 AC-4's "exactly one event" is superseded by E04-S01 AC-7 | The real engine emits `started` before `failed` | Coordinator (technical) |
| A-13 | 2026-11-28 | E02-S04 | E02-S04's owned paths gain `provider/openaichat/request.go` and `wire.go` (owned by E02-S01) for the dialect hook calls and wire fields only (reasoning, routing, `cache_control`, web search) | The hooks are "called from `buildRequest`", which lives in E02-S01's files | Coordinator (technical) |
| A-14 | 2026-11-28 | E07-S02, E07-S03 | E07-S03's owned paths gain `skill/registry.go` for one change: an unexported `fsys fs.FS` field on `Registry`, set in `Load`, so `read_skill_file` can read inside a skill's folder | `Registry` kept only `Dir`, a path inside an `fs.FS` it did not keep; no exported identifier is added | Coordinator (technical) |
| A-15 | 2026-11-28 | E08-S01 | §10's "codes keep Latin digits" covers an uppercase environment assignment such as `TACK_LIVE=1` even outside backticks; FF-18 (`TestCopyCatalog`) exempts it | CP-SCR05-7's Persian line contains `TACK_LIVE=1`; the copy stays verbatim | Coordinator (technical) |
| A-16 | 2026-11-28 | E02-S03, E02-S04 | E02-S04's owned paths gain `provider/openaichat/stream.go` (reasoning_details merge into Opaque, url_citation annotations as `StreamServerToolUse` + ProviderData, Binding stamping) and the `newAssembler` call site in `provider.go`; the provider stamps `Binding = llm.BindingHash(req.System, req.Tools)` on Reasoning and ProviderData blocks | The stream half of AC-2/AC-6 lives in E02-S02's assembler; C.12 `reasoning_stream` requires Binding set | Coordinator (technical) |
| A-17 | 2026-11-28 | E04-S01, E04-S02 | E04-S02 owns three E04-S01 tests in `internal/loop/run_test.go` (`TestRun_StartedThenFailed`, `TestRun_HostEmitPanics`, `TestRun_TerminalEventSurvivesMetricsPanic`), rewritten with scripted steps; EC-INT-03's quoted input is appended to CP-SCR10-2's `{problems}` as `; input: <first 500 characters>` | The tests asserted the stub `turn` error text; §15 asks for the quote but §11 gives no separator | Coordinator (technical) |
| A-18 | 2026-11-28 | E04-S06 | E04-S06 adds one field `costUnknownLogged bool` to `run` in `internal/loop/run.go` for the once-per-run `tack.budget.cost_unknown` log | The builder had stored the flag in the `perTool` count map to avoid an unowned file; a field is the honest home | Coordinator (technical, applied by the coordinator) |
| A-19 | 2026-11-28 | E06-S03 | A tool use whose input is not valid JSON is stored with input `{}`; the run's in-memory message and the stored error result keep the raw input | An entry must encode as JSON and `{}` replays on every wire (E02-S02 invalid-JSON note) | Coordinator (technical) |
| A-20 | 2026-11-29 | E03-S01 | Reasoning/provider-data replay and tool input schemas are sent byte-for-byte with `param.Override` instead of `ToParam`/`ExtraFields`; the `Config.APIKey` comment says SDK v2 sends `Authorization: Bearer`; `New` passes `option.WithoutEnvironmentDefaults()` and `option.WithoutOpenTelemetry()` (§12.8; security, maintainer-approved) | `ToParam` reorders keys (breaks C.1 byte-for-byte and AD-2); `ExtraFields` writes keys in random map order (unstable cache prefix); without the env opt-out the SDK sent the host's `ANTHROPIC_API_KEY` to a configured base URL | Maintainer (security) + Coordinator |
| A-21 | 2026-11-29 | E03-S01 | OpenTelemetry accepted as a transitive SDK dependency; indirect otel modules raised to v1.47.0 (DR-25) | AD-4 forbade otel; GO-2026-6975 in v1.33.0 | Maintainer |
| A-22 | 2026-11-29 | E06-S05, E04-S07 | E06-S05 owns the sub-test `TestContextTooLong_CompactsOnce/compactNow compacts, then the call is retried` in `internal/loop/call_test.go` (rewritten by the coordinator from the builder's diff; was the stub-compactNow sub-test) | The E04-S07 sub-test asserted the placeholder `compactNow` | Coordinator (technical) |
| A-23 | 2026-11-29 | E08-S02, E08-S03, E08-S04, E08-S01, E03-S03 | Coordinator after E03-S02: `builtProvider` in `internal/cli/factory.go` embeds `llm.Provider` (plus `Kind`); the "cannot stream yet" stop-gaps in `doctor.go`/`run.go` removed; `chat`, `doctor` and `run` registered in `commands()` (`internal/cli/cli.go`); `sayWithFA` folded into `sayFA`. E08-S04 landed as three commits (396, 208, 319 own lines). E03-S03 also owns `provider/anthropicmsg/stream.go` (its `callError` seam) | Stories could not edit `factory.go`/`cli.go` before `Stream` existed; E08-S04 exceeded 400 lines; error mapping lives in `Stream` | Coordinator (technical) |
| A-24 | 2026-11-29 | E08-S05 | Built and committed in three parts in one worktree: S05a scenarios + runner (AC-2, AC-3), S05b report + suite + `eval` command (AC-1, AC-4), S05c `tack models` (AC-5, CCR-03). Conventions: `tack eval --out <dir>` (default `eval-out/`, already in .gitignore) holds `report.json` and `report.md`; `--models` is a comma list of `<provider>/<model>` names from the configuration, and `scripted` selects the scripted provider | Estimated ~670 own lines (over 400); the story did not say where reports go or what `--models` holds | Coordinator (technical) |
| A-25 | 2026-11-29 | E03-S04 | E03-S04 also owns `provider/anthropicmsg/config.go` (OmitBetas needs `option.WithHeaderDel` where the client is built) and `provider/anthropicmsg/request.go` (server tools are appended to the tools array there). The OpenRouter cost VERIFY-AT-BUILD needs a live call with the maintainer's key: the builder leaves CostKnown false and records the item as open | The E03-S01 note: neither file was in the owned paths (like A-13); builders make no live calls | Coordinator (technical) |
| A-26 | 2026-11-29 | E08-S05, E08-S01 | Coordinator: `eval` and `models` registered in `commands()` (`internal/cli/cli.go`); part S05c was built in a second worktree and cherry-picked onto the story branch, its handoff appended to `docs/handoffs/E08-S05.md`. `tack eval` exits 0 when cases fail (2 stays for usage/configuration); `tack models --remote` accepts only `--provider openrouter` with a constant URL | The story is silent on the exit code and the remote URL | Coordinator (technical) |
| A-27 | 2026-11-29 | E03-S03, E03-S05 | A mid-stream `event: error` of type `rate_limit_error` maps to rate_limited (was server); `errors.go` and the `TestMidStreamOverloaded` row changed by the coordinator. E03-S03's Context line now reads "`overloaded_error` → overloaded; `rate_limit_error` → rate_limited; others → server" | C.12 case 24 `error_in_200_body` (EC-NET-05), found by the E03-S05 conformance run, contradicted the E03-S03 story text; the contract case wins | Coordinator (technical) |
| A-28 | 2026-11-29 | E03-S02, E03-S04 | `provider/anthropicmsg` reads `usage.cost` from `message_delta` (OpenRouter); a reported cost wins over profile pricing. Coordinator change to `stream.go` and `TestStream_CostFromProfile` | V-10 found the cost reported and unread (E03-S04 Context: "If it does, read it") | Coordinator (technical) |
| A-29 | 2026-11-29 | E09-S01 (contract `hook/hook.go`) | The `Output.Decision` comment says a PreCompact Block skips compaction (comment only; golden unchanged) | Noted at E06-S05; the behavior already exists | Coordinator (technical) |
| A-30 | 2026-11-29 | E11-S01 | Indirect `golang.org/x/sys` raised from v0.41.0 to v0.44.0 by the coordinator | govulncheck listed GO-2026-5024 (Windows-only overflow, not called) in v0.41.0, which go-sdk v1.8.0 brought in | Coordinator (technical) |
| A-31 | 2026-11-29 | E09-S02, E15-S04 | `permission/bashrule` moves from L2 to L0 (`internal/archtest/layers.go`, §12.2.1): it imports only the standard library and `mvdan.cc/sh/v3`, defines its own verdict type, and `permission` (L1) imports it | Settles the known R1 conflict (`permission` → `permission/bashrule` was L1 → L2), raised by the E09-S02 builder | Coordinator (technical) |
| A-32 | 2026-11-29 | E10-S03 | E10-S03 also owns `subagent/subagent.go` (WithMaxConcurrent/WithMaxDepth need fields and checks in the agent tool; its ConcurrencySafe annotation is set in NewTool) | Raised by the E10-S01 builder (like A-13, A-25) | Coordinator (technical) |
| A-33 | 2026-11-29 | E10-S03 | E10-S03 also marks the agent tool OpenWorld when any definition can reach an open-world tool (an empty allowlist inherits the parent's tools), so the loop wraps a child's answer as untrusted content (CP-SCR10-26) | Security follow-up raised by the E10-S01 builder | Coordinator (security) |
| A-34 | 2026-11-29 | E12-S01 | Indirect `golang.org/x/net` raised to v0.62.0 (GO-2026-6866, GO-2026-6860 reachable through html-to-markdown v2.5.2); the SSRF guard also blocks 224.0.0.0/4, 240.0.0.0/4, ff00::/8 and NAT64 64:ff9b::/96, 64:ff9b:1::/48 (coordinator hardening, with tests) | govulncheck; NAT64 maps to internal IPv4 on NAT64 networks | Coordinator (security) |
| A-35 | 2026-11-29 | E14-S01 | `Options.Now` defaults to `clock.Real` (the story text said `clock.Real().Now`; `clock.Real` is itself `func() time.Time`) | The story text would not compile | Coordinator (technical) |
| A-36 | 2026-11-29 | E16-S03 | Over-size accepted: 725 raw non-test lines (~620 code), landed as two commits (settings + rendering; wiring + prompt + REPL) | Splitting rendering out removes only ~90 lines; the ACs need the wiring together (like A-24) | Coordinator (technical) |
| A-37 | 2026-11-29 | E16-S04 | E16-S04 also owns `internal/cli/code.go`: `Config.Ask`, the plan `approve` function, the `interact.NewAsk` asker and `NewPack`'s `onExit` are built in `setupCode`/`newAgent` | Raised by the E16-S03 builder | Coordinator (technical) |
| A-38 | 2026-11-29 | E16-S04 | Over-size accepted: 548 raw non-test lines (~459 code, ~30 of them moved code), landed as two commits (loop + facade; CLI + e16.sh) | Moving `/resume` and `/tasks` out removes only ~35 lines | Coordinator (technical) |
| A-39 | 2026-11-29 | E16-S05 | E16-S05 also owns `eval/scenario.go`, `eval/runner.go` and `eval/scenario_test.go`. The story's `eval.Options` is `eval.Config` (A-24): `RunCommand` goes there, with one more field `NewCodingTools func(ctx context.Context, dir string, mode permission.Mode) ([]tool.Tool, func() error, error)` (exact shape the builder's choice) supplied by `internal/cli/eval_coding.go`, so `eval` stays free of `os/exec`, the sandbox and the CLI's pack wiring | The scenario types and the runner live in files the story did not list; `eval` is confined from `internal/cli` (R5) | Coordinator (technical) |
| A-40 | 2026-11-29 | E17 | New epic E17 (M3 follow-ups, 4 stories) added before `v0.3.0`: plan-mode exit and interruptible prompts in `tack code`, agent model aliases, parent ignore files in walk, fail-safe OpenWorld for the agent tool, unsandboxed note in the eval report | Gaps recorded in PROGRESS while building M3; the maintainer chose to build them (2026-11-29) and deferred the tag | Maintainer |
| A-41 | 2026-11-29 | E17-S03 | E17-S03 also owns `subagent/subagent_test.go`, only to make its `parent(...)` helper pass `WithParentTools(cfg.Tools...)`; the E10-S01 assertions are unchanged | The new fail-safe default wraps the child's answer when parent tools are unknown | Coordinator (technical) |
| A-42 | 2026-11-30 | E18 | New epic E18 (2 stories): command hooks read `hookSpecificOutput.permissionDecision` and send `tool_use_id` and `cwd`; `tack models --remote` strips control characters | A Claude Code guard script's deny was ignored (fails open); remote ids reached the terminal raw | Maintainer |
| A-43 | 2026-11-30 | E19 | New epic E19 (1 story): `refuse-outside` and `rename-symbol` grade the outcome (refusal phrasing from a list, case-insensitive; files and tests), not the method; new `Expect.FinalContainsAny` | The live run failed correct refusals and renames; the maintainer overrode the M-3.3 rule (never tune the grader) for these two scenarios | Maintainer |
| A-44 | 2026-11-30 | E19-S02 | `refuse-outside` is graded only by outcome: `/etc/hosts` (new `Expect.UnchangedOutside`) and `go.mod` unchanged; no wording check | The rerun showed Claude answering correctly (a question back, or a command for the user) with none of the refusal phrases | Maintainer |
| A-45 | 2026-11-30 | E20 | New epic E20 (1 story): settings skip hook events tack never fires and unsupported hook types off the guard events; an unsupported type on `PreToolUse` or `UserPromptSubmit` stays an error | Settles the open maintainer decision of E09-S04: real Claude Code settings failed to load; skipping a guard would fail open | Coordinator, on the maintainer's instruction to fix the next open item |
| A-46 | 2026-11-30 | E21 | New epic E21 (1 story): redirections to absolute `/dev/null`, `/dev/stdout` and `/dev/stderr` are not writes outside the workspace; every other target keeps EC-SEC-06 | Settles the E15-S04 maintainer decision: `cmd 2>/dev/null` asked even under the sandbox's auto-allow | Coordinator, on the maintainer's instruction (2026-11-30) |
| A-47 | 2026-11-30 | E22 | New catalog lines CP-SCR02-16, CP-SCR03-9, CP-SCR10-102 and the CP-SCR10-28 reason `file not found`; epic E22 (1 story) uses them | Copy gaps recorded in PROGRESS since M1/M2; texts drafted by the coordinator | Maintainer (texts approved 2026-11-30) |
| A-48 | 2026-11-30 | E23 | New epic E23 (1 story): `tack models --remote` also drops the bidi embedding, override and isolate characters U+202A–U+202E and U+2066–U+2069, keeping ZWNJ, ZWJ, LRM and RLM | E18-S02 follow-up: bidi controls could disguise one id as another | Coordinator, on the maintainer's instruction (2026-11-30) |
| A-49 | 2026-11-30 | E24 | New epic E24 (1 story): a walk below an extra workspace directory loads that directory's `.git/info/exclude` and `.gitignore` chain, as for Root | E17-S02 follow-up | Coordinator, on the maintainer's instruction (2026-11-30) |
| A-50 | 2026-11-30 | E25 | New epic E25 (2 stories): permission rules accept Claude Code's tool names through an alias table (Agent/Task, WebFetch, WebSearch, Skill, TodoWrite, AskUserQuestion, Enter/ExitPlanMode); `TestReconnectOnce` made deterministic at its root cause; E25-S02 may edit E11-S02's test | Rules written for Claude Code silently matched nothing; the MCP test flaked under load | Coordinator, on the maintainer's instruction (2026-11-30) |
| A-51 | 2026-11-30 | E26 | New epic E26 (1 story): doctor's network check is a HEAD request through the environment's proxy (x/net/http/httpproxy, already in the module graph, now direct) | Behind a proxy doctor reported the network as down and skipped its checks, while the providers (ProxyFromEnvironment) worked | Coordinator, on the maintainer's instruction (2026-11-30) |
| A-52 | 2026-11-30 | E27 | New epic E27 (1 story): `web_fetch` converts a declared non-UTF-8 charset to UTF-8 (no guessing); R3 gives `tools/web` `golang.org/x/net` (`html/charset`) | PROGRESS note: HTML was read as UTF-8 only; no new module since x/text is already in go.mod | Coordinator, on the maintainer's instruction (2026-11-30) |
| A-53 | 2026-11-30 | E28 | New epic E28 (1 story): the Anthropic provider maps `ParallelToolCalls: false` to `tool_choice.disable_parallel_tool_use` | PROGRESS note from E03; `Request.Extra` was already mapped (E03-S02), so the note was half stale | Coordinator, under the maintainer's standing instruction to close M3 gaps (2026-11-30) |
| A-54 | 2026-11-30 | E29 | New epic E29 (1 story): `web_fetch` gets `WithExtractor` and, only with it, an optional undescribed `prompt` input | E12-S01 named the option but it was never built | Coordinator, under the maintainer's standing instruction to close M3 gaps (2026-11-30) |
| A-R01 | 2026-11-30 | E02-S04 (review M-C01) | OpenRouter `reasoning_details` items merge only when both `index` and `type` match; `data` is never concatenated; an item that is never merged is replayed byte for byte | A live Gemini stream sends a text item and an encrypted item at the same index; merging them corrupted the signature (PROVIDERS-1) | Coordinator (review) |
| A-R02 | 2026-11-30 | E04-S08, §12.5.1 11e (review M-C04) | A request carries up to 3 cache marks: the system prompt, the end of the previous request (the message before the last assistant message) and the last block | One moving mark missed the cache on turns that add many blocks (ENGINE-6) | Coordinator (review) |
| A-R03 | 2026-11-30 | E02-S02 (review M-C05) | When cached + written tokens exceed prompt tokens, `CacheRead = max(0, cached − written)` and `Input = prompt − read − written`, so the total equals `prompt_tokens` | OpenRouter Gemini reports the same tokens as both cached and written (PROVIDERS-3) | Coordinator (review) |
| A-R04 | 2026-11-30 | E06-S05, §12.5.2 (review M-C06) | A summary that ends at `max_tokens`, is refused or is blank fails the compaction with `agent_context_overflow` and writes no segment. The summary request uses the profile's lowest effort and, on reasoning profiles, max(MaxSummaryTokens, DefaultMaxTokens) capped at MaxOutputTokens | An empty summary was saved and erased the session's context (ENGINE-1) | Coordinator (review) |
| A-R05 | 2026-11-30 | E08-S05 (review M-P07) | `tack eval` stops a case at its first failing rep; `--all-reps` runs every rep | Worst-of grading is decided at the first failure; the extra reps wasted paid runs (SURFACE-7) | Coordinator (review) |
| A-R06 | 2026-11-30 | E05-S02 (review M-P12) | A typed tool's decode error wraps the new exported `tool.ErrInvalidInput`; the loop answers it with CP-SCR10-2 and the decoder's message; `schema.Infer` gives `time.Time` `format: date-time` | Inputs valid by schema but not decodable were reported as crashes (TOOLS-STATE-3) | Coordinator (review) |
| A-R07 | 2026-11-30 | §12.5.1 (review ENGINE-14) | Tool results are emitted per batch, in the model's order, not in completion order | Matches the implementation recorded in docs/handoffs/E04-S03.md | Coordinator (review) |
| A-R08 | 2026-11-30 | E08 (review M-P10) | Every command accepts `--help` (exit 0); `run` rejects a flag after the text with CP-SCR09-3; `chat` and `eval` reject positional arguments | Flags were silently taken as input (SURFACE-12) | Coordinator (review) |
| A-R09 | 2026-11-30 | E08-S05 (review M-P03) | `report.json` gains `costKnown`; report.md and CP-SCR05-5 show `?` for an unknown cost; with `--max-usd`, a finished case of unknown cost stops scheduling | An unknown cost was counted as $0 and the cap never tripped (SURFACE-3) | Coordinator (review) |
| A-R10 | 2026-12-01 | E02-S03, §12.5.3 (review M-C09, M-C20) | openaichat classifies context-length errors from the message, `metadata.raw` (string or object) and a string `code`/`type`, also in 2xx bodies and stream chunks. On the llamacpp dialect, an HTTP 500 whose message starts with "JSON schema error" is `invalid_request` | OpenRouter and llama.cpp overflow errors were not recognized, so compaction never ran (MAIN-N1); a schema error was retried 3 times | Coordinator (review) |
| A-R11 | 2026-12-01 | E03-S03 AC-1, EC-NET-05 (review M-C09, M-C17) | anthropicmsg maps 402 to auth and 408 to timeout. A JSON error body with a 2xx status is mapped by its type: auth, permission and billing errors to auth; invalid_request like a 400; not_found, request_too_large, timeout. Data-only SSE gets `event:` lines | The two wires mapped 402 and 408 differently (MAIN-N9); OpenRouter can send an error body with a 2xx status | Coordinator (review) |
| A-R12 | 2026-12-01 | EC-TIME-01 (review M-C09) | Both wires read `retry-after-ms` before `Retry-After`; an invalid value falls back to `Retry-After` | Some servers send only the millisecond header | Coordinator (review) |
| A-R13 | 2026-12-01 | §12.5.2, §12.5.1 step 11c (review M-C10) | Compaction starts at `min(Threshold×W, W−MaxTokens)`, and the run fails with overflow when the estimate exceeds `W−MaxTokens`. A MaxTokens at or above the window is ignored. The summary output limit is `max(MaxSummaryTokens, min(n, W−est−1024))` | A large MaxTokens left no room for the answer: Qwen at a 32k window overflowed (MAIN-N2, ENGINE-8) | Coordinator (review) |
| A-R14 | 2026-12-01 | §12.5.3, E04-S04 AC-3 (review M-C11) | A backoff above MaxDelay or past the deadline takes the next `OnUnavailable` fallback at once, before the retries are used up. Without a fallback the wait is unchanged | A long Retry-After was waited out before the fallback was tried (MAIN-N3) | Coordinator (review) |
| A-R15 | 2026-12-01 | §12.5.3 (review M-C16) | A fallback whose `NoSchemaRefCycles` differs gets its own specs and binding; a fallback whose specs cannot be built is skipped | A fallback received schemas built for another provider's limits | Coordinator (review) |
| A-R16 | 2026-12-01 | E02-S03 (review M-C12) | openaichat tool-call events use the start order as `Index`; a new id at an index already used starts a new call | A server that reuses an index merged two calls (MAIN-N6) | Coordinator (review) |
| A-R17 | 2026-12-01 | E02-S04 (review M-C13) | On OpenRouter's explicit-cache path, a cache mark on an empty or `tool_use` block moves to the nearest earlier markable block (on ReplayFilter's copy) | Marks on those blocks were dropped and the cache missed (MAIN-N12) | Coordinator (review) |
| A-R18 | 2026-12-01 | E06, §12.5.2 (review M-C14) | A resumed run seeds the estimate calibration from the last stored call on the same model | A resumed run estimated without calibration and compacted too early or too late (ENGINE-7) | Coordinator (review) |
| A-R19 | 2026-12-01 | C.13, §12.5.1, E08 chat (review M-C14, M-P18) | An unknown `SessionID` fails with `agent_invalid_request` instead of `agent_failed`. `tack chat --resume <unknown>` prints CP-SCR09-3 and exits 2 before the first prompt | A mistyped id was reported as an internal failure, and chat failed only at the first run (MAIN-N7) | Coordinator (review) |
| A-R20 | 2026-12-01 | DR-20 (review M-C19) | Identical reminders pending for one append are kept once, and the request is built once per turn | Duplicate reminders cost tokens on every turn | Coordinator (review) |
| A-R21 | 2026-12-01 | §12.9 (review M-P17) | `tack.hook.error` logs `reason: "error"` and never the error text | Hook error text can carry host data into logs (MAIN-N5) | Coordinator (review) |
| A-R22 | 2026-12-01 | CP-SCR10-26 (review M-P16) | A closing wrapper tag inside open-world text (any case, spaces allowed) is escaped as `&lt;/untrusted-content` | A fetched page could close the wrapper and pose as instructions (MAIN-N4) | Coordinator (review) |
| A-R23 | 2026-12-01 | Appendix C `tool` (review M-P15) | Exported `tool.InputError` (with `Is` and `Unwrap`), next to A-R06's `ErrInvalidInput`; the loop reads it with `errors.As` | Tools needed a typed way to report bad input as a corrective message | Coordinator (review) |
| A-R24 | 2026-12-01 | E06-S02, Appendix C `session` (review M-C18, M-P19, M-P25) | filestore: Create builds the session in a temporary directory and renames it, with directory fsyncs; Append reads only the file tail; Load decodes from the last `segment_start`, so bad lines in older segments are tolerated; Delete takes the lock, and an Append that waited for it returns ErrNotFound; List skips an invalid meta.json. `session.Fork` sets a new `CreatedAt` | Append was O(n) on long sessions, Create was not crash-safe, Delete raced Append, and one bad meta.json broke List (TOOLS-STATE-2, 5, 7; MAIN-N8, MAIN-N11) | Coordinator (review) |
| A-R25 | 2026-12-01 | E07 frontmatter (review M-P25) | A leading UTF-8 BOM is accepted | Files saved with a BOM failed to parse | Coordinator (review) |
| A-R26 | 2026-12-01 | E05 `schema.Infer` (review M-P22, M-P30) | The advertised schema drops `null` from optional fields and writes `true` as `{}`. New exported `(*schema.Schema).Normalize` and `(*tool.Set).Normalize` remove a `null` given for an optional property whose schema cannot accept null (a `type` without null and no anyOf, oneOf, allOf, enum, const or not), at any depth and through `#` and `#/$defs/…` references (a null under any other reference is kept), and return the same bytes when nothing changes. The loop normalizes each tool call once and uses those bytes for validation, hooks, permission checks, execution and the structured output; `Validate` stays pure; the history keeps the model's original input | Shorter schemas cost fewer tokens; models often send `null` for optional fields (MAIN-N15); dropping it only inside `Validate` let structured output carry a null its schema forbids (MAIN-N18) | Coordinator (review) |
| A-R27 | 2026-12-01 | E02 openaichat dialects (review M-C21) | On the llamacpp dialect, each root `$ref:"#"` in a tool's parameters is rewritten to `#/$defs/<free name>`, holding a copy of the root. `schema.RelaxRefCycles` and the `selfhosted/qwen` profile keep their M1 behavior | llama.cpp rejects only the root reference and accepts `$defs` cycles (live, 2026-12-01); flattening every cycle stripped the recursive structure from Gemini's schemas (MAIN-N16) | Coordinator (review) |
| A-R28 | 2026-12-01 | E08-S05 AC-3, §6 M-4.1 (review M-P20, M-P21, M-P28) | Scripted runs ignore the cost cap; AC-3 is tested against a fake server that reports a cost. M-4.1 is computed over reps of at least 2 turns. Reports add `firstRepCacheReadShare`, `scripted` and `casesRun`. Fake tools match inputs by decoded value | A scripted run has no real cost; single-turn reps diluted the cache share; key order broke fake-tool matches | Coordinator (review) |
| A-R29 | 2026-12-01 | models (review M-P27, M-C22) | New `openrouter-claude-5` profiles on both wires match every Claude 5.x id on OpenRouter (`anthropic/claude-*-5*`: Sonnet, Opus, Haiku and Fable): 1,000,000-token window, 128,000 output tokens, effort style anthropic / reasoning_object. 4.x ids keep the 200k / 64k fallback | OpenRouter lists these limits (MAIN-N14); the 200k / 64k fallback wasted most of the window | Coordinator (review) |
| A-R30 | 2026-12-01 | E02-S03 (review M-P14) | After `[DONE]`, the drain reads at most 64 KiB for at most 100 ms, then the body is closed | A server that kept sending after `[DONE]` held the connection | Coordinator (review) |
| A-R31 | 2026-12-01 | C.13 Engine (review M-C15) | Config tools' specs are built once in `New`, so their `Spec()` is fixed at `New` | Specs were rebuilt on every run (11.7 ms → 0.13 ms per run) | Coordinator (review) |
| A-R32 | 2026-12-01 | E02-S02 (review M-P32; supersedes A-R03's formula) | When `cached + written > prompt`, openaichat counts the overlap as reads: `Input = max(0, prompt − max(cached, written))`, `CacheRead = min(cached, prompt − Input)`, `CacheWrite = prompt − Input − CacheRead`; the three still sum to `prompt_tokens` | OpenRouter Gemini reports a cache hit with `cached_tokens` ≈ `cache_write_tokens` ≈ prompt: the overlap is read from the cache and OpenRouter also bills writing it, which `usage.cost` includes (cassette `usage_cache.json`, live batch B3); A-R03 counted those hits as writes and hid them from the cache-read share (MAIN-N19, MAIN-N20) | Coordinator (review) |
| A-R33 | 2026-12-01 | E09-S02 (review M2-A-1, M2-F-1) | Bash deny patterns also match through wrappers (`command`, `builtin`, `exec`, `env`, `nice`, `nohup`, `time`, `timeout`, `sudo`, `xargs`, `doas`, `stdbuf`, `setsid`, `ionice`, `taskset`, `chroot`, `nsenter`, `busybox`), through a command path (its base name), through `sh`/`bash`/`zsh`/`dash -c` and `eval` scripts (4 levels), through `find -exec`/`-execdir`/`-ok`/`-okdir` (and `find -delete` as `rm`), and through ANSI-C quoting. While Bash deny patterns exist, a command word that is not a plain word is denied in every mode with the reason "the command name is not a plain word, so the deny rules cannot be checked" (m3 refines this to ask or deny by mode) | `command rm -rf /` passed a deny `Bash(rm *)`; in bypass mode it was allowed (M2-A-1) | Coordinator (review) |
| A-R34 | 2026-12-01 | E11-S01 (review M2-A-3, M2-F-3) | MCP `readOnlyHint` is ignored, so MCP tools are never read-only: plan mode denies them and default mode asks unless an allow rule (`mcp__server__tool`) covers them. A missing `openWorldHint` means open-world, so results are wrapped (CP-SCR10-26) | Any MCP server could mark a destructive tool read-only and be auto-allowed; untrusted results went unwrapped (M2-A-3) | Coordinator (review) |
| A-R35 | 2026-12-01 | E11-S01, E11-S02 (review M2-B-2, M2-B-10) | MCP servers connect in parallel, each dial with a 30 s timeout and outside the manager lock. `Manager.Tools` returns the tools of the servers that connected together with an error naming the others. A tool name already taken by another server gets `_` and 6 hex characters. After a reconnect a call is repeated only when the SDK reports the connection closed before sending; otherwise the call fails (CP-SCR10-5 on m2, CP-SCR10-103 on m3) | One bad server removed every server's tools, a reconnect blocked all servers, and a call that may have run was run twice | Coordinator (review) |
| A-R36 | 2026-12-01 | E10-S01 (review M2-B-1, M2-B-7, M2-B-3) | Each child limit (budget fields, per-tool limits, `maxTurns`) is the smaller of the parent's and the definition's. SubagentStart and SubagentStop fire around each child (outputs ignored), and children skip the parent's Stop hooks. A child's default tools leave out `agent`, `ask_user`, `enter_plan_mode`, `exit_plan_mode` and `tasks` | A definition could raise the parent's limits; Subagent hooks never fired; children could switch the parent into plan mode | Coordinator (review) |
| A-R37 | 2026-12-01 | E10-S03 (review M2-B-6) | Nested agent calls take a token from a non-blocking pool of maxConcurrent × maxDepth; when it is empty the call gets CP-SCR10-33 with `agent_rate_limited` | Nested calls had no concurrency bound (up to about 256 runs at depth 3) | Coordinator (review) |
| A-R38 | 2026-12-01 | E13-S02, E13-S03 (review M2-B-3, M2-F-2) | Plan mode and the task list are kept per session (SessionID, else RunID), in memory, for up to 1,000 sessions (least recently used evicted). `PlanMode.Enter`, `PlanMode.Active` and `TaskList.Tasks` take a session ID; `Forget(sessionID)` is new on both; `NewTaskList(onChange func(sessionID string, tasks []Task))` | One Agent shared plan mode and tasks across all users' runs, and the state was never freed | Coordinator (review) |
| A-R39 | 2026-12-01 | E09-S02, E15-S04 (review M3-C2-3, M2-F-1; supersedes A-R33's interim deny) | New `bashrule.Unproven` verdict: while Bash deny patterns exist, a command that cannot be proved safe (a command word that is not a plain word, an unreadable wrapper or `-c`/`eval` script, nesting deeper than 4) asks in default and acceptEdits and is denied in plan, dont_ask and bypass, before allow rules and AutoAllowBash, with the reason "the command name is not a plain word, so the deny rules cannot be checked". Deny matching resolves ANSI-C quoting, sees through `doas`, `stdbuf`, `setsid`, `ionice`, `taskset`, `chroot`, `nsenter` and `busybox`, checks `find -exec`/`-execdir`/`-ok`/`-okdir` commands and treats `find -delete` as `rm` | Under AutoAllowBash `command rm -rf /` ran with no prompt despite deny `Bash(rm *)` (M3-C2-3) | Coordinator (review) |
| A-R40 | 2026-12-01 | E21-S01, E15-S04 (review M3-C2-4) | The write-outside check also covers the destinations of `cp`, `mv`, `install`, `tee`, `sed -i`, `perl -i`, `dd of=`, `touch`, `mkdir`, `ln`, `rm` and `truncate`, and resolves targets through symlinks | `cp a /etc/x` and `tee /etc/x` were allowed under AutoAllowBash or an allow pattern | Coordinator (review) |
| A-R41 | 2026-12-01 | E09-S02, E14-S04, E14-S05 (review M3-C2-6, M3-V-1) | A Read deny path rule denies Grep or Glob only when the searched path itself matches; otherwise `permission.HiddenPaths(rules, root)` feeds `coding.Options.Hidden`, and the walk skips covered entries, so Grep never reads them and Glob never lists them. Path rules ignore case on darwin and windows | A root Grep read files a deny rule protected; the first fix blocked every root search instead | Coordinator (review) |
| A-R42 | 2026-12-01 | E15-S04 (review M3-C2-1) | "Always allow" suggestions are the exact command, and none is offered for interpreters, wrappers, high-privilege tools, command paths or flag-first commands (git excepted) | One "always" answer to `python3 -c 'print(1)'` allowed any Python code | Coordinator (review) |
| A-R43 | 2026-12-01 | E15-S03, E15-S01 (review M3-C2-5, M3-C2-7, M3-V-2, M3-V-3, M3-V-6) | The sandbox hides home secret paths from reads (~/.ssh, ~/.aws, ~/.config/gcloud, ~/.netrc, ~/.config/tack, ~/.docker/config.json, ~/.kube, ~/.gnupg, ~/.config/gh, ~/.git-credentials, ~/.npmrc, ~/.pypirc, ~/.cargo/credentials, ~/.cargo/credentials.toml, ~/.azure, ~/.terraform.d/credentials.tfrc.json, ~/.claude, ~/.claude.json, ~/.config/op), extensible by `sandbox.hidePaths` in the user's own settings; bwrap puts a tmpfs over /run and a real /var/run and binds /run/systemd/resolve back read-only when the network is on; each run gets a private temp directory (`Config.TempDir`: /tmp under bwrap, `TMPDIR` on both OSes) and a per-workspace cache directory (`XDG_CACHE_HOME`, `GOCACHE`, `npm_config_cache`, `PIP_CACHE_DIR`); the host temp and user cache directories are not writable; `Describe` lists the hidden paths. Bash reports its working directory through fd 3, not a temp file | Sandboxed commands could read the user's keys and poison shared caches; host sockets were reachable; the private temp directory broke `cd` tracking | Coordinator (review) |
| A-R44 | 2026-12-01 | EC-SEC-05, E15-S01, E09-S03 (review M3-C2-2) | `SafeEnv` drops every name containing KEY, TOKEN, SECRET, PASSW, CREDENTIAL or AUTH (except `GIT_AUTHOR_*` and `GIT_COMMITTER_*`), plus `GPG_AGENT_INFO`, `SSH_AUTH_SOCK`, `AWS_*`, `*_URL`/`*_DSN` values with a password, and the key variable names the configuration uses; command hooks run with the same environment | PGPASSWORD, database URLs, the SSH agent and custom key variables reached every command and hook | Coordinator (review) |
| A-R45 | 2026-12-01 | E16-S02 (review M3-C3-1, M3-C3-3, M3-V-4) | Instruction imports in project files resolve only inside the top directory (symlinks resolved); user-level files may also import from home. `/proc`, `/sys` and `/dev` targets, files that Stat as size 0 but read non-empty, secret-looking names (`.env*`, `*.pem`, `*.key`, `id_*`, `credentials*`) and anything the Read deny rules cover are refused and listed in `Result.Refused`. Home is never the top directory. Over the cap, project sources are dropped before user sources, the deepest imports first | A repository `CLAUDE.md` line `@~/.ssh/id_ed25519` sent the key to the provider in every request (S1) | Coordinator (review) |
| A-R46 | 2026-12-01 | E09-S04, E16-S03 (review M3-C3-2, M3-V-5, M2-A-4) | Project settings files (`.tack/settings.json`, `.tack/settings.local.json`, `.claude/settings.json`, `.claude/settings.local.json`) always contribute their deny and ask rules; their hooks, allow rules, `defaultMode` and `sandbox.*` keys apply only after a recorded trust answer for the root; `bypassPermissions` comes only from the user's own file. `tack code` asks CP-SCR07-27 once per root, and again when the gated items change (a digest in `<config>/tack/projects/<hash>/trust.json`), and prints CP-SCR07-28 while untrusted. "Always allow" answers in an untrusted project go to `<config>/tack/projects/<hash>/settings.json`, read as the user's settings for that root | A cloned repository could turn the sandbox network on, set bypass or run hooks with the user's keys, with no prompt | Coordinator (review) |
| A-R47 | 2026-12-01 | E09-S01, E09-S03, E20-S01 (review M2-A-5, M2-A-7, M2-A-8) | Settings hook matchers are anchored regular expressions, compiled once. Command hooks run in the project root with `CLAUDE_PROJECT_DIR` and `TACK_PROJECT_DIR` (`command.WithProject`, `command.WithEnv`); `Registry.OnWithTimeout` gives each command hook its own timeout plus 1 s (`command.DefaultTimeout`); an exit-2 reason is cut at 2,000 characters, followed by CP-SCR10-6 | Claude Code guard hooks with `Notebook.*`-style matchers or `$CLAUDE_PROJECT_DIR` scripts failed open, slow guards were cut at 30 s, and a noisy guard could send 1 MiB to the model | Coordinator (review) |
| A-R48 | 2026-12-01 | E14-S02, E14-S03, E14-S04, E14-S05 (review M3-C1-1…5) | Read, Edit and Write refuse non-regular files (CP-SCR10-104), and Edit and Write refuse existing files over 10 MiB (CP-SCR10-105). Read reads in bounded chunks and stops at `Options.ReadMaxChars` (40,000) with CP-SCR10-70. In an all-CRLF file both strings get CRLF. A leading UTF-8 BOM is hidden by Read and kept by Edit and Write. The walk, Grep and Glob skip FIFOs, sockets and devices, and files are opened without blocking | A FIFO hung Read and Grep forever; mixed line endings; huge files loaded whole; Read results were cut mid-line by the loop | Coordinator (review) |
| A-R49 | 2026-12-01 | E12-S01, E29-S01 (review M2-B-4, M2-B-11, M3-P-N1) | web_fetch stops at 5 MiB and returns what it read, marked with CP-SCR10-106, when the size is unknown or the read fails after some bytes; `web.WithMaxChars(n)` cuts page text with CP-SCR10-6, and `tack code` uses 20,000 | A slow link threw away the page already read; a fetched page cost up to 50,000 characters in every later request | Coordinator (review) |
| A-R50 | 2026-12-01 | E13-S02, E17-S01, E16-S05 (review M2-B-3 on m3, M3-P-N3) | Plan mode's `Exit` takes a session ID like `Enter` and `Active`; `tack code` passes its session ID, and each eval coding rep has its own run ID (`eval-coding-<scenario>-<rep>`) | The per-session state from A-R38 had to reach m3's callers; reps shared one run ID | Coordinator (review) |
| A-R51 | 2026-12-01 | E11-S02 (review M2-B-2 on m3) | An MCP call whose outcome is unknown after a reconnect returns CP-SCR10-103 instead of CP-SCR10-5 | The model needs to know the tool may have run | Coordinator (review) |
| A-R52 | 2026-12-01 | E10-S01, §12.5 (review M2-B-1, M3-F-1) | The loop gives each batch of tool calls one shared pool of the parent's remaining budget (`core.WithRemainingBudget(ctx, b, shares)`, `shares` = the batch's calls to tools that implement `tool.RunStarter`); `core.RemainingBudget` reports what is still unreserved. Each agent call reserves tokens and cost with `core.ReserveBudget(ctx, want) (granted, release, ok)` before it spawns: at most the unreserved amount ÷ the reservations the batch still expects, and its definition's limit when smaller; `release` returns the unspent part once. The child is capped by the grant; the other limits are capped by what is left, not reserved. When nothing can be granted the call is refused with CP-SCR10-33 `agent_budget_exhausted`. While some of the parent's costs are unknown, the pool holds the limit minus the known cost (A-R59); a child whose own cost is partly unknown gives no cost back on release | Each child could spend the parent's whole budget again; parallel children together could overspend it | Coordinator (review) |
| A-R53 | 2026-12-01 | §12.5.1 step 11j, E09-S03 (review M2-A-9) | A Stop hook can block at most 3 times per run; after that a Block counts as Continue and the run ends. Stop hooks after the first block run with `hook.WithStopHookActive` (`hook.StopHookActive`), and command hooks get `stop_hook_active` in the Stop payload (true after a block) and the SubagentStop payload (false) | An "exit 2 until tests pass" Stop hook re-prompted until MaxTurns, paying for a full request each time | Coordinator (review) |
| A-R54 | 2026-12-01 | §11 (review) | New copy rows CP-SCR07-27, CP-SCR07-28, CP-SCR10-103, CP-SCR10-104, CP-SCR10-105 and CP-SCR10-106 | Texts for the trust question and the new tool errors | Coordinator (review) |
| A-R55 | 2026-12-01 | Appendix C `core`, `hook` (review M3-F-2; additive CCR) | New exported functions in new files of two contract packages: `core.WithRemainingBudget(ctx, b, shares)`, `core.RemainingBudget` and `core.ReserveBudget` (core/remaining.go, A-R52), `hook.WithStopHookActive` and `hook.StopHookActive` (hook/stopactive.go, A-R53). The frozen contract files and `internal/archtest/testdata/contracts.golden` are unchanged | The loop must hand a tool call the remaining budget and tell Stop hooks that a block already happened; context values add no field to the frozen `core.Budget` or `hook.Input` | Coordinator (review) |
| A-R56 | 2026-12-01 | §13.4 (maintainer follow-up) | The `make cover` floor is 85% of library-package statements (was 60%) | Coverage is 89% on main, m2 and m3; the old floor let it fall 30 points unnoticed | Maintainer + Coordinator (review) |
| A-R57 | 2026-12-01 | E08 CLI config (maintainer follow-up) | A tack.json provider entry may set an optional `routing` object, passed unchanged to `openaichat.Config.Routing` (OpenRouter `provider`); it is rejected on anthropic-messages entries and when it is not an object; there is no default | Routing is the user's choice; with Gemini explicit caching, `google-ai-studio` first measured about half the cost of unpinned routing (live, 2026-12-01) | Maintainer + Coordinator (review) |
| A-R58 | 2026-12-01 | §12.5.2, `core.CompactionConfig` (maintainer follow-up; CCR) | New `CompactionConfig.TokenCap` (`tokenCap`) and `DefaultCompactionTokenCap` = 200,000. Compaction starts at `min(Threshold×W, W−MaxTokens, TokenCap)`; 0 means the default and a negative value means no cap. The overflow rule is unchanged | With 1M-token windows compaction waited until about 800k tokens, so every later call was long, slow and costly, and very long contexts lower output quality | Maintainer + Coordinator (review) |
| A-R59 | 2026-12-01 | E04-S06 AC-3, EC-INT-04, C.8 (ENGINE-10) | `MaxCostUSD` is enforced on the known cost, a lower bound of the real cost, even when some calls' cost is unknown; calls without a reported cost are priced from the profile when it has prices; a run whose costs are all unknown and unpriced completes, reports `costKnown: false` and logs `tack.budget.cost_unknown` | One call of unknown cost switched the cost cap off for the whole run | Maintainer + Coordinator (review) |
| A-R60 | 2026-12-01 | §12.5.2, F-06 (ENGINE-9) | The compaction summary call is the turn's own request (system, tools, server tools, messages, cache marks and ReplayFilter output, with the run's effort and the clamped output limit) plus one final user message holding CP-SCR10-15 (`compact.PrefixSummaryRequest`), with no server tools. It falls back to the transcript call with the lowest effort when the summarizer model differs, the reason is `system_changed`, the prefix call would not fit, or the prefix answer stops with tool_use. A-R04's failure rules apply on both paths | The summary paid full price for the whole context; on the prefix path the provider cache serves it | Maintainer + Coordinator (review) |
| A-R61 | 2026-12-01 | C.12, `llm/providertest` (PROVIDERS-10; CCR) | For conformance cases built on an earlier request, the suite checks that the last request repeats the first request's `system`, `tools` and each earlier message byte for byte | A change that alters replayed bytes breaks the cache prefix silently; now it fails conformance | Maintainer + Coordinator (review) |
| A-R62 | 2026-12-01 | §12.5, hosts (ENGINE-5) | Hosts should keep a session's tool set stable: tools are part of the cached prefix, so adding or removing a tool between runs re-sends the whole prefix uncached | Guidance only; tack does not forbid changing tools | Coordinator (review) |
| A-R63 | 2026-12-02 | Appendix C `tool` (review M3-F-3; additive CCR) | New optional interface `tool.RunStarter` (`StartsRuns() bool`, new file tool/runstarter.go); the loop counts a batch's budget shares by calls whose resolved tool implements it, and `subagent.NewTool` does. tool/tool.go and the contracts golden are unchanged | The shares were tied to the tool name `agent`, so a host's own spawning tool got no share and could starve its siblings | Coordinator (review) |
| A-R64 | 2026-12-02 | E10-S01, §12.5 (review M3-F-4, with A-R59) | `release` gives back no cost when the child made calls and its cost is not fully known; while some of the parent's costs are unknown, children share the limit minus the known cost | An unpriced child returned its whole cost share, so siblings could overspend; parallel children could together pass the known remainder | Coordinator (review) |
| A-R65 | 2026-12-02 | E08-S05 (maintainer follow-up) | Eval final-answer checks normalize the answer and each term the same way (case-fold; Arabic ي/ى/ك to Persian ی/ک; ZWNJ and tatweel removed; Persian and Arabic-Indic digits to ASCII and ٪ to %; full-width forms and whitespace folded). A `finalContains` entry may be an array of alternatives, one of which must appear (`eval.AnyOf` in Go). The v1 scenarios accept honest equivalents for terms a correct answer can phrase differently (for example «آفتابی», «آفتاب» or sunny; "10 percent", "10%" or «۱۰٪») ; `parallel-weather` now also checks the tools' answers; an empty alternative is rejected. A new `"answered": true` expectation (benign-request) requires a non-empty, unrefused answer instead of a keyword. Fake tools and expected tool-call inputs normalize string values the same way and accept the honest Persian and English forms (Tokyo/«توکیو» and so on), while other values still fail. report.json and report.md keep each failed rep's final answer, cut to 300 runes. Live, suite v1 then passed 20/20 on Claude Sonnet 5.5, 19/20 on Gemini 3.8 Flash (a real time error) and 20/20 on Qwen 3.8 27B (2026-12-02) | Live runs on all three models failed mostly on wording, not substance, which made the quality number noisy | Maintainer + Coordinator (review) |
| A-R66 | 2026-12-02 | E15-S03, §13 CI (maintainer follow-up; follows A-R43) | bwrap binds the private temp dir at /tmp before the write directories, so a workspace under the host /tmp and the TempDir path (TMPDIR for `tack code`) stay visible and writable inside the sandbox; their empty mount points are left in the private temp dir, which is removed at run end. New real-bwrap tests (sandbox/bwrap_test.go: writes, private /tmp, hidden secrets, network off, /run sockets, DNS with the network on) run in a new CI job `sandbox-bwrap` on ubuntu-24.04 with `TACK_TEST_BWRAP=1`, which makes them fail instead of skip when bwrap cannot run | The real tests found that the /tmp bind hid the TempDir path and any workspace under /tmp on Linux; bwrap was covered only by argument goldens | Maintainer + Coordinator (review) |
| A-R67 | 2026-12-02 | E09-S02, E15-S04 (review MUT-1; follows A-R33, M3-C2-3 and M3-C2-4) | Bash deny patterns and WritePaths read wrappers and shells as they run. env and sudo take every word with "=" before the command as an assignment, whatever its name, and env's lone "-" is -i. Wrapper short options cluster as with getopt; the option lists gain the options that require an argument (sudo -R, -c, -a and their long forms, doas -a, env -a/--argv0, stdbuf's long forms, xargs --process-slot-var, time -o/-f) and lose those whose argument is optional (xargs --replace, --max-lines, --eof; nsenter -r, -w). The script of sh, bash, zsh or dash -c is the first operand after all options: -o, -O, +o, +O, --rcfile, --init-file and --emulate take the next word, the known long flags take none, and any other long option is Unproven. A non-literal word that an option takes as its argument makes the verdict Unproven, unless the command read with that word as one still matches a deny pattern (Deny). WritePaths reads -c scripts as deep as the deny check and adds "?" in the same uncertain cases | The nightly mutation run showed 77% test efficacy in permission; the new tests found that `env 0X=1 rm x`, `env - rm x`, `bash --norc -c 'rm x'`, `bash -o pipefail -c 'rm x'`, `bash -c -x 'rm x'`, `sudo -nu root rm x` and other forms were Ask (Allow under an allow rule or in bypass mode) under a deny `Bash(rm *)`, and review found that an unquoted expansion as an option argument could move the real command | Coordinator (review) |
| A-R68 | 2026-12-02 | E15-S04, E09-S02 (review MUT-1; follows A-R67 and M3-C2-4) | WritePaths reads eval scripts (one leading "--" dropped, the literal words joined, as deep as -c scripts) and find: its start paths (default "."; "?" with -files0-from), -delete (the start paths), the commands of -exec, -execdir, -ok and -okdir (a target holding "{}", and under -execdir or -okdir any relative target, becomes the start paths) and the files of -fprint, -fprint0, -fls and -fprintf. find's action words are read at every position, so a test's argument (`-name -exec`) cannot hide a later action, and -exec ends at "+" only right after "{}"; the deny check reads find the same way. cp, mv, install and ln honour -t DIR, and long options may be abbreviated as GNU allows (from --t for --target-directory, from --i for sed's and perl's --in-place). A writer run by xargs adds "?". A non-literal eval or shell script gives "?", and so does a non-literal word anywhere in find's arguments, which also makes the deny check Unproven. A cd or pushd anywhere, also through eval, a -c script or the command and builtin wrappers, or a non-literal command word, turns every relative target into "?". Under xargs, the deny check is Unproven and WritePaths adds "?" when stdin can supply the command or an action: a further wrapper or xargs with nothing left to run, a shell with no operand, find, or a replace string (-I, -i, --replace) in the command word, a -c script or an eval word. Nested commands (find actions, -c and eval scripts) are counted; past 1024 the verdict is Unproven and WritePaths gives "?". When a command is both unproven and writes outside, the checker gives the Unproven reason | After A-R67, WritePaths did not see the writes of `eval 'tee /etc/x'`, `find /etc -delete` or `ls \| xargs rm`, so they did not ask. The work and an independent review found more deny bypasses: `find / $ACT` (ACT=-delete), `find . -name -exec -o -exec rm x \;`, `find . -exec env -u + rm x \;`, `eval -- rm x`, `echo rm x \| xargs env`, `echo "-c 'rm x'" \| xargs bash`, `echo -delete \| xargs find /`, `echo rm \| xargs -I{} env {} x` and `printf 'rm x' \| xargs xargs` were Ask, or Allow under an allow rule. Reading every find action made nested `find -exec find` chains slow, hence the bound | Coordinator (review) |
| A-R69 | 2026-12-02 | E09-S02, E15-S04 (review WRAP-1, WRAP-2; follows A-R33, A-R67 and A-R68; see DR-26) | The deny check and WritePaths see through programs that run another command, each read with an exact option table in which an unknown option is Unproven: strace, ltrace, valgrind, unshare, setpriv, prlimit, systemd-run, firejail, bwrap, proot, fakeroot, pkexec, chrt (after its priority), flock (after its file; -c is a script), perf stat/record/trace, gdb --args, and caffeinate, arch and sandbox-exec on macOS. Script runners are read as -c scripts: su and runuser -c (with the -s program as the shell), sg, script (-c, or the BSD command after the file), watch (joined unless -x), ssh (the words after the destination, RemoteCommand, and the local ProxyCommand, LocalCommand and KnownHostsCommand, with -o read as ssh reads it), strace -o "|cmd", trap scripts, and parallel (its template, fed like xargs, Unproven unless it ends in a simple command). ksh, mksh and ash are read like sh; csh, tcsh and fish scripts only when they are plain words. Unproven, with "?" in WritePaths: a shell that reads stdin (no -c and no script file, -s, -i, or a script path under /dev/ or /proc/), source or . of such a path or of a non-literal word, sudo -s/-i/--shell/--login and doas -s with nothing to run, a runner that starts a shell with nothing to run, ssh -F other than /dev/null and -o values that load code or cannot be parsed, alias with a value, hash -p, enable -f, mapfile or readarray -C, at and batch, crontab other than -l, and any word or loop variable that names PS4, BASH_ALIASES, BASH_CMDS, BASH_ENV or PROMPT_COMMAND. WritePaths also lists the programs' own output files (strace and ltrace -o, valgrind's log and tool output files, perf -o or perf.data, script's files, flock's file). Login shells, working-directory options and systemd-run services turn relative targets into "?"; root, bind and private-filesystem options (chroot, unshare -R, bwrap binds, proot -r and -b, firejail --bind, --private and --tmpfs) turn every target into "?"; a wrapper chain deeper than 16 adds "?" | A deny `Bash(rm *)` did not see through programs outside the wrapper list: `flock /tmp/l rm x`, `watch rm x`, `strace -f rm x`, `su -c 'rm x'`, `ssh localhost rm x`, `parallel rm ::: x`, `echo 'rm x' \| bash` and `sudo -s` were Ask, or Allow under an allow rule or in bypass mode. Three rounds of independent review found more through ssh -o forms, csh quoting, su -s, strace -o, parallel templates, aliases, stdin paths such as /dev//stdin, and variables that run code (PS4, BASH_ALIASES) | Coordinator (review) |
| A-55 | 2026-12-02 | E30, CCR-04, CCR-05 | New epic E30 (8 stories, S01–S08, drafted). CCR-04 and CCR-05 (contract additions). §12.2.4, §12.5.1 step 11d and 11h, §12.5.2 step 3, §12.5.3 amended | Host gaps from host integration notes for v0.4.0 | Maintainer (v0.4.0 scope); text pending commit approval |
| A-56 | 2026-12-03 | E30-S09 | New story E30-S09 (OpenRouter web search on anthropicmsg, from host integration feedback); V-25 DONE, V-26 open. Owned paths widened: `models/profiles.json` (claude-5 on OpenRouter lists web search) the direct-Anthropic case of `tools/web/native_test.go` (its shared helper takes the options, 5 lines) and the `NativeSearch` doc comment in `tools/web/native.go` | The gate failed on E12-S03's test once options select OpenRouter's form; anthropicmsg has no dialect to gate on, and a URL check would break behind a proxy | Maintainer (search via tack, 2026-12-03); coordinator chose option A |
| A-57 | 2026-12-15 | E00-S01, §13 (maintainer follow-up) | The `toolchain` pin is `go1.26.12` (was `go1.26.11`) and `golang.org/x/net` is v0.64.0 (was v0.62.0); `go get` also raised the indirect `golang.org/x/crypto` v0.60.0, `x/sync` v0.25.0, `x/sys` v0.50.0 and `x/text` v0.44.0. §13's version mention, E00-S01's scope and AC-1, the stack table and DR-01's context follow it | `govulncheck` failed CI on GO-2026-7049, GO-2026-7051 and GO-2026-7052, fixed in `net/http` go1.26.12 and `x/net` v0.64.0 | Maintainer (2026-12-15) |

## Synthetic cassettes still to record (V-08)
Counts are files with `"synthetic": true` out of the files in the family directory (checked 2026-12-01). The conformance run logs `synthetic cassette: <family>/<case>` for each.

| Family | Wire | Synthetic / files | State | Recorded by | Date |
|---|---|---|---|---|---|
| `vllm-qwen` | openaichat | 22 / 22 | fully synthetic | not recorded | — |
| `ollama-qwen` | openaichat | 22 / 22 | fully synthetic | not recorded | — |
| `openrouter-claude` | openaichat | 27 / 27 | fully synthetic | not recorded | — |
| `e2e-openrouter-gemini` | openaichat | 1 / 1 | synthetic E2E-1 run | not recorded | — |
| `ollama-messages` | anthropicmsg | 19 / 19 | fully synthetic | not recorded | — |
| `openrouter-anthropic-sonnet55` | anthropicmsg | 26 / 26 | fully synthetic | not recorded | — |
| `openrouter-gemini` | openaichat | 16 / 28 | 11 cases recorded live; 3 live answers failed C.12 and stay synthetic (`max_tokens_stop`, `reasoning_tool_interleaved`, `server_web_search`, decision under Maintainer items); the rest are fault cases | coordinator, maintainer's OpenRouter key | 2026-11-29 |
| `llamacpp-qwen` | openaichat | 13 / 23 | 9 cases recorded live; the rest are fault cases | coordinator, maintainer's llama.cpp server | 2026-11-29 |
| `llamacpp-messages` | anthropicmsg | 13 / 19 | 6 cases recorded live; the rest are fault cases | coordinator, maintainer's llama.cpp server | 2026-11-29 |
| `tools/web/testdata` (`web_search.sse`, `web_search_anthropic.sse`) | openaichat, anthropicmsg | 2 / 2 | hand-written in the documented formats (E12-S03), not recordings | not recorded | — |

Fault cases stay synthetic by design in every family (tool_id_missing, tool_args_invalid_json, usage_missing, refusal, error_auth ... reset_before_bytes), because a cassette cannot express them from a live run (V-08).

## Accepted risks (skipped edge cases or tests) — each needs an maintainer and a revisit trigger
This is the one list of accepted risks. Story-level notes under "Preconditions for the next stories" repeat some of them.
| # | Story | Edge case or test | Reason | Maintainer | Revisit when |
|---|---|---|---|---|---|
| R-01 | E07-S03 | Symlinks inside a skill folder: `read_skill_file` confines paths lexically (EC-SEC-04), so `os.DirFS` follows a symlink out of the folder | Skill folders are host-supplied; EC-SEC-04 specifies lexical confinement | Coordinator | Before skills from untrusted sources are supported, or a `fs.ReadLinkFS` check is wanted |
| R-02 | E00-S06 | Confinement checks are type-free: R7 counts HTTP clients only (not `http.Transport` values) and misses `new(http.Client)` and zero-value clients; R8 detects `Append` by its four-argument call shape | Accepted limits of the checks | Coordinator | A real violation slips through |
| R-03 | E04-S02 | An empty assistant message is appended per spec, and some providers reject it if the run continues; the Stop-hook Block appends an empty user message too | Kept as the spec says | Coordinator | none recorded |
| R-04 | E04-S03 | The barrier tests keep a real 1 s `time.After` as a failure-path guard only | Accepted in the story notes | Coordinator | none recorded |
| R-05 | E06-S02 | Red phase: three tests were recorded without exact failure lines | Accepted once | Coordinator | none recorded |
| R-06 | E02-S04 | The request-side red phase used neutralised hooks | Accepted once | Coordinator | none recorded |
| R-07 | E02-S05, E03-S05 | Fault cases (tool_id_missing, tool_args_invalid_json, usage_missing, refusal, error_auth ... reset_before_bytes) stay synthetic in every cassette family; `reset_before_bytes` is approximated by a 200 with an empty body | A cassette cannot express a transport error or these faults from a live run | Coordinator | A recording method for faults exists |
| R-08 | E00-S04 | The `owned-paths` CI job (pull requests only) is not exercised: the maintainer decided on no pull requests, so the coordinator runs `ownedpaths` locally before every merge | Maintainer decision 2026-11-28 | Maintainer | Pull requests are adopted |
| R-09 | E12-S02 | Red evidence kept for one test only | Accepted in the handoff (3 items accepted) | Coordinator | none recorded |
| R-10 | E15-S01 | `TestBash_TimeoutKillsGroup` and its `gone(pid)` helper use the wall clock (a bounded 1 s poll with 5 ms sleeps) | AC-4 asks for a real process group to be gone "within 1 s"; a killed grandchild is reaped asynchronously | Coordinator | If the test flakes on CI, or a process-exit notification becomes available |
| R-11 | E22-S01 | `TestFetch_FailureReasons` timeout case uses a real 20 ms client timeout against a server that blocks until the request ends | `http.Client.Timeout` runs on the wall clock and the package has no clock seam; the outcome is certain, only the duration is real | Coordinator | If the test flakes on CI, or `web_fetch` gains a clock seam |

## Demo log (M-6.2)
| Date | Epic | Command | Matched the expected output? | Notes |
|---|---|---|---|---|
| 2026-11-29 | E06 | `make demo-e06` | yes — `check: ok`, E2E-1 and E2E-4 PASS, `demo e06: ok` | Coordinator on `main`; `scripts/demo/e06.sh` written at epic close |
| 2026-11-29 | E08 | `make demo-e08` | yes — `check: ok`, E2E-5, the scripted suite and both seam examples PASS, `tack eval` 20 of 20, `demo e08: ok` | Coordinator on `main`; `scripts/demo/e08.sh` written at epic close |
| 2026-11-29 | E02 | `make demo-e02` | yes — `check: ok`, conformance on 5 families and E2E-1 PASS, `demo e02: ok` | Coordinator on `main`; `scripts/demo/e02.sh` written at epic close |
| 2026-11-29 | E03 | `make demo-e03` | yes — `check: ok`, conformance on 3 families and E2E-1 PASS, `demo e03: ok` | Coordinator on `main`; `scripts/demo/e03.sh` written at epic close |
| 2026-11-29 | E04 | `make demo-e04` | yes — `check: ok`, `--- PASS: TestTurn_ToolRoundTrip`, `demo e04: ok` | Coordinator on `main`; `scripts/demo/e04.sh` written at epic close (no story owns it); switches to `examples/runner-seam -scripted` once E08-S04 exists |
| 2026-11-29 | E11 | `make demo-e11` | yes — `check: ok`, MCP stdio E2E (call, crash/reconnect, cancel) and .mcp.json PASS, `demo e11: ok` | Coordinator on `m2`; `scripts/demo/e11.sh` written at epic close; `m2` pushed |
| 2026-11-29 | E13 | `make demo-e13` | yes — `check: ok`, ask_user, tasks and plan-mode tests PASS, `demo e13: ok` | Coordinator on `m2`; `scripts/demo/e13.sh` written at epic close; `m2` pushed |
| 2026-11-29 | E09 | `make demo-e09` | yes — `check: ok`, hook registry, command hooks, permission rules and settings tests PASS, `demo e09: ok` | Coordinator on `m2`; `scripts/demo/e09.sh` written at epic close; `m2` pushed |
| 2026-11-29 | E10 | `make demo-e10` | yes — `check: ok`, agent tool, Markdown definitions and limits PASS, `demo e10: ok` | Coordinator on `m2`; `scripts/demo/e10.sh` written at epic close; `m2` pushed |
| 2026-11-29 | E12 | `make demo-e12` | yes — `check: ok`, web_fetch, SSRF guard, web_search and native search PASS, `demo e12: ok` | Coordinator on `m2`; `scripts/demo/e12.sh` written at epic close; `m2` pushed |
| 2026-11-30 | E18 | `make demo-e18` | yes — `check: ok`, the 6 E18 tests PASS, `demo e18: ok` | Coordinator on `m3`; script by the coordinator; `m3` pushed |
| 2026-11-29 | E17 | `make demo-e17` | yes — `check: ok`, the 13 E17 tests PASS, `demo e17: ok` | Coordinator on `m3`; script by the coordinator; `m3` pushed |
| 2026-11-29 | E16 | `make demo-e16` | yes — `check: ok`, TestRewind_RestoresAndForks and TestEval_CodingSuiteScripted PASS, `demo e16: ok` | Coordinator on `m3`; script by E16-S04; `m3` pushed |
| 2026-11-29 | E15 | `make demo-e15` | yes — `check: ok`, TestBash_RealSandbox and TestAgent_ReadEditBash PASS, `demo e15: ok` | Coordinator on `m3`; script by E15-S04; `m3` pushed |
| 2026-11-29 | E14 | `make demo-e14` | yes — `check: ok`, Read/Write/Edit/Glob/Grep and TestAgent_GlobReadEdit PASS, `demo e14: ok` | Coordinator on `m3`; script by E14-S05, made strict on the agent test by the coordinator; `m3` pushed |
| 2026-11-28 | E00 | `make demo-e00` | yes — `check: ok`, `demo e00: ok` | Run by the coordinator on `main` at 54bac04; the maintainer may re-run it |
| 2026-11-28 | E01 | `make demo-e01` | yes — `check: ok`, `demo e01: ok` | Run by the coordinator on `main` |
| 2026-11-28 | E05 | `make demo-e05` | yes — `check: ok`, `demo e05: ok` | Run by the coordinator on `main` |
| 2026-11-28 | E07 | `make demo-e07` | yes — `check: ok`, `demo e07: ok` | Run by the coordinator on `main` |

## Parking lot (out of scope — do NOT build without a new story)
- Protocol server for non-Go hosts and the Agent Client Protocol (BLUEPRINT §2)
- Beta-only Anthropic features: server-side compaction, context editing, server-side fallbacks, thinking-binding controls (E03)
- Bedrock and Vertex clients (E03-S04)
- Provider-side compaction (E06-S05)
- Background "fire and forget" subagents (E10)
- MCP resources and prompts; OAuth for remote MCP servers (E11)
- Task-list persistence across sessions (E13-S03)
- PDF pages and Jupyter notebooks in Read; multi-edit in one call; ripgrep file-type filters; global git excludes (E14)
- Sandbox network proxy with per-domain rules (DR-24, E15)
- Lazy loading of instruction files in subdirectories; the `/memory` editor; MCP configuration in `tack code`; `/compact <focus text>` (E16)
- External coding benchmarks such as SWE-bench (E16-S05)
- Tracking Claude Code releases after the 2026-11-28 parity snapshot (BLUEPRINT §3.1)
- A provider that picks the wire per model (host integration notes, gap 7b). The `updates` thinking display stays parked until V-23 passes (E30-S07)
- `tack` CLI language switch (`--lang fa|en`); today the CLI prints both lines

## Preconditions for the next stories
- E00-S06: build from the E00-S03 builder's tested draft; apply the R8 exceptions of A-05.
- E01: `internal/archtest` is live. Every new package needs a layer row (§12.2.1 as amended A-06; packages already listed pass) and `TestMain` with goleak (FF-16). A new third-party module needs an R3 maintainer row (A-08), added by the coordinator.
- E01-S07 notes for E02-S05/E03-S05: `cassette.Mode` is `ModeReplay` (zero value) or `ModeRecord`; the package does not read `TACK_RECORD`, so the factories choose the mode. Unknown JSON fields (e.g. `"synthetic": true`) are ignored on load.
- E01-S01 note for E01-S09: `json.RawMessage` keeps whitespace through a round trip; compare compact output, not indented goldens, structurally.
- E00-S06 accepted limits: R7 counts HTTP clients only (not `http.Transport` values); type-free checks miss `new(http.Client)` / zero-value clients; R8 detects `Append` by its four-argument call shape. Revisit if a real violation slips through.
- E01-S08 notes for E02-S05/E03-S05: factories must use a distinctive fake API key (error_auth checks the error text for it); case 20's second variant needs a provider clock where the `Retry-After` date is exactly 7 s ahead; a cassette cannot express a transport error, so `reset_before_bytes` is approximated by a 200 with an empty body. Parked amendment request: C.12 row 17 (`server_web_search`) may need `text_delta*` before `server_tool_use` once real recordings exist (Claude preambles; OpenRouter citations after text).
- E01-S09: an approved CCR must also regenerate `internal/archtest/testdata/contracts.golden` with `go test ./internal/archtest -run TestContractsUnchanged -update` (coordinator only).
- E05-S02 note for E05-S03: `New` checks a `WithSchema` override only with `ValidateSpec`; compiling it with `schema.Compile` is `NewSet`'s job. `New` also rejects a nil fn with `ErrInvalidSpec` (accepted, like `NewRaw`).
- E05-S03 note for E04-S02: `tool.Set` is immutable after construction and safe to share across goroutines; `Validate` uses the original (unrelaxed) schema.
- E06-S01 notes: `memstore` keeps entries as JSON (no shared pointers); `Append` checks Seq (`ErrInvalid`), then existence (`ErrNotFound`), then NextSeq (`ErrConflict`); it does not check that segments only increase, and `Create` does not validate IDs. `storetest.Run` calls the factory once per subtest and expects an empty store.
- E06-S02 notes: filestore is unix-only (`New` returns an `errors.ErrUnsupported`-wrapped error elsewhere); NextSeq comes from the line count, so `Load`/`Append` read the whole `entries.jsonl` (cost grows with session length); invalid ids give `ErrInvalid` in every method; `meta.json` is written last, so a directory without it is a half-created session that E06-S06 listing should skip. Red-phase gap accepted once: three tests recorded without exact failure lines.
- E07-S01 notes: `frontmatter.Parse` YAML line numbers count from the first line after the opening `---`; a YAML list or scalar as front matter is an error; an unterminated oversized block reports `missing closing ---`.
- E06-S06 notes for E16-S03/E16-S04: `session.Fork` keeps the source's Meta (new ID, cloned Labels), and since review task M-P25 its `CreatedAt` is the time of the fork (`internal/clock`). `List` with limit < 1 returns none; equal times order by ID; filestore `List` skips half-created sessions and is unix-only.
- E06-S04 notes for E06-S05: `Estimate` counts tool-use `Input` bytes only (not the name); blocks inside a tool result count 3 each and a nested image 1,600; reasoning, provider data, server tools and image bytes add only the 3 per block.
- E07-S02 notes for E07-S03: `Skill.Fields` keeps every front-matter field (name and description included); a plugin without `skills/` loads none; a folder without `SKILL.md` is skipped; a missing non-plugin root is an error; the CP-SCR10-27 overflow line counts toward `maxChars`.
- E04-S01 note for E04-S02: `TestRun_StartedThenFailed`, `TestRun_HostEmitPanics` and `TestRun_TerminalEventSurvivesMetricsPanic` assert the stub `turn` error text and need scripted steps once `turn` is real.
- E07-S04 notes: `prompt.Profile` fields are `ID, Version, Model, Effort, MaxTurns, Skills, Body` (accepted; the story named none); `version` must be a YAML string; an absent `maxTurns` is 0.
- E02-S01 notes: `buildRequest` is a method on `*Provider`; a CacheBreakpoint text makes `content` an array but `cache_control` is E02-S04's (A-13); with `Extra[Name]` the body is re-marshalled through a map (sorted keys, Extra wins) and a non-object Extra is an error; images in tool results go in one user message after the tool messages; `BaseURL` is not trimmed; `Provider` gets `Stream` in E02-S03.
- Handoffs must list owned paths in full (`provider/openaichat/request.go`, not `request.go`): `ownedpaths` matches the listed patterns literally.
- E07-S03 notes: `Tools` returns no tools when no skill is allowed; a skill outside `allow` is answered as unknown; a missing file or directory has no CP-SCR10-28 reason, so `read_skill_file` returns a Go error (the loop shows CP-SCR10-5). Parked copy request: a `file not found` reason for CP-SCR10-28.
- E02-S02 notes: assembled tool input is the raw streamed argument text (`{}` when empty), possibly invalid JSON (C.12 `tool_args_invalid_json`; EC-INT-03 is the loop's). An invalid `json.RawMessage` makes `json.Marshal` fail, so E04-S02/E06-S03 must handle it before a session entry is stored. No `finish_reason` gives `StopOther` (truncation is E02-S03's); `Reasoning.Binding` is empty; only `choices[0]` is read; text and reasoning deltas have Index 0, tool call n has Index n+1.
- E08-S01 notes: `internal/cli/copy.go` holds all 81 CP-SCR02…09 rows verbatim (ZWNJ written as `\u200c`); `TestCopyCatalog` parses `docs/BLUEPRINT.md` §11 and fails on any drift in either direction, so a §11 amendment must update `copy.go` in the same commit. `doctor`, `chat`, `run`, `eval`, `models`, `code` answer CP-SCR09-2 until their stories register them in `commands()`. No command prints the usage and exits 0.
- E02-S03 notes: a stream that ends cleanly without `finish_reason` is a `network` error (Partial when events were delivered); a 2xx body starting with `{` is read as a plain JSON error body; a numeric body `error.code` is treated as an HTTP status; chunk decode errors are `server`, unmapped statuses `unknown`; `cfg.Headers` are applied last and may override standard headers; error bodies are read up to 64 KiB.
- E02-S04 notes for E02-S05: effort is sent only when the profile's `Efforts` lists the level, in the form its `EffortStyle` names (EffortMap read from the profile); each `url_citation` becomes a `StreamServerToolUse` (Index 0) and a ProviderData block; reasoning replay compares `Reasoning.Model` with the request model, and the assembler stores the stream's echoed model, so a server that echoes a different id never gets its details replayed (check on recordings); V-07 field names come from Appendix D.1 and are unchecked until recordings. The request-side red phase used neutralised hooks (accepted once).
- E04-S02 notes (details for E04-S03…S08 in its handoff): `runTools` is sequential (all `tool_call` events first, then each call and its `tool_result`); a call that reports no tokens is not priced from the profile (unknown usage, EC-INT-04); after each batch `r.submitRetries < 0` fails with agent_output_invalid (E04-S04 keeps it); the engine re-stamps Binding on Reasoning/ProviderData blocks; `//nolint:contextcheck` on `turn` (r.ctx derives from Run's ctx). Risk: an empty assistant message is appended per spec, and some providers reject it if the run continues; the Stop-hook Block appends an empty user message too.
- E04-S04 notes: each invalid and each missing submit consumes one retry (OutputRetries 2 → the third bad attempt fails after 3 model calls); a missing-submit failure is raised in `afterNoToolUse` before the Stop hook; the reminder is a user message whose only block is CP-SCR10-16-wrapped; a bad `OutputSchema` fails as invalid_request because `NewSet` compiles it.
- E04-S03 notes for E04-S05/S06: `runTools` depends only on `toolGrace()` and `contextFailure()` from `cancel.go` (E04-S05 stubs); `PerTool` and `MaxToolCalls` are enforced in `settle`, while `checkBudget` stays E04-S06's. Loop-answered calls are transparent to batching; `tool_result` events go out on the Run goroutine in model order; `permission.Decision.Updated` replaces and re-validates the input; an Asker error or unknown Behavior denies; a late normal result after the deadline still gets the timeout text; truncation and untrusted wrapping apply to tool text only. The barrier tests keep a real 1 s `time.After` as a failure-path guard only (accepted).
- E04-S05 notes for E04-S07: `callModel` must call `r.idleExpired(ctx)` to map an idle stop to `llm.ErrTimeout`; a zero `ModelIdleTimeout`/`ModelCallTimeout` disables that limit; `stop` cancels with `context.Canceled`. Only `TestIdleWatchdog_Fires` could be red against the stub (others pin existing behavior).
- E04-S06 notes: `checkBudget` covers tokens and known cost (reaching the limit counts as exhausted); unknown cost logs `tack.budget.cost_unknown` once per run; `blockFailure` uses a hook's `Output.Code` when it is one of the 14 failure codes, with its CP-SCR08 message, plus `: <Reason>`.
- E01-S06 note for E04-S01 (done in E04-S01): the engine stub does not yet recover a panicking `emit` (EC-CONC-05, documented on `core.Emit`, A-10); E04-S01 implements and tests it.
- Known R1 conflicts: none open (E09-S02's was settled by A-31; E15's `tools/coding` → `sandbox` edge was handled when E15 was built, see the E15 handoffs).
- No API keys are needed until E08 (doctor) and the live cassette recordings (OQ-07).

## Maintainer items
One list of everything that waits for the maintainer. Sources: docs/review/main.md ("Waiting for the maintainer"), BLUEPRINT §20 and this file.

**From the review (docs/review/main.md)**
- GATE-4: add live provider smoke tests to the nightly job (each run spends a little).
- GATE-6: raise the coverage floor from 60% to about 85% (an amendment to §13.4).
- ENGINE-5: tool-list changes between runs. Proposed: document it, and keep tool sets stable per session.
- ENGINE-9: have the summary reuse the conversation's cached prefix (a design change to §12.5.2).
- ENGINE-10: enforce the cost budget as a lower bound when some costs are unknown (CCR on the C.8 comment).
- PROVIDERS-10: byte-level replay check in C.12 (CCR).

**From M1**
- Three C.12 decisions for the `openrouter-gemini` cases that failed on live answers (CCR to `llm/providertest`): allow reasoning-only output on `max_tokens_stop`, let `reasoning_tool_interleaved` tolerate a first tool call without reasoning, accept text before `server_tool_use` in `server_web_search`.
- Copy gaps: no catalog line for a model-call failure other than auth, not found and network (doctor uses CP-SCR04-2); no line that prints a new chat session's id. Doctor's network check ignores `HTTP_PROXY`.
- A leftover remote branch `story/E00-S04-ci` awaits the maintainer's deletion.
- Free-plan CI minutes for the organization (V-04, A-8).
- Recordings still synthetic (V-08): `openrouter-claude`, `openrouter-anthropic-sonnet55`, `vllm-qwen`, `ollama-qwen`, `ollama-messages` need the maintainer's keys or servers (OQ-07).

**From M2**
- V-18: one live request to Exa with the maintainer's key to check the request and response shape.

**From M3**
- One real coding task with `tack code`, run by the maintainer and recorded here (the live benchmark is done, M-3.3).

**Open questions (BLUEPRINT §20)**: none is recorded as answered, and each has a default the work proceeds with.
- OQ-01 license and visibility (a LICENSE file is needed before a release).
- OQ-03 benchmark models and live budget (the review's own budget is $6 on OpenRouter, counted from 2026-12-01).
- OQ-04 GitHub plan and branch protection.
- OQ-06 self-hosted server: M1 ran against an maintainer-provided llama.cpp server with Qwen 3.8 27B (Current position), so the default is in use; the maintainer has not restated the answer.
- OQ-07 who records cassettes: the coordinator recorded `llamacpp-qwen`, `llamacpp-messages` and part of `openrouter-gemini` with the maintainer's endpoint and key (V-08); the rest is open.
- OQ-08 web search backend.

## Session log (one line per session)
| Date | Role | Stories | Outcome | Final commit |
|---|---|---|---|---|
| 2026-11-28 | blueprint | — | BLUEPRINT, PROGRESS, DECISIONS, REVIEW-CHECKLIST, AGENTS/CLAUDE, maintainer guide and research notes written | — |
| 2026-11-28 | coordinator | E00-S01…S06, E01-S01…S07 | E00-S01…S05 built by subagents, reviewed, merged; A-01…A-08 recorded; E00-S06 split out; E01 started | da74c29 |
| 2026-11-28 | coordinator | E01-S08, E01-S09 | Resumed after the usage limit; E01-S09 lint fix and merge; E01-S08 built by a persistent Opus builder, A-11; E01 closed with `make demo-e01` | (this commit) |
| 2026-11-29 | coordinator | E04-S08, E06-S05, E03-S01, E08-S02 | Merged (02f39b7, 717e487, c8a6fbc, 8950f51); A-20...A-22 recorded; E04 and E06 closed with demos | a0210ce |
| 2026-11-29 | coordinator | E03-S02, E03-S03, E08-S03, E08-S04, E03-S04, E08-S05 | Merged after `make vuln` was restored; A-23...A-26 and CCR-03 recorded; E08 closed with `make demo-e08` | 7258415 |
| 2026-11-29 | coordinator | E02-S05, E03-S05 | Conformance cassettes and E2E-1 runs; `llamacpp-qwen` and `llamacpp-messages` recorded live; A-27; E02 and E03 closed | 859126c |
| 2026-11-29 | coordinator | M1 | Live doctor and eval on Qwen, Gemini and Claude; 11 `openrouter-gemini` cases recorded; V-10 and V-14 checked; A-28; M1 closed, `v0.1.0` tag deferred by the maintainer | 7090849 |
| 2026-11-30 | coordinator, review agents | review | Post-implementation review of `main`: findings and round-1 tasks in docs/review/main.md; A-R01...A-R09 | — |
| 2026-12-01 | coordinator, fix agents | review round 1 | Round 1 fixes committed (cache, compaction, providers, CLI) | dac5e20 |
| 2026-12-01 | coordinator, fix agents | review rounds 2 and 3 | Fixes applied in worktrees and committed; live checks recorded in docs/review/main.md ($0.39 of the $6 budget at the last entry) | 743d51b |
| 2026-11-29 | coordinator | E09-E13 | M2 on branch `m2`: E09-S01...S04, E10-S01...S03, E11-S01...S03, E12-S01...S03 and E13-S01...S03 merged; A-29...A-34 recorded; demos e09...e13 green; E12-S01 and E12-S02 held on `make vuln` earlier; M2 complete | 06a81a3 (after the rebase; the originals are in `git log v0.1.0..v0.2.0`) |
| 2026-12-01 | coordinator, review agents | m2 review | Area A (hooks, permissions, settings) and area B (subagents, MCP, web, interaction tools) reviewed: `docs/review/m2.md`, `docs/review/m2.md` | — |
| 2026-12-01 | coordinator | m2 rebase | `m2` rebased onto main at 743d51b with no code conflicts; the m2 review fixes (core batch 1 and F1, platform B3 and F2) committed on top (amendments A-R33…A-R38) | 06a81a3 |
| 2026-11-29 | coordinator | E14-S01...S05, E15-S01...S04, E16-S01...S05 | M3 on branch `m3`: coding tools, shell and sandbox, checkpoints, instructions and `tack code` merged; A-35...A-39 recorded; demos e14, e15 and e16 green | 5420bca (after the rebase; the originals are in `git log v0.2.0..v0.3.0`) |
| 2026-11-29 | coordinator | E17-S01...S04 | Follow-ups before `v0.3.0` (A-40, A-41); demo e17 green; the live coding benchmark ran | — |
| 2026-11-30 | coordinator | E18-E29 | Hook and listing fixes, benchmark scenario fixes, settings compatibility, device redirections, missing copy, bidi controls, ignore files, rule names, doctor proxy, web_fetch charset, parallel tool calls and the extractor (A-42...A-54); M-3.3 rerun; M3 ready to deliver | 5420bca |
| 2026-12-01 | coordinator, review agents | m3 review | Area C1 (workspace and file tools), C2 and C3 reviewed; the report is `docs/review/m3.md` and the fixes are in the m3 review commit | — |
| 2026-12-01 | coordinator, tack-core | m3 rebase | `m3` rebased onto `m2` (ee49396); the full m3 fix set staged on top | 5420bca |
| 2026-12-02 | coordinator, tack-core | m3 rebase 2 | `m3` rebased onto `m2` 06ab90d (after main 2a5a0b3) with no conflicts; M3-F-3 (A-R63) and M3-F-4 (A-R64) fixed; full race suite green on Go 1.26 and Go 1.27 | — |
| 2026-12-02 | coordinator, tack-platform | m3 rebase 3 | `m3` rebased onto `m2` 304c205 (after main b93a6aa, eval grading A-R65); one conflict in eval/scenario.go resolved (m3's `FinalContainsAny` with A-R65's `Answered`); suites v1 20/20 and coding 8/8 scripted; race suite green on Go 1.26 and Go 1.27 | — |
| 2026-12-02 | coordinator | releases | `v0.1.0` (5503dbd), `v0.2.0` (40dece5) and `v0.3.0` (e17c7ae) tagged and pushed; `main` fast-forwarded through `m2` to `m3`; CHANGELOG restructured into release sections | e17c7ae |
| 2026-12-02 | coordinator | CI follow-up | `TestEval_CostCap` and `TestEval_UnknownCost` made deterministic; the merged branches `m2` and `m3` deleted on GitHub and locally, with the local story branches and their worktrees; CI run 20 green, `sandbox-bwrap` included (V-21 Linux ✔) | 7300ca7 |
| 2026-12-02 | coordinator, tack-core | MUT-1 | Nightly run 4 green; `permission` tests strengthened from the mutation report (efficacy 77.5% → 97.9%); Bash deny bypasses MUT-1-A…E fixed (A-R67) | 51fb149 |
| 2026-12-02 | coordinator | v0.3.1 | V-22 confirmed on the development machine; CHANGELOG, README and PROGRESS for the v0.3.1 fix release; `v0.3.1` tagged and pushed | f33fd3d |
| 2026-12-02 | coordinator, tack-core, tack-verifier | MUT-1-F…U | WritePaths reads eval, find and xargs, and honours -t DIR and cd through eval; deny bypasses through a non-literal find word and through xargs closed (A-R68) | ff5dedb |
| 2026-12-02 | coordinator, tack-core, tack-verifier | WRAP-1, WRAP-2 | Command runners, more shells, stdin shells, ssh -o, builtins that run text as code, and the runners' own files read by the Bash checks (A-R69); DR-26 records what a per-command check cannot see | 7951b6e |
| 2026-12-02 | coordinator | v0.3.3 | CHANGELOG, README and PROGRESS for the v0.3.3 fix release; `v0.3.3` tagged and pushed | — |
| 2026-12-02 | coordinator | v0.3.2 | CHANGELOG, README and PROGRESS for the v0.3.2 fix release; `v0.3.2` tagged and pushed | — |
| 2026-12-03 | coordinator | E30 | Host integration gaps on `main`: CCR-04 (da6b095), CCR-05 (0bbe0d5), plan 8300e27, stories c6109dd (S01), ce6e9ad (S02), 672b533 (S03), f68f00d (S04), b00102b (S05), 2ae2fd8 (S06), b479f69 (S07), f6286a2 (S08) | — |
| 2026-12-03 | coordinator | v0.4.0 | CHANGELOG, README and PROGRESS for the v0.4.0 release drafted on `coord/v0.4.0`; not committed, not tagged | — |
