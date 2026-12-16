# Contributing to tack

tack is built story by story from `docs/BLUEPRINT.md`. Each story is one fresh session with one maintainer of a set of files. Read `AGENTS.md` and `docs/PROGRESS.md` first.

## Branches and worktrees
- Trunk is `main`. One branch per story: `story/<STORY-ID>-<kebab-slug>`, for example `story/E04-S03-parallel-tools`.
- Every builder works in its own git worktree created by the coordinator. Never switch branches, never touch another worktree, never run `git worktree` commands.

## Owned paths
- A story changes only its owned paths (BLUEPRINT §17), its handoff file `docs/handoffs/<STORY-ID>.md`, and `go.mod`/`go.sum` (only through `go get` of dependencies the story names).
- Check it before the handoff:
  ```bash
  go run ./internal/tools/ownedpaths -base origin/main <STORY-ID>
  ```
  The handoff's "Owned paths" list must match the story exactly, because the tool reads it. CI runs the same check on pull requests.
- A needed change outside the owned paths is a stop-and-ask: write it in the handoff and tell the coordinator.

## Session protocol (BLUEPRINT §18.3)
1. Orient: read the story and its context pack; check the preconditions; run `go doc` for every external symbol.
2. Plan: copy `docs/handoffs/_TEMPLATE.md` to `docs/handoffs/<STORY-ID>.md`.
3. Red: write the named tests first and record each first failure line in the handoff.
4. Green: implement inside the owned paths and keep `make check` green.
5. Verify: `make check`, the owned-paths check, the review checklist (`docs/REVIEW-CHECKLIST.md`) over your diff, the story's definition of done.
6. Handoff: finish the handoff file.

## Commits and pull requests (BLUEPRINT §13.7)
- Conventional Commits, at most 72 characters, story ID at the end: `feat(loop): run concurrency-safe tools in parallel [E04-S03]`. Types: feat, fix, test, refactor, docs, chore, build, ci. Scopes are package names.
- Every `git commit` and every `git push` needs the maintainer's explicit approval at that moment, asked separately.
- One pull request per story. Title = commit subject. Body = the handoff file.
- The coordinator squash-merges after green CI and the review checklist. No force-push to `main`.

## Language
Repository files, comments, test names, log messages, handoffs and commit messages are in English. User-facing CLI copy is localized: English is the default and `TACK_LANG` selects a locale (`en`, `fa`; more locales are data). Test data may use any language.
