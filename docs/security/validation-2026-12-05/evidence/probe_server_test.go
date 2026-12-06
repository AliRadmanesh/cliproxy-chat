package server

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"cliproxy-chat/internal/agent"
	"cliproxy-chat/internal/config"
	"cliproxy-chat/internal/search"
	"cliproxy-chat/internal/upstream"
)

type seen struct{ method, uri, auth, body, upgrade string }

func probeSetup(t *testing.T) (*httptest.Server, *memStore, func() []seen) {
	var mu sync.Mutex
	var log []seen
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		log = append(log, seen{r.Method, r.URL.RequestURI(), r.Header.Get("Authorization"), string(b), r.Header.Get("Upgrade")})
		mu.Unlock()
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			c, rw, _ := w.(http.Hijacker).Hijack()
			rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\nHELLO-FROM-UPSTREAM")
			rw.Flush()
			c.Close()
			return
		}
		io.WriteString(w, `{"proxied":true}`)
	}))
	t.Cleanup(up.Close)
	st := newMemStore()
	cfg := &config.Config{AdminPassword: "correct horse battery", SessionSecret: bytes.Repeat([]byte("s"), 32),
		UpstreamURL: up.URL, UpstreamKey: "server-key", Sync: true, MaxSteps: 4, SearchBudget: 5}
	u := upstream.New(cfg.UpstreamURL, cfg.UpstreamKey)
	ag := &agent.Agent{Up: u, Chain: search.Chain{fakeSearch{}}, Fetcher: search.NewFetcher(), MaxSteps: 4, SearchBudget: 5}
	ts := httptest.NewServer(New(cfg, st, u, ag).Handler(fstest.MapFS{"index.html": {Data: []byte("x")}}))
	t.Cleanup(ts.Close)
	return ts, st, func() []seen { mu.Lock(); defer mu.Unlock(); return append([]seen(nil), log...) }
}

// Leads 1+2: gate-side behaviour for a user restricted to ["gpt-x"].
func TestProbeLead1And2(t *testing.T) {
	ts, st, got := probeSetup(t)
	_, key, _ := st.Create("restricted", []string{"gpt-x"})
	bearer := "Authorization"
	bv := "Bearer " + key

	m, ok := requestModel([]byte(`{"model":"gpt-x","session":{"type":"realtime","model":"secret-z"}}`))
	t.Logf("requestModel(nested session.model) = %q ok=%v", m, ok)

	// control: top-level blocked model -> must be 403
	r, b := do(t, client(), "POST", ts.URL+"/v1/chat/completions", `{"model":"secret-z"}`, bearer, bv)
	t.Logf("CONTROL POST top-level model=secret-z -> %d %s", r.StatusCode, strings.TrimSpace(b))

	// lead 1: nested session.model passes gate and reaches upstream unchanged
	body := `{"model":"gpt-x","session":{"type":"realtime","model":"secret-z"}}`
	r, b = do(t, client(), "POST", ts.URL+"/v1/realtime/client_secrets", body, bearer, bv)
	t.Logf("LEAD1 POST /v1/realtime/client_secrets nested model=secret-z -> %d %s", r.StatusCode, strings.TrimSpace(b))

	// lead 2: non-POST routes are not gated at all
	r, b = do(t, client(), "GET", ts.URL+"/v1/realtime?model=secret-z", "", bearer, bv)
	t.Logf("LEAD2 GET /v1/realtime?model=secret-z -> %d %s", r.StatusCode, strings.TrimSpace(b))

	// lead 2: real WebSocket-style upgrade through the proxy by a non-browser client
	c, err := net.Dial("tcp", strings.TrimPrefix(ts.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	io.WriteString(c, "GET /v1/responses HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nAuthorization: "+bv+"\r\n\r\n")
	br := bufio.NewReader(c)
	line, _ := br.ReadString('\n')
	rest, _ := io.ReadAll(br)
	t.Logf("LEAD2 upgrade status line: %q ; payload after 101: %q", strings.TrimSpace(line), string(rest))

	for _, s := range got() {
		t.Logf("UPSTREAM SAW %s %s auth=%q upgrade=%q body=%q", s.method, s.uri, s.auth, s.upgrade, s.body)
	}
}
