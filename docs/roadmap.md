# Roadmap

> Implementation state: see [status.md](status.md) (M1, M1.5, M2 and M3 built; M4 skipped; formal security gates outstanding, manual review done; see deployment.md).

## M0 — Recon (0.5 day) — DONE 2026-12-02, see [m0-results.md](m0-results.md)
- Build + run `cliproxyapi/` locally; confirm `/v1/messages` streaming with existing auth.
- Read `docs/sdk-usage.md`, `internal/cache/claude_web_search_result_cache.go`, `internal/runtime/executor/*` web_search paths.
- **Test: native `web_search` tool through proxy** (curl). Decides ladder start.

## M1 — Wrapper + chat MVP (weekend)
- `chat/` Go server: embed SPA, login, reverse proxy `/v1/*`.
- SPA built with **Preact + Vite** (plain CSS, native elements): streaming chat, model picker, markdown, IndexedDB history, PWA manifest.
- Dockerfile + Hamravesh deploy, SSE verified from phone.
- **GATE: `security-audit` skill, full audit -> `docs/security/m1/`** (auth, proxy exposure, Docker).

## M1.5 — Simple users
- SQLite users table, admin page, key login, per-user model allowlist + active flag. See architecture.md#users. Included in M1's security-audit gate scope.

## M2 — Web search ladder
- `/api/chat` SSE endpoint, Searcher interface, level 1 passthrough, levels 2–4, agent loop, SSRF guard.
- UI: search-step timeline, citations.
- **GATE: `security-audit` skill, full audit -> `docs/security/m2/`** (SSRF in `fetch_url`, prompt injection, SSE endpoint).

## M3 — Polish
- Optional SQLite sync, file/image upload, system prompts/personas, usage display (CLIProxyAPI management API).

- **GATE: `security-audit` -> `docs/security/m3/`**.

## M4 — Single process
- Replace child process with `sdk/cliproxy` embed. Measure RAM.

## Open questions
- ~~Does OAuth path allow native web_search?~~ **Yes** (web_fetch not tested).
- ~~UI framework~~ decided: Preact + Vite, no component lib.
- ~~Multi-user~~ decided: simple named-key users only (no roles/billing).
