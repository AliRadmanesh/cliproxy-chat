package search

import (
	"bytes"
	"context"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var httpClient = &http.Client{}

// ---- Tavily (level 2): returns extracted content, so fewer fetches needed.

type Tavily struct{ Key, Base string }

func (Tavily) Name() string { return "tavily" }

func (t Tavily) Search(ctx context.Context, q string, n int) ([]Result, error) {
	base := orDefault(t.Base, "https://api.tavily.com")
	body, _ := json.Marshal(map[string]any{"query": q, "max_results": n})
	req, _ := http.NewRequestWithContext(ctx, "POST", base+"/search", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+t.Key)
	var out struct {
		Results []struct{ Title, URL, Content string } `json:"results"`
	}
	if err := doJSON(httpClient, req, &out); err != nil {
		return nil, err
	}
	var res []Result
	for _, r := range out.Results {
		res = append(res, Result{r.Title, r.URL, clip(r.Content, 800)})
	}
	return res, nil
}

// ---- Brave (level 2)

type Brave struct{ Key, Base string }

func (Brave) Name() string { return "brave" }

func (b Brave) Search(ctx context.Context, q string, n int) ([]Result, error) {
	base := orDefault(b.Base, "https://api.search.brave.com")
	u := base + "/res/v1/web/search?count=" + strconv.Itoa(n) + "&q=" + url.QueryEscape(q)
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	req.Header.Set("X-Subscription-Token", b.Key)
	req.Header.Set("Accept", "application/json")
	var out struct {
		Web struct {
			Results []struct{ Title, URL, Description string } `json:"results"`
		} `json:"web"`
	}
	if err := doJSON(httpClient, req, &out); err != nil {
		return nil, err
	}
	var res []Result
	for _, r := range out.Web.Results {
		res = append(res, Result{stripTags(r.Title), r.URL, clip(stripTags(r.Description), 800)})
	}
	return res, nil
}

// ---- SearXNG (level 3): needs `search.formats: [html, json]` in its settings.

type SearXNG struct{ Base string }

func (SearXNG) Name() string { return "searxng" }

func (s SearXNG) Search(ctx context.Context, q string, n int) ([]Result, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", s.Base+"/search?format=json&q="+url.QueryEscape(q), nil)
	var out struct {
		Results []struct{ Title, URL, Content string } `json:"results"`
	}
	if err := doJSON(httpClient, req, &out); err != nil {
		return nil, err
	}
	var res []Result
	for _, r := range out.Results {
		if len(res) == n {
			break
		}
		res = append(res, Result{r.Title, r.URL, clip(r.Content, 800)})
	}
	return res, nil
}

// ---- DuckDuckGo HTML (level 4): last resort, fragile and ToS-grey. Off unless
// explicitly listed in SEARCH_ORDER.

type DDG struct{ Base string }

func (DDG) Name() string { return "ddg" }

var (
	ddgLink    = regexp.MustCompile(`(?s)<a[^>]*class="result__a"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	ddgSnippet = regexp.MustCompile(`(?s)<a[^>]*class="result__snippet"[^>]*>(.*?)</a>`)
	tagRe      = regexp.MustCompile(`<[^>]*>`)
)

func (d DDG) Search(ctx context.Context, q string, n int) ([]Result, error) {
	base := orDefault(d.Base, "https://html.duckduckgo.com")
	req, _ := http.NewRequestWithContext(ctx, "POST", base+"/html/", strings.NewReader(url.Values{"q": {q}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; cliproxy-chat)")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	page, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	links := ddgLink.FindAllSubmatch(page, -1)
	snips := ddgSnippet.FindAllSubmatch(page, -1)
	var res []Result
	for i, m := range links {
		if len(res) == n {
			break
		}
		r := Result{Title: stripTags(string(m[2])), URL: ddgTarget(html.UnescapeString(string(m[1])))}
		if i < len(snips) {
			r.Snippet = clip(stripTags(string(snips[i][1])), 800)
		}
		if r.URL != "" {
			res = append(res, r)
		}
	}
	return res, nil
}

// ddgTarget unwraps DDG's //duckduckgo.com/l/?uddg=<url> redirect links.
func ddgTarget(href string) string {
	if strings.HasPrefix(href, "//") {
		href = "https:" + href
	}
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	if t := u.Query().Get("uddg"); t != "" {
		return t
	}
	return href
}

func stripTags(s string) string {
	return strings.TrimSpace(html.UnescapeString(tagRe.ReplaceAllString(s, "")))
}

func orDefault(s, def string) string {
	if s != "" {
		return strings.TrimRight(s, "/")
	}
	return def
}
