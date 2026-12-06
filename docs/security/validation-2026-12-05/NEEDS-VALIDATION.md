# Needs validation

Leads without severity. Not confirmed vulnerabilities. Do not send audit traffic to a live system.

## 1. Model allowlist on /v1 POST checks only top-level `model`, but Codex realtime/live routes use `session.model`
**Fingerprint:** `v1proxy-model-gate-top-level-vs-realtime-session-model`

proxyHandler (handlers.go:94-110) runs requestModel on POST/PUT bodies. requestModel (handlers.go:121-152) reads only the top-level `model` key and skips nested values as RawMessage. Upstream CLIProxyAPI registers POST /v1/realtime, /v1/realtime/calls, /v1/realtime/client_secrets and /v1/realtime/sessions on the same engine (server_routes.go:105-110). For the call routes, modelFromJSON (live.go:786-800) returns session.model first and uses top-level `model` only as a fallback. prepareCallRequest (live.go:566) feeds that value into model selection, and rewriteCallRequestModel (live.go:603-623) writes it into session.model. For client_secrets, normalizeClientSecretSession (client_secret.go:341) reads only clientSession["model"] from the session object. A restricted user can therefore send {"model":"<allowed>","session":{"type":"realtime","model":"<not allowed>"}}, which the gate passes, and upstream picks the nested model. The usage row also records the allowed model. The source trace is consistent. The boundary effect, that a restricted principal obtains a non-allowed model, depends on deployment: a Codex OAuth credential present, the live/realtime handler enabled, and what models the endpoint accepts. The impact is limited to bypassing a per-user model allowlist. It needs an authenticated, restricted user. It is the same class of boundary as the already-noted GET/WebSocket method gap, but a different root cause.

**Claimed root cause:** Parse-location disagreement between the chat gate and upstream. The gate enforces the top-level `model` key, while the Codex live handlers choose the executed model from `session.model` (preferred in modelFromJSON, the only source in createClientSecret/normalizeClientSecretSession). The gate does not check the key upstream will use.

**Trace**
1. `entrypoint` `chat/internal/server/server.go:82` (mux.Handle("/v1/", requireAuth(proxyHandler()))): A restricted user (ccp_ bearer key or cookie) POSTs a JSON body to /v1/realtime, /v1/realtime/calls, /v1/realtime/client_secrets, /v1/realtime/sessions or /v1/live.
2. `propagation` `chat/internal/server/handlers.go:100` (proxyHandler / requestModel): requestModel returns the top-level model with ok=true when a single top-level `model` key exists. The nested session object is ignored. p.Allows passes, the body is replayed unchanged, and ReverseProxy injects the server UPSTREAM_KEY.
3. `propagation` `cliproxyapi/internal/api/server_routes.go:106` (realtime route registration): The realtime/client_secrets/sessions POST routes are served by the same gin engine under realtimeAuth/standardAuth, which the injected shared key satisfies (same auth path the proxy uses for all /v1 traffic; exact middleware not re-read in detail).
4. `propagation` `cliproxyapi/internal/client/codex/live/live.go:786` (modelFromJSON): Returns trimmed Session.Model if non-empty, otherwise top-level Model. prepareCallRequest (line 566) uses it, and rewriteCallRequestModel (line 603-623) sets session.model to codexRealtimeModel(model). normalizeClientSecretSession (client_secret.go:341) uses only clientSession["model"].
5. `sink` `cliproxyapi/internal/client/codex/live/live.go:247` (Handle -> selectOAuth): The upstream Codex realtime call is selected and executed with the model derived from session.model, not the top-level model the gate checked.

**Blockers**
- Local probe established that the chat gate passes a body whose nested session.model is withheld and forwards it unchanged with the server key; upstream modelFromJSON (live.go:786) prefers session.model. The result (a withheld realtime model actually executing) was not observed.
- A Codex OAuth credential must be configured, because the realtime handler selects only codex OAuth credentials; this is a deployment fact outside the repository.
- codexRealtimeModel maps gpt-realtime* to a default live model, so the executed model may differ from the requested one.

**Local plan:** Done for the gate side: requestModel returns the allowed top-level model for {"model":"gpt-x","session":{"model":"secret-z"}} and the proxy forwards the body unchanged. Remaining local step: unit-test live.modelFromJSON on the same body inside the cliproxyapi module once its dependencies are available offline.

**Owner-observed check:** Owner check in staging with a dummy restricted user: confirm whether a Codex OAuth credential and the realtime routes are enabled; if not, this lead cannot execute and the method+path allowlist for lead v1proxy-allowlist-bypass-nonpost-ws-routes removes it anyway.
