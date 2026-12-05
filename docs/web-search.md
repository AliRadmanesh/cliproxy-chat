# Agentic web search

Requirement: model may issue **multiple searches per turn** (search -> read -> refine -> search again), like Claude Code. Fallback ladder, tried in order per request.

## Ladder
| Level | Provider | How | Notes |
|---|---|---|---|
| 1 | **Claude native `web_search`** | Send `tools:[{"type":"web_search_20250305","name":"web_search","max_uses":N}]` to `/v1/messages`. Anthropic runs the loop server-side; multiple searches happen inside one response. | Must verify it passes through OAuth-subscription proxying. Upstream has `internal/cache/claude_web_search_result_cache.go` and web_search handling in executors — read these first. Also `web_fetch` server tool if available. |
| 2 | **Client-side tool loop + Brave/Tavily/Exa** (keyed API) | We define `web_search` + `fetch_url` as normal function tools; server executes them and loops. | Works with any model behind the proxy. Tavily/Exa return extracted content (fewer fetches). |
| 3 | **Self-hosted SearXNG** | Same loop, free backend (`/search?format=json`). | Needs JSON format enabled; flaky engines, rate limits. |
| 4 | **Direct scrape fallback** (DuckDuckGo HTML) | Last resort. | Fragile; ToS-grey. |

Levels 2–4 are all "search provider" implementations behind one Go interface; the agent loop is shared.

```go
type Searcher interface {
    Name() string
    Search(ctx context.Context, q string, n int) ([]Result, error)
}
// Fetcher: fetch_url(url) -> readable text (go-readability), size/time capped.
```

## Fallback rules
1. Config `search.order: [claude_native, tavily, brave, searxng, ddg]`.
2. Level 1 is attempted only if model is Claude-family. Probe once at startup + cache result; on error (`tool not supported`, 4xx/5xx) mark down for a cool-off (e.g. 10 min) and fall to next.
3. Providers 2–4 chosen by first healthy one; per-provider failure (timeout/429/empty) -> next in order within the same query.
4. UI shows which level served each search.

## Agent loop (levels 2–4)
```
messages = [system, user]
for step in 1..MAX_STEPS (default 8):
    resp = stream(model, messages, tools=[web_search, fetch_url])
    forward text deltas to client (SSE)
    if no tool_use: break
    run all tool_use blocks IN PARALLEL (errgroup), emit "search" SSE events
    append assistant tool_use + user tool_result blocks
    if total tool calls > budget: force final answer (tool_choice none)
```
Controls: `MAX_STEPS`, per-turn search budget, per-call timeout (10s), result truncation (~4k tokens/result), URL dedupe, SSRF guard on `fetch_url` (block private/loopback/link-local IPs, re-check after redirects), response size cap (2 MB).
Parallel tool calls: model can emit several `tool_use` in one step; execute concurrently.

## Level 1 specifics
- Response contains `server_tool_use` + `web_search_tool_result` blocks, and text with `citations`. Pass through to UI; render citations as source chips.
- Multi-turn: must send prior `web_search_tool_result` blocks (with `encrypted_content`) back unmodified when continuing a conversation, else citations/context break.
- `pause_turn` stop reason: re-send to continue the server-side loop.
- Open question (test day 1): does the subscription OAuth path accept the server tool? If not, level 1 is skipped permanently and ladder starts at 2.

## Testing
- Unit: each Searcher against recorded fixtures; fallback ordering with fake failing providers.
- Integration: prompt needing >=3 dependent searches, assert >=3 tool rounds and cited answer.
