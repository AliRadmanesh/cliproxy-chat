# Risks

1. **Auth is mandatory.** Proxy holds subscription OAuth tokens; open UI = anyone burns quota. Login + CLIProxyAPI on localhost only + rate limit. Prefer Tailscale / Cloudflare Access in front.
2. **ToS.** Routing a Claude/other subscription through a proxy for a multi-user chat product may violate provider terms. Personal use only until reviewed; do not publish as a hosted service.
3. **SSE buffering** at Hamravesh ingress/nginx -> disable buffering, long timeouts.
4. **SSRF** in `fetch_url` -> IP allowlist checks, no redirects to private ranges.
5. **Prompt injection** from fetched pages -> treat tool results as untrusted; no side-effecting tools exposed.
6. **Upstream drift** -> pin CLIProxyAPI version; keep wrapper decoupled (Option A).
7. **Secrets** -> runtime env only (Hamravesh build args are not runtime env).

## Process control
Security is enforced by the `security-audit` skill gate at each milestone (see `CLAUDE.md`, `docs/roadmap.md`). Reports go to `docs/security/<milestone>/`.
