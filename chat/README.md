# chat/

The Go server that fronts CLIProxyAPI. Stdlib `net/http` plus one dependency (`modernc.org/sqlite`, pure Go).

```
main.go                     wiring: config -> store -> agent -> HTTP server (+ optional child supervisor)
internal/config             env-var config
internal/auth               HMAC-signed session cookie
internal/users              SQLite: users (named keys), usage counters
internal/upstream           client for CLIProxyAPI with the server-side key
internal/search             Searcher providers (tavily/brave/searxng/ddg), Chain fallback, SSRF-guarded Fetcher
internal/agent              one chat turn: level 1 (Claude native) -> levels 2-4 tool loop; SSE event contract
internal/server             routes, login, /v1 gate+proxy, /api/chat SSE, admin API
internal/supervisor         runs CLIProxyAPI as a child (replaced in M4)
web/                        Preact SPA (see web/README.md); web/embed.go embeds web/dist
```

Run tests without installing Go (caches persist in named volumes, so repeat runs take seconds):
```
docker run --rm -v "$PWD":/src -v cliproxy-gomod:/go/pkg/mod -v cliproxy-gobuild:/root/.cache/go-build -w /src golang:1.26-alpine go test ./...
```
With Go installed: `(cd web && npm ci && npm run build) && go test ./... && go run .` (needs the env vars in `../.env.example`).
