# cliproxy-chat

One small Go binary: **CLIProxyAPI** (OAuth-subscription proxy) + **embedded chat web UI** with agentic web search. Mobile-friendly PWA, single pod, low RAM.

- `cliproxyapi/` — upstream clone (router-for-me/CLIProxyAPI, depth 1), starting point. Go module `github.com/router-for-me/CLIProxyAPI/v8`, has `sdk/cliproxy` for embedding.
- `docs/` — design docs. Start with `docs/architecture.md`.

Docs: [architecture](docs/architecture.md) · [web search](docs/web-search.md) · [roadmap](docs/roadmap.md) · [risks](docs/risks.md)

Skills (project-local, `.claude/skills/`): `ui-sdk` (all UI work) and `security-audit` (gate per milestone). Mandatory — see `CLAUDE.md`.
