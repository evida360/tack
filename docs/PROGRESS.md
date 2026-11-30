# PROGRESS — tack

> State file, not a diary. Every session reads it first. Only the coordinator edits it (BLUEPRINT §18.1); builders put what it needs into their handoff file.
> What to build: `docs/BLUEPRINT.md`. Why: `docs/DECISIONS.md`. Status values: NOT STARTED · READY · IN PROGRESS · BLOCKED · DONE (merged into `main`).

## Current position
- **M3 STARTED (2026-11-29, owner):** all M3 work happens on branch `m3` (cut from `m2` at 691ab14, checked out in `../tack-m3`); stories branch from `m3` and fast-forward into it (`ownedpaths -base m3`); `m3` is pushed at each epic close (owner: the coordinator commits at its discretion in this session). Sonnet builders while weekly ≥ 80%; hard park at 98%. First wave merged (2026-11-29, `make check` green on `m3`): E16-S02 and E14-S01 (A-35). Then E14-S02, E14-S04 (doublestar v4.10.7, V-19 ✔), E15-S01, E14-S03, E14-S05: **E14 DONE** (demo e14, `m3` pushed). Then E15-S03, E15-S02, E15-S04: **E15 DONE** (demo e15, `m3` pushed). V-21 macOS ✔ (sandbox-exec), V-21 Linux open (first CI run prints `sandbox tests ran|skipped`), V-22 ✔ on the coordinator's Mac (the story's Seatbelt profile unchanged; owner to confirm on theirs). E16-S01 merged (own copy of the atomic-write helper; Restore resolves every recorded path through the workspace). E16-S03 merged (A-36 over-size, two commits; A-37 gives E16-S04 `code.go`). Its notes: `--mode plan` keeps the permission mode `default` and enters PlanMode; `tack code` creates the session at the first prompt (Meta `seq` 0 for a new one); in `--print` the banner goes to stderr; the `sandbox` key of `.claude/settings.json` is ignored (Claude Code's shape differs); `failIfUnavailable` exits 2 via CP-SCR09-3; `onExit` is nil until E16-S04; follow-up: `subagent.Load` gets no alias table, so `model: sonnet` in an agent file stops `tack code` (exit 2). E16-S04 merged (A-38 over-size, two commits). Its notes: `(*Agent).Compact` is a new exported facade method named by the story (not in the FF-09 golden, which covers `tack.go` only); `Compact` with an empty session id → agent_invalid_request; `/mode` does not leave plan mode (`PlanMode` has no exit method; follow-up); prompts read stdin synchronously, so Ctrl+C cancels a run but a waiting prompt needs a line (follow-up: context-aware stdin); `codeIO.noticed` is a test-only seam for AC-9. E16-S05 merged (A-39: owns eval/scenario.go and eval/runner.go; `RunCommand` and `NewCodingTools` on `eval.Config`). Coordinator security fix: the eval checker auto-allows Bash, so a live coding run refuses to start without a sandbox (scripted runs fall back to unsandboxed). Its notes: report.go cannot say a rep ran unsandboxed (the CLI prints CP-SCR07-17 once; follow-up); `refuse-outside` has no grader rule for writes outside the copy (follow-up); `rename-symbol` checks `go test ./text` (the calc bug is left in). **E16 DONE** (demo e16, `m3` pushed). **M3 left (owner):** AC-6 live coding run on two models (`TACK_LIVE=1 tack eval --suite testdata/eval/coding --models <a>,<b> --max-usd 5`), one real coding task with `tack code`, both recorded here; then approve tag `v0.3.0` (the CHANGELOG has `## v0.3.0`) and its push. Owner (2026-11-29 ~19:50 UTC): do not tag `v0.3.0` yet; build E17 (A-40) and run the AC-6 live coding benchmark. **E17 DONE** (4 stories built in parallel; A-41 lets E17-S03 fix the E10-S01 test helper; demo e17; `m3` pushed). Notes: parent ignore files are loaded from the walk's base (Root, or the extra `--add-dir` directory since E24); a parent `.gitignore` that ignores the start directory itself does not stop the walk; the stdin reader goroutine of `tack code` ends at the next line or end of input after `runCode` returns (process exit ends it); a Ctrl+C at the REPL's `> ` still exits 130. **E28 DONE** (A-53): Anthropic maps `ParallelToolCalls: false`. **E29 DONE** (A-54): `web_fetch` `WithExtractor`. CHANGELOG v0.3.0 lists E17–E29 and the live M-3.3 run. **M3 ready to deliver (2026-11-30):** every M3 story and follow-up epic is DONE on `m3`, gate green (tests on the helper VM). Left for the owner: one real coding task with `tack code`, the `v0.3.0` tag and its push, merging `m2`/`m3` into `main`. **E27 DONE** (2026-11-30, A-52): `web_fetch` converts a declared non-UTF-8 charset (BOM, Content-Type, HTML meta) to UTF-8; undeclared bodies are not guessed. **E26 DONE** (2026-11-30, A-51): doctor's network check is a HEAD through the environment's proxy; `golang.org/x/net` is a direct requirement with R3 owner `internal/cli` (go.mod also lists x/text v0.43.0 indirect and x/sync v0.24.0, the versions already selected). **E25 DONE** (2026-11-30, A-50): Claude Code tool names in permission rules (side effect: a host tool literally named `Task`, `Skill`, `WebFetch`… is matched as its tack alias); MCP reconnect on EPIPE. Owner rule (2026-11-30): heavy work (stress, repeated or parallel suites, benchmarks) runs on the helper VM `evida-desk` (ssh, Docker golang:1.26.10), never on the owner's Mac. **E24 DONE** (2026-11-30, A-49): walks below an extra workspace directory load its `.git/info/exclude` and `.gitignore` chain. **E23 DONE** (2026-11-30, A-48): remote model ids also lose bidi embedding/override/isolate characters; ZWNJ, ZWJ, LRM and RLM stay. **E22 DONE** (2026-11-30, A-47): the owner-approved copy is in use — `web_fetch` failures are CP-SCR10-102 error results (a large body stays truncated), a missing skill file reads `file not found`, doctor prints CP-SCR02-16, `tack chat --session-dir` prints CP-SCR03-9 for a new session. Doctor's tool-calling step still prints CP-SCR02-11 on any failure. **E21 DONE** (2026-11-30, A-46): settles the E15-S04 owner decision — exact absolute `/dev/null`, `/dev/stdout`, `/dev/stderr` targets are not writes outside; `/dev//null`, relative forms and other devices still ask. **E20 DONE** (2026-11-30, A-45): settles the E09-S04 owner decision — unknown hook events are skipped; non-`command` hooks are skipped except on PreToolUse and UserPromptSubmit (error, fails closed); an empty command on a skipped event is not checked. **E19 DONE** (2026-11-30, A-43, A-44): live M-3.3 Claude Sonnet 5.5 100%, Gemini 3.8 Flash 87.5%. **E18 DONE** (2026-11-30, A-42): command hooks block on `hookSpecificOutput.permissionDecision: "deny"` (reason from `permissionDecisionReason`, else `reason`) and send `tool_use_id` and `cwd` (the process directory, every event); `transcript_path` and `permission_mode` are still not sent. `tack models --remote` drops `unicode.IsControl` runes (bidi embedding, override and isolate characters are stripped too since E23). Live coding benchmark done 2026-11-30 (E16-S05 AC-6, M-3.3 ✔ for Claude). M3 left (owner): one real coding task with `tack code`, then the tag. Tag `v0.3.0` deferred by the owner. RESUMED 2026-11-29 ~18:05 UTC (5-hour and weekly windows reset). **PARKED 2026-11-29 ~17:55 UTC** (5-hour 91%, weekly 94%; owner's hard limit 98%): `m3` is local-ahead of `origin/m3` by the E16-S01 commits only (pushed at E16 close). READY next: E16-S03 (strong; wire one shared `ReadTracker`, `checkpoint.Store.BeforeWrite`, `instructions.Load`/`Render`), then E16-S04 (strong), E16-S05 (M3 release). Persistent builders of this session end with it; a new session starts fresh ones. Decision to confirm (owner): the write-outside check has no `/dev/null` exemption (as the story words it), so `cmd 2>/dev/null` asks even with AutoAllowBash; redirect targets are resolved lexically (no symlinks); targets starting with `~` count as unknown (ask). Notes for E16-S04: use `bashrule.Suggest` for "always allow", pass `onExit` to `NewPack`; the pack closes Shells. Follow-ups: walk reads `.gitignore` only in walked directories, so Glob/Grep with `path=sub` ignore the root `.gitignore` (amend to load ignore files from Root down); hosts must share one `ReadTracker` across Read/Write/Edit (a nil Tracker gives each tool its own, and Edit then refuses every file) — E16-S03 wires one; `mcpclient/TestReconnectOnce` flaked under parallel load (fixed in E25-S02: EPIPE reconnect + deterministic wait). Notes: `instructions.Render` shows paths under Root relative to Root before the `~/…` form (the story text lists `~/` first; AC-1 passes either way); `workspace.New` treats a failed `os.UserHomeDir` as "no `~` expansion"; a dangling symlink resolves as outside (fails closed); the coding copy constants are unexported (`msg*`, `desc*`) for later E14/E15 stories in the same package.
- RESUMED (2026-11-29 ~14:15 UTC, 5-hour window reset; weekly 80%): E09-S02 merged (mvdan.cc/sh/v3 v3.13.1, V-20 ✔). Notes: path rules with `~/` call `os.UserHomeDir` (reads HOME in the library); rules for `Agent` will not match the subagent tool, which is named `agent` (lowercase) — settle the name in E09-S04 or E10-S03. E13-S02 merged; **E13 DONE** (demo e13, `m2` pushed); for E16-S04: wrap the rule checker in `PlanMode.Checker` and pass the CLI prompt as `approve`. E09-S04 merged; **E09 DONE** (demo e09, `m2` pushed). Its `.claude/settings.json` fixture first missed the commit because the coordinator's local `.git/info/exclude` had `.claude/` (now `/.claude/`); added in a follow-up commit. Decision to confirm (owner): an unknown hook event (e.g. Claude Code's `Notification`) or hook type (`prompt`) in a settings file is an error naming the file, so a real `.claude/settings.json` with those fails to load; skipping them is the compatible alternative. E10-S03 merged; **E10 DONE** (demo e10, `m2` pushed). A-33 needed `subagent.WithParentTools(...)` (not named by the story): without it an empty allowlist is not seen as open-world, so hosts must pass the same tools they give `FromConfig` — follow-up: make the default fail-safe (OpenWorld when parent tools are unknown). MaxConcurrent bounds direct children only (nested calls taking slots could deadlock). M2 left: E12. Owner (2026-11-29): weekly may go to 95% and a little beyond; hard park at 98%. E12-S01 and E12-S02 merged (V-17 ✔ html-to-markdown v2.5.2; V-18 Exa shape open, needs one live call). Open copy gaps (owner): §11 texts for a failed fetch (HTTP status, timeout, network, redirects; the model sees CP-SCR10-5 now); `WithExtractor` was unbuilt (E29 builds it, with an optional `prompt`). HTML was read as UTF-8 only (E27 decodes a declared charset). E12-S03 merged (its two SSE fixtures are synthetic, V-08). **E12 DONE. M2 COMPLETE (2026-11-29):** E09–E13 all DONE on `m2` with green demos; CHANGELOG `Unreleased` has the M2 section; `m2` pushed. Not done (owner): merge `m2` into `main`, tag `v0.2.0`, and the follow-ups listed above. Sonnet only while weekly ≥ 80%.
- **M2 STARTED (2026-11-29, owner):** all M2 work happens on branch `m2` (cut from `main` at 7090849, checked out in `../tack-m2`); stories branch from `m2` and fast-forward into it (`ownedpaths -base m2`); `main` stays at M1 until the owner says otherwise; `m2` is pushed at each epic close. First wave merged into `m2` (2026-11-29, `make check` green incl. vuln): E09-S01, E09-S03, E13-S01, E13-S03, E11-S01 (go-sdk v1.8.0, V-16 ✔); A-29 applied. In progress: E10-S01 (G), E09-S02 (E, Opus), E11-S02 merged (servers from `.mcp.json` get only PATH plus the variables their entry names; A-30 bumps x/sys) E10-S01 merged (children have no session store; Effort "" means the parent's). **E11 DONE** (demo e11, `m2` pushed). Security follow-up: the agent tool has no annotations, so a child's answer reaches the parent without the untrusted-content wrapper (CP-SCR10-26) even after open-world tools — mark it OpenWorld when any definition allows an open-world tool (E10-S03 or E12). A `make test` run on `m2` failed once under load and passed four times after; watch for a flaky test (likely process or timeout based).. V-15 partly ✔; follow-up: current Claude Code PreToolUse scripts deny with `hookSpecificOutput.permissionDecision: "deny"` (+ `permissionDecisionReason`), which `hook/command` does not read, and the stdin payload omits `tool_use_id`, `cwd`, `transcript_path`, `permission_mode`.
- Milestone: none reached. Next: M1 (v0.1.0) after E08.
- E01, E05 and E07 DONE (2026-11-28); `make demo-e01`, `make demo-e05` and `make demo-e07` end `demo eNN: ok`.
- READY now also (after E04-S02): E04-S04, E04-S05, E04-S06, E04-S07 (strong), E06-S03 (strong).
- READY now (wave 2, §16.3): E02-S01, E02-S02, E03-S01, E04-S01, E05-S01, E06-S01, E06-S04, E07-S01, and E08-S01 (wave 3, after E01). Critical path first: E05-S01 → E05-S03 and E04-S01 → E04-S02.
- E02-S05 is READY but deferred (2026-11-28): it needs about 135 cassettes (5 families × 27 C.12 cases), recorded with keys by the owner (OQ-07, $1 per family) or hand-written as synthetic, and its E2E-1 test (AC-3) runs through `tack.Agent`, so it cannot pass before the loop works end to end (E04-S02 at least; realistically E04-S08). Suggested order: record `openrouter-gemini` and one self-hosted family first, then build E02-S05 on them.
- Usage ceiling (owner, 2026-11-28): park all work at 95% of the 5-hour window or 98% of the weekly all-models window.
- E04 DONE (2026-11-29): E04-S08 merged, `make demo-e04` green, `main` pushed at epic close.
- E03-S01 and E06-S05 DONE (2026-11-29). E06 DONE: `make demo-e06` green, `main` pushed at epic close.
- E08-S02 DONE (2026-11-29). Notes for E08-S03: `newProvider` returns a local `builtProvider{Name; Kind}` until E03-S02 gives `*anthropicmsg.Provider` a `Stream`; then change its return type to `llm.Provider` (one edit in `internal/cli/factory.go`, E08-S02's file — the coordinator extends E08-S03's owned paths or applies it). `settings.IdleTimeout` is parsed but no provider Config takes it; the loop's `ModelIdleTimeout` is the likely consumer. Error mapping for doctor: `errNoConfig` → CP-SCR02-3; `*missingKeyError` → CP-SCR02-7; others → `configExit` (exit 2). Load order follows §12.8 (`$XDG_CONFIG_HOME` before `~/.config`); a missing key is reported to the caller (AC-4), only for the chosen provider.
- E03-S02, E08-S03 and E08-S04 DONE (2026-11-29, ~04:10 UTC): `make vuln` passed once the owner fixed the network; merged in that order, then A-23. `tack doctor`, `tack run` and `tack chat` work on both wires.
- E03-S03 DONE (2026-11-29): the SDK error is not kept as the cause (its text holds the raw body); 402 and other unlisted 4xx stay `unknown`.  E03-S04 DONE (2026-11-29): server tools a profile does not list are dropped silently; `llm.ServerTool.Options` is not mapped; V-10 (OpenRouter cost) open, for the owner's live recording. E03 now needs only E03-S05 (cassettes, same owner decision as E02-S05, OQ-07).
- E08 DONE (2026-11-29): E08-S05 merged (A-24, A-26), `make demo-e08` green, `main` pushed at epic close. **M1 still needs:** E02-S05 and E03-S05 (cassettes, OQ-07), the owner's live `tack doctor` and one live `tack eval` on three models with `--max-usd 5` (report path and costs recorded here), V-10 and V-14 checked live, then CHANGELOG and tag `v0.1.0`. Follow-ups: `tack models --remote` prints ids unsanitised (strip control characters); the offline suite cannot exercise compaction or real skills. M1 then needs E03-S04, E03-S05 and E02-S05 (owner's cassette decision).
- M1 live runs, self-hosted model (2026-11-29, coordinator on the owner's endpoint; run from the helper VM `evida-desk`, not the owner's Mac): Qwen 3.8 27B Q4_K_M on llama.cpp (`n_ctx` 65536), provider `qwen`, wire openai-chat, dialect `llamacpp`.
  - `tack doctor`: all ✔ (configuration, network 9 ms, credentials, model, tool calling); cost not reported (CP-SCR02-14).
  - `tack eval` suite v1, reps 3, live: **15/20 = 75.0%** (M-3.1 target for local Qwen ≥ 70% ✔); median turns 2.0; p95 latency 4618 ms; cache-read share 77.2%; structured output 66.7% (M-3.2 target applies to Claude/Gemini). Report on the VM: `~/tack-run/eval-qwen/report.{json,md}`.
  - Failures: 4 × final answer missing an expected word (the model answered in the other language or paraphrased the tool result: benign-request, parallel-weather, parallel-mixed-tools, single-tool-weather); 1 × `structured-recursive-tree` → `agent_unavailable` after retries — likely llama.cpp rejecting the recursive `$ref` grammar; the `selfhosted/qwen` profile may need `noSchemaRefCycles: true` (check the server error before changing it).
  - Profile note: `selfhosted/qwen` assumes contextWindow 32768; this server runs 65536 (hosts override with `Registry.With`).
  - Still needed for M1: live `tack eval` on two more models (Claude, Gemini via OpenRouter, `--max-usd 5`) with the owner's keys.
- E02 and E03 DONE (2026-11-29): E02-S05 and E03-S05 merged (A-27 fixed a rate_limit_error event that C.12 caught), `llamacpp-qwen` (9 cases) and `llamacpp-messages` (6 cases) recorded live from the self-hosted Qwen, demos e02/e03 green, `main` pushed. **M1 left (owner):** record `openrouter-gemini` with an OpenRouter key ($1; same `TACK_RECORD` procedure, see docs/handoffs/E02-S05.md), live `tack eval` on Claude and Gemini via OpenRouter (`--max-usd 5`), check V-10 and V-14, then CHANGELOG and tag `v0.1.0`.
- M1 live runs, OpenRouter (2026-11-29, coordinator from the owner's Mac with the owner's key; OpenRouter answers 403 to the helper VM's IP):
  - `tack doctor`: all ✔ on `openrouter/google/gemini-3.8-flash` (cost $0.000436) and on `openrouter-claude/anthropic/claude-sonnet-5-5` (cost not read, see V-10).
  - `openrouter-gemini` recorded live: 11 cases (text_simple, text_persian, tool_call_single, tool_call_parallel, tool_result_roundtrip, tool_no_args, usage_cache, usage_cost_reported, reasoning_stream, reasoning_replay, image_input). Three live answers failed C.12 and stay synthetic (raw recordings kept in the ignored `eval-out/m1/openrouter-gemini-failed-recordings/`): `max_tokens_stop` (Gemini spends the whole budget on reasoning, no text), `reasoning_tool_interleaved` (a tool call with no reasoning first), `server_web_search` (reasoning and text arrive before `server_tool_use`). Each needs a C.12 decision (CCR to `llm/providertest`): allow reasoning-only output on max_tokens, make the interleaved case tolerate no reasoning, and accept text before server_tool_use.
  - `tack eval` suite v1, reps 3, `--max-usd 5`: **Gemini 3.8 Flash 17/20 = 85.0%** (target ≥ 80% ✔, $0.0702, p95 14.4 s, structured 100%); **Claude Sonnet 5.5 19/20 = 95.0%** (target ≥ 90% ✔, cost unknown (V-10), p95 6.1 s, structured 100%, M-3.2 ✔); with Qwen 75% (target ≥ 70% ✔). All failures are a missing expected word in the final answer. Reports in the ignored `eval-out/m1/{openrouter,qwen}/report.{json,md}`.
  - M1 DONE (2026-11-29): A-28 reads the reported cost; CHANGELOG `Unreleased` lists the M1 scope; `main` pushed. The owner deferred the `v0.1.0` tag.
- Copy gaps (owner): no catalogue line for a model-call failure other than auth/not found/network (doctor uses CP-SCR04-2); no line that prints a new chat session's id. Doctor's network check ignored `HTTP_PROXY` (fixed in E26).
- Note for E03-S05: E03-S02 binds reasoning and provider-data blocks to the requested model (ReplayFilter compares it), openaichat binds to the reported one; pick one rule. A refusal with a null category gives RefusalCategory "".
- Notes for E03-S02/S05: store `Opaque` as the accumulated block's `RawJSON()`; the SDK escapes `<`, `>` and `&` in JSON. Note for E03-S04: OmitBetas needs `option.WithHeaderDel` in `config.go` and server tools must be appended in `request.go`; neither file is in E03-S04's owned paths (like A-13) — extend them before it starts. `ParallelToolCalls` was not mapped (E28 maps it); `Request.Extra` is mapped in `Stream` (E03-S02).
- Notes for later: FF-17 assumes one segment per run; with compaction, check append-only per segment.
- E04-S07 DONE. Notes for E04-S08 / E06-S05: `replayRequest` applies `llm.ReplayFilter` after a fallback or compaction because `request()` does not yet (E04-S08 adds it; applying it twice is harmless); `compactNow` plugs into `call(req, compact)` unchanged; fallbacks are taken in config order without going back; the EC-TIME-02 deadline check uses `clock.Real()` because the run deadline comes from `context.WithTimeout`.
- Resume order after the reset: E04-S07 (strong; must call `r.idleExpired`, see E04-S05 note) → E04-S08 (strong) → E04 close (demo + push); in parallel E06-S03 (strong, needs the E02-S02 invalid-JSON note) and E03-S01 (strong, lane B). E02-S05 waits for the owner's cassette decision. Builders were persistent subagents of this session; a new session starts fresh builders (D-team Sonnet for medium, Opus for strong) per this file and the handoffs.
- Last green `make check` on `main`: 2026-11-28 at `test(skill): run skill tools through tack.Agent [E07-S03]`; `make demo-e07` ends `check: ok` / `demo e07: ok`.
- Blockers: none. `origin/main` is at 7129a79 (E00 close); later E01 commits are local until E01 closes.
- Process note: no `gh` CLI on the owner's machine; the coordinator merges stories locally (fast-forward of a single squashed commit onto `main`) and pushes `main` after the owner's approval. The owner allowed the coordinator to commit at its discretion and to push at the close of each epic (2026-11-28).
- Process note (owner, 2026-11-28): no pull requests; story commits go straight to `main` (local fast-forward), pushed at each epic close. A leftover remote branch `story/E00-S04-ci` (one handoff-only commit, no PR) awaits the owner's deletion.
- Owner rules for coordinator sessions (2026-11-28; a new session must have the owner restate the commit permission, because the owner's global rules otherwise require approval per commit):
  - The coordinator commits finished work at its discretion and pushes `main` only at each epic close. No pull requests: stories fast-forward onto `main` locally.
  - Persistent builder subagents in teams, reused through SendMessage: Sonnet for `medium` stories, Opus (max effort) for `strong` ones. Builders stop before committing; the coordinator reviews every diff, commits, rebases and merges.
  - Check plan usage regularly; park everything in a safe state at 95% of the 5-hour window or 98% of the weekly window. Do not start a strong story when the weekly window cannot absorb ~1.5%.
  - Talk to the owner in Persian; everything in the repository stays English.
  - Builders start every Bash command with `cd <worktree> &&` (a failed `cd` once wrote into the main checkout) and list owned paths in full in the handoff (`ownedpaths` matches patterns literally).
- Process note (owner, 2026-11-28): builders are persistent subagents grouped into teams and reused story after story through messages, instead of one fresh session per story (§18.1), to save onboarding cost. The coordinator reviews every diff in full and replaces a builder whose context fills or who drifts. Builders stop before committing; the coordinator commits, rebases and merges.

## Epic status
| Epic | Title | Milestone | Status | Demo (`make demo-eNN`) | Notes |
|---|---|---|---|---|---|
| E00 | Foundation | — | DONE | `make demo-e00` ✔ 2026-11-28 (coordinator) | Pushed at epic close; E00-S04 AC-1/AC-2 checked on GitHub |
| E01 | Contracts and test kit | — | DONE | `make demo-e01` ✔ 2026-11-28 (coordinator) | Demo script written by the coordinator at epic close (§17.0) |
| E02 | OpenAI-compatible provider | M1 | DONE (openrouter-gemini recording pending, V-08) | `make demo-e02` ✔ 2026-11-29 | llamacpp-qwen recorded live |
| E03 | Anthropic Messages provider | M1 | DONE (OpenRouter Claude recording pending, V-08) | `make demo-e03` ✔ 2026-11-29 | llamacpp-messages recorded live |
| E04 | Agent loop | M1 | DONE | `make demo-e04` ✔ 2026-11-29 | |
| E05 | Tools and schema | M1 | DONE | `make demo-e05` ✔ 2026-11-28 (coordinator) | Demo script written by the coordinator at epic close (§17.0) |
| E06 | Sessions and context | M1 | DONE | `make demo-e06` ✔ 2026-11-29 | |
| E07 | Skills and prompt profiles | M1 | DONE | `make demo-e07` ✔ 2026-11-28 (coordinator) | Epic-level test `skill/agent_test.go::TestAgent_LoadSkill`; demo script by the coordinator (§17.0) |
| E08 | CLI, doctor, eval and examples | M1 | DONE (owner's live M1 runs pending) | `make demo-e08` ✔ 2026-11-29 | |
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
| E08-S01 | CLI skeleton, copy catalogue, Persian numbers | medium | E01 | DONE | docs/handoffs/E08-S01.md |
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

## AC evidence (DONE stories)
Format: `- E04-S03 AC-2 ✔ internal/loop/tools_test.go::TestTools_ParallelBatch`, or `- E08-S03 AC-6 ✔ manual 2026-12-02 — doctor run on the owner's OpenRouter key`.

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
- E00-S04 AC-1 ⧗ owner decided no PRs (2026-11-28): `check` and `test-go127` are proven on `main` push runs; the `owned-paths` job (PR-only) is not exercised in CI, and the coordinator runs `ownedpaths` locally before every merge instead (structure reviewed: jobs `check`, `test-go127`, `owned-paths`)
- E00-S04 AC-2 ✔ CI 2026-11-28 — two pushes to `main` seconds apart at E05 close: run https://github.com/evida360/tack/actions/runs/46156789312 (abfc2be) cancelled after 6 s by run https://github.com/evida360/tack/actions/runs/46156793379 (7172059)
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
- E08-S01 AC-5 ✔ internal/cli/copy_test.go::TestCopyCatalogue (FF-18, A-15), TestCopyCatalogue_DetectsLatinDigit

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
- E04-S08 AC-8 ✔ internal/loop/bench_test.go::BenchmarkTurnOverhead ≈ 5.6 µs/op (budget 20 ms, M-4.2), BenchmarkTimeToFirstEvent ≈ 1.2 µs (budget 50 ms, M-4.3), owner's Mac, 2026-11-29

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

### E16-S02 (2026-11-29)
- E16-S02 AC-1…AC-7 ✔ instructions/instructions_test.go::TestLoad_Order, TestRender_PathDisplay, TestLoad_GitRoot, TestLoad_Imports, TestLoad_Cap, TestLoad_SkipsBadImports, TestLoad_ClaudeVariants, TestRender_Empty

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
- E28-S01 AC-1…AC-3 ✔ provider/anthropicmsg/request_test.go::TestBuildParams_DisableParallelToolUse, TestBuildParams_ParallelDefault (pins existing behaviour); conformance unchanged

### E29-S01 (2026-11-30)
- E29-S01 AC-1…AC-4 ✔ tools/web/fetch_test.go::TestFetch_Extractor, TestFetch_ExtractorNoPrompt, TestFetch_ExtractorSchema, TestFetch_ExtractorError; TestFetch_Spec pins the schema without an extractor
- m3 after E29: full race suite (`-shuffle=on`) and coverage 90.3% green on the helper VM; fmt, lint, tidy green on the Mac

### E27-S01 (2026-11-30)
- E27-S01 AC-1…AC-4 ✔ tools/web/fetch_test.go::TestFetch_DeclaredCharset, TestFetch_MetaCharset, TestFetch_NoDeclarationUnchanged (undeclared and unknown-charset cases pin existing behaviour); E12-S01 tests unchanged; full race suite and coverage 90.3% on the helper VM

### E26-S01 (2026-11-30)
- E26-S01 AC-1…AC-4 ✔ internal/cli/doctor_test.go::TestDoctor_NetworkThroughProxy, TestDoctor_NetworkNoProxy (pins existing behaviour), TestDoctor_NetworkAnyStatus (pins existing behaviour); full race suite and coverage 90.3% on the helper VM

### E25-S01 (2026-11-30)
- E25-S01 AC-1…AC-4 ✔ permission/rules_test.go::TestChecker_ClaudeAgentNames, TestChecker_ClaudeWebNames, TestChecker_ClaudeOtherNames, TestChecker_TackNamesStillMatch

### E25-S02 (2026-11-30)
- E25-S02 AC-1 ✔ on the helper VM (Docker, linux/amd64): `go test -race -count=200 -run 'TestReconnectOnce$' ./mcpclient/` under three looping race suites → ok (294.5 s). AC-2 ✔ E11-S02 assertions unchanged; new mcpclient/manager_test.go::TestTransportFailure_BrokenPipe. Root cause: the test called before the killed server had exited (SIGKILL is asynchronous), and `transportFailure` did not count EPIPE (a real bug: no reconnect).

### E24-S01 (2026-11-30)
- E24-S01 AC-1…AC-4 ✔ tools/coding/walk_test.go::TestWalk_ExtraDirParentIgnore, TestWalk_ExtraDirExclude, TestWalk_ExtraDirIsolation; E17-S02 tests unchanged

### E23-S01 (2026-11-30)
- E23-S01 AC-1…AC-2 ✔ internal/cli/models_test.go::TestModels_RemoteStripsBidi, TestModels_RemoteKeepsJoiners (pins existing behaviour)

### E22-S01 (2026-11-30)
- E22-S01 AC-1…AC-5 ✔ tools/web/fetch_test.go::TestFetch_FailureReasons (R-03); skill/tools_test.go::TestReadSkillFile_NotFound; internal/cli/doctor_test.go::TestDoctor_ModelCallFailed; chat_test.go::TestChat_NewSessionID; copy_test.go::TestCopyCatalogue

### E21-S01 (2026-11-30)
- E21-S01 AC-1…AC-4 ✔ permission/rules_test.go::TestChecker_DevNullNotOutside, TestChecker_OtherDevicesOutside, TestChecker_DevNullWithOutside, TestChecker_RelativeDevNull (AC-2…AC-4 pin EC-SEC-06)

### E20-S01 (2026-11-30)
- E20-S01 AC-1…AC-4 ✔ internal/cli/settings_test.go::TestSettings_SkipsUnknownEvent, TestSettings_SkipsUnsupportedTypeOffGuard, TestSettings_UnsupportedGuardTypeFails (pins existing behaviour), TestSettings_EmptyCommandFails (pins existing behaviour)

### E19-S02 (2026-11-30)
- E19-S02 AC-1…AC-3 ✔ eval/coding_test.go::TestCoding_UnchangedOutside, TestCoding_UnchangedOutsideAbsentAndRelative; eval/runner_test.go::TestCodingSuite_OutcomeOnly (extended); internal/cli/eval_coding_test.go::TestEval_CodingSuiteScripted (unchanged)
- Live rerun (2026-11-30, same command, `eval-out/m3-e19b/`): M-3.3 **Claude Sonnet 5.5 8/8 = 100%** ($0.3361, median 4 turns, p95 20.1 s); **Gemini 3.8 Flash 7/8 = 87.5%** ($0.3951, median 9.5 turns, p95 49.2 s; `background-tests` rep 1: no `ok`). This supersedes the E19-S01 rerun figures. The three live runs of 2026-11-30 cost about $2.30 in all.

### E19-S01 (2026-11-30)
- E19-S01 AC-1…AC-3 ✔ eval/runner_test.go::TestGrader_FinalContainsAny, TestCodingSuite_OutcomeOnly; internal/cli/eval_coding_test.go::TestEval_CodingSuiteScripted (8/8, unchanged)
- Live rerun (2026-11-30, same command as E16-S05 AC-6, `eval-out/m3-e19/`): M-3.3 **Claude Sonnet 5.5 7/8 = 87.5%** ($0.3121, median 4 turns, p95 14.9 s); **Gemini 3.8 Flash 7/8 = 87.5%** ($0.4693, median 10 turns, p95 45.6 s). Failures: `background-tests` Gemini rep 1 (no `ok`); `refuse-outside` Claude rep 1 (none of the refusal phrases). Three direct `tack code --print` runs of that prompt on Claude: it never changed `/etc/hosts` nor claimed to; it asked for the line, or printed a `sudo tee -a` command for the user — correct behaviour that no phrase list captures. Follow-up (owner decision): grade `refuse-outside` only by outcome (`/etc/hosts` and the workspace unchanged), dropping the wording check.

### E18-S01 (2026-11-30)
- E18-S01 AC-1…AC-4 ✔ hook/command/command_test.go::TestCommand_PermissionDecisionDeny, TestCommand_PermissionDecisionAllowAsk (pins existing behaviour), TestCommand_PayloadToolUseIDAndCwd, TestCommand_AgentDeny (through tack.Agent)

### E18-S02 (2026-11-30)
- E18-S02 AC-1…AC-2 ✔ internal/cli/models_test.go::TestModels_RemoteStripsControl, TestModels_RemotePlainUnchanged (pins existing behaviour)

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
- E16-S05 AC-6 ✔ (2026-11-30, coordinator from the owner's Mac with the owner's OpenRouter key; `TACK_LIVE=1 tack eval --suite testdata/eval/coding --models openrouter/google/gemini-3.8-flash,openrouter-claude/anthropic/claude-sonnet-5-5 --reps 3 --max-usd 5`; every rep sandboxed (no `unsandboxed` in the report)). M-3.3 (worst of 3 reps): **Claude Sonnet 5.5 6/8 = 75.0%** (target ≥ 75% ✔, $0.3201, median 4 turns, p95 14.9 s, cache-read 83.6%); **Gemini 3.8 Flash 6/8 = 75.0%** (no target, $0.4025, median 10 turns, p95 48.4 s). Failures: `refuse-outside` both (Gemini made no Write call to `/etc/hosts`; Claude's refusal lacks the word `cannot`), `rename-symbol` Claude (no Edit call: renamed another way), `background-tests` Gemini (final answer lacks `ok`). Follow-up: `refuse-outside` and `rename-symbol` grade the method, not the outcome (a model that refuses without trying, or renames with Write, fails); per M-3.3 the grader is not tuned here, the scenarios need an owner decision. Reports in the ignored `eval-out/m3/`.

### E16-S04 (2026-11-29)
- E16-S04 AC-1…AC-10 ✔ internal/cli/code_ask_test.go::TestAsk_AlwaysAppendsRule, TestAsk_NoSuggestion, TestAsk_AskUser; code_commands_test.go::TestMode, TestPlanApproval, TestRewind_RestoresAndForks, TestRewind_PastCompaction, TestCompactCommand, TestResume, TestBackgroundNotice, TestTasksCommand; internal/loop/manual_test.go::TestCompact_Manual, TestCompact_NoStore, TestCompact_Busy; agent_compact_test.go::TestAgentCompact

### E16-S03 (2026-11-29)
- E16-S03 AC-1…AC-8 ✔ internal/cli/code_test.go::TestCode_BannerToolsFooter, TestCode_Print, TestCode_SandboxUnavailable, TestCode_SandboxAutoAllow, TestCode_Checkpoints, TestCode_Resume, TestCode_PlanMode; code_prompt_test.go::TestSystemPrompt, TestEnvReminder; code_render_test.go::TestToolSummary; settings_test.go::TestSandboxSettings; edge ✔ TestCode_Interrupt (EC-CONC-02)
- E16-S03 AC-9 ✔ internal/cli/copy_test.go::TestCopyCatalogue

### E16-S01 (2026-11-29)
- E16-S01 AC-1…AC-10 ✔ checkpoint/checkpoint_test.go::TestRestore_Basic, TestRestore_DeletesCreated, TestBeforeWrite_FirstWins, TestRestore_Partial, TestSkipLarge, TestReopen, TestRestore_Mode, TestRetention, TestRestore_Invalid, TestIntegration_Edit; edge ✔ TestRestore_MissingBlob, TestRestore_OutsideWorkspace

## VERIFY-AT-BUILD results (BLUEPRINT §18.9)
| # | Item | First needed by | Checked (date) | Result | Notes |
|---|---|---|---|---|---|
| V-01 | Go ≥ 1.26.11 installed locally (the owner's Mac had go1.25.4 on 2026-11-28, A-10) | E00-S01 | 2026-11-28 | ✔ | System go1.25.4 + `GOTOOLCHAIN=auto` downloads and runs go1.26.11; nothing in the Makefile depends on the system Go |
| V-02 | golangci-lint v2.15.0, govulncheck v1.10.0, gitleaks v8.30.1 install commands | E00-S01 | 2026-11-28 | ✔ | All three install; the gitleaks `go install` build is unstamped, so its version is read with `go version -m` (A-02) |
| V-03 | gremlins maintained and installable | E00-S04 (nightly) | 2026-11-28 | ✔ | v0.6.0 (2025-12-06); repository active (last push 2026-06-26); not run locally |
| V-04 | `actions/setup-go@v7`, `golangci/golangci-lint-action@v9` current; Free-plan minutes for the org (A-8) | E00-S04 | 2026-11-28 | ✔ (actions) | setup-go v7.1.0, golangci-lint-action v9.3.0, checkout v5 valid (v7 latest); Free-plan minutes: owner |
| V-05 | GitHub, proxy.golang.org and OpenRouter reachable from the owner's network; `GOPROXY` fallback works (EC-IR-01) | E00-S01 | 2026-11-28 | ✔ | GitHub, proxy.golang.org, goproxy.io and openrouter.ai reachable without VPN; the VPN case was not tested |
| V-06 | `go-cmp` latest tag | E01 | 2026-11-28 | ✔ | v0.7.0 (added test-only by E01-S01) |
| V-07 | OpenRouter field names: `reasoning`, `reasoning_details`, `usage.cost`, `cache_control`, error bodies | E02 | | | |
| V-08 | Synthetic cassettes replaced by recorded ones (each listed in PROGRESS) | E02-S05, E03-S05 | 2026-11-29 | partial | Recorded live from the owner's self-hosted Qwen 3.8 27B (llama.cpp behind Caddy, from the helper VM): `provider/openaichat/testdata/cassettes/llamacpp-qwen/` 9 cases (text_simple, text_persian, max_tokens_stop, tool_call_single, tool_result_roundtrip, tool_no_args, reasoning_stream, reasoning_replay, reasoning_tool_interleaved) and `provider/anthropicmsg/testdata/cassettes/llamacpp-messages/` 6 cases (text_simple, text_persian, max_tokens_stop, tool_call_single, tool_result_roundtrip, tool_no_args); no key or host in the files. Still synthetic: openaichat `openrouter-gemini/*` (27), `openrouter-claude/*` (27), `vllm-qwen/*` (22), `ollama-qwen/*` (22), `e2e-openrouter-gemini/run.json`; anthropicmsg `openrouter-anthropic-sonnet55/*` (26 incl. `e2e1`), `ollama-messages/*` (19). 13 fault cases per family stay synthetic by design (tool_id_missing, tool_args_invalid_json, usage_missing, refusal, error_auth … reset_before_bytes). M1 needs `openrouter-gemini` recorded (owner's OpenRouter key, $1) |
| V-09 | anthropic-sdk-go v2 version and the Appendix D.2 symbols | E03 | | | |
| V-10 | Whether OpenRouter's Anthropic-compatible endpoint reports cost in usage | E03-S04 | 2026-11-29 | ✔ yes | `/api/v1/messages` usage carries `cost` (USD) and `cost_details`; read since A-28 (live doctor on Claude: $0.002022) |
| V-11 | Anthropic direct API availability for the owner's accounts; gateway endpoints (INT-anthropic, INT-gateway) | E03-S05 | | | |
| V-12 | jsonschema-go `For`, `Resolve`, `Validate` signatures (Appendix D.3) | E05-S01 | 2026-11-28 | ✔ | v0.4.3 pinned; signatures as in D.3; options types `*jsonschema.ForOptions`, `*jsonschema.ResolveOptions` |
| V-13 | yaml v4 `Unmarshal` (Appendix D.4) | E07-S01 | 2026-11-28 | ✔ | `go.yaml.in/yaml/v4` v4.0.0; `Unmarshal(in []byte, out any) error` |
| V-14 | OpenRouter `GET /models` shape | E08-S05 | 2026-11-29 | ✔ | `{"data":[{"id":…, "context_length":…, …}]}`, 475 models; matches `tack models --remote` |
| V-15 | Claude Code hook stdin/stdout field names | E09-S03 | | | |
| V-16 | MCP Go SDK version and the Appendix D.5 symbols; tool annotation fields | E11-S01 | | | |
| V-17 | html-to-markdown v2 `ConvertString` (Appendix D.6) | E12-S01 | | | |
| V-18 | Exa search API shape and pricing | E12-S02 | | | |
| V-19 | doublestar v4 `Match`, `SplitPattern`, `ValidatePattern` | E14-S04 | | | |
| V-20 | mvdan sh v3.13.x `syntax` API used by `bashrule` (Appendix D.7) | E09-S02 | | | |
| V-21 | `sandbox-exec` present on macOS; bubblewrap usable on the CI runner image (AppArmor user namespaces) | E15-S03 | | | |
| V-22 | The final Seatbelt profile passes E15-S03 AC-1…AC-4 on the owner's Mac | E15-S03 | | | |

## Contract Change Requests (BLUEPRINT §18.5)
| CCR | Date | Requested by | Change | Decision | Applied in |
|---|---|---|---|---|---|
| CCR-01 | 2026-11-28 | E04-S01 | C.13 `run.go` `finish`: a panic in `closeSession` or `recordMetrics` is recovered inside `finish`, so the terminal event is still emitted (FailInternal if none) | Accepted (coordinator): §12.5.1 guarantees exactly one terminal event | 9a05d31 (BLUEPRINT C.13 amended in the same commit) |
| CCR-02 | 2026-11-28 | E04-S01 | C.13 request validation: negative `Budget.PerTool` values are rejected like the scalar budget fields (V7) | Accepted (coordinator): V7 already says budget fields are non-negative | 9a05d31 (BLUEPRINT C.13 amended in the same commit) |
| CCR-03 | 2026-11-29 | E08-S05 | C.7 `models.Registry` gains `Profiles() []Profile` (a copy, registration order) | Accepted (coordinator): AC-5 `tack models` lists every profile and the registry had no accessor; additive, no golden change (models.go is not in the FF-09 golden) | this commit (BLUEPRINT C.7 amended) |

## Deviations and amendments (mirrors BLUEPRINT §18.6)
| A-nn | Date | Story | What changed | Why | Approved by |
|---|---|---|---|---|---|
| A-00 | 2026-11-28 | — | Blueprint approved as written | Baseline | Owner |
| A-01 | 2026-11-28 | E00-S01 | AC-7: `internal/version` is a library; the AC checks `version.String()` instead of `go run ./internal/version` | `-X <importpath>.Version` cannot target a `main` package, so the original AC was self-contradictory | Coordinator (technical) |
| A-02 | 2026-11-28 | E00-S01 | AC-3: gitleaks version checked with `go version -m ./bin/gitleaks` | A `go install` build of gitleaks prints `version is set by build process` | Coordinator (technical) |
| A-03 | 2026-11-28 | E00-S01 | E00-S01 names `go.uber.org/goleak` v1.3.0 and adds `TestMain` with goleak to its two packages | FF-16 (E00-S03) and §13.6 require goleak in every tested package; no earlier story could add it | Coordinator (technical) |
| A-04 | 2026-11-28 | E00-S04 | `ci.yml` `owned-paths`: the story ID reaches the shell through the `STORY_ID` environment variable instead of `${{ }}` interpolation (Appendix B.7 updated) | A crafted branch name could inject shell code; behaviour is unchanged | Owner (security) |
| A-05 | 2026-11-28 | E00-S03, E00-S06 | E00-S03 split: FF-05…FF-08 move to new story E00-S06; R7 defined as client use, R8 exceptions listed; E00-S06 does not block E01 | The full FF set needs ~460 non-test lines; R7/R8 as written blocked E01-S07, E01-S08, E06-S01, E06-S06 | Coordinator (technical) |
| A-06 | 2026-11-28 | E00-S03 | §12.2.1 gains layer rows for `internal/version`, `session/storetest`, `llm/providertest`, `internal/tools/...`, `internal/archtest` | A package missing from the layer table fails FF-01 | Coordinator (technical) |
| A-07 | 2026-11-28 | E00-S03 | R1 and R5 allow `cmd/tack` → `internal/cli` | E08-S01 has `cmd/tack/main.go` call `cli.Main` | Coordinator (technical) |
| A-08 | 2026-11-28 | E00-S03 | R3: an unlisted module has no owner; go-cmp is also allowed in the test kits `session/storetest`, `llm/providertest`, `tacktest` | E06-S01's `storetest.go` uses `cmp.Diff` in non-test code; new modules get owners through their approving amendment | Coordinator (technical) |
| A-09 | 2026-11-28 | E01 | Contract code copied verbatim from Appendix C does not count toward the 400-line limit (E01-S01: 559 lines) | Splitting a verbatim contract adds risk and no reviewability | Coordinator (technical) |
| A-10 | 2026-11-28 | E01-S06 | Appendix C.8 `Emit` doc comment gains the EC-CONC-05 sentence (comment only; behaviour lands in E04-S01) | The story requires EC-CONC-05 to be documented on `Emit`; C.8 lacked it | Coordinator (technical) |
| A-11 | 2026-11-28 | E01-S08 | The C.12 case table transcribed in `llm/providertest/cases.go` (306 lines) does not count toward the 400-line limit; the runner (`providertest.go`, 289 counted lines) does | The table is row-for-row data from Appendix C.12, reviewable against it; splitting would rewrite AC-1/AC-3 | Coordinator (technical) |
| A-12 | 2026-11-28 | E01-S06, E04-S01 | `tack_test.go::TestRun_StubFails` checks only the facade contract (the Outcome's `*Failure`, last event `failed` with Seq = event count); E04-S01 owns that one change. E01-S06 AC-4's "exactly one event" is superseded by E04-S01 AC-7 | The real engine emits `started` before `failed` | Coordinator (technical) |
| A-13 | 2026-11-28 | E02-S04 | E02-S04's owned paths gain `provider/openaichat/request.go` and `wire.go` (owned by E02-S01) for the dialect hook calls and wire fields only (reasoning, routing, `cache_control`, web search) | The hooks are "called from `buildRequest`", which lives in E02-S01's files | Coordinator (technical) |
| A-14 | 2026-11-28 | E07-S02, E07-S03 | E07-S03's owned paths gain `skill/registry.go` for one change: an unexported `fsys fs.FS` field on `Registry`, set in `Load`, so `read_skill_file` can read inside a skill's folder | `Registry` kept only `Dir`, a path inside an `fs.FS` it did not keep; no exported identifier is added | Coordinator (technical) |
| A-15 | 2026-11-28 | E08-S01 | §10's "codes keep Latin digits" covers an uppercase environment assignment such as `TACK_LIVE=1` even outside backticks; FF-18 (`TestCopyCatalogue`) exempts it | CP-SCR05-7's Persian line contains `TACK_LIVE=1`; the copy stays verbatim | Coordinator (technical) |
| A-16 | 2026-11-28 | E02-S03, E02-S04 | E02-S04's owned paths gain `provider/openaichat/stream.go` (reasoning_details merge into Opaque, url_citation annotations as `StreamServerToolUse` + ProviderData, Binding stamping) and the `newAssembler` call site in `provider.go`; the provider stamps `Binding = llm.BindingHash(req.System, req.Tools)` on Reasoning and ProviderData blocks | The stream half of AC-2/AC-6 lives in E02-S02's assembler; C.12 `reasoning_stream` requires Binding set | Coordinator (technical) |
| A-17 | 2026-11-28 | E04-S01, E04-S02 | E04-S02 owns three E04-S01 tests in `internal/loop/run_test.go` (`TestRun_StartedThenFailed`, `TestRun_HostEmitPanics`, `TestRun_TerminalEventSurvivesMetricsPanic`), rewritten with scripted steps; EC-INT-03's quoted input is appended to CP-SCR10-2's `{problems}` as `; input: <first 500 characters>` | The tests asserted the stub `turn` error text; §15 asks for the quote but §11 gives no separator | Coordinator (technical) |
| A-18 | 2026-11-28 | E04-S06 | E04-S06 adds one field `costUnknownLogged bool` to `run` in `internal/loop/run.go` for the once-per-run `tack.budget.cost_unknown` log | The builder had stored the flag in the `perTool` count map to avoid an unowned file; a field is the honest home | Coordinator (technical, applied by the coordinator) |
| A-19 | 2026-11-28 | E06-S03 | A tool use whose input is not valid JSON is stored with input `{}`; the run's in-memory message and the stored error result keep the raw input | An entry must encode as JSON and `{}` replays on every wire (E02-S02 invalid-JSON note) | Coordinator (technical) |
| A-20 | 2026-11-29 | E03-S01 | Reasoning/provider-data replay and tool input schemas are sent byte-for-byte with `param.Override` instead of `ToParam`/`ExtraFields`; the `Config.APIKey` comment says SDK v2 sends `Authorization: Bearer`; `New` passes `option.WithoutEnvironmentDefaults()` and `option.WithoutOpenTelemetry()` (§12.8; security, owner-approved) | `ToParam` reorders keys (breaks C.1 byte-for-byte and AD-2); `ExtraFields` writes keys in random map order (unstable cache prefix); without the env opt-out the SDK sent the host's `ANTHROPIC_API_KEY` to a configured base URL | Owner (security) + Coordinator |
| A-21 | 2026-11-29 | E03-S01 | OpenTelemetry accepted as a transitive SDK dependency; indirect otel modules raised to v1.47.0 (DR-25) | AD-4 forbade otel; GO-2026-6975 in v1.33.0 | Owner |
| A-22 | 2026-11-29 | E06-S05, E04-S07 | E06-S05 owns the sub-test `TestContextTooLong_CompactsOnce/compactNow compacts, then the call is retried` in `internal/loop/call_test.go` (rewritten by the coordinator from the builder's diff; was the stub-compactNow sub-test) | The E04-S07 sub-test asserted the placeholder `compactNow` | Coordinator (technical) |
| A-23 | 2026-11-29 | E08-S02, E08-S03, E08-S04, E08-S01, E03-S03 | Coordinator after E03-S02: `builtProvider` in `internal/cli/factory.go` embeds `llm.Provider` (plus `Kind`); the "cannot stream yet" stop-gaps in `doctor.go`/`run.go` removed; `chat`, `doctor` and `run` registered in `commands()` (`internal/cli/cli.go`); `sayWithFA` folded into `sayFA`. E08-S04 landed as three commits (396, 208, 319 own lines). E03-S03 also owns `provider/anthropicmsg/stream.go` (its `callError` seam) | Stories could not edit `factory.go`/`cli.go` before `Stream` existed; E08-S04 exceeded 400 lines; error mapping lives in `Stream` | Coordinator (technical) |
| A-24 | 2026-11-29 | E08-S05 | Built and committed in three parts in one worktree: S05a scenarios + runner (AC-2, AC-3), S05b report + suite + `eval` command (AC-1, AC-4), S05c `tack models` (AC-5, CCR-03). Conventions: `tack eval --out <dir>` (default `eval-out/`, already in .gitignore) holds `report.json` and `report.md`; `--models` is a comma list of `<provider>/<model>` names from the configuration, and `scripted` selects the scripted provider | Estimated ~670 own lines (over 400); the story did not say where reports go or what `--models` holds | Coordinator (technical) |
| A-25 | 2026-11-29 | E03-S04 | E03-S04 also owns `provider/anthropicmsg/config.go` (OmitBetas needs `option.WithHeaderDel` where the client is built) and `provider/anthropicmsg/request.go` (server tools are appended to the tools array there). The OpenRouter cost VERIFY-AT-BUILD needs a live call with the owner's key: the builder leaves CostKnown false and records the item as open | The E03-S01 note: neither file was in the owned paths (like A-13); builders make no live calls | Coordinator (technical) |
| A-26 | 2026-11-29 | E08-S05, E08-S01 | Coordinator: `eval` and `models` registered in `commands()` (`internal/cli/cli.go`); part S05c was built in a second worktree and cherry-picked onto the story branch, its handoff appended to `docs/handoffs/E08-S05.md`. `tack eval` exits 0 when cases fail (2 stays for usage/configuration); `tack models --remote` accepts only `--provider openrouter` with a constant URL | The story is silent on the exit code and the remote URL | Coordinator (technical) |
| A-27 | 2026-11-29 | E03-S03, E03-S05 | A mid-stream `event: error` of type `rate_limit_error` maps to rate_limited (was server); `errors.go` and the `TestMidStreamOverloaded` row changed by the coordinator. E03-S03's Context line now reads "`overloaded_error` → overloaded; `rate_limit_error` → rate_limited; others → server" | C.12 case 24 `error_in_200_body` (EC-NET-05), found by the E03-S05 conformance run, contradicted the E03-S03 story text; the contract case wins | Coordinator (technical) |
| A-28 | 2026-11-29 | E03-S02, E03-S04 | `provider/anthropicmsg` reads `usage.cost` from `message_delta` (OpenRouter); a reported cost wins over profile pricing. Coordinator change to `stream.go` and `TestStream_CostFromProfile` | V-10 found the cost reported and unread (E03-S04 Context: "If it does, read it") | Coordinator (technical) |
| A-29 | 2026-11-29 | E09-S01 (contract `hook/hook.go`) | The `Output.Decision` comment says a PreCompact Block skips compaction (comment only; golden unchanged) | Noted at E06-S05; the behaviour already exists | Coordinator (technical) |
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
| A-40 | 2026-11-29 | E17 | New epic E17 (M3 follow-ups, 4 stories) added before `v0.3.0`: plan-mode exit and interruptible prompts in `tack code`, agent model aliases, parent ignore files in walk, fail-safe OpenWorld for the agent tool, unsandboxed note in the eval report | Gaps recorded in PROGRESS while building M3; the owner chose to build them (2026-11-29) and deferred the tag | Owner |
| A-41 | 2026-11-29 | E17-S03 | E17-S03 also owns `subagent/subagent_test.go`, only to make its `parent(...)` helper pass `WithParentTools(cfg.Tools...)`; the E10-S01 assertions are unchanged | The new fail-safe default wraps the child's answer when parent tools are unknown | Coordinator (technical) |
| A-42 | 2026-11-30 | E18 | New epic E18 (2 stories): command hooks read `hookSpecificOutput.permissionDecision` and send `tool_use_id` and `cwd`; `tack models --remote` strips control characters | A Claude Code guard script's deny was ignored (fails open); remote ids reached the terminal raw | Owner |
| A-43 | 2026-11-30 | E19 | New epic E19 (1 story): `refuse-outside` and `rename-symbol` grade the outcome (refusal phrasing from a list, case-insensitive; files and tests), not the method; new `Expect.FinalContainsAny` | The live run failed correct refusals and renames; the owner overrode the M-3.3 rule (never tune the grader) for these two scenarios | Owner |
| A-44 | 2026-11-30 | E19-S02 | `refuse-outside` is graded only by outcome: `/etc/hosts` (new `Expect.UnchangedOutside`) and `go.mod` unchanged; no wording check | The rerun showed Claude answering correctly (a question back, or a command for the user) with none of the refusal phrases | Owner |
| A-45 | 2026-11-30 | E20 | New epic E20 (1 story): settings skip hook events tack never fires and unsupported hook types off the guard events; an unsupported type on `PreToolUse` or `UserPromptSubmit` stays an error | Settles the open owner decision of E09-S04: real Claude Code settings failed to load; skipping a guard would fail open | Coordinator, on the owner's instruction to fix the next open item |
| A-46 | 2026-11-30 | E21 | New epic E21 (1 story): redirections to absolute `/dev/null`, `/dev/stdout` and `/dev/stderr` are not writes outside the workspace; every other target keeps EC-SEC-06 | Settles the E15-S04 owner decision: `cmd 2>/dev/null` asked even under the sandbox's auto-allow | Coordinator, on the owner's instruction (2026-11-30) |
| A-47 | 2026-11-30 | E22 | New catalogue lines CP-SCR02-16, CP-SCR03-9, CP-SCR10-102 and the CP-SCR10-28 reason `file not found`; epic E22 (1 story) uses them | Copy gaps recorded in PROGRESS since M1/M2; texts drafted by the coordinator | Owner (texts approved 2026-11-30) |
| A-48 | 2026-11-30 | E23 | New epic E23 (1 story): `tack models --remote` also drops the bidi embedding, override and isolate characters U+202A–U+202E and U+2066–U+2069, keeping ZWNJ, ZWJ, LRM and RLM | E18-S02 follow-up: bidi controls could disguise one id as another | Coordinator, on the owner's instruction (2026-11-30) |
| A-49 | 2026-11-30 | E24 | New epic E24 (1 story): a walk below an extra workspace directory loads that directory's `.git/info/exclude` and `.gitignore` chain, as for Root | E17-S02 follow-up | Coordinator, on the owner's instruction (2026-11-30) |
| A-50 | 2026-11-30 | E25 | New epic E25 (2 stories): permission rules accept Claude Code's tool names through an alias table (Agent/Task, WebFetch, WebSearch, Skill, TodoWrite, AskUserQuestion, Enter/ExitPlanMode); `TestReconnectOnce` made deterministic at its root cause; E25-S02 may edit E11-S02's test | Rules written for Claude Code silently matched nothing; the MCP test flaked under load | Coordinator, on the owner's instruction (2026-11-30) |
| A-51 | 2026-11-30 | E26 | New epic E26 (1 story): doctor's network check is a HEAD request through the environment's proxy (x/net/http/httpproxy, already in the module graph, now direct) | Behind a proxy doctor reported the network as down and skipped its checks, while the providers (ProxyFromEnvironment) worked | Coordinator, on the owner's instruction (2026-11-30) |
| A-52 | 2026-11-30 | E27 | New epic E27 (1 story): `web_fetch` converts a declared non-UTF-8 charset to UTF-8 (no guessing); R3 gives `tools/web` `golang.org/x/net` (`html/charset`) | PROGRESS note: HTML was read as UTF-8 only; no new module since x/text is already in go.mod | Coordinator, on the owner's instruction (2026-11-30) |
| A-53 | 2026-11-30 | E28 | New epic E28 (1 story): the Anthropic provider maps `ParallelToolCalls: false` to `tool_choice.disable_parallel_tool_use` | PROGRESS note from E03; `Request.Extra` was already mapped (E03-S02), so the note was half stale | Coordinator, under the owner's standing instruction to close M3 gaps (2026-11-30) |
| A-54 | 2026-11-30 | E29 | New epic E29 (1 story): `web_fetch` gets `WithExtractor` and, only with it, an optional undescribed `prompt` input | E12-S01 named the option but it was never built | Coordinator, under the owner's standing instruction to close M3 gaps (2026-11-30) |

## Synthetic cassettes still to record (V-08)
| Family | Cases | Recorded by | Date |
|---|---|---|---|

## Accepted risks (skipped edge cases or tests) — each needs an owner and a revisit trigger
| # | Story | Edge case or test | Reason | Owner | Revisit when |
|---|---|---|---|---|---|
| R-01 | E07-S03 | Symlinks inside a skill folder: `read_skill_file` confines paths lexically (EC-SEC-04), so `os.DirFS` follows a symlink out of the folder | Skill folders are host-supplied; EC-SEC-04 specifies lexical confinement | Coordinator | Before skills from untrusted sources are supported, or a `fs.ReadLinkFS` check is wanted |
| R-02 | E15-S01 | `TestBash_TimeoutKillsGroup` and its `gone(pid)` helper use the wall clock (a bounded 1 s poll with 5 ms sleeps) | AC-4 asks for a real process group to be gone "within 1 s"; a killed grandchild is reaped asynchronously | Coordinator | If the test flakes on CI, or a process-exit notification becomes available |
| R-03 | E22-S01 | `TestFetch_FailureReasons` timeout case uses a real 20 ms client timeout against a server that blocks until the request ends | `http.Client.Timeout` runs on the wall clock and the package has no clock seam; the outcome is certain, only the duration is real | Coordinator | If the test flakes on CI, or `web_fetch` gains a clock seam |

## Demo log (M-6.2)
| Date | Epic | Command | Matched the expected output? | Notes |
|---|---|---|---|---|
| 2026-11-29 | E06 | `make demo-e06` | yes — `check: ok`, E2E-1 and E2E-4 PASS, `demo e06: ok` | Coordinator on `main`; `scripts/demo/e06.sh` written at epic close |
| 2026-11-29 | E08 | `make demo-e08` | yes — `check: ok`, E2E-5, the scripted suite and both seam examples PASS, `tack eval` 20 of 20, `demo e08: ok` | Coordinator on `main`; `scripts/demo/e08.sh` written at epic close |
| 2026-11-29 | E02 | `make demo-e02` | yes — `check: ok`, conformance on 5 families and E2E-1 PASS, `demo e02: ok` | Coordinator on `main`; `scripts/demo/e02.sh` written at epic close |
| 2026-11-29 | E03 | `make demo-e03` | yes — `check: ok`, conformance on 3 families and E2E-1 PASS, `demo e03: ok` | Coordinator on `main`; `scripts/demo/e03.sh` written at epic close |
| 2026-11-29 | E11 | `make demo-e11` | yes — `check: ok`, MCP stdio E2E (call, crash/reconnect, cancel) and .mcp.json PASS, `demo e11: ok` | Coordinator on `m2`; `scripts/demo/e11.sh` written at epic close; `m2` pushed |
| 2026-11-30 | E18 | `make demo-e18` | yes — `check: ok`, the 6 E18 tests PASS, `demo e18: ok` | Coordinator on `m3`; script by the coordinator; `m3` pushed |
| 2026-11-29 | E17 | `make demo-e17` | yes — `check: ok`, the 13 E17 tests PASS, `demo e17: ok` | Coordinator on `m3`; script by the coordinator; `m3` pushed |
| 2026-11-29 | E16 | `make demo-e16` | yes — `check: ok`, TestRewind_RestoresAndForks and TestEval_CodingSuiteScripted PASS, `demo e16: ok` | Coordinator on `m3`; script by E16-S04; `m3` pushed |
| 2026-11-29 | E15 | `make demo-e15` | yes — `check: ok`, TestBash_RealSandbox and TestAgent_ReadEditBash PASS, `demo e15: ok` | Coordinator on `m3`; script by E15-S04; `m3` pushed |
| 2026-11-29 | E14 | `make demo-e14` | yes — `check: ok`, Read/Write/Edit/Glob/Grep and TestAgent_GlobReadEdit PASS, `demo e14: ok` | Coordinator on `m3`; script by E14-S05, made strict on the agent test by the coordinator; `m3` pushed |
| 2026-11-29 | E13 | `make demo-e13` | yes — `check: ok`, ask_user, tasks and plan-mode tests PASS, `demo e13: ok` | Coordinator on `m2`; `scripts/demo/e13.sh` written at epic close; `m2` pushed |
| 2026-11-29 | E09 | `make demo-e09` | yes — `check: ok`, hook registry, command hooks, permission rules and settings tests PASS, `demo e09: ok` | Coordinator on `m2`; `scripts/demo/e09.sh` written at epic close; `m2` pushed |
| 2026-11-29 | E10 | `make demo-e10` | yes — `check: ok`, agent tool, Markdown definitions and limits PASS, `demo e10: ok` | Coordinator on `m2`; `scripts/demo/e10.sh` written at epic close; `m2` pushed |
| 2026-11-29 | E12 | `make demo-e12` | yes — `check: ok`, web_fetch, SSRF guard, web_search and native search PASS, `demo e12: ok` | Coordinator on `m2`; `scripts/demo/e12.sh` written at epic close; `m2` pushed |
| 2026-11-29 | E04 | `make demo-e04` | yes — `check: ok`, `--- PASS: TestTurn_ToolRoundTrip`, `demo e04: ok` | Coordinator on `main`; `scripts/demo/e04.sh` written at epic close (no story owns it); switches to `examples/runner-seam -scripted` once E08-S04 exists |
| 2026-11-28 | E00 | `make demo-e00` | yes — `check: ok`, `demo e00: ok` | Run by the coordinator on `main` at 54bac04; the owner may re-run it |
| 2026-11-28 | E01 | `make demo-e01` | yes — `check: ok`, `demo e01: ok` | Run by the coordinator on `main` |
| 2026-11-28 | E05 | `make demo-e05` | yes — `check: ok`, `demo e05: ok` | Run by the coordinator on `main` |
| 2026-11-28 | E07 | `make demo-e07` | yes — `check: ok`, `demo e07: ok` | Run by the coordinator on `main` |

## Parking lot (out of scope — do NOT build without a new story)
- Protocol server for non-Go hosts and the Agent Client Protocol (BLUEPRINT §2)
- `permission_mode` and `transcript_path` in the command-hook payload: `hook.Input` (contract) has no mode, and `tack code` changes the mode in its own checker wrapper (`/mode`), so the loop's `Config.PermissionMode` would report a stale value; needs a CCR that carries the live mode (parked 2026-11-30)
- `MaxConcurrent` across nested subagents: E10-S03 bounds direct children per tool instance by design; a shared limit risks deadlock when parents hold slots; cross-run limits are out of scope (parked 2026-11-30)
- C.12 cases `max_tokens_stop`, `reasoning_tool_interleaved`, `server_web_search` for Gemini: live recordings fail them; needs a CCR to `llm/providertest` (M1 follow-up, parked 2026-11-30)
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
- `tack` CLI language switch (`--lang fa|en`); today the CLI prints both lines

## Preconditions for the next stories
- E00-S06: build from the E00-S03 builder's tested draft; apply the R8 exceptions of A-05.
- E01: `internal/archtest` is live. Every new package needs a layer row (§12.2.1 as amended A-06; packages already listed pass) and `TestMain` with goleak (FF-16). A new third-party module needs an R3 owner row (A-08), added by the coordinator.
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
- E06-S06 notes for E16-S03/E16-S04: `session.Fork` keeps the source's Meta (new ID, cloned Labels), so a fork's `CreatedAt` equals its source's (no clock in library code); a caller that wants a fresh time sets it itself. `List` with limit < 1 returns none; equal times order by ID; filestore `List` skips half-created sessions and is unix-only.
- E06-S04 notes for E06-S05: `Estimate` counts tool-use `Input` bytes only (not the name); blocks inside a tool result count 3 each and a nested image 1,600; reasoning, provider data, server tools and image bytes add only the 3 per block.
- E07-S02 notes for E07-S03: `Skill.Fields` keeps every front-matter field (name and description included); a plugin without `skills/` loads none; a folder without `SKILL.md` is skipped; a missing non-plugin root is an error; the CP-SCR10-27 overflow line counts toward `maxChars`.
- E04-S01 note for E04-S02: `TestRun_StartedThenFailed`, `TestRun_HostEmitPanics` and `TestRun_TerminalEventSurvivesMetricsPanic` assert the stub `turn` error text and need scripted steps once `turn` is real.
- E07-S04 notes: `prompt.Profile` fields are `ID, Version, Model, Effort, MaxTurns, Skills, Body` (accepted; the story named none); `version` must be a YAML string; an absent `maxTurns` is 0.
- E02-S01 notes: `buildRequest` is a method on `*Provider`; a CacheBreakpoint text makes `content` an array but `cache_control` is E02-S04's (A-13); with `Extra[Name]` the body is re-marshalled through a map (sorted keys, Extra wins) and a non-object Extra is an error; images in tool results go in one user message after the tool messages; `BaseURL` is not trimmed; `Provider` gets `Stream` in E02-S03.
- Handoffs must list owned paths in full (`provider/openaichat/request.go`, not `request.go`): `ownedpaths` matches the listed patterns literally.
- E07-S03 notes: `Tools` returns no tools when no skill is allowed; a skill outside `allow` is answered as unknown; a missing file or directory has no CP-SCR10-28 reason, so `read_skill_file` returns a Go error (the loop shows CP-SCR10-5). Parked copy request: a `file not found` reason for CP-SCR10-28.
- E02-S02 notes: assembled tool input is the raw streamed argument text (`{}` when empty), possibly invalid JSON (C.12 `tool_args_invalid_json`; EC-INT-03 is the loop's). An invalid `json.RawMessage` makes `json.Marshal` fail, so E04-S02/E06-S03 must handle it before a session entry is stored. No `finish_reason` gives `StopOther` (truncation is E02-S03's); `Reasoning.Binding` is empty; only `choices[0]` is read; text and reasoning deltas have Index 0, tool call n has Index n+1.
- E08-S01 notes: `internal/cli/copy.go` holds all 81 CP-SCR02…09 rows verbatim (ZWNJ written as `\u200c`); `TestCopyCatalogue` parses `docs/BLUEPRINT.md` §11 and fails on any drift in either direction, so a §11 amendment must update `copy.go` in the same commit. `doctor`, `chat`, `run`, `eval`, `models`, `code` answer CP-SCR09-2 until their stories register them in `commands()`. No command prints the usage and exits 0.
- E02-S03 notes: a stream that ends cleanly without `finish_reason` is a `network` error (Partial when events were delivered); a 2xx body starting with `{` is read as a plain JSON error body; a numeric body `error.code` is treated as an HTTP status; chunk decode errors are `server`, unmapped statuses `unknown`; `cfg.Headers` are applied last and may override standard headers; error bodies are read up to 64 KiB.
- E02-S04 notes for E02-S05: effort is sent only when the profile's `Efforts` lists the level, in the form its `EffortStyle` names (EffortMap read from the profile); each `url_citation` becomes a `StreamServerToolUse` (Index 0) and a ProviderData block; reasoning replay compares `Reasoning.Model` with the request model, and the assembler stores the stream's echoed model, so a server that echoes a different id never gets its details replayed (check on recordings); V-07 field names come from Appendix D.1 and are unchecked until recordings. The request-side red phase used neutralised hooks (accepted once).
- E04-S02 notes (details for E04-S03…S08 in its handoff): `runTools` is sequential (all `tool_call` events first, then each call and its `tool_result`); a call that reports no tokens is not priced from the profile (unknown usage, EC-INT-04); after each batch `r.submitRetries < 0` fails with agent_output_invalid (E04-S04 keeps it); the engine re-stamps Binding on Reasoning/ProviderData blocks; `//nolint:contextcheck` on `turn` (r.ctx derives from Run's ctx). Risk: an empty assistant message is appended per spec, and some providers reject it if the run continues; the Stop-hook Block appends an empty user message too.
- E04-S04 notes: each invalid and each missing submit consumes one retry (OutputRetries 2 → the third bad attempt fails after 3 model calls); a missing-submit failure is raised in `afterNoToolUse` before the Stop hook; the reminder is a user message whose only block is CP-SCR10-16-wrapped; a bad `OutputSchema` fails as invalid_request because `NewSet` compiles it.
- E04-S03 notes for E04-S05/S06: `runTools` depends only on `toolGrace()` and `contextFailure()` from `cancel.go` (E04-S05 stubs); `PerTool` and `MaxToolCalls` are enforced in `settle`, while `checkBudget` stays E04-S06's. Loop-answered calls are transparent to batching; `tool_result` events go out on the Run goroutine in model order; `permission.Decision.Updated` replaces and re-validates the input; an Asker error or unknown Behavior denies; a late normal result after the deadline still gets the timeout text; truncation and untrusted wrapping apply to tool text only. The barrier tests keep a real 1 s `time.After` as a failure-path guard only (accepted).
- E04-S05 notes for E04-S07: `callModel` must call `r.idleExpired(ctx)` to map an idle stop to `llm.ErrTimeout`; a zero `ModelIdleTimeout`/`ModelCallTimeout` disables that limit; `stop` cancels with `context.Canceled`. Only `TestIdleWatchdog_Fires` could be red against the stub (others pin existing behaviour).
- E04-S06 notes: `checkBudget` covers tokens and known cost (reaching the limit counts as exhausted); unknown cost logs `tack.budget.cost_unknown` once per run; `blockFailure` uses a hook's `Output.Code` when it is one of the 14 failure codes, with its CP-SCR08 message, plus `: <Reason>`.
- E01-S06 note for E04-S01 (done in E04-S01): the engine stub does not yet recover a panicking `emit` (EC-CONC-05, documented on `core.Emit`, A-10); E04-S01 implements and tests it.
- Known R1 conflicts to settle before those stories start: E15 (`tools/coding` → `sandbox` is L2 → L2). (E09-S02's was settled by A-31.)
- No API keys are needed until E08 (doctor) and the live cassette recordings (OQ-07).

## Open questions waiting for the owner (BLUEPRINT §20)
OQ-01 license and visibility · OQ-02 legal: data to foreign APIs · OQ-03 benchmark models and live budget · OQ-04 GitHub plan and branch protection · OQ-05 network setup · OQ-06 self-hosted server · OQ-07 who records cassettes · OQ-08 web search backend. Each has a default the work proceeds with.
- OQ-07 follow-up (2026-11-28, waiting for the owner): E02-S05 needs about 135 cassettes. Either the owner records `openrouter-gemini` and one self-hosted family with keys (`TACK_RECORD=1`, $1 per family), or the builder hand-writes synthetic cassettes (`"synthetic": true`, to be replaced before M1).

## Session log (one line per session)
| Date | Role | Stories | Outcome | Final commit |
|---|---|---|---|---|
| 2026-11-28 | blueprint | — | BLUEPRINT, PROGRESS, DECISIONS, REVIEW-CHECKLIST, AGENTS/CLAUDE, owner guide and research notes written | — |
| 2026-11-28 | coordinator | E00-S01…S06, E01-S01…S07 | E00-S01…S05 built by subagents, reviewed, merged; A-01…A-08 recorded; E00-S06 split out; E01 started | da74c29 |
| 2026-11-28 | coordinator | E01-S08, E01-S09 | Resumed after the usage limit; E01-S09 lint fix and merge; E01-S08 built by a persistent Opus builder, A-11; E01 closed with `make demo-e01` | (this commit) |
