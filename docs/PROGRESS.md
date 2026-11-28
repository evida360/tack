# PROGRESS — tack

> State file, not a diary. Every session reads it first. Only the coordinator edits it (BLUEPRINT §18.1); builders put what it needs into their handoff file.
> What to build: `docs/BLUEPRINT.md`. Why: `docs/DECISIONS.md`. Status values: NOT STARTED · READY · IN PROGRESS · BLOCKED · DONE (merged into `main`).

## Current position
- Milestone: none reached. Next: M1 (v0.1.0) after E08.
- READY now: **E00-S02**, **E00-S03**, **E00-S05** (parallel, non-overlapping owned paths).
- Running: E00-S02, E00-S03, E00-S05 (coordinator-managed builder subagents, one worktree each).
- Last green `make check` on `main`: 2026-11-28 at `feat(tools): add repo skeleton, Makefile and coverfloor [E00-S01]`.
- Blockers: none. V-01 resolved: system go1.25.4 with `GOTOOLCHAIN=auto` downloads go1.26.11 from the `toolchain` line.
- Process note: no `gh` CLI on the owner's machine; the coordinator merges stories locally (fast-forward of a single squashed commit onto `main`) and pushes `main` after the owner's approval. The owner allowed the coordinator to commit at its discretion (2026-11-28); every push is still approved separately.

## Epic status
| Epic | Title | Milestone | Status | Demo (`make demo-eNN`) | Notes |
|---|---|---|---|---|---|
| E00 | Foundation | — | IN PROGRESS | — | |
| E01 | Contracts and test kit | — | NOT STARTED | — | |
| E02 | OpenAI-compatible provider | M1 | NOT STARTED | — | |
| E03 | Anthropic Messages provider | M1 | NOT STARTED | — | |
| E04 | Agent loop | M1 | NOT STARTED | — | |
| E05 | Tools and schema | M1 | NOT STARTED | — | |
| E06 | Sessions and context | M1 | NOT STARTED | — | |
| E07 | Skills and prompt profiles | M1 | NOT STARTED | — | |
| E08 | CLI, doctor, eval and examples | M1 | NOT STARTED | — | |
| E09 | Hooks and permissions | M2 | NOT STARTED | — | |
| E10 | Subagents | M2 | NOT STARTED | — | |
| E11 | MCP client | M2 | NOT STARTED | — | |
| E12 | Web tools | M2 | NOT STARTED | — | |
| E13 | Interaction tools | M2 | NOT STARTED | — | |
| E14 | Coding workspace tools | M3 | NOT STARTED | — | |
| E15 | Shell and sandbox | M3 | NOT STARTED | — | |
| E16 | Checkpoints, instructions and `tack code` | M3 | NOT STARTED | — | |

## Story status
One row per story, in BLUEPRINT order. Evidence lines (one per AC, copied from the handoff) go under the epic heading below when a story is DONE.

| Story | Title | Builder | Depends on | Status | Handoff |
|---|---|---|---|---|---|
| E00-S01 | Repository skeleton, Makefile and coverage floor tool | medium | none | DONE | docs/handoffs/E00-S01.md |
| E00-S02 | Lint configuration and forbidden-call rules | medium | E00-S01 | IN PROGRESS | — |
| E00-S03 | Fitness-function harness | strong | E00-S01 | IN PROGRESS | — |
| E00-S04 | CI workflows | medium | E00-S02, E00-S05 | NOT STARTED | — |
| E00-S05 | Owned-paths checker and handoff template | medium | E00-S01 | IN PROGRESS | — |
| E01-S01 | Package `llm` | medium | E00 | NOT STARTED | — |
| E01-S02 | Package `tool` (contract) | medium | E01-S01 | NOT STARTED | — |
| E01-S03 | Package `session` (contract) | medium | E01-S01 | NOT STARTED | — |
| E01-S04 | Packages `hook`, `permission`, `observe` (contracts) | medium | E01-S01, E01-S02 | NOT STARTED | — |
| E01-S05 | Package `models` and seed profiles | medium | E01-S01 | NOT STARTED | — |
| E01-S06 | `core` types, the `tack` facade, clock/ids and `tacktest` | strong | E01-S02, E01-S03, E01-S04, E01-S05 | NOT STARTED | — |
| E01-S07 | `internal/cassette`: HTTP record and replay | medium | E00 | NOT STARTED | — |
| E01-S08 | `llm/providertest`: provider conformance suite | strong | E01-S06, E01-S07 | NOT STARTED | — |
| E01-S09 | Contracts golden (FF-09) | medium | E01-S06, E00-S03 | NOT STARTED | — |
| E02-S01 | Config and request mapping | medium | E01 | NOT STARTED | — |
| E02-S02 | SSE parser and stream assembly | medium | E01 | NOT STARTED | — |
| E02-S03 | HTTP transport and error classification | medium | E02-S01, E02-S02 | NOT STARTED | — |
| E02-S04 | OpenRouter and self-hosted dialects | medium | E02-S03 | NOT STARTED | — |
| E02-S05 | Conformance cassettes and suite run | medium | E02-S04, E01-S08 | NOT STARTED | — |
| E03-S01 | Client construction and request mapping | strong | E01 | NOT STARTED | — |
| E03-S02 | Streaming and response assembly | strong | E03-S01 | NOT STARTED | — |
| E03-S03 | Errors, refusals and pause_turn | medium | E03-S02 | NOT STARTED | — |
| E03-S04 | Endpoint variants and server tools | medium | E03-S03 | NOT STARTED | — |
| E03-S05 | Conformance cassettes and suite run | medium | E03-S04, E01-S08 | NOT STARTED | — |
| E04-S01 | Engine skeleton, validation and the event emitter | strong | E01 | NOT STARTED | — |
| E04-S02 | The turn: model call, tool round trips and stop reasons | strong | E04-S01, E05-S03 | NOT STARTED | — |
| E04-S03 | Tool execution: parallel batches, limits, permissions, safety | medium | E04-S02 | NOT STARTED | — |
| E04-S04 | Structured output via the submit tool | medium | E04-S02, E05-S01 | NOT STARTED | — |
| E04-S05 | Cancellation, deadlines and the idle watchdog | medium | E04-S02 | NOT STARTED | — |
| E04-S06 | Budgets and model-call hooks | medium | E04-S02 | NOT STARTED | — |
| E04-S07 | Model calls: retries, backoff, fallbacks and error mapping | strong | E04-S02 | NOT STARTED | — |
| E04-S08 | Replay, reminders, cache marks, invariants and load | strong | E04-S03, E04-S04, E04-S05, E04-S06, E04-S07 | NOT STARTED | — |
| E05-S01 | Package `schema` | medium | E01 | NOT STARTED | — |
| E05-S02 | Typed tools: `tool.New[In]` | medium | E05-S01 | NOT STARTED | — |
| E05-S03 | Tool sets | medium | E05-S02 | NOT STARTED | — |
| E05-S04 | Result helpers and examples | medium | E05-S03 | NOT STARTED | — |
| E06-S01 | Memory store and the store conformance suite | medium | E01 | NOT STARTED | — |
| E06-S02 | File store | medium | E06-S01 | NOT STARTED | — |
| E06-S03 | Sessions in the loop | strong | E04-S02, E06-S01, E06-S02 | NOT STARTED | — |
| E06-S04 | Token estimation | medium | E01 | NOT STARTED | — |
| E06-S05 | Compaction | strong | E06-S03, E06-S04 | NOT STARTED | — |
| E06-S06 | Fork and list sessions | medium | E06-S02 | NOT STARTED | — |
| E07-S01 | Front matter parser | medium | E01 | NOT STARTED | — |
| E07-S02 | Skill registry | medium | E07-S01 | NOT STARTED | — |
| E07-S03 | Skill tools | medium | E07-S02, E05-S02 | NOT STARTED | — |
| E07-S04 | Prompt profiles and strict templates | medium | E07-S01 | NOT STARTED | — |
| E08-S01 | CLI skeleton, copy catalogue, Persian numbers | medium | E01 | NOT STARTED | — |
| E08-S02 | Configuration and provider factory | medium | E08-S01, E02-S01, E03-S01 | NOT STARTED | — |
| E08-S03 | `tack doctor` | medium | E08-S02, E04-S02 | NOT STARTED | — |
| E08-S04 | `tack chat`, `tack run` and host-integration examples | medium | E08-S02, E04-S08, E06-S03 | NOT STARTED | — |
| E08-S05 | `tack eval`, the v1 suite and `tack models` | medium | E08-S04 | NOT STARTED | — |
| E09-S01 | Hook registry | medium | M1 | NOT STARTED | — |
| E09-S02 | Permission rules and modes | strong | E09-S01 | NOT STARTED | — |
| E09-S03 | Command hooks (Claude-Code-compatible) | medium | E09-S01 | NOT STARTED | — |
| E09-S04 | Settings files for the CLI | medium | E09-S02, E09-S03 | NOT STARTED | — |
| E10-S01 | Agent tool and spawning | strong | M1 | NOT STARTED | — |
| E10-S02 | Subagent definitions from Markdown | medium | E10-S01, E07-S01 | NOT STARTED | — |
| E10-S03 | Parallel subagents and limits | medium | E10-S01 | NOT STARTED | — |
| E11-S01 | MCP servers as tools | medium | M1 | NOT STARTED | — |
| E11-S02 | `.mcp.json` and the server manager | medium | E11-S01 | NOT STARTED | — |
| E11-S03 | MCP end-to-end with a stdio test server | medium | E11-S02 | NOT STARTED | — |
| E12-S01 | WebFetch with an SSRF guard | strong | M1 | NOT STARTED | — |
| E12-S02 | WebSearch with pluggable backends | medium | M1 | NOT STARTED | — |
| E12-S03 | Provider-native web search | medium | E12-S01, E02-S04, E03-S04 | NOT STARTED | — |
| E13-S01 | Ask the user | medium | M1 | NOT STARTED | — |
| E13-S02 | Plan mode | medium | E09-S02 | NOT STARTED | — |
| E13-S03 | Task list | medium | M1 | NOT STARTED | — |
| E14-S01 | Workspace confinement and the coding pack skeleton | strong | M2 | NOT STARTED | — |
| E14-S02 | Read tool | medium | E14-S01 | NOT STARTED | — |
| E14-S03 | Write and Edit | medium | E14-S02 | NOT STARTED | — |
| E14-S04 | Ignore-aware walker and Glob | medium | E14-S01 | NOT STARTED | — |
| E14-S05 | Grep | medium | E14-S04 | NOT STARTED | — |
| E15-S01 | Bash tool (foreground) | strong | E14-S01 | NOT STARTED | — |
| E15-S02 | Background shells | strong | E15-S01 | NOT STARTED | — |
| E15-S03 | OS sandbox | strong | E15-S01 | NOT STARTED | — |
| E15-S04 | The coding pack and shell permission refinements | strong | E14-S03, E14-S05, E15-S02 | NOT STARTED | — |
| E16-S01 | File checkpoints | medium | E14-S03 | NOT STARTED | — |
| E16-S02 | Project instructions | medium | M2 | NOT STARTED | — |
| E16-S03 | `tack code`: wiring, system prompt and streaming | strong | E16-S01, E16-S02, E15-S04, E13 (M2) | NOT STARTED | — |
| E16-S04 | `tack code`: permission prompts, slash commands, rewind and compaction | strong | E16-S03 | NOT STARTED | — |
| E16-S05 | Coding benchmark and the M3 release | medium | E16-S04, E08-S05 | NOT STARTED | — |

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

## VERIFY-AT-BUILD results (BLUEPRINT §18.9)
| # | Item | First needed by | Checked (date) | Result | Notes |
|---|---|---|---|---|---|
| V-01 | Go ≥ 1.26.11 installed locally (the owner's Mac had go1.25.4 on 2026-11-28, A-10) | E00-S01 | 2026-11-28 | ✔ | System go1.25.4 + `GOTOOLCHAIN=auto` downloads and runs go1.26.11; nothing in the Makefile depends on the system Go |
| V-02 | golangci-lint v2.15.0, govulncheck v1.10.0, gitleaks v8.30.1 install commands | E00-S01 | 2026-11-28 | ✔ | All three install; the gitleaks `go install` build is unstamped, so its version is read with `go version -m` (A-02) |
| V-03 | gremlins maintained and installable | E00-S04 (nightly) | | | |
| V-04 | `actions/setup-go@v7`, `golangci/golangci-lint-action@v9` current; Free-plan minutes for the org (A-8) | E00-S04 | | | |
| V-05 | GitHub, proxy.golang.org and OpenRouter reachable from the owner's network; `GOPROXY` fallback works (EC-IR-01) | E00-S01 | 2026-11-28 | ✔ | GitHub, proxy.golang.org, goproxy.io and openrouter.ai reachable without VPN; the VPN case was not tested |
| V-06 | `go-cmp` latest tag | E01 | | | |
| V-07 | OpenRouter field names: `reasoning`, `reasoning_details`, `usage.cost`, `cache_control`, error bodies | E02 | | | |
| V-08 | Synthetic cassettes replaced by recorded ones (each listed in PROGRESS) | E02-S05, E03-S05 | | | |
| V-09 | anthropic-sdk-go v2 version and the Appendix D.2 symbols | E03 | | | |
| V-10 | Whether OpenRouter's Anthropic-compatible endpoint reports cost in usage | E03-S04 | | | |
| V-11 | Anthropic direct API availability for the owner's accounts; gateway endpoints (INT-anthropic, INT-gateway) | E03-S05 | | | |
| V-12 | jsonschema-go `For`, `Resolve`, `Validate` signatures (Appendix D.3) | E05-S01 | | | |
| V-13 | yaml v4 `Unmarshal` (Appendix D.4) | E07-S01 | | | |
| V-14 | OpenRouter `GET /models` shape | E08-S05 | | | |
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

## Deviations and amendments (mirrors BLUEPRINT §18.6)
| A-nn | Date | Story | What changed | Why | Approved by |
|---|---|---|---|---|---|
| A-00 | 2026-11-28 | — | Blueprint approved as written | Baseline | Owner |
| A-01 | 2026-11-28 | E00-S01 | AC-7: `internal/version` is a library; the AC checks `version.String()` instead of `go run ./internal/version` | `-X <importpath>.Version` cannot target a `main` package, so the original AC was self-contradictory | Coordinator (technical) |
| A-02 | 2026-11-28 | E00-S01 | AC-3: gitleaks version checked with `go version -m ./bin/gitleaks` | A `go install` build of gitleaks prints `version is set by build process` | Coordinator (technical) |
| A-03 | 2026-11-28 | E00-S01 | E00-S01 names `go.uber.org/goleak` v1.3.0 and adds `TestMain` with goleak to its two packages | FF-16 (E00-S03) and §13.6 require goleak in every tested package; no earlier story could add it | Coordinator (technical) |
| A-04 | 2026-11-28 | E00-S04 | `ci.yml` `owned-paths`: the story ID reaches the shell through the `STORY_ID` environment variable instead of `${{ }}` interpolation (Appendix B.7 updated) | A crafted branch name could inject shell code; behaviour is unchanged | Owner (security) |

## Synthetic cassettes still to record (V-08)
| Family | Cases | Recorded by | Date |
|---|---|---|---|

## Accepted risks (skipped edge cases or tests) — each needs an owner and a revisit trigger
| # | Story | Edge case or test | Reason | Owner | Revisit when |
|---|---|---|---|---|---|

## Demo log (M-6.2)
| Date | Epic | Command | Matched the expected output? | Notes |
|---|---|---|---|---|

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
- `tack` CLI language switch (`--lang fa|en`); today the CLI prints both lines

## Preconditions for the next stories (E00-S02, E00-S03, E00-S05)
- E00-S01 is merged: `make check` exists; `make tools` takes about 2 minutes in a fresh worktree.
- E00-S01 put `//nolint` directives with reasons on `internal/version.Version` (gochecknoglobals) and on `os.ReadFile` in coverfloor (gosec); E00-S02's config must keep them valid or report them.
- goleak v1.3.0 is already in `go.mod` (A-03); both existing test packages have `TestMain` with `goleak.VerifyTestMain`.
- No API keys are needed until E08 (doctor) and the live cassette recordings (OQ-07).

## Open questions waiting for the owner (BLUEPRINT §20)
OQ-01 license and visibility · OQ-02 legal: data to foreign APIs · OQ-03 benchmark models and live budget · OQ-04 GitHub plan and branch protection · OQ-05 network setup · OQ-06 self-hosted server · OQ-07 who records cassettes · OQ-08 web search backend. Each has a default the work proceeds with.

## Session log (one line per session)
| Date | Role | Stories | Outcome | Final commit |
|---|---|---|---|---|
| 2026-11-28 | blueprint | — | BLUEPRINT, PROGRESS, DECISIONS, REVIEW-CHECKLIST, AGENTS/CLAUDE, owner guide and research notes written | — |
| 2026-11-28 | coordinator | E00-S01 | E00-S01 built by a subagent, reviewed, merged; A-01…A-03 recorded; E00-S02, S03, S05 started | bc18b4e |
