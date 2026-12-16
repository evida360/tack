# tack — instructions for coding agents

tack is a Go library (module `github.com/evida360/tack`) that gives Go services a Claude-Code-class agent harness on any Anthropic- or OpenAI-compatible model, plus the `tack` CLI. Parallel sessions build it story by story. You remember nothing between sessions: the repository is the memory.

## Read first, every session
1. `docs/PROGRESS.md`: where the work stands, which stories are READY, VERIFY-AT-BUILD results.
2. Your story in `docs/BLUEPRINT.md` §17, the rules in §17.0, and only the sections in the story's Context pack.
3. `docs/REVIEW-CHECKLIST.md`: the standard your diff must meet.
4. `docs/DECISIONS.md`: the reason behind a rule, when you need it.

The session protocol is BLUEPRINT §18. The prompts that start sessions are in BLUEPRINT Appendix A.

## Roles (BLUEPRINT §18.1)
- **Builder:** one story per fresh session, in its own worktree, on branch `story/<STORY-ID>-<slug>`. A builder changes only:
  - the story's owned paths;
  - `docs/handoffs/<STORY-ID>.md`;
  - `go.mod`/`go.sum`, and only through `go get` of modules the story names.
- **Coordinator:** the only role that edits `docs/PROGRESS.md`, `docs/DECISIONS.md`, `docs/BLUEPRINT.md` (amendments only), `docs/REVIEW-CHECKLIST.md`, this file and `CLAUDE.md`.

## Rules
- **Tests first.** Every AC gets its named test. See it fail, and record the first failure line in the handoff.
- **The gate.** `make check` must be green before the handoff. Never weaken, skip or bypass a gate rule.
- **Verified APIs only.** Use only APIs you confirmed with `go doc` at the pinned version, and paste the signatures in the handoff. Never write library calls from memory.
- **Contracts are frozen.** Contract files (BLUEPRINT Appendix C) change only through a Contract Change Request (§18.5). Never edit another story's files or tests.
- **No improvised text.** Model-facing and CLI text comes from BLUEPRINT §11 by CP-ID.
- **Stay small.** Keep a story's diff at or below 400 changed non-test lines.
- **Nothing unnamed.** Add no dependency, exported identifier or behavior the story does not name.
- **Stop and ask** when:
  - an AC contradicts the contract code;
  - a symbol is missing;
  - a change outside the owned paths seems needed;
  - a test cannot be deterministic;
  - the diff grows past the limit.
  To stop, write the question in the handoff, mark the story BLOCKED and tell the maintainer.
- **English repository, localized product.** Every file, comment, test name, log message, handoff and commit message is in English. User-facing CLI copy is localized: English is the default and `TACK_LANG` selects a locale. Test data may use any language (DR-23).
- **Approval.** Never commit and never push without the maintainer's explicit approval. Ask separately for each commit and each push, every time.
- **No subscription login.** Never use or imitate Claude subscription login; use API keys only (DR-17). Never read or print `.env` files or keys.

## Commands
- Gate: `make check` (fmt, lint, race-enabled tests, coverage floor, tidy, vuln, secrets)
- Tools: `make tools` (pinned golangci-lint, govulncheck and gitleaks into `./bin`)
- Owned paths: `go run ./internal/tools/ownedpaths -base origin/main <STORY-ID>`
- Epic demo: `make demo-eNN`

## Conventions (full text in BLUEPRINT §13)
- `go 1.26.0` directive with `toolchain go1.26.12`; CI also tests on Go 1.27.x.
- Commit messages: `type(scope): subject [<STORY-ID>]` (Conventional Commits, at most 72 characters).
- **Tests:**
  - name them `Test<Unit>_<Behavior>`, with the first line `// <STORY-ID> AC-n`;
  - put goleak in every package;
  - use no wall clock, network or sleeps: use `internal/clock`, `tacktest.ScriptedProvider`, `httptest` or cassettes instead.
- **Library code:** no globals, `time.Now`, `context.Background`, printing or `panic`. Log through `log/slog` with the allowed keys only (BLUEPRINT §12.9).
- **Unknowns:** if something is not in BLUEPRINT or PROGRESS, do not assume it. Ask, or record it in the handoff.
