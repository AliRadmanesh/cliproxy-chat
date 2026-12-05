# Architecture

## Goal
One process/one image: serves the proxy API and a chat UI. Phone-usable, installable PWA. Idle RAM target < 80 MB.

## Options
| | A. Wrapper binary (start here) | B. Embed via `sdk/cliproxy` | C. Fork upstream |
|---|---|---|---|
| Process | wrapper + child/sidecar CLIProxyAPI | single | single |
| Upstream updates | trivial (bump image/tag) | go.mod bump, API drift risk | merge pain |
| Effort | lowest | medium | highest |

**Decision: A first, move to B once stable.** Upstream ships `sdk/` (see `cliproxyapi/docs/sdk-usage.md`, `sdk-advanced.md`, `examples/`) so B is realistic. Avoid C.

## Layout (Option A)
```
browser/phone ──HTTPS──> chat-server (Go)
                          ├─ /            embedded SPA (//go:embed web/dist)
                          ├─ /auth/*      login, session cookie
                          ├─ /api/chat    SSE; runs the agentic search loop
                          └─ /v1/*        reverse proxy -> CLIProxyAPI (127.0.0.1:8317), auth-gated
```
CLIProxyAPI binds to localhost only; chat-server is the only public listener.

## Components
- **chat-server (new, `chat/`)**: stdlib `net/http`, `embed.FS`, `httputil.ReverseProxy`. Session auth (argon2/bcrypt password from env, signed cookie). 
- **Web UI (new, `chat/web/`)**: Preact + Vite, PWA manifest + service worker. Markdown + code highlight, streaming render, model picker, search-step display (collapsible "searched for X").
- **Storage**: v1 browser IndexedDB only (no server state). v2 optional SQLite via pure-Go `modernc.org/sqlite` for cross-device history.
- **Search backends**: see `web-search.md`.

## Deploy (Hamravesh)
- Multi-stage Dockerfile: node build UI -> go build (CGO off) -> distroless/alpine. One image runs both processes (tiny supervisor) or two containers in one pod.
- Persist CLIProxyAPI `auths/` dir on a volume (OAuth tokens).
- Disable ingress proxy buffering for SSE; raise idle/read timeout (>=300s).
- Secrets via runtime env (not build args).

## API surface used
- Claude format `POST /v1/messages` (needed for native `web_search` server tool + thinking).
- OpenAI format `POST /v1/chat/completions` for non-Claude models.
- `GET /v1/models` for picker.

## UI stack: Preact + Vite
Preact (~4 KB gz) + Vite, plain CSS, no component lib. Native platform first: `<dialog>`, `<details>` (collapsible search steps), `<select>` (model picker), `inert`/`:focus-visible` for a11y; CSS logical properties for RTL. Deps: `preact`, `marked` (markdown), `highlight.js/lib/core` + few languages (lazy), `idb-keyval` (history), `vite-plugin-pwa`. Pin versions. Supersedes ui-sdk/React (too heavy, beta, unstyled). Svelte 5 was runner-up (bigger runtime floor, smaller ecosystem here).

## Users (simple, 9router-style)
CLIProxyAPI only has a flat `access.api-keys` list (no names, disable flag or model allowlist; it does expose `/v8/management/observability/usage/api-keys`). 9router's "users" are just named API keys with `isActive` + an allowlist. We copy only that, in the wrapper:
- SQLite `users(id, name, key_hash, active, allowed_models, created_at)`. No roles, budgets or billing.
- Admin password (env) can create / disable / delete users; creating one shows the key once (store hash only).
- User logs into the chat UI with their key (no separate password system).
- Wrapper checks key + active + model allowlist, then forwards to CLIProxyAPI using one server-side client key (never exposed).
- Per-user usage: log request counts/tokens in SQLite. Optional later: simple per-user rate limit.
