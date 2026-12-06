# Security audit run 2: local revalidation of run-1 leads (cliproxy-chat)

**Profile:** standard, **scoped revalidation**. **Source ref:** `2b032a9` (worktree clean). **Budget:** none; 3 fresh verifier agents. **Execution:** sandboxed source-and-local-only (macOS `sandbox-exec`: no external network, loopback only, writes limited to a scratch copy, empty env, `GOPROXY=off`, Go 1.27.4). Dependencies were downloaded once, outside the sandbox, pinned by `go.sum`. **Prior run:** run-1 (source-only, 0 confirmed, 9 needs_validation, 1 rejected). Its ledger validates and remains the source-coverage record; no same-source record was carried unchecked, all ten were re-examined.

> **This is a partial pass.** It resolves the ten run-1 records with local execution. It did not hunt for new issues, did not build a new coverage ledger (`run_status: incomplete`, reason `scoped_revalidation_without_new_coverage_ledger`), did not build the Docker image, and did not run a real upstream or model. Verifiers were grouped three ways, not one per record. Existing Go tests all pass in the sandbox.

## Verdict for deployment
**No critical or high finding. Seven confirmed issues (3 medium, 4 low) and 1 lead remain.** Nothing here is remote or unauthenticated: every issue needs a valid user key or cookie. If your users are trusted people you created yourself, this is deployable with the three medium fixes below as the pre-deploy set. If you rely on per-user model restrictions or run on a small host, do them first. Per the project gate, "clean or accepted-risk-documented" is not yet met until you fix or accept each item below.

## Confirmed findings
| Sev | Title | Boundary | Result observed locally |
|---|---|---|---|
| medium | Model allowlist not applied to non-POST/PUT `/v1` routes (WebSocket, realtime GET) (`v1proxy-allowlist-bypass-nonpost-ws-routes`) | restricted user -> models admin withheld | Upgrade GET to `/v1/responses` got 101 through the proxy with the server key; `GET /v1/realtime?model=` reached upstream ungated |
| medium | Sync pull memory: page limited by rows, not bytes (`users/sync-pull-page-unbounded-memory`) | user -> availability | 128 MB stored: 697 MB peak heap for one pull, 1.47 GB for four parallel |
| medium | Unbounded model string stored per request (`server/usage-model-string-unbounded-persistence`) | user -> shared /data volume | 8 MB model stored as 8 MB; +18 MB db/WAL growth |
| low | Sync writes scan all stored bytes on the single DB connection (`users/sync-put-quota-scan-length-data-single-conn`) | user -> other users' latency | other user's lookup 17 us -> ~50 ms mean, 120-240 ms worst; does not worsen with more attacker goroutines |
| low | Auth aggregates all usage rows each request (`server/usage-aggregate-on-every-auth-unbounded-usage-rows`) | user -> latency | 18 ms per auth at 100k rows for that user only |
| low | `fetch_url` errors reveal blocked-vs-nonexistent hosts and IPs (`agent/fetch-url-error-text-internal-dns-ip-oracle`) | user -> internal DNS facts | `dial tcp 127.0.0.1:80: blocked address` vs `lookup X: no such host` |
| low | Any user can trip a global 10-minute native-search cooloff (`agent-native-cooloff-global-dos-by-any-user`) | user -> search behavior of all users | next user's turn skipped native search; upstream returns 400 for unknown model |

Full path, reproduction and fix for each: `FINDINGS-DETAIL.md`.

## Needs validation (no severity)
1. `v1proxy-model-gate-top-level-vs-realtime-session-model`: the gate checks only the top-level `model`; the upstream realtime handler uses `session.model`. Gate half reproduced. Needs a Codex OAuth credential and the realtime routes enabled to matter. Closed anyway by fix 1 below. See `NEEDS-VALIDATION.md`.

## Resolved without a finding
- `search/fetch_url-model-chosen-url-exfil-channel`: **rejected** as a boundary violation. The tool's purpose is fetching model-chosen URLs; the probe shows only that the query reaches a public host. Residual prompt-injection risk, hardening only (cap URL length, or require URLs to come from the user message or search results).
- `v1proxy-shared-key-tunnel-hub-exposure`: stays rejected (run-1).

## Recommended fixes, in order
1. **`handlers.go` proxyHandler:** for restricted users allow only `POST` on `/v1/chat/completions`, `/v1/messages`, `/v1/responses`, `/v1/completions`, `/v1/messages/count_tokens` and `GET /v1/models`; 403 everything else, including any `Upgrade`. Closes the allowlist finding, the realtime lead and the unmodelled-routes concern (`/v1/videos`, `/v1/live`, ...).
2. **Cap model length (~256 bytes)** in proxyHandler and handleChat; truncate in RecordUsage.
3. **Sync:** cap `ChatsSince` pages by bytes (~4 MB), add a concurrency limit on `/api/sync`, set a compose `mem_limit`. Replace the quota `SUM(LENGTH())` scan with a stored counter, and keep per-user usage counters instead of aggregating on every auth.
4. Map `fetch_url` errors to fixed messages; only trip the native cooloff on 5xx/429/network errors.
5. Run-1 hardening notes still apply (add `.dockerignore`, pin base images, session revocation, compose `cap_drop`/`no-new-privileges`, healthcheck). They were source-only and are unchanged.

## Not covered
Docker image build and runtime hardening; real upstream behavior (WebSocket frames, realtime, native search); real-model prompt-injection susceptibility; host RAM, disk size and ingress limits; anything outside run-1's scope. Re-run this skill on the fixed code before the deploy gate.

## Run notes
- I first wrote setup files into run-1's directory by mistake; I removed only my own files (`agents/main`, `sandbox.sb`, `sbrun.sh`) and verified run-1 is intact (16 entries, 26 agent dirs, ledger still validates).
- The initial sandbox blocked loopback and the server tests failed; I allowed loopback only. This is host loopback, not an isolated namespace.
- Lead 5 turned out less severe than run-1 suggested (a latency tax that does not scale with attacker concurrency); lead 2 was promoted by the verifier after I traced the upstream per-turn auth and confirmed the shared key satisfies it.
- Validators: `findings.json` PASS (10 records); run-1 `coverage-ledger.json` PASS (15 units).
