package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"cliproxy-chat/internal/agent"
	"cliproxy-chat/internal/config"
	"cliproxy-chat/internal/search"
	"cliproxy-chat/internal/upstream"
)

// fakeUpstream plays CLIProxyAPI: records the Authorization it received and,
// for chat completions, asks for one web_search first, then answers.
type fakeUpstream struct {
	srv      *httptest.Server
	lastAuth atomic.Value
	calls    atomic.Int32
}

func newFakeUpstream(t *testing.T) *fakeUpstream {
	f := &fakeUpstream{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.lastAuth.Store(r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"gpt-x"},{"id":"claude-y"},{"id":"secret-z"}]}`)
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			if f.calls.Add(1) == 1 {
				io.WriteString(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"web_search","arguments":"{\"que"}}]}}]}`+"\n\n")
				io.WriteString(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"ry\":\"go 1.25\"}"}}]}}]}`+"\n\n")
				io.WriteString(w, `data: {"usage":{"prompt_tokens":10,"completion_tokens":5},"choices":[]}`+"\n\ndata: [DONE]\n\n")
				return
			}
			var body struct{ Messages []map[string]any }
			json.NewDecoder(r.Body).Decode(&body)
			last := body.Messages[len(body.Messages)-1]
			if last["role"] != "tool" || !strings.Contains(last["content"].(string), "Go 1.25 released") {
				t.Errorf("tool result not fed back: %v", last)
			}
			io.WriteString(w, `data: {"choices":[{"delta":{"content":"Answer"}}]}`+"\n\n")
			io.WriteString(w, `data: {"usage":{"prompt_tokens":20,"completion_tokens":7},"choices":[]}`+"\n\ndata: [DONE]\n\n")
		default:
			io.WriteString(w, `{"proxied":true}`)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

type fakeSearch struct{}

func (fakeSearch) Name() string { return "fake" }
func (fakeSearch) Search(_ context_, q string, n int) ([]search.Result, error) {
	return []search.Result{{Title: "Go 1.25 released", URL: "https://go.dev/blog", Snippet: "yes"}}, nil
}

func setup(t *testing.T) (*httptest.Server, *fakeUpstream, *memStore) {
	t.Helper()
	fu := newFakeUpstream(t)
	st := newMemStore()
	cfg := &config.Config{AdminPassword: "correct horse battery", SessionSecret: bytes.Repeat([]byte("s"), 32),
		UpstreamURL: fu.srv.URL, UpstreamKey: "server-key", Sync: true, MaxSteps: 4, SearchBudget: 5}
	up := upstream.New(cfg.UpstreamURL, cfg.UpstreamKey)
	ag := &agent.Agent{Up: up, Chain: search.Chain{fakeSearch{}}, Fetcher: search.NewFetcher(), MaxSteps: 4, SearchBudget: 5}
	spa := fstest.MapFS{"index.html": {Data: []byte("<html>spa</html>")}}
	ts := httptest.NewServer(New(cfg, st, up, ag).Handler(spa))
	t.Cleanup(ts.Close)
	return ts, fu, st
}

func client() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

func do(t *testing.T, c *http.Client, method, url, body string, hdr ...string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestAuthGating(t *testing.T) {
	ts, _, _ := setup(t)
	c := client()
	for _, p := range []string{"/auth/me", "/api/models", "/v1/models", "/v1/messages", "/api/admin/users"} {
		if r, _ := do(t, c, "GET", ts.URL+p, ""); r.StatusCode != 401 {
			t.Errorf("%s unauthenticated = %d, want 401", p, r.StatusCode)
		}
	}
	if r, body := do(t, c, "GET", ts.URL+"/", ""); r.StatusCode != 200 || !strings.Contains(body, "spa") {
		t.Error("SPA should be public")
	}
	if r, _ := do(t, c, "POST", ts.URL+"/auth/login", `{"password":"wrong"}`); r.StatusCode != 401 {
		t.Error("bad password accepted")
	}
}

func TestLoginRateLimit(t *testing.T) {
	ts, _, _ := setup(t)
	c := client()
	var last int
	for i := 0; i < 7; i++ {
		r, _ := do(t, c, "POST", ts.URL+"/auth/login", `{"password":"wrong"}`)
		last = r.StatusCode
	}
	if last != 429 {
		t.Errorf("after 7 failures got %d, want 429", last)
	}
}

func TestCrossOriginBlocked(t *testing.T) {
	ts, _, _ := setup(t)
	r, _ := do(t, client(), "POST", ts.URL+"/auth/login", `{"password":"correct horse battery"}`, "Origin", "https://evil.test")
	if r.StatusCode != 403 {
		t.Errorf("cross-origin POST = %d, want 403", r.StatusCode)
	}
}

func TestAdminUserLifecycleAndAllowlist(t *testing.T) {
	ts, fu, _ := setup(t)
	admin := client()
	if r, _ := do(t, admin, "POST", ts.URL+"/auth/login", `{"password":"correct horse battery"}`); r.StatusCode != 200 {
		t.Fatal("admin login failed")
	}
	_, body := do(t, admin, "POST", ts.URL+"/api/admin/users", `{"name":"bob","allowedModels":["gpt-x"]}`)
	var created struct {
		User struct{ ID int64 }
		Key  string
	}
	json.Unmarshal([]byte(body), &created)
	if !strings.HasPrefix(created.Key, "ccp_") {
		t.Fatalf("no key: %s", body)
	}

	bob := client()
	if r, _ := do(t, bob, "POST", ts.URL+"/auth/login", `{"key":"`+created.Key+`"}`); r.StatusCode != 200 {
		t.Fatal("user login failed")
	}
	// bob is not admin
	if r, _ := do(t, bob, "GET", ts.URL+"/api/admin/users", ""); r.StatusCode != 403 {
		t.Error("user reached admin API")
	}
	// model list filtered
	_, body = do(t, bob, "GET", ts.URL+"/api/models", "")
	if strings.Contains(body, "secret-z") || !strings.Contains(body, "gpt-x") {
		t.Errorf("models not filtered: %s", body)
	}
	// proxy: disallowed model refused, allowed model forwarded with the SERVER key
	if r, _ := do(t, bob, "POST", ts.URL+"/v1/chat/completions", `{"model":"secret-z"}`); r.StatusCode != 403 {
		t.Errorf("disallowed model = %d", r.StatusCode)
	}
	if r, _ := do(t, bob, "POST", ts.URL+"/v1/chat/completions", `{}`); r.StatusCode != 403 {
		t.Errorf("missing model must fail closed, got %d", r.StatusCode)
	}
	// ambiguous bodies must not slip a blocked model past the check (parser differential)
	for _, b := range []string{
		`{"model":"secret-z","model":"gpt-x"}`, `{"model":"gpt-x","model":"secret-z"}`,
		`{"Model":"gpt-x","model":"secret-z"}`, `{"MODEL":"gpt-x"}`, `[{"model":"gpt-x"}]`, `{"model":"gpt-x"`,
	} {
		if r, _ := do(t, bob, "POST", ts.URL+"/v1/other", b); r.StatusCode != 403 {
			t.Errorf("ambiguous body %s = %d, want 403", b, r.StatusCode)
		}
	}
	// (use a path the fake answers generically)
	_, body = do(t, bob, "POST", ts.URL+"/v1/other", `{"model":"gpt-x"}`, "Authorization", "Bearer client-supplied")
	if !strings.Contains(body, "proxied") || fu.lastAuth.Load() != "Bearer server-key" {
		t.Errorf("proxy: body=%s auth=%v", body, fu.lastAuth.Load())
	}
	// API clients can use the key directly as Bearer
	if r, _ := do(t, http.DefaultClient, "POST", ts.URL+"/v1/other", `{"model":"gpt-x"}`, "Authorization", "Bearer "+created.Key); r.StatusCode != 200 {
		t.Errorf("bearer key = %d", r.StatusCode)
	}
	// ...but not for the cookie-only /api
	if r, _ := do(t, http.DefaultClient, "GET", ts.URL+"/api/models", "", "Authorization", "Bearer "+created.Key); r.StatusCode != 401 {
		t.Error("bearer must not authenticate /api/*")
	}

	// deactivate -> immediate lockout of the existing session AND the key
	do(t, admin, "PATCH", ts.URL+"/api/admin/users/"+itoa(created.User.ID), `{"active":false}`)
	if r, _ := do(t, bob, "GET", ts.URL+"/auth/me", ""); r.StatusCode != 401 {
		t.Error("deactivated user's session still valid")
	}
	if r, _ := do(t, http.DefaultClient, "POST", ts.URL+"/v1/other", `{"model":"gpt-x"}`, "Authorization", "Bearer "+created.Key); r.StatusCode != 401 {
		t.Error("deactivated key still valid")
	}
}

func TestChatAgentLoop(t *testing.T) {
	ts, _, st := setup(t)
	c := client()
	do(t, c, "POST", ts.URL+"/auth/login", `{"password":"correct horse battery"}`)
	_, body := do(t, c, "POST", ts.URL+"/api/chat",
		`{"model":"gpt-x","search":true,"messages":[{"role":"user","content":"news?"}]}`)

	var types []string
	for _, line := range strings.Split(body, "\n") {
		if d, ok := strings.CutPrefix(line, "data: "); ok {
			var e agent.Event
			json.Unmarshal([]byte(d), &e)
			types = append(types, e.Type)
			if e.Type == "search_start" && e.Input != "go 1.25" {
				t.Errorf("tool args not reassembled: %q", e.Input)
			}
			if e.Type == "usage" {
				var u struct{ Input, Output int }
				json.Unmarshal([]byte(d), &u)
				if u.Input != 30 || u.Output != 12 {
					t.Errorf("usage not summed: %s", d)
				}
			}
		}
	}
	want := "search_start,search_result,delta,usage,done"
	if strings.Join(types, ",") != want {
		t.Errorf("events = %v, want %s", types, want)
	}
	_ = st
}

func TestChatValidation(t *testing.T) {
	ts, _, _ := setup(t)
	c := client()
	do(t, c, "POST", ts.URL+"/auth/login", `{"password":"correct horse battery"}`)
	for _, b := range []string{
		`{"model":"gpt-x","messages":[]}`,
		`{"model":"gpt-x","messages":[{"role":"system","content":"x"}]}`,
		`{"model":"gpt-x","messages":[{"role":"user","content":[{"type":"image","mediaType":"image/svg+xml","data":"x"}]}]}`,
		`{"model":"gpt-x","messages":[{"role":"assistant","content":"x"}]}`,
	} {
		if r, _ := do(t, c, "POST", ts.URL+"/api/chat", b); r.StatusCode != 400 {
			t.Errorf("%s -> %d, want 400", b, r.StatusCode)
		}
	}
}

func TestInflightCap(t *testing.T) {
	f := newInflight()
	for i := 0; i < maxConcurrentChats; i++ {
		if !f.acquire(7) {
			t.Fatalf("acquire %d refused", i)
		}
	}
	if f.acquire(7) {
		t.Error("cap not enforced")
	}
	if !f.acquire(8) {
		t.Error("cap must be per caller")
	}
	f.release(7)
	if !f.acquire(7) {
		t.Error("release did not free a slot")
	}
}

func TestSyncIsolationAndAuth(t *testing.T) {
	ts, _, _ := setup(t)
	if r, _ := do(t, http.DefaultClient, "GET", ts.URL+"/api/sync", ""); r.StatusCode != 401 {
		t.Error("sync must require a session")
	}
	admin := client()
	do(t, admin, "POST", ts.URL+"/auth/login", `{"password":"correct horse battery"}`)
	_, body := do(t, admin, "POST", ts.URL+"/api/admin/users", `{"name":"eve"}`)
	var created struct{ Key string }
	json.Unmarshal([]byte(body), &created)
	eve := client()
	do(t, eve, "POST", ts.URL+"/auth/login", `{"key":"`+created.Key+`"}`)

	if r, b := do(t, admin, "PUT", ts.URL+"/api/sync/c1", `{"updated":5,"data":{"title":"admin secret"}}`); r.StatusCode != 200 {
		t.Fatalf("put: %d %s", r.StatusCode, b)
	}
	if _, b := do(t, admin, "GET", ts.URL+"/api/sync?since=0", ""); !strings.Contains(b, "admin secret") {
		t.Errorf("owner can't read own chat: %s", b)
	}
	if _, b := do(t, eve, "GET", ts.URL+"/api/sync?since=0", ""); strings.Contains(b, "admin secret") {
		t.Errorf("user read admin's chat: %s", b)
	}
	// bad inputs
	for _, c := range [][3]string{{"PUT", "/api/sync/bad%20id", `{"updated":1,"data":{}}`}, {"PUT", "/api/sync/c2", `{"updated":1,"data":"str"}`},
		{"PUT", "/api/sync/c2", `{"data":{}}`}, {"DELETE", "/api/sync/c1", ``}} {
		if r, _ := do(t, eve, c[0], ts.URL+c[1], c[2]); r.StatusCode != 400 {
			t.Errorf("%v = %d, want 400", c, r.StatusCode)
		}
	}
	// bearer keys don't work on /api/sync
	if r, _ := do(t, http.DefaultClient, "GET", ts.URL+"/api/sync", "", "Authorization", "Bearer "+created.Key); r.StatusCode != 401 {
		t.Error("bearer must not authenticate /api/sync")
	}
}
