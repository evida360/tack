# Post-implementation review

After M1, M2 and M3 were implemented (2026-11-30), the maintainer asked for a full review of each milestone branch. The review checks:
- whether the product is what the blueprint and the maintainer intended;
- where it drifted, is weak, or has gaps;
- above all, which optimizations bring agent output quality to the best achievable at the lowest consumption (tokens and cost first, then latency, CPU and memory).

## Order
1. **`main` (M1).** Review, fix, re-review until clean.
2. **`m2` (M2).** Rebase onto the fixed `main`, then the same loop.
3. **`m3` (M3).** Rebase onto the fixed `m2`, then the same loop.

## Files
- **`main.md`, `m2.md`, `m3.md`:** one file per branch, committed on that branch. Each holds:
  - the findings, with severity and category;
  - the fix tasks, each with its model, effort, owned paths and acceptance test;
  - the result of each round.

## Severity and categories
- **Severity:**
  - S1: wrong results, data loss, a security issue or a broken invariant.
  - S2: a likely bug or significant waste.
  - S3: medium.
  - S4: low.
- **Categories:**
  - DRIFT: differs from the blueprint and its amendments without a record.
  - BUG: wrong behavior.
  - WEAK: works but is fragile or partial.
  - GAP: missing.
  - PERF: latency, CPU or memory.
  - TOKENS: tokens, cost or cache hit rate.
  - QUALITY: agent output quality.
  - TEST: missing, weak or flaky tests.
  - DOC: docs out of sync with the code.

## Agent categories (one agent per category, tasks given one after another)
| Category | Model / effort | Scope | Mode |
|---|---|---|---|
| tack-core | opus / high | Engine and providers: internal/loop, compact, core, tack.go, provider/*, llm, models, schema | Fixes, in its own worktree |
| tack-platform | sonnet / medium | Tools, skills, prompts, session stores, CLI, eval, examples, fitness functions, dev tools, Makefile, CI | Fixes, in its own worktree |
| tack-docs | haiku / low | PROGRESS sync, CHANGELOG, README, CONTRIBUTING, comments | Fixes, in its own worktree |
| tack-verifier | opus / medium | Re-reviews each fix round; reviews m2 and m3 area by area | Read-only |

- At most one agent per category runs at a time, so at most four run in parallel.
- A category agent keeps its context: the coordinator sends it the next task, or the next round, instead of starting a new agent.
- A task that needs a stronger model than its category is flagged to the maintainer first. Nothing runs on fable without that.

The agent definitions live in `.claude/agents/tack-*.md` (local to the coordinator's machine).

## Rules
- **Fixers:** fix agents work in their own worktree, inside their owned paths only. They run the gate before finishing and never commit, push or rebase.
- **Coordinator:** applies the verified changes and runs `make check` on the branch.
- **Maintainer:** approves each commit, and separately each push.
- **Deviations:** a fix that changes specified behavior records an amendment in `docs/BLUEPRINT.md` §18.6, like any other deviation.
