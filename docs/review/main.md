# Review of `main` (M1)

Started 2026-11-30. Base commit `7090849`. Gate before review: `make check` green (26 s, coverage 90.1%, no vulnerabilities, no leaks).

The review areas were engine, providers, tools and state, surface (CLI, eval, examples), and gate and docs. Four area reviews stopped early by the maintainer's decision; their unchecked items are listed at the end and go to the verifier.

## Findings

Severity: S1 critical · S2 high · S3 medium · S4 low.

| ID | Sev | Cat | Finding | Task |
|---|---|---|---|---|
| PROVIDERS-1 | S1 | BUG | OpenRouter `reasoning_details` items with the same index but different types (text plus encrypted) are fused, so the signature is replayed in the wrong shape | M-C01 |
| ENGINE-2 | S2 | BUG | Host-set `CacheBreakpoint` flags are stored and pile up past Anthropic's limit of 4 marks | M-C02 |
| ENGINE-3 / PROVIDERS-2 | S2 | TOKENS | openaichat drops `cache_control` on tool and assistant messages, so OpenRouter Claude history is never cached in tool loops | M-C03 |
| PROVIDERS-3 | S2 | BUG | openaichat usage double-counts when cache read and write overlap (Gemini) | M-C05 |
| ENGINE-1 | S2 | BUG | Compaction accepts an empty or truncated summary and saves an empty segment | M-C06 |
| TOOLS-STATE-1 | S2 | TOKENS | Stores re-encode raw JSON (compacted, HTML-escaped), so resumed runs replay different tool-call bytes and miss the cache | M-C07 |
| PROVIDERS-5 | S2 | PERF | anthropicmsg stream assembly is quadratic: 8k deltas take 126 ms and 378 MB | M-C08 |
| GATE-1 | S2 | TEST | FF-18's model half (`TestModelCopy`) is missing; most CP-SCR10 strings are unchecked | M-P01 |
| SURFACE-1 | S2 | BUG | `tack run --json` prints an empty line and loses the outcome when a tool input is invalid JSON | M-P02 |
| SURFACE-3 | S2 | BUG | eval counts an unknown cost as $0, and the cost cap never trips | M-P03 |
| SURFACE-2 | S2 | BUG | doctor maps by HTTP status, not cause: three seeded misconfigurations get the wrong line | M-P04 |
| PROVIDERS-4 | S2 | PERF | Default HTTP clients speak HTTP/1 only and keep 2 idle connections per host | M-P05 |
| ENGINE-6 | S3 | TOKENS | Only one moving message breakpoint; a turn with many tool calls misses the cache | M-C04 |
| PROVIDERS-6 | S3 | PERF | openaichat does not drain the body after `[DONE]`, so connections are not reused | M-P06 |
| SURFACE-7 | S3 | TOKENS | eval keeps running reps after a case has already failed | M-P07 |
| SURFACE-5 | S3 | DRIFT | `tack run` text mode prints every turn's text | M-P08 |
| SURFACE-4 | S3 | BUG | `idleTimeout` from tack.json is never applied | M-P09 |
| SURFACE-12 | S3 | GAP | No per-command `--help`; flags after the text become input | M-P10 |
| TOOLS-STATE-4 | S3 | QUALITY | Validation reports one random problem with a noisy text | M-P11 |
| TOOLS-STATE-3 | S3 | QUALITY | Input that passes the schema but fails decoding is reported as a crash | M-P12 |
| ENGINE-15 | S4 | DOC | `internal/loop/seams.go` was not deleted at M1 close | M-P13 |
| GATE-5 | S4 | DRIFT | 8 `//nolint` sites lack a story ID | M-D01 |
| GATE-3 | S3 | DOC | CHANGELOG understates the synthetic cassettes; README still says "under construction" | M-D02 |
| ENGINE-4, 5, 7, 8, 9, 10, 11, 12, 13 | S3–S4 | mixed | Fallback specs; tool-list changes; calibration; output room in the threshold; summary cache prefix; cost budget; reminder shape; duplicate hook context; request built twice | Round 2 |
| PROVIDERS-7, 9, 10, 11 | S3–S4 | mixed | 200 JSON error body on anthropicmsg; profiles vs evidence; byte-level replay check; provider benchmarks | Round 2 (9 needs live checks) |
| TOOLS-STATE-2, 5, 6, 7, 9, 10, 11, 12 | S2–S4 | mixed | Filestore append and load cost; crash in Create; per-run schema compilation; storetest gaps; Infer nullable types; tacktest fidelity; prompt placeholders | Round 2 |
| SURFACE-6, 8, 9, 10, 13 | S3–S4 | mixed | Seam examples; eval scheduling and markers; M-4.1 measurement; fake tool matching; Persian rules in dynamic lines | Round 2 |
| GATE-2, 4, 6, 7, 8, 9, 10 | S3–S4 | mixed | PROGRESS truth; nightly live job; coverage floor; looser fitness functions; owned-paths gaps; CI hygiene; commit subject length | Round 2 (4 and 6 need maintainer decisions) |
| ENGINE-14 | S4 | DOC | `tool_result` order differs from §12.5.1 (per batch, in model order) | Round-end docs |

**Already fixed on `m3`, so not repeated here:**
- PROVIDERS-8 (E28-S01);
- TOOLS-STATE-8 (E22-S01);
- SURFACE-11 (E26-S01);
- the control-character part of SURFACE-14 (E18-S02, E23-S01).

**Live evidence:** the M1 eval measured a cache-read share of 47.1% on Claude and 40.2% on Gemini, against the M-4.1 target of 60%. ENGINE-2, ENGINE-3, ENGINE-6 and TOOLS-STATE-1 are the likely causes; the share is re-measured live after round 1.

## Round 1 tasks

Each task names its acceptance test. A task marked "A-Rnn" changes specified behavior; the coordinator records that amendment at the end of the round. Review amendments use the A-Rnn series so they never collide with `m2`/`m3` amendments A-29…A-54.

### tack-core (opus / high), in this order
- **M-C01 — Merge `reasoning_details` by index and type (PROVIDERS-1, A-R01).**
  - `provider/openaichat/openrouter.go` `detailsMerger.add`: merge two items only when both `index` and `type` match; never concatenate `data`; keep every item's fields as received.
  - Test: replaying `testdata/.../openrouter-gemini/reasoning_stream.json` yields two items, and the `reasoning.encrypted` one is byte-equal to what was received.
  - Owned: `provider/openaichat/openrouter.go`, `provider/openaichat/dialects_test.go`, `provider/openaichat/testdata/dialects/**`.
- **M-C02 — Never store or replay host cache breakpoints (ENGINE-2).**
  - Clear `CacheBreakpoint` on the copies of `Input` and `History` before they enter history, and on the replay copy before the engine sets its own marks (`internal/loop/run.go` `begin`, `internal/loop/history.go`).
  - Test: 4 runs on a memstore session, each with a marked input block; every request carries only the engine's marks.
  - Probe: scratchpad `bpprobe`.
  - Owned: `internal/loop/run.go`, `internal/loop/history.go`, `internal/loop/history_test.go`.
- **M-C03 — Cache marks on openaichat tool and assistant messages (ENGINE-3, PROVIDERS-2).**
  - When the profile's cache mode is explicit and a tool result or assistant text block carries the breakpoint, send that message's content as text parts with `cache_control` on the last part.
  - Test: a request golden for a tool round trip shows `cache_control` on the tool message.
  - Probe: scratchpad `cacheprobe`.
  - Owned: `provider/openaichat/request.go`, `provider/openaichat/wire.go`, `provider/openaichat/dialects_test.go`, `provider/openaichat/testdata/requests/**`.
- **M-C04 — A second moving message breakpoint (ENGINE-6, A-R02).**
  - Besides the system mark and the last block, mark the last block of the previous request, so at most 3 marks are sent.
  - Test: a turn that adds 25 blocks keeps a mark at the previous request's last block; the request never carries more than 3 marks.
  - Owned: `internal/loop/history.go`, `internal/loop/history_test.go`.
- **M-C05 — Usage without double counting (PROVIDERS-3, A-R03).**
  - In `provider/openaichat/stream.go` `mapUsage`: when cached + written > prompt, `CacheRead = cached − written` and `Input = prompt − cached`.
  - Test: with prompt 7007, cached 7002 and written 7002, `TotalInputTokens()` equals 7007.
  - Owned: `provider/openaichat/stream.go`, `provider/openaichat/stream_test.go`.
- **M-C06 — A failed summary fails the compaction (ENGINE-1, A-R04).**
  - When the summary call ends with `max_tokens` or a refusal, or returns blank text, write no segment and fail with `agent_context_overflow`.
  - The summary request uses the profile's lowest supported effort and a token limit that leaves room for thinking.
  - Test: a scripted truncated summary leaves no `segment_start` and fails `agent_context_overflow`.
  - Probe: scratchpad `sumprobe`.
  - Owned: `internal/loop/compact.go`, `internal/loop/compact_test.go`, `compact/summary.go`, `compact/summary_test.go`.
- **M-C07 — Exact tool-call bytes across resume (TOOLS-STATE-1).**
  - When the loop appends an assistant message, it compacts each tool input once without HTML escaping, and keeps those same bytes in history.
  - Both stores encode with `SetEscapeHTML(false)`.
  - `storetest` gains an exact-bytes round trip with `{"z":1,"a":"<&>"}`.
  - `tacktest.ScriptedProvider.Requests()` copies requests without re-encoding raw JSON.
  - Test: a resumed run's first request equals the previous run's bytes for that call.
  - Owned: `internal/loop/session.go`, `internal/loop/turn.go` (the append only), `session/memstore/memstore.go`, `session/filestore/filestore.go`, `session/storetest/storetest.go`, `tacktest/tacktest.go`, and their tests.
- **M-C08 — Linear anthropicmsg stream assembly (PROVIDERS-5, plus PROVIDERS-11 for this wire).**
  - Switch on the event and delta types, and read union fields directly. Accumulate text, thinking, signature and tool input per index with builders. Build the thinking opaque by overlaying onto the start block's raw JSON.
  - `TestStream_ThinkingRoundTrip` stays byte-exact.
  - Add benchmarks at 1k and 8k text and thinking deltas, with numbers before and after.
  - Owned: `provider/anthropicmsg/stream.go`, `provider/anthropicmsg/stream_test.go`.

### tack-platform (sonnet / medium), in this order
- **M-P01 — `TestModelCopy` (GATE-1).**
  - A new `internal/loop/copy_test.go` parses BLUEPRINT §11 SCR-10 and asserts every CP-SCR10 constant or template in `internal/loop/copy.go` is byte-identical.
  - It asserts that every CP-SCR10 ID used in the non-test code of `compact`, `skill` and `internal/cli` has a row, and that the strings match.
  - It includes a case proving the test fails on a changed string.
  - Owned: `internal/loop/copy_test.go`. If a package needs its own test: `compact/copy_test.go`, `skill/copy_test.go`, `internal/cli/copy_model_test.go`.
- **M-P02 — `tack run --json` never prints an empty line (SURFACE-1).**
  - When an event or the outcome cannot be marshalled, encode the offending raw input as a JSON string.
  - Test: a scripted tool call with input `{"expression":"1+` gives only parseable lines, and the last line is `outcome`.
  - Owned: `internal/cli/run.go`, `internal/cli/run_test.go`.
- **M-P03 — Unknown cost in eval (SURFACE-3).**
  - Track known and unknown cost per case and per model: `costKnown` in report.json, `?` in report.md and CP-SCR05-5.
  - With `--max-usd` set, a finished case with unknown cost stops scheduling and prints a warning.
  - Unit tests.
  - Owned: `eval/runner.go`, `eval/report.go`, `eval/*_test.go`, `internal/cli/eval.go`, `internal/cli/eval_test.go`.
- **M-P04 — doctor maps causes (SURFACE-2).**
  - In the tools check, not_found and invalid_request become CP-SCR02-11.
  - A base-path 404 (an error body that does not name the model) becomes CP-SCR02-5.
  - A 400 that names the model becomes CP-SCR02-9.
  - The E2E fakes separate "bad URL" from "network down".
  - Sub-tests: `bad_url_path`, `no_tools_404`, `unknown_model_400`.
  - Owned: `internal/cli/doctor.go`, `internal/cli/doctor_test.go`, `internal/cli/e2e_doctor_test.go`.
- **M-P05 — HTTP/2 and connection reuse (PROVIDERS-4).**
  - Build the default transports from `http.DefaultTransport.(*http.Transport).Clone()`, keeping the 30 s dial and TLS timeouts, with `ForceAttemptHTTP2`, `MaxIdleConnsPerHost` 32 and `IdleConnTimeout` 90 s.
  - Test: an `EnableHTTP2` TLS httptest server sees `HTTP/2.0`.
  - Owned: `provider/openaichat/config.go`, `provider/openaichat/config_test.go` (new), `provider/anthropicmsg/config.go`, `provider/anthropicmsg/config_test.go` (new).
- **M-P06 — Drain the body after `[DONE]` (PROVIDERS-6).**
  - Read at most 64 KiB of the remainder before closing.
  - Test: 5 sequential calls reuse one connection (counted with `ConnState`).
  - Owned: `provider/openaichat/provider.go`, `provider/openaichat/provider_test.go`.
- **M-P07 — Stop eval reps at the first failure (SURFACE-7, A-R05).**
  - The default stops a case at its first failing rep; `--all-reps` runs every rep.
  - Test: a failing first rep makes exactly one provider call.
  - Owned: `eval/runner.go`, `eval/runner_test.go`, `internal/cli/eval.go`.
- **M-P08 — Text mode prints only the final text (SURFACE-5).**
  - Test: a scripted narration plus a tool call prints only the last turn's text.
  - Owned: `internal/cli/run.go`, `internal/cli/run_test.go`.
- **M-P09 — Apply `idleTimeout` (SURFACE-4).**
  - Pass the value to `ModelIdleTimeout` in run, chat, doctor and eval.
  - Test: a gated scripted provider times out at the configured value.
  - Owned: `internal/cli/run.go`, `internal/cli/chat.go`, `internal/cli/doctor.go`, `internal/cli/eval.go`, `eval/runner.go`, tests.
- **M-P10 — Per-command help (SURFACE-12).**
  - On `flag.ErrHelp`, print CP-SCR09-1 plus the flag defaults and exit 0.
  - A flag after the text is rejected with CP-SCR09-3.
  - Tests per command.
  - Owned: `internal/cli/{doctor,run,chat,eval,models}.go`, tests.
- **M-P11 — Deterministic, complete validation messages (TOOLS-STATE-4).**
  - For object roots, list in this order:
    - every missing required field;
    - every unknown property;
    - the per-property problems in sorted order.
  - Join the problems with `; ` and drop the `validating root:` chain.
  - Test: the same text over 100 calls, and every missing name listed.
  - Owned: `schema/schema.go`, `schema/schema_test.go`.
- **M-P12 — Decode errors are invalid input (TOOLS-STATE-3, A-R06).**
  - A typed tool's decode error returns a sentinel that the loop maps to CP-SCR10-2 with the decoder's message.
  - `time.Time` infers `format: date-time`.
  - Test: `TestNew_DecodeErrorIsInvalidInput`.
  - Owned: `tool/typed.go`, `tool/typed_test.go`, `internal/loop/tools.go` (the mapping only), `schema/schema.go`.
- **M-P13 — Delete `internal/loop/seams.go` (ENGINE-15).**
  - Only if `golangci-lint` stays green without it.
  - Owned: `internal/loop/seams.go`.

### tack-docs (haiku / low)
- **M-D01 — Story IDs on `//nolint` sites (GATE-5).**
  - Append the story ID to each reason, changing comments only:
    - `internal/loop/turn.go:15` and `internal/loop/turn_test.go:188` → `[E04-S02]`;
    - `llm/providertest/cases.go:122` and `llm/providertest/suite_test.go:119` and `:438` → `[E01-S08]`;
    - `provider/openaichat/conformance_test.go:123` and `:190` → `[E02-S05]`.
- **M-D02 — Truthful CHANGELOG and README (GATE-3).**
  - Add a "Known limitations" list to the M1 entry. Its facts:
    - five cassette families are hand-written: vllm-qwen, ollama-qwen, ollama-messages, openrouter-claude and openrouter-anthropic-sonnet55;
    - llamacpp-qwen, llamacpp-messages and openrouter-gemini are partly recorded live;
    - three openrouter-gemini C.12 cases are unresolved;
    - the v0.1.0 tag is not created yet.
  - Change the README status line to "M1 complete; M2 and M3 on branches `m2` and `m3`".

## Round 1 result (2026-11-30)
- **Verdict:** all 23 tasks pass (verifier tack-verifier). Recorded as amendments A-R01…A-R09 (BLUEPRINT §18.6).
- **Gate:**
  - Mac: gofmt, golangci-lint (0 issues), `go mod tidy`, govulncheck and gitleaks are clean.
  - Helper VM: the full race suite is green; coverage 89.8%.
- **Cassettes:** the E2E cassettes `e2e-openrouter-gemini/run.json` and `openrouter-anthropic-sonnet55/e2e1.json` changed only the request hashes of interactions 2 and 3, because M-C03 and M-C04 change those request bytes. The Gemini one should be re-recorded live.
- **Measured:** anthropicmsg stream assembly at 8k deltas went from 804 ms and 344 MB to 182 ms and 21 MB (helper VM).
- **Not done inside round-1 tasks:**
  - marks on blocks nested inside a ToolResult are not cleared;
  - no log line for a failed summary (§12.9 has no event name);
  - doctor's plain model check has no idle watchdog.
- **Live risk to check before relying on it:** OpenRouter must accept array content with `cache_control` on `tool` messages (M-C03).

## Round 2 tasks

### tack-core (opus / high), in this order
- **M-C09 — Context-length errors and status mapping on both wires (MAIN-N1, MAIN-N9).**
  - openaichat: also read `error.metadata.raw` and the string `code`/`type` fields (`context_length_exceeded`, `exceed_context_size_error`), and add the phrases "context size" and "maximum number of tokens".
  - anthropicmsg: map 402 to auth and 408 to timeout.
  - Both wires: read `retry-after-ms`.
  - Table tests with each body.
  - Owned: `provider/openaichat/errors.go`, `provider/openaichat/errors_test.go`, `provider/anthropicmsg/errors.go`, `provider/anthropicmsg/errors_test.go`, `provider/*/testdata/**`.
- **M-C10 — Output room in compaction (MAIN-N2, ENGINE-8).**
  - The threshold and overflow checks compare against min(Threshold × window, window − MaxTokens).
  - The summary's output limit is min(its value, window − estimate − margin) and never below MaxSummaryTokens.
  - Tests on a 32k profile.
  - Owned: `internal/loop/compact.go`, `internal/loop/compact_test.go`.
- **M-C11 — Bounded Retry-After and fallback first (MAIN-N3).**
  - When the wait exceeds MaxDelay or the run deadline, try the `OnUnavailable` fallback first. With a fallback, cap the wait at MaxDelay.
  - Tests: Retry-After of 1 h with a fallback; a deadline-exceeding backoff with a fallback.
  - Owned: `internal/loop/call.go`, `internal/loop/call_test.go`.
- **M-C12 — Tool calls that reuse an index (MAIN-N6).**
  - A chunk with a new non-empty `id` at a started index opens a new call.
  - Test: two ids at index 0.
  - Owned: `provider/openaichat/stream.go`, `provider/openaichat/stream_test.go`.
- **M-C13 — No lost cache marks (MAIN-N12, wire part).**
  - On openaichat, a marked block with empty text moves the mark to the last non-empty part of that request, and an assistant message ending in `tool_use` keeps its mark.
  - Golden tests.
  - Owned: `provider/openaichat/request.go`, `provider/openaichat/dialects_test.go`, `provider/openaichat/testdata/requests/**`.
- **M-C14 — Seed the estimate calibration on resume (ENGINE-7), and map a missing session (MAIN-N7, loop part).**
  - `loadSession` seeds `lastInputTokens` and `lastEstimate` from the last stored assistant usage.
  - `storeFailure` maps `session.ErrNotFound` to `agent_invalid_request`.
  - Tests: the first compaction check after a resume uses the calibrated estimate; an unknown session ID fails `agent_invalid_request`.
  - Owned: `internal/loop/session.go`, `internal/loop/session_test.go`, `internal/loop/compact.go`, `internal/loop/compact_test.go`.
- **M-C15 — Build the base tool set once per Engine (TOOLS-STATE-6).**
  - Build the base `tool.Set` and its LLM specs once in `loop.New`, one per NoSchemaRefCycles value. Each run uses `base.With(req.Tools…, submit)`.
  - Add tools to the loop benchmarks, with numbers before and after.
  - Owned: `internal/loop/engine.go`, `internal/loop/run.go`, `internal/loop/bench_test.go`.
- **M-C16 — Fallback rebuilds the specs (ENGINE-4).**
  - When the fallback profile's caps differ (NoSchemaRefCycles, StrictTools), rebuild the specs and the binding.
  - Test with a recursive schema.
  - Owned: `internal/loop/call.go`, `internal/loop/call_test.go`.
- **M-C17 — HTTP 200 error bodies on anthropicmsg (PROVIDERS-7).**
  - Wrap the transport so that a 2xx response that is not `text/event-stream` has its error object (at most 64 KiB) mapped through the 2xx table.
  - httptest tests for a JSON 200 error body and for SSE without `event:` lines.
  - Owned: `provider/anthropicmsg/config.go`, `provider/anthropicmsg/errors.go`, `provider/anthropicmsg/stream.go`, tests.
- **M-C19 — Hook context deduplication and a single request build (ENGINE-12, ENGINE-13).**
  - Identical pending reminders added in one append are kept once.
  - The request is built once per turn.
  - Add a long-history benchmark.
  - Owned: `internal/loop/history.go`, `internal/loop/turn.go`, `internal/loop/compact.go`, `internal/loop/call.go`, `internal/loop/bench_test.go`, and their tests. Do this task after M-C15, which also edits `bench_test.go`.
- **M-C18 — Filestore at scale and after crashes (TOOLS-STATE-2, 5, 7; MAIN-N11 store part).**
  - Append reads only the tail.
  - Create builds the session in a `.tmp-` directory, fsyncs it and renames it into place.
  - Load decodes only the last segment.
  - Delete takes the flock.
  - Add benchmarks and an allocation test (one Append on a 10 MB file allocates under 1 MB).
  - Owned: `session/filestore/filestore.go`, `session/filestore/filestore_test.go`.

### tack-platform (sonnet / medium), in this order
- **M-P14 — Bound the drain after `[DONE]` by time.** A timer closes the body after 100 ms. Test with a server that keeps the body open. Owned: `provider/openaichat/provider.go`, `provider/openaichat/provider_test.go`.
- **M-P15 — Typed decode error.**
  - Replace the string cut in the loop with a typed error, read through `errors.As`.
  - Owned: `tool/typed.go`, `internal/loop/tools.go`, `internal/loop/decode_test.go`.
- **M-P16 — Escape the untrusted wrapper (MAIN-N4).**
  - Neutralise `</untrusted-content` inside the wrapped text.
  - Test with a result that contains the closing tag.
  - Owned: `internal/loop/tools.go`, `internal/loop/tools_test.go`.
- **M-P17 — No host text in `tack.hook.error` (MAIN-N5).**
  - Log a fixed `reason`; the error goes to the host through OnError only.
  - Owned: `internal/loop/hooks.go`, `internal/loop/hooks_test.go`.
- **M-P18 — Unknown `--resume` id (MAIN-N7, CLI part).**
  - chat checks the session first and fails with CP-SCR09-3 and exit 2. The loop part is in M-C14.
  - Owned: `internal/cli/chat.go`, `internal/cli/chat_test.go`.
- **M-P19 — One bad meta.json does not break List (MAIN-N8).** Owned: `session/filestore/list.go`, `session/filestore/list_test.go`.
- **M-P20 — Correct cache-read share and eval markers (SURFACE-9, part of SURFACE-8).**
  - Compute M-4.1 over multi-turn reps on explicit-cache profiles, and report the first-rep share separately.
  - Put `scripted` and the number of cases run in both reports.
  - Owned: `eval/report.go`, `eval/report_test.go`, `eval/runner.go`.
- **M-P21 — Fake tools match decoded values (SURFACE-10).** Owned: `eval/scenario.go`, `eval/scenario_test.go`, `testdata/eval/v1/**`.
- **M-P22 — Compact, provider-friendly inferred schemas (TOOLS-STATE-10).**
  - Drop `"null"` from the types of optional fields, and replace `true` with `{}`.
  - Update the golden file.
  - Owned: `schema/schema.go`, `schema/schema_test.go`, `schema/testdata/**`.
- **M-P23 — Deterministic nested validation messages (MAIN-N12, schema part).** Owned: `schema/schema.go`, `schema/schema_test.go`.
- **M-P24 — storetest gaps (TOOLS-STATE-9).** Add cases for:
  - aliasing;
  - a later entry with a wrong Seq;
  - Append to a missing session;
  - Delete then Create;
  - Lister.
  Owned: `session/storetest/storetest.go`.
- **M-P25 — Small correctness items (MAIN-N10, MAIN-N11 non-store part).**
  - `Budget.MaxTokens` uses ">".
  - Fork sets a new `CreatedAt`.
  - A UTF-8 BOM before front matter is accepted.
  - Owned: `internal/loop/budget.go`, `session/fork.go`, `internal/frontmatter/frontmatter.go`, and their tests.

### Queued for the next platform batch
- **M-P27 — Claude 5.x limits on OpenRouter (MAIN-N14, from the verifier's live check of the public models list).**
  - Add profiles for `anthropic/claude-*-5*` (Sonnet, Opus and Haiku 5.x) on both wires, with a 1,000,000-token window and 128,000 maximum output. Keep the 200,000 fallback for older `anthropic/claude-*` models.
  - Add a models test that `anthropic/claude-sonnet-5.5` resolves to the new profile.
  - Owned: `models/profiles.json`, `models/models_test.go`.

- **M-P29 — Recursive schemas on self-hosted servers.**
  - Extend `schema.RelaxRefCycles` to replace root `#` references (and any cycle without `$defs`) with a plain object.
  - Set `noSchemaRefCycles: true` on `selfhosted/qwen`.
  - Test with the exact `structured-recursive-tree` schema from testdata/eval/v1/structured.jsonl.
  - Owned: `schema/relax.go`, `schema/schema_test.go`, `schema/testdata/**`, `models/profiles.json`, `models/models_test.go`.
- **M-C20 (core) — A schema error on llama.cpp is not retryable.**
  - On the llamacpp dialect, an HTTP 500 whose message starts with "JSON schema error" maps to invalid_request, so tack does not retry it 3 times.
  - Test with the captured body.
  - Owned: `provider/openaichat/errors.go`, `provider/openaichat/errors_test.go`.

### Waiting for the maintainer
- **GATE-4:** add live provider smoke tests to the nightly job (each run spends a little).
- **GATE-6:** raise the coverage floor from 60% to about 85% (an amendment to §13.4).
- **ENGINE-5:** tool-list changes between runs. Proposed: document it, and keep tool sets stable per session.
- **ENGINE-9:** have the summary reuse the conversation's cached prefix (a design change to §12.5.2).
- **ENGINE-10:** enforce the cost budget as a lower bound when some costs are unknown (CCR on the C.8 comment).
- **PROVIDERS-10:** byte-level replay check in C.12 (CCR).
- **PROVIDERS-9 and ENGINE-11:** live checks, run by the coordinator within the maintainer's budget.

## Round 2 result (2026-12-01)
- **Verdict (tack-verifier):** 29 of 30 tasks pass. M-P27 is incomplete: only `anthropic/claude-sonnet-5?5*` matches (MAIN-N17).
- **Gate:**
  - Mac: gofmt, golangci-lint, tidy, govulncheck and gitleaks are clean.
  - Helper VM: the race suite is green; coverage 88.9%.
- **Measured (helper VM):**
  - tool specs per run: 11.7 ms → 0.13 ms;
  - filestore Append on a long session: 30.7 ms → 0.20 ms; Load: 223 ms → 25 ms;
  - a turn over a long history: 270 µs → 209 µs.
- **New findings:**
  - **MAIN-N15 (S3, QUALITY):** after M-P22, `schema.Infer` advertises and validates with the compact schema. A typed tool now rejects `null` for an optional field, which models often send and encoding/json accepts. Each rejection costs a corrective turn.
  - **MAIN-N16 (S3, QUALITY):** M-P29 flattens every cyclic `$ref` for all `noSchemaRefCycles` profiles, so Gemini loses the recursive structure it handled at M1. A live probe shows that llama.cpp accepts `$defs` cycles and rejects only the root `#`.
  - **MAIN-N17 (S4, GAP):** the M-P27 profiles match Sonnet only.
  - **S4, TEST:** the `Nlink == 0` branch of filestore Append (M-C18) has no test.
- **Amendments:** A-R10 onward in BLUEPRINT §18.6.

## Round 3 tasks
### tack-core (opus / high), in this order
- **M-C21 — Root `#` references on llama.cpp (MAIN-N16).**
  - Revert M-P29's schema part to dac5e20, so Gemini gets its M1 schemas again. Set `selfhosted/qwen` back to `noSchemaRefCycles: false`.
  - On the llamacpp dialect only, rewrite each root `{"$ref":"#"}` to `#/$defs/<free name>`, holding a copy of the root. A schema with no root reference is sent byte for byte.
  - Owned: `schema/relax.go`, `schema/schema_test.go`, `schema/testdata/**`, `models/**`, `provider/openaichat/**`.
- **M-C22 — Claude 5.x profiles for every family (MAIN-N17).**
  - Take each family's limits from the public model list, and match every 5.x id on both wires.
  - Add one models test per family.
  - Owned: `models/profiles.json`, `models/models_test.go`.
- **M-C23 — Test Append after an unlink (the M-C18 gap).** Owned: `session/filestore/filestore_test.go`.

### tack-platform (sonnet / medium), in this order
- **M-P30 — Typed tools accept `null` for optional fields (MAIN-N15).**
  - The advertised schema stays compact.
  - Validation accepts `null` for every optional property at any depth. A required property still rejects it.
  - Owned: `schema/schema.go`, `schema/nullable_test.go`, `tool/typed.go`, `tool/typed_test.go`.
- **GATE-2 — PROGRESS.md made true:**
  - current position;
  - V-07, V-09 and V-11;
  - the synthetic cassettes;
  - the session log;
  - accepted risks;
  - one list of maintainer items.

  Owned: `docs/PROGRESS.md`.

## Round 3 result (2026-12-01)
- **Verdict (tack-verifier):** M-C21, M-C22, M-C23 and GATE-2 pass. M-P30 fails (MAIN-N18).
- **Gate:** Mac checks are clean. Helper VM: the race suite is green; coverage 89.0%.
- **MAIN-N18 (S2, BUG):** M-P30 drops null optionals inside `Schema.Validate`, but callers keep the original bytes. Structured output can then hold `"note":null` against its schema, and raw or MCP tools receive nulls their schema forbids.
- **Round 3b, platform:**
  - **M-P31:**
    - `Schema.Validate` goes back to pure validation.
    - New `Schema.Normalize` and `Set.Normalize`. A null stays when the property's schema could accept it.
    - The loop normalizes once and uses those bytes for validation, hooks, permissions, execution and the structured output. The history keeps the model's original input.
  - **M-C23 hardening:** the spin loop gets a 10 s failure deadline.
- **MAIN-N19 (S3, QUALITY; live batch B3 and cassette `usage_cache.json`):** OpenRouter Gemini reports cache hits with `cached_tokens` ≈ `cache_write_tokens` ≈ prompt. A-R03 maps them to writes, so the cache-read share misses them, which explains the drop from 40.2% to 16.3%. Fix M-P32: overlapping tokens count as reads, and the parts still sum to the prompt.
- **Notes for the maintainer (S4):**
  - OpenRouter lists Claude 4.6–4.8 at 1M / 128k, but they keep the 200k / 64k fallback.
  - A 1M window lets compaction wait until about 800k tokens, which makes every call expensive. A token cap on compaction is proposed as an maintainer decision.

## Round 3b result (2026-12-01)
- **Verdict (tack-verifier):** M-P31, M-P32 and the M-C23 guard pass. Main is ready to commit.
- **Gate:**
  - Mac: gofmt, lint, tidy, govulncheck and gitleaks are clean.
  - Helper VM: the race suite is green; coverage 89.0%.
- **MAIN-N20 (S4, DOC):** the overlap in OpenRouter usage is billed as a read plus a write. The A-R32 and `mapUsage` wording now say so.
- **Gemini production setting (live B4):**
  - Keep `cache: explicit`, and send OpenRouter routing `{"order":["google-ai-studio"],"allow_fallbacks":true}` through `openaichat.Config.Routing`. AI Studio comes first, with failover kept. This is about half the cost of the unpinned setting.
  - The CLI's tack.json has no routing key yet (an maintainer item).

## Live checks (maintainer budget: $6 on OpenRouter for this review, counted from 2026-12-01, plus the local model)
| Date | Check | Result | Spend (running) |
|---|---|---|---|
| 2026-12-01 | Public model list (no key) | Claude Sonnet 5.5 on OpenRouter: 1,000,000-token window, 128,000 output; Gemini 3.8 Flash: 1,048,576 and 65,536 → MAIN-N14 | $0.00 |
| 2026-12-01 | M-C03 tool-message cache marks, live | OpenRouter accepts the content parts (HTTP 200). Claude's cache read grows per tool turn (535 → 593 → 649 → 705). Gemini prompts were too small to cache | $0.01 |
| 2026-12-01 | `tack eval` v1, reps 3, M1 → now | Claude Sonnet 5.5: 95% → 95%, cache share 47.1% → 47.7%, cost $0.18. Gemini 3.8 Flash: 85% → 80%, cache share 40.2% → 16.3% (one run; A/B pending), cost $0.070 → $0.043 | $0.24 |
| 2026-12-01 | Local Qwen 3.8 27B on llama.cpp (free) | 15/20 → 14/20, structured output 66.7% → 85.7%, cache share 77.2% → 74.4%. `structured-recursive-tree` still fails `agent_unavailable` | $0.24 |
| 2026-12-01 | llama.cpp over-window error body | HTTP 400 `exceed_context_size_error` (captured for M-C09) | $0.24 |
| 2026-12-01 | `output_config.effort` on OpenRouter's Anthropic endpoint | Accepted (low, medium, high, xhigh, max) → effortStyle for the M-P27 profiles | $0.24 |
| 2026-12-01 | Gemini 3.8 Flash cache A/B: explicit marks (A) vs automatic (B); ~7.8k-token system prompt, 7-call tool task, 3 runs each | All runs pass. Mean cost A $0.0243 vs B $0.0236: no measurable benefit from marks. A is erratic: cache writes, and full misses after a write. B reads about 4k tokens per call steadily. More pairs needed before changing the profile | $0.39 |
| 2026-12-01 | llama.cpp with a recursive output schema (free) | `items: {"$ref":"#"}` → HTTP 500 "JSON schema error … unsupported $ref #"; a plain object → 200 with a correct tool call. Cause of the qwen `agent_unavailable` → M-P29, M-C20 | $0.39 |
| 2026-12-01 | llama.cpp: a `$defs` cycle versus a root `#` (free) | `items: {"$ref":"#/$defs/Root"}` → HTTP 200 and a correct full tree; `items: {"$ref":"#"}` → HTTP 500 "unsupported $ref #". Only the root reference is unsupported → MAIN-N16, M-C21 | $0.39 |
| 2026-12-01 | Gemini 3.8 Flash cache A/B, batch B3: 5 more pairs at 7.8k tokens plus one pair at 20.7k | All 12 runs pass. Over 8 pairs: explicit (A) mean $0.0237, median $0.0294, range $0.012–0.032, bimodal; automatic (B) mean $0.0261, median $0.0263, range $0.018–0.029. 20.7k prompt: A $0.069, B $0.044. In A's cheap runs, every call reports cached ≈ written ≈ prompt at about 1/6 of the uncached price: these are cache hits, which A-R03 labels as writes → MAIN-N19, M-P32. Next: pin the OpenRouter provider (B4) | $0.752 |
| 2026-12-01 | Gemini explicit cache with a pinned OpenRouter provider, batch B4 (3 runs per pin, 7.8k prompt) | Explicit marks pinned to `google-ai-studio`: $0.0124, $0.0129, $0.0120 (calls after the first cost about 1/6 of a cold call). Pinned to `google-vertex`: $0.0304, $0.0295, $0.0292 (a write, then a full miss). Automatic pinned to AI Studio: $0.0186, $0.0190. Raw usage on AI Studio: the first use reports cached 7723 = written 7723 and is billed at the read price plus the write price; later calls report cached 7723, written 0. Explicit marks + AI Studio cost about half of the unpinned automatic mode | $0.918 |

## Not yet checked (for the verifier)
- **Engine:**
  - adversarial event-invariant tests;
  - a backoff that would pass the deadline skips the `OnUnavailable` fallback (`call.go:96-98`);
  - `Retry-After` is uncapped;
  - `MaxTokens` compares with `>=`;
  - denied calls are counted;
  - the schema is validated twice per call;
  - `</untrusted-content>` is not escaped inside the wrapper;
  - tool workers outlive `Run` after the grace period;
  - image size is unbounded;
  - log keys against §12.9;
  - concurrency across Agents on one session.
- **Providers:**
  - openaichat index reuse with new ids, and the 1 MiB SSE line cap;
  - OpenRouter `metadata.raw` errors and context-length classification;
  - 402 and 408 mapping differs between the wires; `retry-after-ms`;
  - Ollama effort;
  - `MaxTokens` is not clamped to `MaxOutputTokens`;
  - tool caching with an empty system prompt;
  - `Config.Headers` secrets are not redacted; `Set-Cookie` values in cassettes.
- **Tools and state:**
  - frontmatter: BOM and YAML aliases;
  - skill: listing size and symlinks;
  - Fork: `CreatedAt` and a cut in the middle of a tool round;
  - filestore: Delete racing Append, directory fsync, one bad meta.json breaking List;
  - `WithStrict` with optional fields;
  - `RelaxRefCycles` edge cases.
- **Surface:**
  - an anthropic config with no key variable;
  - chat: an unknown `--resume` id, and a second Ctrl+C during wind-down;
  - NDJSON streaming overhead.
