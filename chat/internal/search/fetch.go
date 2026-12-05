package search

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	maxBody     = 2 << 20 // response size cap
	maxTextRune = 16000   // ~4k tokens handed to the model
)

// Fetcher implements fetch_url with an SSRF guard.
//
// The guard lives in the dialer's Control hook, which runs on the *resolved*
// IP right before connect. That covers literal IPs, DNS names resolving to
// private space, DNS rebinding, and every redirect hop (each hop dials again).
type Fetcher struct{ client *http.Client }

func NewFetcher() *Fetcher { return newFetcher(blockedIP) }

func newFetcher(blocked func(netip.Addr) bool) *Fetcher {
	dialer := &net.Dialer{
		Timeout: 5 * time.Second,
		Control: func(network, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return err
			}
			if blocked(ap.Addr().Unmap()) {
				return errors.New("blocked address")
			}
			return nil
		},
	}
	return &Fetcher{client: &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			Proxy:               nil, // a proxy would bypass the dial-time check
			DialContext:         dialer.DialContext,
			DisableKeepAlives:   true,
			TLSHandshakeTimeout: 5 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return checkURL(req.URL)
		},
	}}
}

// Extra ranges netip's helpers don't cover: CGNAT, and NAT64 / 6to4 which embed
// an IPv4 address that could point back into private space.
var extraBlocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),     // "this network"
	netip.MustParsePrefix("100.64.0.0/10"), // CGNAT
	netip.MustParsePrefix("192.0.0.0/24"),  // IETF protocol assignments
	netip.MustParsePrefix("198.18.0.0/15"), // benchmarking
	netip.MustParsePrefix("240.0.0.0/4"),   // reserved + broadcast
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("2002::/16"),
}

func blockedIP(a netip.Addr) bool {
	return !a.IsValid() || a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() ||
		a.IsLinkLocalMulticast() || a.IsMulticast() || a.IsUnspecified() || slices.ContainsFunc(extraBlocked, func(p netip.Prefix) bool { return p.Contains(a) })
}

// checkURL is the pre-flight check: scheme, no credentials, standard ports.
func checkURL(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("only http/https URLs are allowed")
	}
	if u.User != nil || u.Hostname() == "" {
		return errors.New("invalid URL")
	}
	if p := u.Port(); p != "" && p != "80" && p != "443" {
		return errors.New("only ports 80 and 443 are allowed")
	}
	return nil
}

// Fetch returns readable text for rawURL, plus its title.
func (f *Fetcher) Fetch(ctx context.Context, rawURL string) (title, text string, err error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", "", errors.New("invalid URL")
	}
	if err := checkURL(u); err != nil {
		return "", "", err
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; cliproxy-chat)")
	req.Header.Set("Accept", "text/html,text/plain,application/json;q=0.9,*/*;q=0.1")
	resp, err := f.client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", "", fmt.Errorf("http %d", resp.StatusCode)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	switch {
	case strings.Contains(ct, "html"), strings.HasPrefix(ct, "text/"),
		strings.Contains(ct, "json"), strings.Contains(ct, "xml"):
	default:
		return "", "", fmt.Errorf("unsupported content type %q", ct)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return "", "", err
	}
	if strings.Contains(ct, "html") {
		title, text := htmlToText(string(body))
		return title, clip(text, maxTextRune), nil
	}
	return "", clip(string(body), maxTextRune), nil
}

// squash trims each line and drops blank ones to keep token usage down.
func squash(s string) string {
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.Join(strings.Fields(line), " "); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

var (
	titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	// Elements whose content is never readable prose.
	dropRes = func() (res []*regexp.Regexp) {
		for _, t := range []string{"head", "script", "style", "noscript", "svg", "nav", "header", "footer", "aside", "form", "iframe"} {
			res = append(res, regexp.MustCompile(`(?is)<`+t+`\b.*?</`+t+`>`)) // RE2 has no backreferences
		}
		return
	}()
	blockRe = regexp.MustCompile(`(?i)</?(p|div|br|li|ul|ol|h[1-6]|tr|table|section|article|blockquote|pre)\b[^>]*>`)
)

// htmlToText is a deliberately small extractor: drop chrome elements, turn
// block tags into newlines, strip the rest. Good enough to feed a model.
func htmlToText(page string) (title, text string) {
	if m := titleRe.FindStringSubmatch(page); m != nil {
		title = stripTags(m[1])
	}
	for _, re := range dropRes {
		page = re.ReplaceAllString(page, " ")
	}
	page = blockRe.ReplaceAllString(page, "\n")
	return title, squash(html.UnescapeString(tagRe.ReplaceAllString(page, "")))
}
