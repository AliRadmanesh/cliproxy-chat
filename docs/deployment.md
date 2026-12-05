# Deployment guide

One image, one public port (8080). The `chat` server is PID 1 and supervises CLIProxyAPI on `127.0.0.1:8317` inside the same container. State lives on one volume, `/data`.

> **Read first:** [security/README.md](security/README.md). The formal `security-audit` full-audit gate has *not* been run (only a manual review, with fixes). The full Docker image **was** built and run locally (real CLIProxyAPI binary, ~40 MiB idle RAM). What was never tested is a real OAuth login and a live chat, because no provider credential was available in the test environment.

## 0. What you need
- A host or PaaS (Hamravesh, a VPS, etc.) that runs a Docker image, gives you a persistent volume, and terminates HTTPS in front of port 8080.
- A Claude (or other supported) subscription to log in with via OAuth.
- Web search needs no extra keys: only Claude's native search is enabled by default (`SEARCH_ORDER=claude_native`). Other providers exist in the code but are unused and untested live.
- Git with submodules (`cliproxyapi/` is a submodule at v8.1.8).

Region caveat: the server must reach the provider's OAuth and API endpoints. If your host's region or network blocks them, login and requests will fail. This is untested.

## 1. Configuration (environment, never baked into the image)

| Variable | Required | Meaning |
|---|---|---|
| `CHAT_ADMIN_PASSWORD` | yes | 12+ chars, use a long random one. Logs you in as admin. |
| `UPSTREAM_KEY` | yes | Random secret shared by `chat` and the child proxy (`openssl rand -hex 32`). Never shown to browsers. |
| `CHAT_COOKIE_SECURE` | no (default `true`) | Leave `true` behind HTTPS. `false` only for plain-http local tests. |
| `CHAT_TRUST_PROXY` | no (default `false`) | Set `true` when behind an ingress that appends the client IP to `X-Forwarded-For` (needed for per-IP login rate limiting). |
| `CHAT_SESSION_SECRET` | no | 32+ chars. If unset, a key is generated once into `/data/session.key`. Change/delete to log everyone out. |
| `CHAT_SYNC` | no (default `true`) | Store conversations on the server (SQLite in `/data/chat.db`) so they sync across a user's devices. **Stored in plaintext**, so the server admin can read them. `false` keeps history in each browser only. |
| `SEARCH_ORDER` | no | Default `claude_native`. |
| `CHAT_MAX_STEPS` / `CHAT_SEARCH_BUDGET` | no | Agent loop limits (default 8 / 10). |

Set `CHAT_DATA_DIR=/data`, `CHAT_ADDR=:8080` and `CLIPROXY_BIN` already come from the Dockerfile. `.env.example` lists the same names.

## 2. Build and smoke test locally (do this before pushing anywhere)
```sh
git clone --recurse-submodules <your repo> && cd cliproxy-chat
# or, in an existing clone: git submodule update --init
docker build -t cliproxy-chat .          # needs internet for npm + Go modules
cp .env.example .env                     # then fill in the two required values
docker compose up -d
curl -i http://localhost:8080/           # 200, with a Content-Security-Policy header
docker compose logs chat                 # expect "listening on :8080" and no restart loop from cliproxyapi
```
Local http testing needs `CHAT_COOKIE_SECURE=false` in `.env`, otherwise the browser won't keep the login cookie. Remove it for production.

If the build fails at the `proxy` stage, check that `cliproxyapi/` is populated (submodule) and that the build host can reach `proxy.golang.org`.

## 3. Log in the provider (OAuth) once
CLIProxyAPI stores tokens under `/data/auths`. The easiest way to create them is to log in on your own machine with the same image, writing into a volume, then copy the files to production.

```sh
docker volume create ccauth
docker run --rm -it -p 54545:54545 -v ccauth:/data \
  --entrypoint /bin/sh cliproxy-chat -c \
  'printf "config-version: 8\nserver:\n  host: \"0.0.0.0\"\noauth:\n  auth-dir: \"/data/auths\"\n" > /tmp/c.yaml; \
   cliproxyapi -config /tmp/c.yaml -claude-login -no-browser'
```
Open the URL it prints in your browser; the callback goes to `localhost:54545` (published above). Other providers have their own flags (`-codex-login`, `-xai-login`, ...; see `cliproxyapi/cmd/server/main.go`). This step is **untested** here, so if it misbehaves, follow upstream's README for the login flow and just make sure the resulting `*.json` credential files end up in `/data/auths`.

Then copy them to production (adjust to your platform; the files must be owned by uid 10001 and mode 0600):
```sh
docker run --rm -v ccauth:/from alpine tar -C /from/auths -cf - . > auths.tar
# Locally on a compose host:
docker run --rm -i -v cliproxy-chat_chat-data:/to alpine sh -c 'mkdir -p /to/auths && tar -C /to/auths -xf - && chown -R 10001:10001 /to/auths && chmod 600 /to/auths/*' < auths.tar
```
On a PaaS, use its file upload / shell on the persistent volume instead (`/data/auths`). Treat `auths.tar` as a secret and delete it afterwards. Tokens refresh themselves into the same directory, so the volume must be persistent.

## 4. Deploy

### Docker host (compose)
Use `docker-compose.yml` as is, behind a reverse proxy that terminates TLS. Bind to loopback if the proxy runs on the same host: change the port line to `"127.0.0.1:8080:8080"`. Do not publish 8317.

Example Caddy (SSE-friendly, streams by default):
```
chat.example.com {
    reverse_proxy 127.0.0.1:8080 { flush_interval -1 }
}
```
For nginx add `proxy_buffering off; proxy_read_timeout 3600s;` for the location.

### Hamravesh / other PaaS
1. Create an app from this repo's `Dockerfile` (make sure submodules are fetched in the build), or build and push the image to a registry you control and deploy that image.
2. Container port **8080**, HTTPS domain on the platform ingress.
3. Add the environment variables from section 1 as secrets.
4. Attach a **persistent volume mounted at `/data`** (at least 1 GB). Without it you lose users, users, synced chats and OAuth tokens on every restart.
5. Ingress: disable response buffering and raise the read/idle timeout to 300 s or more (chat replies are SSE; the server sends a heartbeat every 15 s). Set `CHAT_TRUST_PROXY=true` if the ingress sets `X-Forwarded-For`.
6. One replica only (SQLite and the OAuth token files are single-writer).
7. Upload the credentials from step 3 into `/data/auths`, then restart the app once.

## 5. After it is up
1. Open `https://<domain>`, choose admin login, enter `CHAT_ADMIN_PASSWORD`.
2. Open the model picker: Claude models listed means the OAuth credential works. An empty list or a 502 means no credential or the child proxy is failing, so check the logs.
3. Send a message with the Search pill on; you should see the "Searched the web" step with sources.
4. Admin menu -> Users: create a user, copy the key (shown once), log in as them in a private window, confirm only the allowed models appear.
5. From your phone: send a long answer and confirm it streams without stalling (this was never tested on a real device or keyboard).
6. Sync: in a second browser or device, log in as the same user; the chats from the first should appear within a few seconds (they also refresh when the tab regains focus). Limits: 2000 chats and 256 MB per user; conflicts are resolved by newest edit wins per chat.
7. `curl -H "Authorization: Bearer <user key>" https://<domain>/v1/models` should list only that user's models.

## 6. Operations
- **Backup**: the `/data` volume (`chat.db*`, `session.key`, `auths/`). Stop the app or snapshot the volume for a clean SQLite copy.
- **Update**: `git pull --recurse-submodules`, rebuild, redeploy; the volume carries over. To bump CLIProxyAPI, move the submodule to a new tag, rebuild, and re-run the checks in section 5.
- **Log everyone out**: delete `/data/session.key` (or change `CHAT_SESSION_SECRET`) and restart.
- **Rotate `UPSTREAM_KEY`** or the admin password: change the env var and restart; `cliproxy.yaml` is re-rendered on every start.
- **Remove a user**: Admin -> Users -> disable (takes effect on the next request) or delete.
- **Memory**: the supervisor runs two processes; idle RAM was never measured on a real deploy (the M4 single-process embed is skipped until you have numbers).

## 7. Known gaps at deploy time
- Full `security-audit` gates for M1/M2/M3 not run (see security/README.md).
- OAuth login inside the image and a real chat through it were not exercised (no credential available); the first deploy is the test.
- UI not tested on a real iOS/Android keyboard.
- Not implemented: the M4 single-process embed, `pause_turn` resume for native search. Personas and settings are not synced (per browser).
- No per-user token or request-rate limit (only the 3-concurrent-chats cap and login throttling)
- Synced chats are plaintext in SQLite and included in volume backups..
