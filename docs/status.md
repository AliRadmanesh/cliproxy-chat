# Implementation status

What was built from `roadmap.md`, how it deviates, and what is still open. Code map: `chat/README.md`.

## Done
| Milestone | State |
|---|---|
| M1 wrapper + chat MVP | Go server (`chat/`), Preact SPA (`chat/web/`), session login, gated `/v1/*` proxy, Dockerfile + entrypoint, PWA. |
| M1.5 users | SQLite users (name, sha256 key hash, active, model allowlist), admin dialog, per-user request/token counters. |
| M2 search ladder | `/api/chat` SSE; level 1 Claude native; levels 2-4 Tavily/Brave/SearXNG/DDG behind `Searcher`+`Chain`; shared agent loop; SSRF-guarded `fetch_url`; UI step timeline + citations. |
| M3 polish (part) | Personas/system prompts, image upload, usage display (from our own SQLite, not the CPA management API). |

## UI redesign (2026-12-02)
ChatGPT/Claude-style: collapsible sidebar grouped by date, minimal header with model picker and a `...` popover menu (persona, users, sign out), empty-state starter prompts, assistant text without bubbles, code blocks with language label + copy, collapsed "Searched the web" pill + source chips, retry on errors, jump-to-latest, light/dark. **Composer** is a rounded card whose textarea grows with the text (CSS `field-sizing: content` with a JS fallback) up to 45% of the visible height, paste/drag-drop images, Search pill, round send/stop button, sized to the visual viewport so it stays above phone keyboards. Verified in desktop and 390px-wide Chrome; not on a real iOS/Android keyboard.

## Not done / deviations
- **M0 recon**: run, see `m0-results.md`. Level 1 is *probed lazily* (no startup probe): first failure before any text marks it down for 10 min and the turn falls to level 2. Limitations: no `pause_turn` resume, and history is text-only (encrypted search blocks are not replayed).
- **M3 optional SQLite sync**: done (2026-12-04, `CHAT_SYNC`, default on). See below.
- **M4 embed (`sdk/cliproxy`)**: skipped; needs RAM measurement on a real deploy. Supervisor child process is used.
- **Readability**: `go-readability` dropped for a ~20-line stdlib HTML->text extractor (`search/fetch.go`).
- **Agent loop API**: levels 2-4 use `/v1/chat/completions` (works for every model), not `/v1/messages`.
- **Remote markdown images are blocked** (CSP + DOMPurify): a prompt-injected page could otherwise exfiltrate the chat through an image URL.

## Verification state
- `go mod tidy` done (`chat/go.sum` created; Go bumped to 1.26 because `modernc.org/sqlite` v1.64 needs it). `go vet` + `go test ./...` pass for `search`, `agent`, `auth`, `server`, `users` (real SQLite).
- **End-to-end run (2026-12-02)**: real `chat` server in front of the real CLIProxyAPI with one Claude OAuth credential: SPA served, admin login, `/api/models`, `/api/chat` with native search (search_start, search_result, citations, usage, done), restricted user (model filtering, 403 on disallowed model and on admin API), user key as Bearer on `/v1/messages` (allowed OK, disallowed 403), usage counters recorded.
- **Not verified**: the Docker image build and `deploy/entrypoint.sh` (child-process mode with v8 config keys), the UI in an actual browser (only its API was exercised), Tavily/Brave/SearXNG live.
- Running Go here: no local Go; use `golang:1.26-alpine` with named volumes for the module and build caches (second runs take seconds).

## Chat sync (2026-12-04)
`users/chats.go` + `server/sync.go` (`GET /api/sync?since=`, `PUT|DELETE /api/sync/{id}`), client in `web/src/store.js`. IndexedDB stays the UI's source; changes are queued and pushed in the background, pulled on login, tab focus and reconnect. Last-write-wins per chat by client time, server `seq` cursor, tombstones for deletes, local copy is dropped when a browser switches accounts. Verified: Go tests, a two-device + offline + account-switch simulation against the built container, and a real Chrome load (pull + push requests, no errors). Not synced: personas, settings.

## Pre-deploy pass (2026-12-04)
- Docker: the full image now builds (network restored) and runs with the real CLIProxyAPI binary: proxy starts on 127.0.0.1:8317 with our rendered config, chat server reaches it, ~40 MiB idle RAM. Earlier offline check:: `entrypoint.sh` renders `/data/cliproxy.yaml` with keys matching upstream `config.example.yaml`, SPA served with CSP headers, admin login works, `/v1/*` 401 when signed out, `/data` files 0600 as uid 10001. The `proxy` stage could not run here (Go module proxy returned 403 in this sandbox); `WORKDIR /data` added to the Dockerfile.
- Manual security review ([security/README.md](security/README.md)): fixed a model-allowlist bypass (duplicate JSON keys), extra SSRF ranges, per-caller concurrent-chat cap. Tests added for all three.
- Deploy steps: [deployment.md](deployment.md).

## Security gates (CLAUDE.md)
Only a guidance-mode `security-audit` pass was done (fixed: image exfil CSP, NAT64/6to4 SSRF ranges). **The formal M1/M2/M3 full audits are still not run; `docs/security/README.md` is a single-reviewer manual pass, not a substitute.** Known accepted/open items for them: stateless 30-day sessions (no server-side revocation; rotate `session.key` to log everyone out), no per-user token/request rate limit on `/api/chat` (concurrency is capped at 3), upstream error snippets are shown to the user, `UPSTREAM_KEY` is written 0600 to `/data/cliproxy.yaml`.
