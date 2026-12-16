# TACK

<img align="right" width="180" src="docs/assets/tack-gopher.svg" alt="The tack gopher: a Go gopher holding a giant red pushpin that it has tacked into the ground">

TACK is a Go library that gives a Go service a Claude-Code-class agent harness: a loop that calls a model, runs its tools in parallel, keeps a session, compacts long conversations and reports what it cost. It works with any Anthropic- or OpenAI-compatible model: direct, through OpenRouter or a gateway, or self-hosted (llama.cpp, vLLM, Ollama). It is not a wrapper around one vendor's SDK. It also ships the `tack` command-line tool.

The Go module is `github.com/evida360/tack`; packages and the command are written in lowercase.

## What TACK is
TACK is built for services that run many agent sessions at once, on networks that are not always reliable, and where cost and answer quality matter more than speed.

- **Providers:** OpenAI-compatible chat completions (OpenRouter, llama.cpp, vLLM, Ollama) and Anthropic Messages (direct, through OpenRouter, or through a gateway), each with its quirks handled: reasoning replayed byte for byte, prompt caching, reported cost, error mapping and retries.
- **Agent loop:** parallel tool calls, retries with backoff and fallbacks, budgets (turns, tool calls, tokens, cost, duration), structured output through a submit tool with corrective retries, hooks around model and tool calls, and an append-only transcript that keeps each provider's cache valid.
- **Tools:** typed tools from Go structs with schemas inferred and every input validated against the schema the model saw.
- **Sessions and context:** a file store and a memory store, resume, and compaction with a summary.
- **Skills:** loaded from Markdown with front matter.
- **Eval:** a scenario suite with worst-of-N grading, a cost cap and JSON and Markdown reports.
- **CLI:** `tack doctor`, `run`, `chat`, `eval` and `models`, with localized output (English default; `TACK_LANG` selects a locale such as Persian).
- **More:** hooks and permissions, subagents, MCP, web tools, interaction tools, and the `tack code` coding agent with file and shell tools, a sandbox and checkpoints (see Status).

## Status
`main` holds the whole product (v0.5.4). The public repository publishes the tag `v0.5.4`; the milestone and patch tags in the table below were withdrawn on 2026-12-15, so the table records the history behind the current tree.

| Release | Milestone | What it added |
|---|---|---|
| v0.1.0 | M1 | The engine and providers (OpenRouter, Anthropic, OpenAI-compatible, llama.cpp, vLLM, Ollama), tools and schemas, sessions and compaction, skills, eval, and the CLI commands `doctor`, `run`, `chat`, `eval` and `models`. |
| v0.2.0 | M2 | Hooks (Claude-Code-compatible command hooks) and permissions, subagents, the MCP client, web tools (`web_fetch` behind an SSRF guard, `web_search`, provider-native search), and interaction tools (ask the user, plan mode, task list). |
| v0.3.0 | M3 | The `tack code` coding agent: `Read`, `Write`, `Edit`, `Glob`, `Grep` and `Bash` tools, an OS sandbox, file checkpoints with `/rewind`, project instructions (`AGENTS.md`, `CLAUDE.md`), and the coding eval suite. |
| v0.3.1 | — | A security fix: Bash deny rules hold against more wrapper and shell forms (`env`, `sudo`, `bash -c` behind options). |
| v0.3.2 | — | A security fix: the Bash checks read `eval`, `find` and `xargs`, so their writes and deny rules are no longer missed. |
| v0.3.3 | — | A security fix: the Bash checks see through command runners (`strace`, `flock`, `watch`, `su -c`, `ssh`, `parallel` and others), more shells, shells that read stdin, and builtins that run text as code. |
| v0.4.0 | — | Host integration fixes: model-call hooks on every provider call, a Retry-After cap, a per-run system prompt, submit description and upstream error text. |
| v0.5.0 | — | Web search for Claude on OpenRouter's Messages API (`openrouter:web_search`); options on the Anthropic wire now select OpenRouter's form (breaking). |
| v0.5.1 | — | The first tag of the public repository; the whole product above. |
| v0.5.2 | — | Dependency and toolchain bumps for the Go vulnerability scan: `net/http` go1.26.12 and `golang.org/x/net` v0.64.0 (GO-2026-7049…7052). |
| v0.5.4 | — | The public history is one commit dated in UTC; no functional change. |

docs/PROGRESS.md has the current state, and CHANGELOG.md the details.

## Install
As a library:

```sh
go get github.com/evida360/tack@v0.5.4
```

The command line tool (Go 1.26 or newer):

```sh
go install github.com/evida360/tack/cmd/tack@v0.5.4   # or @latest
# or, from a checkout:
go build -o tack ./cmd/tack
```

## Quick start: library
One agent with one typed tool, on OpenRouter, with a cost cap. This program was compiled against this repository; the same shapes are used in `examples/runner-seam` (a host port with six events, a spend guard and a submit tool) and `examples/callback-seam` (callbacks instead of a runner).

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/provider/openaichat"
	"github.com/evida360/tack/tool"
)

type weatherIn struct {
	City string `json:"city" jsonschema:"the city name"`
}

func main() {
	provider, err := openaichat.New(openaichat.Config{
		BaseURL: "https://openrouter.ai/api/v1",
		APIKey:  os.Getenv("OPENROUTER_API_KEY"),
		Dialect: openaichat.DialectOpenRouter,
	})
	if err != nil {
		log.Fatal(err)
	}
	weather, err := tool.New("get_weather", "Returns the weather of a city.",
		func(_ context.Context, in weatherIn, _ tool.Call) (tool.Result, error) {
			return tool.TextResult("sunny, 20°C in " + in.City), nil
		})
	if err != nil {
		log.Fatal(err)
	}
	agent, err := tack.New(tack.Config{
		Provider: provider,
		Model:    "google/gemini-3.8-flash",
		Effort:   llm.EffortLow,
		Tools:    []tool.Tool{weather},
		Budget:   core.Budget{MaxCostUSD: 0.05},
	})
	if err != nil {
		log.Fatal(err)
	}
	out, err := agent.Run(context.Background(),
		tack.RunRequest{Input: []llm.Block{llm.TextBlock("What is the weather in Tokyo?")}},
		func(ev core.Event) {
			if ev.Type == core.EventTextDelta {
				fmt.Print(ev.Text)
			}
		})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("\n%d turns, cost $%.4f (known: %v)\n", out.Turns, out.Usage.CostUSD, out.Usage.CostKnown)
}
```

For tests and demos, `tacktest.ScriptedProvider` replays scripted model answers with no network.

## Quick start: CLI
`tack doctor --init` writes an example `tack.json`. A provider names the environment variable that holds its key; keys are never stored in the file.

```json
{
  "providers": {
    "openrouter": {
      "wire": "openai-chat",
      "baseURL": "https://openrouter.ai/api/v1",
      "apiKeyEnv": "OPENROUTER_API_KEY",
      "dialect": "openrouter",
      "routing": {"order": ["google-ai-studio"], "allow_fallbacks": true}
    },
    "local": {"wire": "openai-chat", "baseURL": "http://127.0.0.1:8000/v1", "dialect": "vllm", "idleTimeout": "180s"}
  },
  "default": {"provider": "openrouter", "model": "google/gemini-3.8-flash", "effort": "low"}
}
```

`routing` is optional and only valid on `openai-chat` providers; it is sent unchanged as OpenRouter's `provider` preferences. `TACK_PROVIDER`, `TACK_MODEL`, `TACK_EFFORT` and `TACK_CONFIG` override the file.

```sh
tack doctor                      # checks the configuration, the network, the key, the model and tool calling
tack run "Write a haiku"         # one run; --json prints one JSON line per event
tack run --output-schema schema.json --out result.json "Extract the person: Sara is 30."
tack chat --session-dir ./sessions            # an interactive session; --resume <id> continues one
tack models --remote --provider openrouter    # lists the models the provider offers
TACK_LIVE=1 tack eval --models openrouter/google/gemini-3.8-flash --max-usd 5
tack code                        # the coding agent
```

Flags (`tack <command> --help` prints them):

| Command | Flags |
|---|---|
| `doctor` | `--config`, `--init` |
| `run` | `--config`, `--json`, `--output-schema`, `--out` |
| `chat` | `--config`, `--session-dir`, `--resume` |
| `eval` | `--suite` (default `testdata/eval/v1`), `--models`, `--reps` (default 3), `--all-reps`, `--max-usd`, `--out` (default `eval-out`), `--config` |
| `models` | `--provider`, `--remote` |
| `code` | `--model`, `--provider`, `--mode`, `--add-dir`, `--resume`, `--continue`, `--no-sandbox`, `--print` |

Without `TACK_LIVE=1`, `tack eval` runs the scenarios on a scripted provider and says so.

## Cost and quality controls
- **Effort:** `minimal`, `low`, `medium`, `high`, `xhigh` or `max`, mapped per model profile to what each wire accepts.
- **Budgets:** `core.Budget` limits a run: `MaxTurns`, `MaxToolCalls`, `MaxTokens`, `MaxCostUSD` (enforced on the known cost, a lower bound, even when some calls report no cost), `MaxDuration` and `PerTool`.
- **Compaction:** a long session is summarized into a new segment once it passes the smallest of 0.8 × the context window, the window minus the output limit, and `TokenCap` tokens (default 200,000), so a million-token window does not carry its whole size in every call. The summary call reuses the conversation's cached prefix. `core.CompactionConfig` sets the threshold, the summariser model and the cap.
- **Prompt caching:** up to three cache marks per request on the wires that take them (the system prompt, the end of the previous request, the last block); the transcript is append-only so the cached prefix holds. The eval report shows the cache-read share.
- **Cost:** a cost the provider reports is used; otherwise it is computed from the model profile, and an unknown cost is shown as `?`, never as zero.
- **OpenRouter routing:** your choice, with no default. With Gemini explicit caching, OpenRouter's `google-ai-studio` endpoint measured about half the cost of unpinned routing (live, 2026-12-01).

## Benchmarks
### Answer quality (live)
`tack eval` suite v1: 20 cases, 3 reps each, worst of three counts, graded on 2026-12-02.

| Model | Pass rate | Structured output | Cost per suite run | p95 latency | Cache-read share |
|---|---|---|---|---|---|
| openrouter-claude/anthropic/claude-sonnet-5.5 | 100.0% | 100.0% | $0.1689 | 4150 ms | 32.6% |
| openrouter/google/gemini-3.8-flash | 95.0% | 100.0% | $0.0477 | 19675 ms | 0.0% |
| qwen/qwen3.8-27b | 100.0% | 100.0% | $0.0000 (self-hosted) | 4803 ms | 85.8% |

The one Gemini failure is a wrong time in an answer (`parallel-mixed-tools`, rep 2). Claude ran with `effort: low`; in our runs the model's default effort cost about 37% more on this suite.

### Engine (Go benchmarks)
`make bench` on a 16-core linux/amd64 benchmark host (Intel Xeon E5-2680 v4, 2.40 GHz), Go 1.26.10, one run.

| Benchmark | ns/op | allocs/op |
|---|---|---|
| Loop: one turn, no tools (`BenchmarkTurnOverhead`) | 23,414 | 49 |
| Loop: one turn with tool calls (`BenchmarkTurnOverheadTools`) | 130,345 | 86 |
| Loop: one turn over a long history (`BenchmarkTurnLongHistory`) | 231,716 | 567 |
| Loop: time to the first event (`BenchmarkTimeToFirstEvent`) | 8,165 | 51 |
| Anthropic stream, 1,000 text deltas | 25,144,345 | 24,496 |
| Anthropic stream, 8,000 text deltas | 188,358,762 | 193,005 |
| File store: one `Append` | 202,313 | 20 |

The loop adds between about 23 and 231 microseconds per turn, far below a model call. The stream rows include the HTTP and SDK path of a full response, not the parser alone.

### Reproduce
```sh
make bench                                     # the engine table, on your machine
TACK_LIVE=1 tack eval --suite testdata/eval/v1 --models <provider>/<model> --max-usd 5 --out eval-out
```
The second command spends money on a live provider; `eval-out/report.md` has the same columns as the quality table. Add `--all-reps` to run every rep after a failure.

## Development
- `make tools` installs the pinned linter, `govulncheck` and `gitleaks` into `./bin`.
- `make check` is the gate: format, lint, race-enabled shuffled tests, a coverage floor of 85% on library packages, tidy, vulnerabilities and secrets.
- `make bench` runs the benchmarks; `make fuzz-smoke` runs every fuzz target for 10 seconds; `make demo-eNN` runs an epic's demo.

## Documents
- docs/BLUEPRINT.md: what is built and how (the source of truth)
- docs/PROGRESS.md: where the work stands
- docs/DECISIONS.md: why things are the way they are
- docs/maintainer/README.md: the maintainer's guide
- AGENTS.md and CLAUDE.md: instructions for coding agents

## Artwork
The tack gopher in docs/assets (an SVG, and a 512 × 512 PNG for avatars) is based on the Go gopher by Renée French, licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
