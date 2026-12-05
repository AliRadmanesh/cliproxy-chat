# cliproxy-chat

Go binary = CLIProxyAPI (`cliproxyapi/`, upstream clone) + embedded chat UI (`chat/`) with agentic web search. Read `docs/` first (architecture, web-search, roadmap, risks).

## Required skills (project-local, `.claude/skills/`)
Using it is a **mandatory step**, not optional:

| Skill | Use | When |
|---|---|---|
| `security-audit` | Security review of auth, reverse proxy, `fetch_url` (SSRF), SSE endpoint, Docker/deploy, prompt injection from fetched pages. | Gate at end of every milestone + before every deploy |

## Workflow gates
1. Milestone M1, M2, M3 each end with a `security-audit` run (full audit mode, output to `docs/security/<milestone>/`). Fix or document every finding before moving on.
2. Quick `security-audit` guidance-mode pass on any change touching: auth/session, `/v1/*` proxy, `fetch_url`, search providers, Dockerfile, env/secrets.
3. No deploy without a clean (or accepted-risk-documented) audit of the current code.

## Rules
- UI: Preact + Vite, plain CSS, native elements first; no component lib. Pin versions.
- Don't modify `cliproxyapi/` unless unavoidable; keep wrapper decoupled (see docs/architecture.md).
- Never read `.env*` or `auths/` contents.
