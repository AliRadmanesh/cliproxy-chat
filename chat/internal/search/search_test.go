package search

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

type fake struct {
	name string
	res  []Result
	err  error
}

func (f fake) Name() string { return f.name }
func (f fake) Search(context.Context, string, int) ([]Result, error) {
	return f.res, f.err
}

func TestChainFallsThroughInOrder(t *testing.T) {
	c := Chain{
		fake{name: "a", err: errors.New("429")},
		fake{name: "b"}, // empty
		fake{name: "c", res: []Result{{Title: "ok"}}},
		fake{name: "d", res: []Result{{Title: "never"}}},
	}
	res, who, err := c.Search(context.Background(), "q", 3)
	if err != nil || who != "c" || res[0].Title != "ok" {
		t.Fatalf("got %v %q %v", res, who, err)
	}
}

func TestChainAllFail(t *testing.T) {
	_, _, err := Chain{fake{name: "a", err: errors.New("x")}}.Search(context.Background(), "q", 3)
	if !errors.Is(err, ErrNoResults) {
		t.Fatal(err)
	}
}

func TestTavilyParsesFixture(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`{"results":[{"title":"T","url":"https://x.test","content":"body"}]}`))
	}))
	defer srv.Close()
	res, err := Tavily{Key: "k", Base: srv.URL}.Search(context.Background(), "q", 3)
	if err != nil || len(res) != 1 || res[0].URL != "https://x.test" {
		t.Fatalf("%v %v", res, err)
	}
}

func TestDDGParsesFixture(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<a class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fgo.dev%2F&amp;rut=1">Go <b>lang</b></a>
<a class="result__snippet" href="#">The Go <b>language</b></a>`))
	}))
	defer srv.Close()
	res, err := DDG{Base: srv.URL}.Search(context.Background(), "go", 3)
	if err != nil || len(res) != 1 || res[0].URL != "https://go.dev/" || res[0].Title != "Go lang" || res[0].Snippet != "The Go language" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestBlockedIPs(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "10.1.2.3", "192.168.0.1", "172.16.5.5", "169.254.169.254",
		"100.64.0.1", "0.0.0.0", "::1", "fe80::1", "fc00::1", "224.0.0.1", "64:ff9b::7f00:1", "2002:7f00:1::1",
		"0.1.2.3", "192.0.0.8", "198.18.0.1", "240.0.0.1", "255.255.255.255", "::ffff:127.0.0.1"} {
		if !blockedIP(netip.MustParseAddr(s)) {
			t.Errorf("%s should be blocked", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"} {
		if blockedIP(netip.MustParseAddr(s)) {
			t.Errorf("%s should be allowed", s)
		}
	}
}

func TestFetchRejectsBadURLsAndPrivateTargets(t *testing.T) {
	f := NewFetcher()
	for _, u := range []string{"file:///etc/passwd", "ftp://x.test/", "http://user:pw@x.test/", "http://x.test:8080/"} {
		if _, _, err := f.Fetch(context.Background(), u); err == nil {
			t.Errorf("%s should be rejected", u)
		}
	}
	// A real local server must be unreachable through the production guard.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("secret")) }))
	defer srv.Close()
	if _, _, err := f.Fetch(context.Background(), strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)); err == nil {
		t.Error("loopback fetch should fail")
	}
}

func TestDialGuardBlocksResolvedAddress(t *testing.T) {
	// The guard runs at dial time on the resolved IP, which is what makes it
	// effective against DNS rebinding and redirect hops (each hop re-dials).
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hi")) }))
	defer ok.Close()
	f := newFetcher(func(a netip.Addr) bool { return false })
	resp, err := f.client.Get(ok.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	f = newFetcher(func(a netip.Addr) bool { return a.IsLoopback() })
	if _, err := f.client.Get(ok.URL); err == nil || !strings.Contains(err.Error(), "blocked address") {
		t.Fatalf("want blocked address, got %v", err)
	}
}

func TestHTMLToText(t *testing.T) {
	title, text := htmlToText(`<html><head><title>Hi &amp; bye</title><style>p{}</style></head>
<body><nav>menu</nav><script>evil()</script><h1>Head</h1><p>One <b>two</b></p><p>Three</p></body></html>`)
	if title != "Hi & bye" || text != "Head\nOne two\nThree" {
		t.Fatalf("%q %q", title, text)
	}
}
