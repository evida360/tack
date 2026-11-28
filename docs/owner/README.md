# Owner's guide to tack

This guide is for the owner (Mohsen). It explains how the work runs and what you do at each step. It assumes no Go knowledge. The full detail is in `docs/BLUEPRINT.md`; you do not need to read that to run the project.

## What tack is
tack is a Go library that gives Evida's Go services an agent like Claude Code's:
- it calls tools, many of them in parallel;
- it returns validated structured answers;
- it remembers and compacts long conversations;
- it retries and falls back to other models;
- it supports skills, hooks, permissions, subagents, MCP and web tools;
- later, it adds coding tools.

It works with any model that speaks the Anthropic or the OpenAI protocol: Claude directly, OpenRouter, a gateway, or a model you host yourself. It also has a command-line tool, `tack`, for checks, demos, benchmarks and local coding.

## What you get, and when
| Milestone | Version | What it means for you |
|---|---|---|
| M1 | v0.1.0 | A library ready to put into evida-core and evida-desk later. `tack doctor` checks your setup; `tack eval` compares models on the same tasks with a cost cap. |
| M2 | v0.2.0 | Hooks, permissions, subagents, MCP servers, web fetch and search, plan mode, ask-the-user. |
| M3 | v0.3.0 | `tack code`: a coding agent like Claude Code on a model you choose, with a sandbox and rewind. |

Wiring tack into evida-core and evida-desk is not part of this project for now; examples inside tack show how it will fit.

## How the work runs
- **Sessions.** The work is done by Claude Code sessions. Each session has one job:
  - **Coordinator** (one at a time, strongest model): keeps the progress file, decides what can start, prepares a separate folder (a "worktree") for each story, reviews finished stories and merges them.
  - **Builder** (one per story; several can run at once): builds one small story in its own folder and writes a report, the "handoff file".
- **What you do:**
  - open the sessions and paste the prompts;
  - approve every commit and every push (each one separately);
  - answer the open questions when you can;
  - run the demos at the end of each epic.
- **Memory.** Nothing depends on memory between sessions: everything is written in `docs/`.

## Starting today
1. **Install Go 1.26.11 or later.** On 2026-11-28 your Mac had Go 1.25.4. Check with:
   ```bash
   go version
   ```
2. **Check the Go module download.** In the tack folder:
   ```bash
   go env GOPROXY
   ```
   If downloads fail later, set a fallback (it is also in the README):
   ```bash
   go env -w GOPROXY=https://proxy.golang.org,https://goproxy.io,direct
   ```
3. **Start the coordinator.** Open a Claude Code session in the `tack` folder, choose the strongest model and the highest effort, and paste the coordinator prompt from `docs/BLUEPRINT.md` Appendix A.2. It will tell you that story E00-S01 is ready, create its folder `../tack-E00-S01`, and print a builder prompt.
4. **Start the builder.** Open a second session in `../tack-E00-S01` and paste the builder prompt. Use the model tier the coordinator names (`medium` means a mid-tier model such as Claude Sonnet 5.5; `strong` means the strongest model).
5. **When the builder asks:** approve its commit, then its push. Then go back to the coordinator, which merges the story and prints the next prompts.
6. **More stories.** After the first story, up to three stories can run at once (up to six in the busiest phase). Each needs its own session.

## Your approvals
- **Every commit and every push.** Every session asks you separately each time. Say yes only to what it shows you.
- **Merges and version tags** (v0.1.0, v0.2.0, v0.3.0). The coordinator asks before each one.
- **Changes to the plan.** Any change that alters what users see, money (budgets, costs), data retention or security comes to you first. Small technical corrections are reported to you afterwards.

## Demos: how to see progress yourself
At the end of each epic, the coordinator asks you to run, in the tack folder:
```bash
make demo-e04
```
(with the epic's number). The last line should end with `ok`. Tell the coordinator whether it did; it records the result.

From M1 on you can also run:
- `go run ./cmd/tack doctor`: checks your key, network, model and tool calling, one line in Persian and one in English per check.
- `go run ./cmd/tack eval --suite testdata/eval/v1 --models <ids> --max-usd 5`: compares models; it never spends more than the cap.

## Keys and cost
- **Builders never need keys.** All tests and demos use a scripted fake model.
- **When you need a key:** for doctor, live benchmarks and recording test data. Then copy `.env.example` to `.env` and fill in only what you use (for example `OPENROUTER_API_KEY`). Never commit `.env`; it is ignored by git.
- **Spending is explicit.** Live calls happen only with `TACK_LIVE=1`, and every live run prints its cost.

## When something goes wrong
- **A builder says BLOCKED.** It wrote the question in its handoff file. Open a coordinator session; it decides, or asks you.
- **`make check` is red on `main`.** Nothing merges until it is green. The coordinator opens a small fix story first.
- **Network problems** (GitHub, the Go proxy or OpenRouter unreachable): try your VPN and the `GOPROXY` fallback, then tell the coordinator.
- **A session ran out of context or crashed.** Open a fresh session of the same kind with the same prompt. It continues from the files.

## Open questions waiting for you
Each has a default, so the work does not stop. Answer them when you can (details in BLUEPRINT §20):
- **OQ-01** — License and visibility. Default: private, proprietary.
- **OQ-02** — Legal check on sending data to foreign model APIs. Default: tack stays neutral; each product decides.
- **OQ-03** — Which models to benchmark, and the monthly live budget. Default: Claude Sonnet 5.5, gemini-3.8-flash, a local Qwen; $20 a month.
- **OQ-04** — The GitHub plan, branch protection and CI minutes.
- **OQ-05** — The network setup for GitHub, the Go proxy and OpenRouter.
- **OQ-06** — Which self-hosted model server (vLLM, llama.cpp or Ollama).
- **OQ-07** — Who records the live test data, and with what budget. Default: you, $1 per provider family.
- **OQ-08** — Which web search service to use. Default: Exa, with your key.

## Where things are
| File | What it is |
|---|---|
| `docs/PROGRESS.md` | Where the work stands: what is done, running, blocked |
| `docs/BLUEPRINT.md` | The full plan; sections 1–7 and 16 are the readable overview |
| `docs/DECISIONS.md` | Why each technical choice was made |
| `docs/handoffs/` | One report per finished story |
| `AGENTS.md`, `CLAUDE.md` | The rules every coding session follows |
