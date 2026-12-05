package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"cliproxy-chat/internal/auth"
	"cliproxy-chat/internal/users"
)

// Principal is the authenticated caller: the admin or one user.
type Principal struct {
	Admin bool
	User  *users.User
}

func (p *Principal) Name() string {
	if p.Admin {
		return "admin"
	}
	return p.User.Name
}

func (p *Principal) UserID() int64 { // 0 = admin in the usage table
	if p.Admin {
		return 0
	}
	return p.User.ID
}

func (p *Principal) Allows(model string) bool { return p.Admin || p.User.Allows(model) }

// AllowedModels is nil for "all".
func (p *Principal) AllowedModels() []string {
	if p.Admin {
		return nil
	}
	return p.User.AllowedModels
}

type ctxKey struct{}

func principalFrom(ctx context.Context) *Principal { return ctx.Value(ctxKey{}).(*Principal) }

// authenticate resolves the caller from the session cookie, or (for API
// clients hitting /v1/*) from `Authorization: Bearer <user key>`.
func (s *Server) authenticate(r *http.Request) *Principal {
	if c, err := r.Cookie(auth.CookieName); err == nil {
		if sess, err := s.signer.Verify(c.Value); err == nil {
			if sess.Admin {
				return &Principal{Admin: true}
			}
			// Re-check on every request so deactivation is immediate.
			if u, err := s.users.ByID(sess.UserID); err == nil && u.Active {
				return &Principal{User: u}
			}
		}
	}
	if k, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && strings.HasPrefix(r.URL.Path, "/v1/") {
		if u, err := s.users.ByKey(k); err == nil && u.Active {
			return &Principal{User: u}
		}
	}
	return nil
}

func (s *Server) requireAuth(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := s.authenticate(r)
		if p == nil {
			writeErr(w, http.StatusUnauthorized, "not signed in")
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, p)))
	})
}

func (s *Server) requireAdmin(h http.HandlerFunc) http.Handler {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if !principalFrom(r.Context()).Admin {
			writeErr(w, http.StatusForbidden, "admin only")
			return
		}
		h(w, r)
	})
}

func (s *Server) setCookie(w http.ResponseWriter, sess auth.Session) {
	http.SetCookie(w, &http.Cookie{
		Name: auth.CookieName, Value: s.signer.Sign(sess), Path: "/",
		MaxAge: int(auth.TTL.Seconds()), HttpOnly: true, Secure: s.cfg.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if !s.login.allow(ip) {
		writeErr(w, http.StatusTooManyRequests, "too many attempts, try again in a minute")
		return
	}
	var body struct{ Key, Password string }
	if !decode(w, r, &body, 4<<10) {
		return
	}
	switch {
	case body.Password != "":
		// Constant-time compare of fixed-length digests.
		if subtle.ConstantTimeCompare(digest(body.Password), digest(s.cfg.AdminPassword)) != 1 {
			s.login.fail(ip)
			writeErr(w, http.StatusUnauthorized, "invalid credentials")
			return
		}
		s.setCookie(w, auth.Session{Admin: true})
		writeJSON(w, 200, map[string]any{"role": "admin", "name": "admin"})
	case body.Key != "":
		u, err := s.users.ByKey(body.Key)
		if err != nil || !u.Active {
			s.login.fail(ip)
			writeErr(w, http.StatusUnauthorized, "invalid credentials")
			return
		}
		s.setCookie(w, auth.Session{UserID: u.ID})
		writeJSON(w, 200, map[string]any{"role": "user", "name": u.Name})
	default:
		writeErr(w, http.StatusBadRequest, "key or password required")
	}
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: auth.CookieName, Path: "/", MaxAge: -1, HttpOnly: true,
		Secure: s.cfg.CookieSecure, SameSite: http.SameSiteStrictMode})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	role := "user"
	if p.Admin {
		role = "admin"
	}
	providers := s.agent.Providers()
	if providers == nil {
		providers = []string{}
	}
	writeJSON(w, 200, map[string]any{"role": role, "name": p.Name(), "models": p.AllowedModels(), "search": providers, "sync": s.chatStore != nil})
}

// clientIP is the rate-limit key. Behind an ingress every request shares the
// proxy's address, so X-Forwarded-For is honoured only when CHAT_TRUST_PROXY=true.
func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.TrustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[len(parts)-1]) // last hop = the one our ingress saw
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// limiter blocks an IP for a minute after 5 failed logins.
type limiter struct {
	mu    sync.Mutex
	fails map[string][]time.Time
}

func newLimiter() *limiter { return &limiter{fails: map[string][]time.Time{}} }

const (
	loginWindow   = time.Minute
	loginMaxFails = 5
)

func (l *limiter) recent(ip string) []time.Time {
	cut := time.Now().Add(-loginWindow)
	kept := l.fails[ip][:0]
	for _, t := range l.fails[ip] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(l.fails, ip) // keeps the map from growing without bound
	} else {
		l.fails[ip] = kept
	}
	return kept
}

func (l *limiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.recent(ip)) < loginMaxFails
}

func (l *limiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fails[ip] = append(l.recent(ip), time.Now())
}

func digest(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

// maxConcurrentChats is the per-caller cap on simultaneous /api/chat turns.
const maxConcurrentChats = 3

type inflight struct {
	mu sync.Mutex
	n  map[int64]int
}

func newInflight() *inflight { return &inflight{n: map[int64]int{}} }

func (f *inflight) acquire(id int64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.n[id] >= maxConcurrentChats {
		return false
	}
	f.n[id]++
	return true
}

func (f *inflight) release(id int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.n[id]--; f.n[id] <= 0 {
		delete(f.n, id)
	}
}
