# Confirmed findings (detail)

Each was reproduced in a sandboxed local fixture (no external network, scratch-only writes, dummy data) and independently re-read by a fresh verifier. Probe sources and output: `agents/main/artifacts/`.

## 1. A caller-chosen model string of up to 32 MB is stored per request with no length cap or retention
**Severity: medium** (likelihood medium: One authenticated user and large requests; slow but easy. Impact medium: Can fill the shared volume (database, session key, auths) over many requests; recoverable by deleting rows.)  
**Confidence:** high. Growth reproduced; volume size and the number of requests to exhaust it are deployment facts.  
**Fingerprint:** `server/usage-model-string-unbounded-persistence`

On /v1 POST/PUT and /api/chat the model string is recorded in usage.model as sent. An unrestricted user (the default) can send any string, so each request can write up to the 32 MB body limit to the shared data volume, and nothing prunes usage rows.

**Root cause:** No length or known-model validation before persisting a caller-supplied identifier, and no usage retention.  
**Intended behavior:** Usage rows should be small and bounded; a user should not be able to grow shared storage by sending junk model names.

**Conditions**
- authentication_level: Any active user key or session.
- authorization_role: The user has no model allowlist (the default); restricted users are blocked for unknown models.
- environmental_dependency: Disk exhaustion depends on the /data volume size, which the repo does not set.

**Trace**
1. `entrypoint` `chat/internal/server/handlers.go:95` (proxyHandler): An authenticated /v1 POST/PUT reads up to 32 MB (maxProxyBody) into memory. requestModel at line 100 extracts the single top-level 'model' string.
2. `propagation` `chat/internal/server/handlers.go:103` (proxyHandler): p.Allows(model) is true for any string when the caller has no allowlist. The ok check applies only when AllowedModels is non-nil, so no length or known-model check occurs.
3. `propagation` `chat/internal/server/handlers.go:109` (proxyHandler): RecordUsage is called with the verbatim model string before rp.ServeHTTP, so it happens regardless of upstream outcome.
4. `propagation` `chat/internal/users/store.go:184` (Store.RecordUsage): INSERT INTO usage(user_id,ts,model,input_tokens,output_tokens) stores the full string. There is no cap, and no pruning anywhere. The only usage deletion is Delete(user), which removes that user's rows.
5. `sink` `chat/internal/server/handlers.go:220` (handleChat): The /api/chat equivalent calls RecordUsage with req.Model after agent.Run, even if Run errored. Validate (types.go:58) only requires Model != ''.

**Local reproduction (target-neutral)**  
Attacker: An authenticated unrestricted user.  
Inputs: `POST /v1/<any> with {"model":"<very long string>"}`; `POST /api/chat with a long model`  
Steps:
1. Call RecordUsage with models of 1 KB, 1 MB and 8 MB on a temp database and compare file growth.

**Observed:** Stored length equalled the string length at each size. Database plus WAL grew 8 KB, 1.07 MB and 17.9 MB respectively (about 2.2x for the 8 MB string). Filling a disk was not attempted.

**Fix:** Reject models longer than about 256 bytes in proxyHandler and handleChat, truncate in RecordUsage as a backstop, and prune old usage rows.
- `chat/internal/server/handlers.go`: if len(model) > 256 { writeErr(w, http.StatusBadRequest, "invalid model"); return }  // proxyHandler and handleChat
- `chat/internal/users/store.go`: model = model[:min(len(model),256)] in RecordUsage
---

## 2. One user's sync pull materialises several times the stored data in memory, with no byte cap or concurrency limit
**Severity: medium** (likelihood medium: One account and ordinary requests; parallelism is free. Impact medium: Can take down the shared process (and the /v1 proxy) on a small host; recoverable by restart, no data loss. OOM itself not demonstrated.)  
**Confidence:** medium. Memory multiplier reproduced and independently re-read; the host RAM that decides OOM is unknown.  
**Fingerprint:** `users/sync-pull-page-unbounded-memory`

ChatsSince bounds a page by row count (25), not bytes. A user can store 256 MB of chats (items up to 32 MB). Each row is copied from the driver into a string, then into a json.RawMessage, then into the response encoder. GET /api/sync has no concurrency cap and the compose file sets no memory limit.

**Root cause:** Pagination is by row count only and the per-owner byte quota is much larger than a safe page.  
**Intended behavior:** A sync pull should have bounded memory per request regardless of what one user has stored.

**Conditions**
- authentication_level: Any active user with a session cookie, and CHAT_SYNC enabled (default true).
- data_state: The user has stored a large history (up to the 256 MB quota).
- environmental_dependency: Whether the process is OOM-killed depends on host or container RAM, which the repo does not set.

**Trace**
1. `entrypoint` `chat/internal/server/sync.go:31` (handleSyncPull): GET /api/sync?since=N by any authenticated cookie principal. 'since' is client-controlled and an out-of-range value resets to 0. There is no concurrency or response size control.
2. `propagation` `chat/internal/users/chats.go:54` (ChatsSince): Query selects up to chatPage+1 rows including the full data TEXT column. Each row is scanned into a string (line 65) and copied to json.RawMessage (line 74). The page limit is a row count of 25 (line 18).
3. `sink` `chat/internal/server/sync.go:38` (handleSyncPull): writeJSON marshals the whole items slice into one response, which makes another full copy of up to the page's data before it is written.

**Local reproduction (target-neutral)**  
Attacker: An authenticated user with sync enabled.  
Inputs: `PUT /api/sync/{id} x8 with ~16 MB JSON objects`; `then repeated GET /api/sync?since=0, several in parallel`  
Steps:
1. Create one dummy user and store 8 items of about 16 MB.
2. Call ChatsSince(since=0) plus JSON encoding once, then four in parallel, sampling heap in use.

**Observed:** With 128 MB stored, one pull peaked at 697 MB of heap in use (about 5.4x the data) and four parallel pulls peaked at 1.47 GB. At the 256 MB quota this extrapolates to roughly twice that. No OOM kill was observed.

**Fix:** Cap each page by cumulative bytes (about 4 MB, always at least one item, set more=true), add a per-process semaphore on /api/sync, and set a container memory limit.
- `chat/internal/users/chats.go`: accumulate len(data) while scanning; stop the page and set more=true once the running total exceeds 4<<20 (after at least one item)
- `docker-compose.yml`: mem_limit: 1g  # size to the host
---

## 3. Model allowlist is not applied to non-POST/PUT /v1 routes, so a restricted user can reach withheld models over the Responses WebSocket
**Severity: medium** (likelihood medium: Needs only a user key and one raw request; no special timing. Impact medium: Defeats the per-user model restriction (cost and policy control) but crosses no authentication or data-isolation boundary.)  
**Confidence:** medium. Gate bypass and the 101 through the real proxy code are reproduced locally; upstream per-turn auth and model routing were traced in source, but no real upstream executed a withheld model.  
**Fingerprint:** `v1proxy-allowlist-bypass-nonpost-ws-routes`

proxyHandler enforces the per-user model allowlist only inside an `if POST || PUT` block. Every other method, including a GET with `Upgrade: websocket`, goes straight to the reverse proxy with the privileged server key injected. Upstream serves GET /v1/responses as a WebSocket whose per-frame `model` is executed through the normal credential routing, and its per-turn auth re-runs the same access check that the injected shared key satisfies. A restricted user can therefore name a model the admin withheld in a WebSocket frame, and the gate never sees it. The local probe proved the gate-side half end to end; no real upstream executed a frame.

**Root cause:** The gate is a denylist keyed on method and body shape, not a fail-closed method and path allowlist for restricted principals.  
**Intended behavior:** A restricted user must name exactly one allowed model, and the wrapper fails closed (docs/architecture.md, handlers.go comment on requestModel).

**Conditions**
- authentication_level: Any active user with a valid key or session cookie.
- authorization_role: The user must be restricted (non-nil allowedModels); that is the principal the control exists for.
- system_configuration: An upstream credential serving the target model must exist; for a withheld model this is true by construction because the user's model list comes from the same upstream.
- third_party_dependency: Upstream /v1/responses WebSocket route is enabled (it is registered by default in the vendored CLIProxyAPI).

**Trace**
1. `entrypoint` `chat/internal/server/server.go:82` (Handler: mux.Handle("/v1/", s.requireAuth(s.proxyHandler()))): Any active user key or session cookie reaches the /v1/ catch-all for all methods and sub-paths. Only GET /v1/models is handled locally (line 81).
2. `propagation` `chat/internal/server/handlers.go:94` (proxyHandler closure): The Allows/requestModel check sits inside `if r.Method == POST || PUT`. GET, including an Upgrade: websocket request, skips it and goes straight to rp.ServeHTTP at line 111.
3. `propagation` `chat/internal/server/handlers.go:85` (ReverseProxy.Rewrite): The outbound request has Cookie, Authorization, X-Api-Key and forwarding headers removed. Authorization is then set to the privileged server UPSTREAM_KEY.
4. `sink` `cliproxyapi/internal/api/server_routes.go:90` (v1.GET("/responses", openaiResponsesHandlers.ResponsesWebsocket)): Upstream WebSocket route behind standard auth, which the injected key satisfies. Each frame's model is read at openai_responses_websocket.go:723 and passed on with no reference to the chat-side allowlist. The realtime routes at lines 105-112 are also GET and ungated.

**Local reproduction (target-neutral)**  
Attacker: A restricted user holding a Bearer key.  
Inputs: `GET /v1/responses with Upgrade: websocket, then a response.create frame whose model is not in the user's allowlist`; `GET /v1/realtime?model=<withheld model>`  
Steps:
1. Create a dummy user restricted to one model.
2. As that user send a raw HTTP/1.1 Upgrade request to /v1/responses with the Bearer key.
3. Observe whether the proxy completes the upgrade and what the upstream stub sees.

**Observed:** Control: POST /v1/chat/completions with a withheld model returned 403. A GET Upgrade to /v1/responses returned 101 Switching Protocols through the proxy, the upstream stub saw Authorization: Bearer server-key and Upgrade: websocket, and bytes flowed back after the upgrade. GET /v1/realtime?model=secret-z reached upstream with the query intact. No gate decision was made for either.

**Fix:** For restricted users (AllowedModels() != nil), allow only an explicit method+path list and return 403 for everything else, including any request carrying Upgrade.
- `chat/internal/server/handlers.go`: if p.AllowedModels() != nil && !restrictedRouteOK(r) { writeErr(w, http.StatusForbidden, "route not allowed"); return }  // restrictedRouteOK: POST on /v1/chat/completions, /v1/messages, /v1/responses, /v1/completions, /v1/messages/count_tokens; GET /v1/models; no Upgrade header
---

## 4. A caller-caused upstream error disables native web search for all users for 10 minutes
**Severity: low** (likelihood medium: One request per 10 minutes keeps it active. Impact low: Other users lose native search for a window and their queries go to third-party providers; no data exposed to the attacker, no outage.)  
**Confidence:** medium. Mechanism reproduced and upstream 400 traced in source; real upstream not exercised.  
**Fingerprint:** `agent-native-cooloff-global-dos-by-any-user`

Agent.Run sets one process-wide 10-minute cooloff whenever the native search level fails before any text, including for errors the caller can cause. The upstream returns HTTP 400 `unknown provider for model X` for an unrouteable model, and an unrestricted user may send any model name. While the cooloff is active every user's Claude search turn falls back to the client-side tool loop.

**Root cause:** Caller-induced 4xx errors are treated as an upstream-health signal for a shared circuit breaker.  
**Intended behavior:** Only upstream outages (5xx, 429, network errors) should trip the breaker.

**Conditions**
- authentication_level: Any active user.
- authorization_role: The user has no model allowlist (default), or is allowed a claude* model.
- system_configuration: claude_native must be in SEARCH_ORDER (NativeOK).

**Trace**
1. `entrypoint` `chat/internal/server/handlers.go:158` (handleChat): An authenticated user POSTs /api/chat. decode reads the body (32 MB cap), Validate runs, and p.Allows(req.Model) runs. Any user whose allowlist permits a claude* model, or an unrestricted user, reaches Run with attacker-shaped model name and content.
2. `propagation` `chat/internal/agent/types.go:80` (Request.Validate): Image parts are checked only for user role, media type in {png,jpeg,webp,gif} and non-empty data. Base64 validity is not checked, and the model name is only checked to be non-empty.
3. `propagation` `chat/internal/agent/native.go:56` (runNative): toClaude forwards the image data and text verbatim to /v1/messages. A non-200 response returns upstreamError with wroteText=false. An SSE 'error' event returns an error at native.go:105 before any text. A transport error returns 'upstream unreachable'.
4. `sink` `chat/internal/agent/agent.go:52` (Agent.Run): When err != nil, wroteText is false and ctx.Err() is nil, nativeDownUntil.Store(now+10m) is set on the shared Agent. The gate at agent.go:46 then skips runNative for every user's search turn until it expires. runLoop at agent.go:54 handles those turns instead.

**Local reproduction (target-neutral)**  
Attacker: An authenticated user.  
Inputs: `POST /api/chat {"model":"claude-nonexistent","search":true,...}`  
Steps:
1. With a stub upstream returning 400 on /v1/messages, run one failing search turn, then a normal one, and check which endpoints are called.

**Observed:** After the failing turn the cooloff was set about 10 minutes ahead; the next user's search turn made no /v1/messages call and used chat/completions instead. In the upstream source an unknown model yields 400 model_not_found via the shared provider resolution that /v1/messages also uses. Not run against the real upstream.

**Fix:** Only set the cooloff for 5xx, 429 or network errors: have upstreamError return a typed error with the status and skip the cooloff for other 4xx.
- `chat/internal/agent/agent.go`: if err != nil && !wroteText && ctx.Err()==nil && isOutage(err) { nativeDownUntil.Store(...) }
---

## 5. fetch_url errors reveal whether a name resolves to a blocked address and which IP, via the SSE stream
**Severity: low** (likelihood low: Needs the model to cooperate; retryable. Impact low: Reveals existence and addresses of internal names; no ports, content or access.)  
**Confidence:** high. Error text reproduced exactly; reachability through the model is behavioural.  
**Fingerprint:** `agent/fetch-url-error-text-internal-dns-ip-oracle`

Fetcher.Fetch returns the raw HTTP client error, and the agent loop sends err.Error() to the browser in the search_result event. The SSRF guard error is wrapped with the resolved address, so a user who gets the model to fetch a chosen hostname can tell a name that resolves to a private address from a nonexistent name, and read the address.

**Root cause:** Transport errors are relayed verbatim instead of being mapped to a fixed set of messages.  
**Intended behavior:** Errors shown to users should not disclose internal resolution results; web_search already returns a constant on failure.

**Conditions**
- authentication_level: Any active user with search enabled.
- user_interaction: The model must choose to call fetch_url on the user-supplied URL; this is common but not deterministic.
- environmental_dependency: Only names that resolve inside the container network (for example compose service names) reveal anything new.

**Trace**
1. `entrypoint` `chat/internal/server/handlers.go:158` (POST /api/chat handleChat): Authenticated user submits a chat request (decoded at line 161, validated at 164); the agent loop then runs and the model may call fetch_url with a user-steered URL.
2. `propagation` `chat/internal/search/fetch.go:43` (dialer.Control): Dial guard runs on the resolved address and returns errors.New('blocked address'); net.Dialer wraps Control errors in an OpError that carries the network and resolved address.
3. `propagation` `chat/internal/search/fetch.go:110` (Fetcher.Fetch): Returns the raw error from f.client.Do (a *url.Error containing the URL and the underlying dial error) unmodified; checkURL errors earlier are static strings.
4. `sink` `chat/internal/agent/loop.go:297` (toolRunner.run): emit(Event{Type:'search_result', Error: err.Error()}) sends the raw text to the browser; line 298 returns the same text to the model.

**Local reproduction (target-neutral)**  
Attacker: An authenticated user steering the model.  
Inputs: `Ask the assistant to fetch http://<internal-service-name>/ and then a nonexistent name`  
Steps:
1. Call Fetch against localhost, 127.0.0.1 and unresolvable names inside the loopback-only sandbox and compare the error text.

**Observed:** localhost gave `dial tcp [::1]:80: blocked address`, 127.0.0.1 gave `dial tcp 127.0.0.1:80: blocked address`, and unresolvable names gave `lookup <name>: no such host`.

**Fix:** Map fetch errors to a small fixed set (for example blocked destination, fetch failed) in fetch.go and loop.go, and log the detail server-side only.
- `chat/internal/agent/loop.go`: emit(Event{Type:"search_result", ID:c.ID, Error:"fetch failed"}); log.Printf("fetch_url: %v", err)  // and return a generic string to the model
---

## 6. Authentication aggregates all of a user's usage rows on every request; the table is never pruned
**Severity: low** (likelihood low: Needs about 100k requests for an 18 ms effect. Impact low: Mostly self-inflicted slowness plus small queueing for others.)  
**Confidence:** medium. Per-user growth reproduced; effect on other users inferred from the single-connection design.  
**Fingerprint:** `server/usage-aggregate-on-every-auth-unbounded-usage-rows`

selectUser LEFT JOINs the usage table and computes COUNT/SUM/MAX over every row the user has ever generated, on each authenticated request, on the single connection. Usage rows are inserted per request and removed only when the user is deleted.

**Root cause:** Per-user totals are recomputed from an append-only table on the hot path, with no counters or retention.  
**Intended behavior:** Authentication should cost constant time regardless of history length.

**Conditions**
- authentication_level: Any active user key or session.
- data_state: The user has accumulated many usage rows (about 100k for 18 ms).

**Trace**
1. `entrypoint` `chat/internal/server/session.go:60` (authenticate): Cookie user path calls s.users.ByID on every request (line 66 calls ByKey on the /v1 bearer path); authenticated low-privilege user is the lower-trust principal.
2. `propagation` `chat/internal/users/store.go:111` (selectUser / ByID / ByKey): Query LEFT JOINs usage on user_id and computes COUNT, SUM, SUM, MAX with GROUP BY over every row of that user; only usage_user(user_id) index exists (line 67), so the token sums need a table lookup per row.
3. `propagation` `chat/internal/server/handlers.go:109` (proxyHandler): Each permitted /v1 POST/PUT inserts a usage row via RecordUsage before the upstream is contacted; handleChat does the same at line 220. No per-user rate limit or cap is visible on /v1.
4. `sink` `chat/internal/users/store.go:50` (Open): db.SetMaxOpenConns(1) serializes all DB work for all users on one connection, so a long aggregate delays other users' auth and writes (busy_timeout 5000 in the DSN at line 46).

**Local reproduction (target-neutral)**  
Attacker: An authenticated user generating requests.  
Inputs: `Many small POST /v1/* requests that each record a usage row`  
Steps:
1. Insert usage rows for a dummy user in steps up to 100k and time ByID for that user and for a second user with no rows.

**Observed:** ByID for the heavy user took 0.2 ms at 1k rows, 1.8 ms at 10k and 18 ms at 100k. The second user's own lookup stayed at about 15 microseconds. Cross-user queueing was not measured directly; it follows from the single connection.

**Fix:** Keep running request and token counters (and last_used) on the users row, updated in RecordUsage, and prune or roll up old usage rows.
- `chat/internal/users/store.go`: maintain counters in users and select them directly; drop the LEFT JOIN aggregate from selectUser
---

## 7. Every sync write scans all of the owner's stored bytes on the single shared DB connection, adding latency for all users
**Severity: low** (likelihood medium: Trivial to run once the history is stored. Impact low: Adds tens to hundreds of ms to every user's requests while it runs; no stall or data impact shown.)  
**Confidence:** high. Reproduced locally with a clear linear trend and independently re-read.  
**Fingerprint:** `users/sync-put-quota-scan-length-data-single-conn`

writeChat computes the owner's usage with SELECT COUNT(*), SUM(LENGTH(data)) inside a transaction before any cheap rejection, on the only database connection. A user holding a large history makes each tiny write cost a full scan, and every other user's authentication lookup queues behind it.

**Root cause:** Quota is recomputed by scanning stored values on every write instead of being kept as a counter, on a single-connection pool.  
**Intended behavior:** A write should cost time proportional to its own size, and one user's writes should not noticeably slow others.

**Conditions**
- authentication_level: Any active user with a session cookie, CHAT_SYNC enabled.
- data_state: The attacker has stored a large history (the scan cost scales with it).

**Trace**
1. `entrypoint` `chat/internal/server/sync.go:41` (handleSyncPut): PUT /api/sync/{id}, authenticated cookie principal. Body up to 32 MB (maxSyncBody, line 18, decode at line 51). Validation is only chat id regex, updated>0 and data being a JSON object (lines 43-57).
2. `propagation` `chat/internal/server/sync.go:59` (handleSyncPut): Calls chatStore.PutChat with the caller's user id and the raw data. No rate or concurrency limit is applied on this route.
3. `propagation` `chat/internal/users/chats.go:95` (writeChat): s.db.Begin() takes the only pooled connection (MaxOpenConns=1) and holds it until commit or rollback.
4. `sink` `chat/internal/users/chats.go:111` (writeChat): SELECT COUNT(*), COALESCE(SUM(LENGTH(data)),0) over all of the owner's non-deleted chats (excluding id), run before the quota comparison at line 115, which can return ErrQuota only after the scan.

**Local reproduction (target-neutral)**  
Attacker: An authenticated user with sync enabled.  
Inputs: `PUT /api/sync/{id} with a ~100-byte object, repeated, after storing a large history`  
Steps:
1. Store 64 MB for dummy user A, then loop tiny PutChat calls from 1, 8 and 32 goroutines.
2. Meanwhile time ByID for dummy user B.

**Observed:** A tiny write cost 6.5 ms with 8 MB stored, 27 ms with 32 MB and 47 ms with 64 MB (linear). Victim ByID went from about 17 microseconds to about 50 ms mean and 120-240 ms worst, with no further growth from 1 to 32 attacker goroutines. This is a latency tax, not an outage; at the 256 MB cap it extrapolates to roughly 200 ms per write.

**Fix:** Keep a per-owner byte counter updated in the same transaction (or an indexed size column) so writes do not scan, and optionally rate-limit sync writes.
- `chat/internal/users/chats.go`: replace the SUM(LENGTH(data)) scan with a chat_quota(owner,bytes,n) row updated by the same tx
---
