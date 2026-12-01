# tack — review brief (2026-11-30)

The condensed context for the post-implementation review. Reviewers and fixers read this first, then only the files their scope names.

## Owner intent (non-negotiable)
- **What tack is:** a Go library that gives Go services (Evida CORE, "antology"; Evida DESK) a Claude-Code-class agent harness. It must be complete, powerful and bug-free. It also ships a `tack` CLI.
- **Models:** any Anthropic- or OpenAI-compatible model, especially OpenRouter and self-hosted servers (vLLM, llama.cpp, Ollama). tack is not a wrapper around an SDK and is not tied to Claude.
- **Production use:** multi-tenant services with many concurrent runs, on-prem deployments, and unstable network access from Iran.
- **Most important now:** the best achievable agent output quality at the lowest consumption (tokens and cost first, then latency, CPU and memory).
- **Repository rules:**
  - Everything is English. Persian appears only in the CLI copy catalogue and in test data (DR-23).
  - Never commit or push without the owner's approval.
  - No Claude subscription login (DR-17).
  - Never read `.env` files.

## Branches (linear history)
- **`main`:** M1, epics E00–E08: contracts, both providers, the loop, tools and schema, sessions and compaction, skills and prompts, CLI/doctor/eval/examples.
- **`m2`:** `main` + 46 commits. M2, epics E09–E13: hooks and permissions, subagents, MCP, web tools, interaction tools.
- **`m3`:** `m2` + 74 commits. M3, epics E14–E16: coding tools, shell and sandbox, checkpoints, instructions and `tack code`. It also holds fix epics E17–E29 (amendments A-33…A-54).
- **Fix order:** fixes land on `main` first. Then `m2` rebases onto `main`, and `m3` onto `m2`.

## Sources of truth (read only what your scope needs)
- **`docs/BLUEPRINT.md`:**
  - §12.5.1 run contract; §12.5.2 compaction; §12.5.3 retries and fallbacks;
  - §12.2 layers and rules R1–R9; §12.9 logs and security; §12.10 fitness functions;
  - §11 copy (CP-IDs); §15 edge cases;
  - §17 stories with ACs; Appendix C contracts; §18.6 amendments.
- **Other docs:** `docs/PROGRESS.md` (state, follow-ups, accepted risks, live results), `docs/DECISIONS.md`, `docs/handoffs/<STORY-ID>.md`.
- **Amendments are approved deviations.** Drift means code that differs from the blueprint plus its amendments without a record.

## Review rubric
- **Categories:**
  - DRIFT: differs from the spec without a record.
  - BUG: wrong behaviour.
  - WEAK: works but is fragile or partial.
  - GAP: missing against the spec or the owner's intent.
  - PERF: latency, CPU, memory, allocations.
  - TOKENS: tokens, cost, cache hit rate.
  - QUALITY: agent output quality — prompts, tool descriptions, error texts, structured-output reliability.
  - TEST: missing, weak or flaky tests.
  - DOC: docs out of sync with code.
- **Severity:**
  - S1: wrong results, data loss, a security issue or a broken invariant.
  - S2: a likely bug or significant waste.
  - S3: medium.
  - S4: low.
- **Be skeptical.** Verify against code and tests. Do not report a finding you have not confirmed. Mark doubtful ones "unconfirmed".

## Invariants to verify
1. **Events:** exactly one terminal event per run; strictly increasing `Seq`; nothing emitted after `Run` returns; host emit panics are contained.
2. **Append-only history (DR-05):**
   - stored and replayed history is never edited or reordered;
   - system and tools are frozen per segment;
   - `BindingHash` + `ReplayFilter` drop mismatched reasoning at request time;
   - operator reminders are appended (DR-20).
3. **Retries (DR-07, §12.5.3):**
   - only retryable codes, and never after partial output;
   - full-jitter backoff: 3 attempts, base 1 s, max 30 s;
   - `Retry-After` wins; the run deadline is respected;
   - fallbacks `OnUnavailable` and `OnRefusal`.
4. **Compaction (§12.5.2):** threshold 0.8 of the window; at most 2 per run; a new segment with the CP-SCR10-14 wrapper; the summary call has no tools; the estimate is calibrated against real usage.
5. **Budgets:** turns, tool calls, tokens, cost, duration, per tool; unknown cost is handled.
6. **Tool execution:**
   - concurrency-safe tools run in parallel (at most 8), others run serially;
   - results are truncated at 50,000 characters on rune boundaries;
   - panics are recovered;
   - permission and hook points are honoured;
   - open-world results are wrapped as untrusted (CP-SCR10-26).
7. **Provider wire fidelity:**
   - reasoning replayed byte-for-byte;
   - `cache_control` placement;
   - effort mapping per profile;
   - usage and cost parsing;
   - error mapping, including HTTP 200 with an error body and mid-stream errors;
   - SSE comments ignored; tool-call ID generation; `Retry-After` parsing.
8. **Library hygiene:** no payload logging (allowed slog keys only), no mutable globals, no wall clock or background contexts in library code.
9. **Copy:** CLI and model-facing strings are byte-identical to their §11 CP-IDs.

## Optimization lens (the owner's top priority)
- **Tokens and cost:**
  - prompt-cache breakpoint placement on both wires (system, tools, last stable message), and the cache-read share (M-4.1 ≥ 60%);
  - compaction trigger accuracy;
  - tool-result size limits;
  - duplicated content in history (for example, reminders repeated every turn);
  - skill-listing size;
  - cost of structured-output retries;
  - default `max_tokens` and effort per profile.
- **Agent output quality:**
  - tool descriptions and error texts that let the model recover;
  - submit-tool reliability;
  - reminder strategy;
  - effort defaults.
- **Latency, CPU and memory:**
  - per-turn request building (copying or re-marshalling the whole history);
  - streaming parser allocations;
  - HTTP client reuse (keep-alive, HTTP/2, timeouts);
  - event emission overhead;
  - goroutine counts;
  - filestore append and fsync cost;
  - compiling schemas once.
- **Measure, don't guess.** Run the existing benchmarks (`go test -bench=. -benchmem ./pkg`) where a claim needs numbers. Propose a benchmark when one is missing.

## Findings format (return exactly this, most severe first)
```
### <AREA>-<n> — <title>
Severity: S1|S2|S3|S4 · Category: <one of the rubric categories> · Confirmed|Unconfirmed
Where: <file:line>, <blueprint § or story ID>
What: <1–3 sentences; evidence: a quote of ≤ 3 lines, a test or a benchmark result>
Fix: <the concrete change, and the test that proves it>
Size: S (<50 lines) | M (50–200) | L (>200)
Model/effort: <per policy below>
Owned paths: <files the fix may touch>
```
End with: the totals per severity, the strongest parts of the area (2–4 lines), and anything you could not check.

## Agent categories (one agent per category, tasks given one after another)
| Category | Model / effort | Scope | Mode |
|---|---|---|---|
| tack-core | opus / high | Engine and providers: internal/loop, compact, core, tack.go, provider/*, llm, models, schema | Fixes, in its own worktree |
| tack-platform | sonnet / medium | Tools, skills, prompts, session stores, CLI, eval, examples, fitness functions, dev tools, Makefile, CI | Fixes, in its own worktree |
| tack-docs | haiku / low | PROGRESS sync, CHANGELOG, README, CONTRIBUTING, comments | Fixes, in its own worktree |
| tack-verifier | opus / medium | Re-reviews each fix round; reviews m2 and m3 area by area | Read-only |

- At most one agent per category runs at a time, so at most four run in parallel.
- A category agent keeps its context: the coordinator sends it the next task, or the next round, instead of starting a new agent.
- A task that needs a stronger model than its category is flagged to the owner first. Nothing runs on fable without that.

## Rules for agents
- **Reviewers are read-only.** They edit no files and run no git command that changes state (`git diff`, `git log` and `git show` are fine). `go test`, `go vet` and benchmarks are fine.
- **Fixers work in their own worktree, inside their owned paths only.** They never commit, push, rebase or switch branches. They run `make check` (or at least the touched packages' tests with `-race`, plus `./bin/golangci-lint run` on them) before finishing, and report the files changed and the test evidence.
- **English only** in code, comments, tests and docs.
