# Security review, 2026-12-04 (pre-deploy pass)

**Honest scope.** This is a single-reviewer, source-first read of the code that touches the trust boundaries, plus tests. It is **not** the multi-agent six-phase `security-audit` full-audit workflow that `CLAUDE.md` asks for at each milestone gate, and it produced no `findings.json` or coverage ledger. Treat the M1/M2/M3 gates as **partially satisfied**: run `/security-audit` in full-audit mode if you want the formal gate before exposing this to people you don't trust.

Reviewed in depth: `internal/server/*` (auth, `/v1` proxy, `/api/chat`, admin), `internal/auth`, `internal/config`, `internal/search/fetch.go` (SSRF), `deploy/entrypoint.sh`, `Dockerfile`, `internal/supervisor`.
Not reviewed in depth: `internal/agent/*` beyond the untrusted-content wrapping, search providers, `internal/users` SQL, the Preact SPA (markdown rendering relies on DOMPurify + CSP, only checked at the header level), and `cliproxyapi/` itself.

## Findings

| # | Milestone | Severity | Finding | Status |
|---|---|---|---|---|
| 1 | M1.5 | **High** (for restricted users) | **Model-allowlist bypass via JSON parser differential.** The `/v1/*` gate read `model` with Go's `encoding/json` (last duplicate key wins, case-insensitive match). CLIProxyAPI reads it with gjson (first exact match). `{"model":"blocked","model":"allowed"}` passed the gate and ran `blocked`. Impact: a restricted user reaches models the admin withheld. | **Fixed** in `handlers.go` (`requestModel`: rejects duplicate / differently-cased `model` keys, non-object and truncated bodies for restricted users). Regression test in `TestAdminUserLifecycleAndAllowlist`. |
| 2 | M2 | Low | `fetch_url` SSRF block-list missed `0.0.0.0/8`, `192.0.0.0/24`, `198.18.0.0/15`, `240.0.0.0/4`. | **Fixed** (`fetch.go`, `TestBlockedIPs`). Dial-time check on the resolved IP, no proxy, and a re-check on every redirect hop were already in place. |
| 3 | M2 | Medium (cost / availability) | No limit on concurrent `/api/chat` turns per caller; one key could fan out unbounded upstream calls. | **Fixed**: 3 concurrent turns per caller (`inflight` in `session.go`), 429 beyond that. Test `TestInflightCap`. No token-rate limit yet. |
| 4 | M1 | Low, accepted | Sessions are stateless 30-day HMAC cookies; no server-side revocation. Deactivating a user is immediate (DB re-check per request), but a stolen *admin* cookie lives until expiry. | **Accepted.** Rotate `session.key` (or set a new `CHAT_SESSION_SECRET`) to log everyone out. |
| 5 | M1 | Low, accepted | Upstream error text is shown to the user in the SSE `error` event. | **Accepted**; may reveal upstream provider messages, not secrets. |
| 6 | M1 | Low, accepted | `UPSTREAM_KEY` is written to `/data/cliproxy.yaml` (0600, owner `app`) so the child can read it. | **Accepted.** The child gets a minimal env, so it never sees the admin password or search keys. |
| 7 | M1 | Info | Admin auth is a single shared password compared by SHA-256 digests in constant time, with 5 failures/minute/IP. Strong random 12+ chars is enforced only by length. | Use a long random password. |

| 8 | M3 | Info | **Chat sync** (added after this review's first pass): per-caller scoping on every query, session-cookie auth only (Bearer keys rejected), id validated (`^[A-Za-z0-9_-]{1,64}$`), future timestamps clamped (24 h) so a client can't win every conflict, 2000 chats / 256 MB per owner, 32 MB body cap, user deletion purges their chats. Isolation and auth are covered by `TestSyncIsolationAndAuth` and `users/chats_test.go`. | Reviewed by me only. Chats are stored in plaintext. |

## Checked and found sound
- `/v1/*` strips `Cookie`, `Authorization`, `X-Api-Key`, `X-Forwarded-For`, `Forwarded` and injects the server key; the upstream only listens on `127.0.0.1:8317`.
- Bearer user keys authenticate `/v1/*` only, never `/api/*` (tested).
- CSRF: `SameSite=Strict`, `HttpOnly`, `Secure` by default, plus an `Origin` vs `Host` check on state-changing requests (an `Origin: null` is rejected).
- Keys stored as SHA-256 hashes; shown once at creation.
- Fetched pages and search results are wrapped as untrusted data; CSP blocks remote images (exfiltration channel) and inline script.
- Container runs as uid 10001; `/data` files are 0600.

## Deploy preconditions (from this review)
1. Terminate TLS at the ingress; keep `CHAT_COOKIE_SECURE=true`.
2. Set `CHAT_TRUST_PROXY=true` **only** when behind an ingress that appends the real client IP to `X-Forwarded-For` (otherwise every login attempt shares one rate-limit bucket); never set it when directly exposed.
3. `CHAT_ADMIN_PASSWORD`: long and random. Never reuse it as a user key.
4. Do not publish port 8317; only 8080.
5. Re-run the tests after any change to `/v1`, `fetch_url` or auth.
