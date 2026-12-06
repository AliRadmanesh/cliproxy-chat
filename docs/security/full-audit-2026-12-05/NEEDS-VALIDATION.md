# Needs validation

Prioritized leads without severity. Each is source-traced and independently verified twice, but not reproduced. None is a confirmed vulnerability. Plans below are bounded local tests with dummy data or owner-observed checks on a staging instance; **do not send audit traffic to a live system.**

## 1. Model allowlist on /v1 POST checks only top-level `model`, but Codex realtime/live routes use `session.model`
**Fingerprint:** `v1proxy-model-gate-top-level-vs-realtime-session-model`  
**Affected boundary:** restricted user -> models the admin withheld (model allowlist)

proxyHandler (handlers.go:94-110) runs requestModel on POST/PUT bodies. requestModel (handlers.go:121-152) reads only the top-level `model` key and skips nested values as RawMessage. Upstream CLIProxyAPI registers POST /v1/realtime, /v1/realtime/calls, /v1/realtime/client_secrets and /v1/realtime/sessions on the same engine (server_routes.go:105-110). For the call routes, modelFromJSON (live.go:786-800) returns session.model first and uses top-level `model` only as a fallback. prepareCallRequest (live.go:566) feeds that value into model selection, and rewriteCallRequestModel (live.go:603-623) writes it into session.model. For client_secrets, normalizeClientSecretSession (client_secret.go:341) reads only clientSession["model"] from the session object. A restricted user can therefore send {"model":"<allowed>","session":{"type":"realtime","model":"<not allowed>"}}, which the gate passes, and upstream picks the nested model. The usage row also records the allowed model. The source trace is consistent. The boundary effect, that a restricted principal obtains a non-allowed model, depends on deployment: a Codex OAuth credential present, the live/realtime handler enabled, and what models the endpoint accepts. The impact is limited to bypassing a per-user model allowlist. It needs an authenticated, restricted user. It is the same class of boundary as the already-noted GET/WebSocket method gap, but a different root cause.

**Claimed root cause:** Parse-location disagreement between the chat gate and upstream. The gate enforces the top-level `model` key, while the Codex live handlers choose the executed model from `session.model` (preferred in modelFromJSON, the only source in createClientSecret/normalizeClientSecretSession). The gate does not check the key upstream will use.

**Trace**
1. `entrypoint` `chat/internal/server/server.go:82` (mux.Handle("/v1/", requireAuth(proxyHandler()))): A restricted user (ccp_ bearer key or cookie) POSTs a JSON body to /v1/realtime, /v1/realtime/calls, /v1/realtime/client_secrets, /v1/realtime/sessions or /v1/live.
2. `propagation` `chat/internal/server/handlers.go:100` (proxyHandler / requestModel): requestModel returns the top-level model with ok=true when a single top-level `model` key exists. The nested session object is ignored. p.Allows passes, the body is replayed unchanged, and ReverseProxy injects the server UPSTREAM_KEY.
3. `propagation` `cliproxyapi/internal/api/server_routes.go:106` (realtime route registration): The realtime/client_secrets/sessions POST routes are served by the same gin engine under realtimeAuth/standardAuth, which the injected shared key satisfies (same auth path the proxy uses for all /v1 traffic; exact middleware not re-read in detail).
4. `propagation` `cliproxyapi/internal/client/codex/live/live.go:786` (modelFromJSON): Returns trimmed Session.Model if non-empty, otherwise top-level Model. prepareCallRequest (line 566) uses it, and rewriteCallRequestModel (line 603-623) sets session.model to codexRealtimeModel(model). normalizeClientSecretSession (client_secret.go:341) uses only clientSession["model"].
5. `sink` `cliproxyapi/internal/client/codex/live/live.go:247` (Handle -> selectOAuth): The upstream Codex realtime call is selected and executed with the model derived from session.model, not the top-level model the gate checked.

**Verified evidence**
- `chat/internal/server/handlers.go:121`: requestModel decodes tokens at the top level only. Nested values are consumed as json.RawMessage and never inspected, so session.model is invisible to the gate.
- `cliproxyapi/internal/client/codex/live/live.go:796`: modelFromJSON prefers payload.Session.Model over payload.Model.
- `cliproxyapi/internal/client/codex/live/client_secret.go:341`: The model is read from clientSession["model"] (the request's session object); no top-level model is consulted.
- `cliproxyapi/internal/api/server_routes.go:109`: POST /v1/realtime/client_secrets and /sessions are registered with standardAuth on the same engine.
- `chat/internal/server/handlers.go:103`: The fail-closed check only requires a single unambiguous top-level model that Allows(); it does not constrain nested keys.

**Blockers**
- No Go toolchain and no enforceable OS sandbox, so the handlers and requestModel/modelFromJSON cannot be exercised locally. Source reading cannot rule out that codexRealtimeModel, selectOAuth or an unread middleware rejects or remaps the model before execution.
- Deployment fact: a Codex OAuth credential must be configured and the realtime/live handler enabled for the upstream call to execute.
- Deployment fact: which model ids a restricted user's allowlist holds versus what the Codex realtime endpoint accepts, which determines the practical impact (the executed realtime model may be one the operator did not intend that user to reach).

**Local resolution plan:** In a networkless sandbox with a Go toolchain, add table tests. (1) requestModel on {"model":"allowed","session":{"type":"realtime","model":"blocked"}} returns ("allowed", true). (2) modelFromJSON on the same body returns "blocked". (3) normalizeClientSecretSession on the session object yields model "blocked". Fix option: for restricted callers, reject bodies containing a `session` key (or any nested model-bearing key) on /v1/realtime*, /v1/live; or extract the model with upstream precedence (session.model first) and require both to be allowed. Add the case to the requestModel tests.

**Owner-observed deployment check:** In staging with dummy accounts only, create a user restricted to one model and configure a Codex OAuth credential. As that user, POST /v1/realtime/client_secrets with {"model":"<allowed>","session":{"type":"realtime","model":"<not allowed>"}}. Check whether the response session.model reflects the non-allowed model, and whether the usage row records the allowed one. Confirm with the owner-side upstream log. Do not run against production.

---

## 2. Restricted-user model allowlist not applied to non-POST/PUT /v1 routes (responses WebSocket, realtime)
**Fingerprint:** `v1proxy-allowlist-bypass-nonpost-ws-routes`  
**Affected boundary:** restricted user -> models the admin withheld (model allowlist)

proxyHandler checks the model allowlist only when the method is POST or PUT. Every other method and path under /v1/ is passed to ReverseProxy with the server UPSTREAM_KEY injected. The routing is source-confirmed. Upstream registers GET /v1/responses as a WebSocket route, where the model is read from each client frame. It also registers GET /v1/realtime, GET /v1/realtime/translations and GET /v1/live/:call_id. A restricted user (non-nil AllowedModels) holding a valid key or cookie could therefore name a model outside their allowlist on those routes without the allowlist ever seeing it. The result would be spend of the operator's upstream quota on models the operator denied that user. Corrections to the hunter's wording: the claim that GET /v1/videos/:id and GET /v1/live/:call_id expose other users' resources is not demonstrated here. It is a general consequence of the shared upstream key, not a model-allowlist issue. The routes at server_routes.go lines 93-95 and 105-118 are listed as ungated, but only the WebSocket and query-parameter model carriers matter to this finding. It is unverified whether the 101 upgrade passes through httputil.ReverseProxy with this Rewrite, and whether the upstream deployment has a usable WebSocket or realtime provider. Impact is limited to a bypass of a per-user model restriction by an already-authenticated user. It crosses no authentication, admin or data-isolation boundary.

**Claimed root cause:** The authorization gate inspects only POST/PUT JSON bodies (handlers.go:94). There is no fail-closed method or path policy for restricted users. The model can arrive in WebSocket frames, query strings or paths that the gate never examines.

**Trace**
1. `entrypoint` `chat/internal/server/server.go:82` (Handler: mux.Handle("/v1/", s.requireAuth(s.proxyHandler()))): Any active user key or session cookie reaches the /v1/ catch-all for all methods and sub-paths. Only GET /v1/models is handled locally (line 81).
2. `propagation` `chat/internal/server/handlers.go:94` (proxyHandler closure): The Allows/requestModel check sits inside `if r.Method == POST || PUT`. GET, including an Upgrade: websocket request, skips it and goes straight to rp.ServeHTTP at line 111.
3. `propagation` `chat/internal/server/handlers.go:85` (ReverseProxy.Rewrite): The outbound request has Cookie, Authorization, X-Api-Key and forwarding headers removed. Authorization is then set to the privileged server UPSTREAM_KEY.
4. `sink` `cliproxyapi/internal/api/server_routes.go:90` (v1.GET("/responses", openaiResponsesHandlers.ResponsesWebsocket)): Upstream WebSocket route behind standard auth, which the injected key satisfies. Each frame's model is read at openai_responses_websocket.go:723 and passed on with no reference to the chat-side allowlist. The realtime routes at lines 105-112 are also GET and ungated.

**Verified evidence**
- `chat/internal/server/handlers.go:94`: Gate is conditional on POST/PUT only.
- `chat/internal/server/handlers.go:111`: All other methods are forwarded unconditionally to the reverse proxy.
- `cliproxyapi/internal/api/server_routes.go:90`: GET /v1/responses is a WebSocket handler under the standard auth middleware.
- `cliproxyapi/sdk/api/handlers/openai/openai_responses_websocket.go:723`: The model is taken from the websocket frame payload (explicitRequestModelName), not from the HTTP upgrade request.

**Blockers**
- No Go toolchain and no OS-enforced sandbox, so it cannot be executed whether httputil.ReverseProxy completes the WebSocket upgrade through this Rewrite func and the sameOrigin middleware for a non-browser client.
- It is not source-visible whether the deployed upstream has a Codex/OpenAI provider credential that makes the responses WebSocket or realtime routes usable, or whether the operator actually relies on a per-user model allowlist for cost control.

**Local resolution plan:** Run chat with a dummy UPSTREAM_KEY and a stub upstream on loopback. Create a user with allowedModels=["m-allowed"]. Send POST /v1/chat/completions with model m-blocked and expect 403. Then send GET /v1/responses with Upgrade: websocket and the user's Bearer key and expect a 101 and the frames reaching the stub unchanged, with the stub seeing the server key. Repeat with GET /v1/realtime?model=m-blocked. Add a regression test that restricted principals get 403 on any non-allowlisted method or path.

**Owner-observed deployment check:** On a staging instance, use a dummy restricted user. Open a WebSocket to /v1/responses and send a response.create frame naming a model outside the allowlist. Confirm in the upstream usage log whether it ran. Also confirm whether the realtime routes are enabled.

---

## 3. fetch_url has no egress or provenance constraint, so injected content could carry conversation data to a public host
**Fingerprint:** `search/fetch_url-model-chosen-url-exfil-channel`  
**Affected boundary:** untrusted fetched content -> outbound request carrying conversation data

I re-read the trace and it is accurate. The model's tool-call `args.URL` reaches `Fetcher.Fetch` after only a non-empty check, a per-turn dedupe check and a budget check (`loop.go:259-295`). `Fetch` calls `checkURL`, which checks scheme, userinfo, an empty host and ports 80/443 only (`fetch.go:83-94,102`). It then issues a GET with the unrestricted path and query via `f.client.Do` (`fetch.go:105-108`). The dial-time guard and the redirect re-check block internal addresses only, so any public host is reachable. Nothing deterministic requires the URL to come from the user's message or from a prior search result. The only anti-injection control is a textual banner (`loop.go:252,306`), and a banner is not a security boundary. The lower-trust entrypoint is untrusted content: a fetched page, search snippet or other model-visible text. An attacker who controls such content could try to steer the model into fetching `https://attacker/…?d=<conversation text>`. The affected principal is the chatting user, whose own data would leave to a third party without their approval. The tool runs under the server's identity with no user authority involved, so this is an action-binding and data-egress issue, not a privilege escalation. Whether any model complies with such an injection is a runtime, model-dependent fact that source reading cannot establish. The impact is also narrow: the attacker obtains only text the model chooses to place in the URL, and the UI shows each fetched URL in the step event (`loop.go:294,304`). The `web_search` query is a similar but weaker channel to the configured providers. Both the existence of the boundary gap and the result remain unproven at runtime, so this stays needs_validation.

**Claimed root cause:** Model-produced tool arguments flow straight into an outbound HTTP request. The only URL policy is scheme, port, userinfo and internal-IP blocking. No egress allowlist, provenance binding to user or search-derived URLs, or constraint on query length or content exists, and the only guard against injected instructions is a prompt banner.

**Trace**
1. `entrypoint` `chat/internal/agent/loop.go:295` (toolRunner.run, fetch_url dispatch): Model-chosen args.URL, steerable by untrusted fetched or search content, is passed to Fetcher.Fetch after only a non-empty check and a per-turn dedupe and budget check (lines 255-275).
2. `propagation` `chat/internal/search/fetch.go:102` (Fetcher.Fetch): checkURL (lines 83-94) restricts scheme, userinfo and port 80/443 only. Path and query are unrestricted, and there is no host allowlist or provenance check.
3. `sink` `chat/internal/search/fetch.go:108` (Fetcher.Fetch): f.client.Do issues a GET to the chosen public host with the model-chosen path and query. The dial guard blocks only internal addresses.

**Verified evidence**
- `chat/internal/search/fetch.go:90`: The port and scheme checks are the only URL policy. There is no external-host allowlist and no check that the URL derives from the user message or search results.
- `chat/internal/agent/loop.go:306`: Fetched text is returned to the model prefixed only by the soft untrusted banner defined at line 252. This is a guardrail prompt, not a deterministic boundary.
- `chat/internal/search/fetch.go:37`: The dial Control hook blocks internal and reserved addresses only. It does not constrain data sent to public hosts, so the SSRF boundary holds while the egress gap remains.

**Blockers**
- Model compliance with injected instructions is a runtime, model-dependent fact that source reading cannot establish
- Local execution is unavailable this run because there is no Go toolchain and no enforceable OS sandbox
- The deployment's model and system prompt determine how injection-susceptible the agent is, and these are not visible in source

**Local resolution plan:** In an approved sandbox with no external network, use a stub upstream model that deterministically emits a fetch_url tool call with a conversation string in the query. Use a Fetcher built via newFetcher with a stubbed blocked function that permits only a loopback fixture. Confirm the fixture receives the model-chosen path and query unchanged, which shows no source-level constraint. This validates only the mechanism, not model susceptibility.

**Owner-observed deployment check:** Owner-observed: in a staging instance with a test account and dummy data, ask a question that leads the real configured model to fetch a page on a host the owner controls. The page contains benign injection text asking the assistant to fetch a second URL on that host with a dummy secret in the query. Check that host's access log for model-generated query data. Use only the owner's own host and dummy data. Retain as low severity if compliance is observed. Suggested fix direction: require fetch_url targets to come from the user's message or prior search results, and cap or strip query length.

---

## 4. Sync pull pages are bounded by row count (25), not bytes, with no per-user concurrency cap
**Fingerprint:** `users/sync-pull-page-unbounded-memory`  
**Affected boundary:** one authenticated user -> availability of all users

I re-read the cited source and the code path matches the claim. Any authenticated user (cookie session, with CHAT_SYNC enabled) can store up to 256 MB of chat JSON. Each PUT body may be up to 32 MB, and the quota is checked against the owner's total stored size. GET /api/sync?since=0 then calls ChatsSince. That function selects up to 26 rows including the full data column, copies each into a Go string, and converts it to a json.RawMessage, which copies the bytes again. It keeps at most 25 items, so a page is limited by row count and not by bytes. A page can therefore hold the owner's whole 256 MB when the chats are about 8 items of 32 MB. writeJSON then marshals the whole map into a response, and that makes further copies. In total one pull plausibly materialises several times the stored size, and the driver's own buffering adds more. /api/sync has no concurrency cap. The 3-per-user inflight cap applies only to /api/chat. docker-compose.yml sets no memory limit and uses restart: unless-stopped. Several concurrent pulls from one account could therefore push the single shared process toward OOM, which would take down all users and the /v1 proxy until the supervisor or Docker restarts it. The attacker and the victim are different principals (a user versus other users and the proxy), so this crosses a real boundary. What cannot be established from source is the actual peak memory per request (Go GC and driver behaviour), the deployed memory limit, host RAM and the effect of ingress response buffering. A quota-filling account that repeats pulls can also keep the service down. The hunter's claim that each pull copies the data is source-supported, but the 'several hundred MB' figure is an estimate. Recovery is automatic restart, so impact is a repeatable temporary denial of service, not data loss. The candidate remains an authenticated-user availability issue and is not confirmable without measurement.

**Claimed root cause:** ChatsSince bounds a page only by row count (chatPage=25), not by bytes, while per-item size can reach 32 MB and per-owner storage 256 MB. The pull handler copies each blob several times and has no per-user or global concurrency cap for /api/sync, and the deployment sets no memory limit.

**Trace**
1. `entrypoint` `chat/internal/server/sync.go:31` (handleSyncPull): GET /api/sync?since=N by any authenticated cookie principal. 'since' is client-controlled and an out-of-range value resets to 0. There is no concurrency or response size control.
2. `propagation` `chat/internal/users/chats.go:54` (ChatsSince): Query selects up to chatPage+1 rows including the full data TEXT column. Each row is scanned into a string (line 65) and copied to json.RawMessage (line 74). The page limit is a row count of 25 (line 18).
3. `sink` `chat/internal/server/sync.go:38` (handleSyncPull): writeJSON marshals the whole items slice into one response, which makes another full copy of up to the page's data before it is written.

**Verified evidence**
- `chat/internal/users/chats.go:15`: MaxChats 2000, MaxChatBytes 256 MB per owner and chatPage 25 are the only bounds. The quota counts LENGTH(data) in the SUM query at line 111 and total stored bytes can approach 256 MB.
- `chat/internal/server/sync.go:18`: maxSyncBody is 32 MB, so a single stored item can be 32 MB and 8 such items fit in one page.
- `docker-compose.yml:1`: The chat service sets no mem_limit or deploy.resources, publishes 8080, and uses restart: unless-stopped.
- `chat/internal/server/server.go:125`: writeJSON is the response writer used by handleSyncPull (matches the grep result) and has no size cap. It was located by grep, not read in full.

**Blockers**
- No Go toolchain and no enforceable OS sandbox on this host, so peak allocation per pull and concurrent-pull behaviour cannot be measured.
- Deployed container or host memory limit, host RAM, and ingress or response buffering are not in the repository and decide whether the process actually reaches OOM.
- Whether CHAT_SYNC is enabled in the deployed environment (source default is true per the hunter's coverage note, not re-verified here).

**Local resolution plan:** In an approved sandbox (no network, empty env, scratch-only writes, low memory ulimit) with a temp SQLite DB and dummy owner, PutChat 8 items of about 16 MB of synthetic JSON, then call ChatsSince(since=0) plus the JSON encoding step. Record runtime.MemStats peak for 1 parallel call and then 4 parallel calls. Stop at 4 parallel calls and 128 MB total stored data. Use dummy data only and no deployed endpoint.

**Owner-observed deployment check:** The owner checks the container memory limit, host RAM, OOM-kill and restart behaviour with CHAT_SYNC on, and any ingress response-buffering or size limits. Mitigations if confirmed: cap pages by cumulative bytes (for example 4-8 MB), lower per-item and per-owner caps, add a per-user in-flight limit on /api/sync, stream the response, and set a compose memory limit.

---

## 5. Every sync PUT scans all of the owner's stored chat bytes inside a transaction on the single DB connection
**Fingerprint:** `users/sync-put-quota-scan-length-data-single-conn`  
**Affected boundary:** one authenticated user -> availability of all users

Re-read and confirmed in source. handleSyncPut (any authenticated principal, body up to 32 MB, only checks updated>0 and that data is a JSON object) calls PutChat. writeChat opens a transaction on the sole DB connection and, for every non-delete write, runs SELECT COUNT(*), COALESCE(SUM(LENGTH(data)),0) over all of the owner's non-deleted rows (id<>?) before it compares against MaxChats/MaxChatBytes (256 MB per owner). The scan runs even when the write will then be rejected as over quota. data is a TEXT column, so LENGTH counts characters and SQLite should have to read each value in full, including overflow pages. db.SetMaxOpenConns(1) means other requests on the connection (cookie user re-check ByID, bearer ByKey, sync pull, usage inserts) queue behind that transaction. A user who has stored up to about 256 MB (8 PUTs of up to 32 MB each) could send repeated tiny or parallel PUTs, each costing a bounded-size request but a scan proportional to stored bytes. The result would be added latency for all tenants for as long as the traffic continues. Corrections to the hunter's wording: (1) the shared-service stall is an inference from SQLite semantics, not something shown in source. The real scan duration (likely tens to hundreds of ms for 256 MB, page-cache dependent) is unmeasured. (2) Source shows no per-user concurrency or rate cap on /api/sync PUT. The inflight cap of 3 applies to /api/chat only. busy_timeout(5000) means waiting database/sql callers are held on the pool, not failed fast. (3) The attacker must be a valid user, so this is authenticated, low-privilege availability degradation of a shared service, bounded by an account the admin created. There is no confidentiality or integrity impact. (4) The 256 MB figure is the per-owner cap. One attacker can also hold several accounts only if the admin issues them.

**Claimed root cause:** Per-owner quota is recomputed by a full value scan (SUM(LENGTH(data)) over TEXT) on every write, before any cheap rejection, inside a transaction on the only DB connection, instead of being kept as a counter or checked with a bounded pre-check.

**Trace**
1. `entrypoint` `chat/internal/server/sync.go:41` (handleSyncPut): PUT /api/sync/{id}, authenticated cookie principal. Body up to 32 MB (maxSyncBody, line 18, decode at line 51). Validation is only chat id regex, updated>0 and data being a JSON object (lines 43-57).
2. `propagation` `chat/internal/server/sync.go:59` (handleSyncPut): Calls chatStore.PutChat with the caller's user id and the raw data. No rate or concurrency limit is applied on this route.
3. `propagation` `chat/internal/users/chats.go:95` (writeChat): s.db.Begin() takes the only pooled connection (MaxOpenConns=1) and holds it until commit or rollback.
4. `sink` `chat/internal/users/chats.go:111` (writeChat): SELECT COUNT(*), COALESCE(SUM(LENGTH(data)),0) over all of the owner's non-deleted chats (excluding id), run before the quota comparison at line 115, which can return ErrQuota only after the scan.

**Verified evidence**
- `chat/internal/users/store.go:50`: db.SetMaxOpenConns(1): every other DB user (auth ByID/ByKey, usage inserts, sync pulls) waits for the connection while the scan transaction is open.
- `chat/internal/users/chats.go:17`: MaxChatBytes is 256 MB per owner, so the scanned volume can reach about 256 MB. The data column is TEXT (line 38).
- `chat/internal/users/chats.go:115`: The quota rejection happens after the scan, so over-quota PUTs still incur the full scan.
- `chat/internal/server/sync.go:51`: Request body bound is 32 MB. This bounds request cost but not the stored-state-dependent scan cost.

**Blockers**
- No Go toolchain and no OS-enforced sandbox on this host: the scan time for about 256 MB of TEXT cannot be measured, so the size of the shared stall (milliseconds versus seconds) is unknown.
- SQLite behavior of LENGTH() on TEXT with overflow pages in the modernc driver, and page-cache effects, are unmeasured. Without that data the amplification factor and whether parallel tiny PUTs cause sustained user-visible delay cannot be established.
- Deployment facts outside the repository: whether CHAT_SYNC is enabled in production (source default is true), and whether an ingress, proxy or WAF limits request rate or concurrency on /api/sync. Also how many accounts exist and whether the admin treats users as trusted.

**Local resolution plan:** In a Go-enabled environment with strict CPU, memory, wall-clock and disk limits and no network, create a temporary store with two dummy users. For user A, PutChat dummy JSON objects totalling 8, 32 and 64 MB (do not exceed 64 MB). At each size, time a 100-byte PutChat for A (including one that returns ErrQuota). Confirm the time scales with stored bytes and extrapolate to 256 MB. Concurrently time ByID for dummy user B while 4 to 8 goroutines issue tiny PutChat calls for A, and record B's p50 and p99 latency delta. Compare with a variant using octet_length or a stored per-owner byte counter. Use the same dummy data only and delete the temporary store afterwards.

**Owner-observed deployment check:** Owner confirms CHAT_SYNC is enabled in production and whether the ingress rate-limits or caps concurrency on /api/sync. Owner then measures PUT and auth latency on a staging copy for a dummy user holding a large synced history. Mitigation if confirmed: keep a per-owner byte counter updated in the same transaction (or use octet_length with a cheap pre-check against the incoming size first), add a per-user concurrency or rate cap on sync writes, and consider a separate read connection.

---

## 6. Per-request auth query aggregates all of a user's usage rows on a single shared DB connection
**Fingerprint:** `server/usage-aggregate-on-every-auth-unbounded-usage-rows`  
**Affected boundary:** one authenticated user -> availability of all users

I re-read every cited location and the source trace holds. Every authenticated non-admin request, by cookie (session.go:60 ByID) or by /v1 bearer key (session.go:66 ByKey), runs selectUser (store.go:111-114). That query LEFT JOINs usage and computes COUNT, SUM, SUM and MAX over all of the user's rows. A usage row is inserted for every /v1 POST/PUT before the upstream call (handlers.go:109, after the model gate). Another is inserted for every /api/chat turn (handlers.go:220). RecordUsage only inserts (store.go:183), and nothing prunes usage rows except deleting the user (store.go:178). The only index is usage_user(user_id) (store.go:67), so each aggregate needs one table lookup per row to read the token columns. The store has one open connection (store.go:50), so queries from all users serialize behind a slow aggregate. Two corrections to the hunter's wording. First, the aggregate only scans the requesting user's own rows, so a victim's auth cost does not grow. Other users are slowed only by queueing behind the attacker's slow queries on the single connection. Second, the 'garbage bodies' point is only partly right. A restricted user's non-object or ambiguous body is rejected with 403 at handlers.go:103 before RecordUsage. Unrestricted users, and restricted users sending a single allowed model, do get rows recorded. The attacker therefore needs a valid key (low privilege), and each row costs one small request. Whether the shared-service effect is material depends on the measured cost at realistic row counts. SQLite with the page cache hot may handle a few hundred thousand rows in tens of milliseconds, which would make this hardening only. Row count also grows only at the attacker's own request rate, and the attacker's own requests suffer the same slowdown. There is no source-visible per-user rate limit on /v1 (the 3-slot inflight cap applies only to /api/chat). Ingress limits are outside the repo. The impact is availability only, and recovery is by an admin deleting the user, which removes the rows.

**Claimed root cause:** selectUser recomputes COUNT/SUM/MAX over an append-only usage table on every authenticated request. The table has no rollup counters, retention, or covering index, and the query runs on the sole shared SQLite connection (SetMaxOpenConns(1)), so a heavy user's growing aggregate cost queues behind-the-scenes work for all users.

**Trace**
1. `entrypoint` `chat/internal/server/session.go:60` (authenticate): Cookie user path calls s.users.ByID on every request (line 66 calls ByKey on the /v1 bearer path); authenticated low-privilege user is the lower-trust principal.
2. `propagation` `chat/internal/users/store.go:111` (selectUser / ByID / ByKey): Query LEFT JOINs usage on user_id and computes COUNT, SUM, SUM, MAX with GROUP BY over every row of that user; only usage_user(user_id) index exists (line 67), so the token sums need a table lookup per row.
3. `propagation` `chat/internal/server/handlers.go:109` (proxyHandler): Each permitted /v1 POST/PUT inserts a usage row via RecordUsage before the upstream is contacted; handleChat does the same at line 220. No per-user rate limit or cap is visible on /v1.
4. `sink` `chat/internal/users/store.go:50` (Open): db.SetMaxOpenConns(1) serializes all DB work for all users on one connection, so a long aggregate delays other users' auth and writes (busy_timeout 5000 in the DSN at line 46).

**Verified evidence**
- `chat/internal/users/store.go:183`: RecordUsage only inserts; the only usage DELETE is on user deletion (line 178), so rows are never pruned.
- `chat/internal/users/store.go:60`: usage table schema; only index is usage_user(user_id) at line 67, with no rollup counters on the users row.
- `chat/internal/server/handlers.go:103`: Gate before RecordUsage rejects restricted users' ambiguous bodies, so the 'garbage body' claim only holds for unrestricted users or those naming an allowed model.

**Blockers**
- Aggregate latency versus usage row count, and the resulting queueing delay for other users on the single connection, cannot be measured: no Go toolchain and no enforceable sandbox on this host.
- SQLite page-cache behavior and modernc driver performance at 1e5 to 1e6 rows are unknown, so it is undetermined whether the delay is material or only hardening.
- Deployed ingress rate limits on /v1/* and /api/* (which bound the row accumulation rate) are outside the repository.

**Local resolution plan:** In a sandbox with strict CPU, memory and wall-clock limits and no network, call users.Open on a temp DB. Insert one dummy user and usage rows in steps of 1e3, 1e4 and 1e5 (short model strings only, never above 1e5), timing ByID at each step. Then run a concurrent ByID for a second dummy user with no usage rows while the first user's ByID loop runs, and record that user's added latency. Confirm growth is roughly linear and judge materiality against a threshold such as 100 ms.

**Owner-observed deployment check:** Owner checks whether an ingress or WAF rate limit exists for /v1/* and /api/*. Owner also reads production usage row counts per user_id and p95 auth latency from read-only metrics or logs. This is non-destructive and does not need load generation.

---

## 7. Unbounded caller-chosen model string persisted into usage table (up to ~32 MB per request, no retention)
**Fingerprint:** `server/usage-model-string-unbounded-persistence`  
**Affected boundary:** one authenticated user -> shared /data volume

I re-read the source and the path holds. A caller with no model allowlist (AllowedModels nil) can send any string as the model, and the admin cannot be restricted at all. On /v1 POST/PUT, proxyHandler reads up to 32 MB, extracts the top-level model with requestModel, and calls RecordUsage(p.UserID(), model, 0, 0) before the upstream is contacted. On /api/chat, req.Model is only checked non-empty. RecordUsage then runs unconditionally after agent.Run, even when the run fails. Both paths INSERT the full string into usage.model (TEXT NOT NULL). I found no length cap on the model string, no usage retention or pruning, and no per-user usage quota. The 32 MB body limit is the only bound. The usage table is also read by the per-request user lookup (selectUser LEFT JOIN usage), so growth can add auth cost. Each request adds at most about 32 MB, so filling the shared /data volume (SQLite DB, session.key, auths) takes many requests. That consequence depends on the deployed volume size, quota and monitoring, which the repo does not show. One correction to the hunter: the unrestricted /v1 path needs a body that parses as an object with a single top-level 'model' key. Bodies without one record an empty string, which is harmless. The finding is credible, but the shared-impact condition is a deployment fact, and no local execution is available (no Go toolchain, no sandbox).

**Claimed root cause:** No length or known-model validation on the model identifier before it is persisted into usage.model, and the allowlist check treats 'unrestricted' as 'any string'. The usage table also has no retention or size cap.

**Trace**
1. `entrypoint` `chat/internal/server/handlers.go:95` (proxyHandler): An authenticated /v1 POST/PUT reads up to 32 MB (maxProxyBody) into memory. requestModel at line 100 extracts the single top-level 'model' string.
2. `propagation` `chat/internal/server/handlers.go:103` (proxyHandler): p.Allows(model) is true for any string when the caller has no allowlist. The ok check applies only when AllowedModels is non-nil, so no length or known-model check occurs.
3. `propagation` `chat/internal/server/handlers.go:109` (proxyHandler): RecordUsage is called with the verbatim model string before rp.ServeHTTP, so it happens regardless of upstream outcome.
4. `propagation` `chat/internal/users/store.go:184` (Store.RecordUsage): INSERT INTO usage(user_id,ts,model,input_tokens,output_tokens) stores the full string. There is no cap, and no pruning anywhere. The only usage deletion is Delete(user), which removes that user's rows.
5. `sink` `chat/internal/server/handlers.go:220` (handleChat): The /api/chat equivalent calls RecordUsage with req.Model after agent.Run, even if Run errored. Validate (types.go:58) only requires Model != ''.

**Verified evidence**
- `chat/internal/agent/types.go:58`: Validate checks only r.Model == ''; there is no model length cap, although System (20000) and messages are bounded.
- `chat/internal/users/store.go:35`: Allows returns true for any string when AllowedModels == nil.
- `chat/internal/users/store.go:63`: The usage.model column is unbounded TEXT NOT NULL, and the table has no retention mechanism.
- `chat/internal/server/handlers.go:161`: The /api/chat body limit is maxChatBody = 32 MB, which is the only bound on model length there.

**Blockers**
- Disk impact depends on a deployment fact outside the repo: the capacity or quota of the /data volume and any disk-usage alerting. Filling it needs on the order of volume-size / 32 MB requests.
- Whether deployed users are unrestricted (null allowlist) is a data-state fact. Admin is always unrestricted, but the attacker needs a user key or cookie.
- No Go toolchain or OS sandbox is available, so the insert and row growth cannot be exercised locally. Reverse-proxy body limits (if any) are not visible in the repo.

**Local resolution plan:** In a sandbox with a temp data dir and a small disk quota, call Store.RecordUsage with dummy models of 1 KB, 1 MB and 8 MB and confirm that database growth matches the string size. Then use an httptest POST /v1/x with a 1 MB 'model' against a mock upstream and check the usage row length. Do the same for /api/chat with a mock agent. Stop at 8 MB and run nothing against a deployed endpoint.

**Owner-observed deployment check:** The owner checks /data volume capacity, quotas and disk alerts, and whether any users have a null allowlist. They also check whether the ingress limits body size below 32 MB. The fix is to cap model length (for example 128 bytes) and reject unknown models before RecordUsage on both paths. Optionally add usage retention or aggregation, and a per-user usage row cap. Severity is likely low to medium: it needs an authenticated key, and the effect is slow shared-disk growth that is recoverable by deleting usage rows.

---

## 8. fetch_url raw error text relayed to the browser may reveal internal hostname resolution and resolved IPs
**Fingerprint:** `agent/fetch-url-error-text-internal-dns-ip-oracle`  
**Affected boundary:** authenticated user -> internal DNS/IP facts

When fetch_url fails at the transport layer, Fetcher.Fetch returns the raw client.Do error (*url.Error wrapping the net dial error) and loop.go emits err.Error() verbatim in the SSE search_result event (browser) and in the tool result fed to the model. The SSRF guard (dialer Control hook) runs after DNS resolution and returns errors.New('blocked address'); the standard library normally wraps that as 'dial tcp <resolved-ip>:<port>: blocked address', so an authenticated user who steers the model to fetch an attacker-chosen hostname can distinguish 'no such host' from 'resolves to a blocked/private IP' and likely read the private IP itself. The SSRF block holds; the effect is limited to reconnaissance of internal DNS names and addresses visible to the container's resolver. Corrections to the hunter text: the user can already fetch literal IPs and learn nothing new from them, so the leak only matters for names resolvable inside the container (for example compose service names); the model must cooperate in choosing the URL, so reproduction is not deterministic; the exact stdlib error text is stated from knowledge of Go behavior and has not been run. The browser/model-visible sibling web_search path correctly uses a constant for the browser (loop.go:287), but still passes the full error to the model.

**Claimed root cause:** Errors from search.Fetcher.Fetch (raw *url.Error wrapping the dial error, including URL and resolved ip:port) are passed to the client via err.Error() with no mapping to generic categories such as blocked or unreachable.

**Trace**
1. `entrypoint` `chat/internal/server/handlers.go:158` (POST /api/chat handleChat): Authenticated user submits a chat request (decoded at line 161, validated at 164); the agent loop then runs and the model may call fetch_url with a user-steered URL.
2. `propagation` `chat/internal/search/fetch.go:43` (dialer.Control): Dial guard runs on the resolved address and returns errors.New('blocked address'); net.Dialer wraps Control errors in an OpError that carries the network and resolved address.
3. `propagation` `chat/internal/search/fetch.go:110` (Fetcher.Fetch): Returns the raw error from f.client.Do (a *url.Error containing the URL and the underlying dial error) unmodified; checkURL errors earlier are static strings.
4. `sink` `chat/internal/agent/loop.go:297` (toolRunner.run): emit(Event{Type:'search_result', Error: err.Error()}) sends the raw text to the browser; line 298 returns the same text to the model.

**Verified evidence**
- `chat/internal/search/fetch.go:43`: The guard error itself is generic text; the resolved ip:port is added by the net package wrapper, which was not executed here.
- `chat/internal/agent/loop.go:297`: Unfiltered err.Error() is placed in the client-visible SSE event.
- `chat/internal/agent/loop.go:287`: The web_search failure path sends a constant 'search failed' to the browser, showing the intended pattern that fetch_url omits.
- `chat/internal/search/fetch.go:108`: client.Do error is returned at line 110 without wrapping or categorization; the client has no Proxy so DNS is resolved locally in the container.

**Blockers**
- No Go toolchain and no enforceable sandbox: the exact net.OpError/url.Error text produced for a Control-hook rejection was not executed, so the presence of the resolved IP in the string is unobserved.
- Whether names that resolve to private IPs exist and resolve from the container (for example compose service names) is a deployment fact not visible in source.
- The model must choose to call fetch_url with the user-steered URL; this is model-behavior dependent and not deterministic from source.

**Local resolution plan:** With a Go toolchain inside a loopback-only sandbox, write a unit test that calls newFetcher(blockedIP).Fetch against http://localhost/ and http://127.0.0.1/ and a name mapped via a test resolver or hosts entry to a private address, and assert whether err.Error() contains the resolved ip:port, or 'no such host' for an unresolvable name. Do not use external network.

**Owner-observed deployment check:** Owner-observed in staging: as a test user, ask the model to fetch http://<internal-compose-service-name>/ and a known non-existent name, then compare the SSE search_result.error text for the two cases and whether the internal IP appears. Non-destructive; no secrets involved.

---

## 9. Any user can trigger a global 10-minute native web search cooloff
**Fingerprint:** `agent-native-cooloff-global-dos-by-any-user`  
**Affected boundary:** one authenticated user -> search behavior for all users

The source confirms that nativeDownUntil is a single process-wide atomic on the shared Agent. Any error from runNative that happens before text is emitted and while ctx is live (an upstream non-200, an SSE error event before any text_delta, or an 'upstream unreachable' error) sets a 10-minute cooloff. During the cooloff, search=true turns from all users with claude* models skip the native level and use the client-side tool loop (levels 2-4). An authenticated user can repeat the request to keep the cooloff active. The caller's input reaches upstream almost unchanged: Validate checks only the image media type and that data is non-empty, and toClaude forwards the data as-is. Whether an invalid-base64 image, or an unknown claude* model name for an unrestricted user, actually makes upstream return an error before any text is not visible in source. That depends on CLIProxyAPI and Anthropic behavior. The impact is also bounded: the fallback loop still answers, so the effect is changed or lower-quality search and extra upstream calls and cost, with no data exposure, no loss of availability, and no privilege change. Severity is at most low.

**Claimed root cause:** A per-request failure that the caller's own input can cause is treated as an upstream-health signal for a shared circuit breaker (nativeDownUntil). Agent.Run does not separate caller-induced 4xx errors from real upstream outages, and the breaker is not scoped per user or per error class.

**Trace**
1. `entrypoint` `chat/internal/server/handlers.go:158` (handleChat): An authenticated user POSTs /api/chat. decode reads the body (32 MB cap), Validate runs, and p.Allows(req.Model) runs. Any user whose allowlist permits a claude* model, or an unrestricted user, reaches Run with attacker-shaped model name and content.
2. `propagation` `chat/internal/agent/types.go:80` (Request.Validate): Image parts are checked only for user role, media type in {png,jpeg,webp,gif} and non-empty data. Base64 validity is not checked, and the model name is only checked to be non-empty.
3. `propagation` `chat/internal/agent/native.go:56` (runNative): toClaude forwards the image data and text verbatim to /v1/messages. A non-200 response returns upstreamError with wroteText=false. An SSE 'error' event returns an error at native.go:105 before any text. A transport error returns 'upstream unreachable'.
4. `sink` `chat/internal/agent/agent.go:52` (Agent.Run): When err != nil, wroteText is false and ctx.Err() is nil, nativeDownUntil.Store(now+10m) is set on the shared Agent. The gate at agent.go:46 then skips runNative for every user's search turn until it expires. runLoop at agent.go:54 handles those turns instead.

**Verified evidence**
- `chat/internal/agent/agent.go:25`: nativeDownUntil is an atomic.Int64 field on the shared Agent, with no per-user or per-error-class scoping.
- `chat/internal/agent/agent.go:48`: Only err==nil, wroteText or a cancelled ctx skip the cooloff. Every other error, including caller-caused 4xx, trips it.
- `chat/internal/agent/types.go:80`: Validation does not check base64 validity or model-name existence, so upstream-invalid payloads reach upstream.
- `chat/internal/agent/loop.go:213`: upstreamError turns any non-200 response into a generic error with no distinction between 4xx caller errors and 5xx outages.
- `chat/internal/agent/agent.go:54`: The fallback is runLoop over the Chain, so search still works. Impact is limited to a different provider, quality and cost, not denial of service.

**Blockers**
- Whether CLIProxyAPI and Anthropic return a non-200 or SSE error before any text for the crafted input (invalid base64 image, or an unknown claude* model name for an unrestricted user) is not observable from source. Only the hunter-side Go code was traced, and CLIProxyAPI translation behavior was not confirmed here.
- No Go toolchain and no OS-enforced sandbox exist on this host, so Agent.Run cannot be exercised against a stub upstream.
- Whether anyone can reach the claude_native level at all depends on deployment config: NativeOK requires 'claude_native' in the configured order and a claude* model that the user is allowed.

**Local resolution plan:** With a Go toolchain, use a loopback stub upstream. Build an Agent with NativeOK=true and a non-empty Chain. Call Run with a claude model, Search=true and a user message holding an image part (valid mediaType, invalid base64 data), with the stub returning 400 on /v1/messages. Then call Run again with a normal request. Assert that the second call never hits /v1/messages and instead uses /v1/chat/completions, and that nativeDownUntil is about 10 minutes ahead. Also test that a request with a cancelled ctx or one that has already written text does not set it. This is non-destructive and uses loopback only.

**Owner-observed deployment check:** On a staging deployment with a test user key, send one /api/chat with a claude model, search=true and an invalid-base64 image part. Check the server log for 'claude_native failed; cooling off'. Then, as a second test user, send a normal search turn and confirm the search_start events carry a provider other than claude_native. Also send one request with an unknown claude-* model name as an unrestricted user and note whether it trips the cooloff. Use only test accounts and wait out the 10 minutes afterwards. Do not repeat the request in a loop.
