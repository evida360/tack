# tack

tack is a Go library that gives any Go service a Claude-Code-class agent harness.
It works with any Anthropic- or OpenAI-compatible model: direct, through OpenRouter,
through a gateway, or self-hosted. It also ships the `tack` command-line tool.

Status: M1 complete; M2 and M3 on branches `m2` and `m3`.

## Documents
- docs/BLUEPRINT.md: what is built and how (the source of truth)
- docs/PROGRESS.md: where the work stands
- docs/DECISIONS.md: why things are the way they are
- docs/owner/README.md: the owner's guide
- AGENTS.md and CLAUDE.md: instructions for coding agents

## Develop
Run `make tools`, then `make check`.

## Network
If proxy.golang.org is unreachable, set GOPROXY=https://proxy.golang.org,https://goproxy.io,direct and GOTOOLCHAIN=auto.
