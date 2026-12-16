# Review checklist — tack

> BLUEPRINT §14.4, verbatim. Builders answer it in every handoff (`reviewed: n items, n fixed, n accepted with reason`); reviewers apply it to every PR. Change it only through the coordinator, in the same commit as §14.4.

```
REVIEW CHECKLIST — apply to every story before it is marked DONE.
Stop at the first unanswered item and fix it; do not batch.

Gate
[ ] `make check` green on the whole repo, not just the changed files
[ ] No gate rule weakened, skipped or ignored to make this pass (if it was: DR entry, reason)
[ ] No new flaky test; any flake seen is quarantined with a follow-up story

Scope and contracts (tack-specific)
[ ] Only the story's owned paths changed (`go run ./internal/tools/ownedpaths <STORY-ID>` passes)
[ ] No exported identifier of a frozen contract package changed (FF-09 passes; no CCR needed or CCR approved)
[ ] Every external symbol used was confirmed with `go doc` at the pinned version; signatures pasted in the handoff

Correctness
[ ] Every AC of this story is demonstrably met, verified against behavior not description
[ ] Nothing implemented that no AC asked for
[ ] Every listed edge case is covered by a test or explicitly accepted with a reason

Design
[ ] Change sits in the package the architecture assigns it to; no forbidden dependency direction
[ ] No logic duplicated from elsewhere in the repo (searched before writing)
[ ] The documented Go / SDK path used, not an invention
[ ] Append-only rule respected: no code edits, truncates or reorders stored or replayed history
[ ] One-way doors (entry JSON format, public API, event fields, new dependency) identified and recorded as a DR

Tests
[ ] Each AC maps to a named test; each was seen failing before implementation
[ ] Tests assert concrete expected values, not types/lengths/no-throw
[ ] Tests assert behavior, not internal calls; they would survive a refactor
[ ] Deterministic: no wall clock, no network, no order dependence, seeded randomness
[ ] Mutation score on internal/loop, schema, tool, permission, provider/openaichat not reduced

Failure behavior
[ ] Empty / one / many / max / boundary all specified and covered
[ ] Provider timeout, 5xx, 429, partial stream and malformed output each have defined behavior
[ ] Cancellation leaves no goroutine running and emits no event after Run returns
[ ] Nothing is left in a half-written state on failure (store entries, files)

Security
[ ] Input validated at the trust boundary (tool inputs against schema, config at startup)
[ ] Authorization decisions stay with the host (Metadata passed; no ambient credentials)
[ ] No secret, prompt text, tool payload or reasoning in logs, events' Failure.Message or fixtures
[ ] Budgets and limits apply to anything that costs money or calls external systems
[ ] Every external symbol traces to a pinned dependency in the stack table; no invented APIs
[ ] Any new dependency: recognized, maintained, license-compatible, DR entry written

Scale
[ ] No per-run work that grows with total sessions; no unbounded buffers or goroutines
[ ] Behavior at 200 concurrent runs and at 1M-token contexts is stated and acceptable

Observability
[ ] Decision points logged with dotted event names and allowed keys only; run_id present
[ ] Outcome metric emitted through observe.Metrics; errors carry codes
[ ] This change is diagnosable by someone who did not write it

Copy
[ ] All CLI and model-facing strings come from the copy catalog by CP-ID
[ ] Persian CLI lines use Persian digits and the §10 rules

Language (DR-23)
[ ] Every doc, comment, Go doc comment, test name, log message, handoff and commit message in this change is English
[ ] User-facing text comes from the locale catalog; test data may use any language, and no user-facing string is hard-coded outside it

Shape
[ ] Diff is within 400 changed non-test lines, or the story is split
[ ] A human can explain every non-obvious decision in this change
[ ] Handoff file written: what changed, what was skipped, deviations, ACs satisfied, red-before-green evidence
```
