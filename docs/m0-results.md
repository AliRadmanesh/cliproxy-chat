# M0 results (2026-12-02)

Setup: prebuilt `eceasy/cli-proxy-api:latest` (built 2026-11-22, slightly older than the `cliproxyapi/` clone, 2026-11-27) in Docker, bound to 127.0.0.1:8317, one Claude OAuth credential (login via `-claude-login -no-browser`), scratch config in `data/m0/` (git-ignored). Model: `claude-haiku-5-5`.

| Check | Result |
|---|---|
| `GET /v1/models` | 20 Claude models listed |
| `POST /v1/messages` streaming | Works; standard Anthropic SSE events |
| Native `web_search_20250305` via OAuth | **Works.** 2 `server_tool_use` + 2 `web_search_tool_result` (19 result entries), 3 `citations_delta`, 0 errors, `end_turn` |
| Real `agent.Run`, level 1 | 2 sequential searches, events translated correctly, answer streamed |
| Real `agent.Run`, level 2-4 loop (DDG provider) | 3 rounds: parallel searches, parallel `fetch_url`, then another search; answer produced; ~44k input tokens, so tool results are large (consider lowering the 16k-char fetch cap) |

Decisions: ladder starts at level 1 for Claude models (no need to skip it). Not tested: `web_fetch` server tool, `pause_turn` behaviour (never triggered), non-Claude models, Tavily/Brave/SearXNG.

The full `chat` binary was not run end-to-end (Go modules can't be downloaded in this sandbox); the agent/upstream/search packages were run directly against the live proxy.
