// Package config loads all runtime settings from environment variables.
// Secrets only ever come from the runtime environment (never build args).
package config

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	Addr          string // public listener, e.g. ":8080"
	DataDir       string // sqlite db + generated session key live here
	AdminPassword string
	SessionSecret []byte
	CookieSecure  bool // set Secure on cookies (turn off only for local http dev)
	TrustProxy    bool // trust X-Forwarded-For for login rate limiting
	Sync          bool // store conversations server-side for cross-device sync

	UpstreamURL string // CLIProxyAPI base URL (loopback)
	UpstreamKey string // the one server-side client key; never sent to browsers

	ChildBin    string // optional: run CLIProxyAPI as a supervised child
	ChildConfig string

	SearchOrder []string // ladder order, e.g. claude_native,tavily,brave,searxng,ddg
	TavilyKey   string
	BraveKey    string
	SearxURL    string

	MaxSteps     int // agent loop iterations per turn
	SearchBudget int // total tool calls per turn
}

func Load() (*Config, error) {
	c := &Config{
		Addr:          env("CHAT_ADDR", ":8080"),
		DataDir:       env("CHAT_DATA_DIR", "./data"),
		AdminPassword: os.Getenv("CHAT_ADMIN_PASSWORD"),
		CookieSecure:  envBool("CHAT_COOKIE_SECURE", true),
		TrustProxy:    envBool("CHAT_TRUST_PROXY", false),
		Sync:          envBool("CHAT_SYNC", true),
		UpstreamURL:   strings.TrimRight(env("UPSTREAM_URL", "http://127.0.0.1:8317"), "/"),
		UpstreamKey:   os.Getenv("UPSTREAM_KEY"),
		ChildBin:      os.Getenv("CLIPROXY_BIN"),
		ChildConfig:   os.Getenv("CLIPROXY_CONFIG"),
		TavilyKey:     os.Getenv("TAVILY_API_KEY"),
		BraveKey:      os.Getenv("BRAVE_API_KEY"),
		SearxURL:      strings.TrimRight(os.Getenv("SEARXNG_URL"), "/"),
		MaxSteps:      envInt("CHAT_MAX_STEPS", 8),
		SearchBudget:  envInt("CHAT_SEARCH_BUDGET", 10),
	}
	if len(c.AdminPassword) < 12 {
		return nil, errors.New("CHAT_ADMIN_PASSWORD must be set (min 12 chars)")
	}
	if c.UpstreamKey == "" {
		return nil, errors.New("UPSTREAM_KEY must be set (an entry of CLIProxyAPI's access.api-keys)")
	}
	order := env("SEARCH_ORDER", "claude_native")
	for _, n := range strings.Split(order, ",") {
		if n = strings.TrimSpace(n); n != "" {
			c.SearchOrder = append(c.SearchOrder, n)
		}
	}
	if err := os.MkdirAll(c.DataDir, 0o700); err != nil {
		return nil, err
	}
	secret, err := sessionSecret(c.DataDir)
	if err != nil {
		return nil, err
	}
	c.SessionSecret = secret
	return c, nil
}

// sessionSecret uses CHAT_SESSION_SECRET if set, else generates one once and
// persists it so sessions survive restarts.
func sessionSecret(dir string) ([]byte, error) {
	if s := os.Getenv("CHAT_SESSION_SECRET"); len(s) >= 32 {
		return []byte(s), nil
	}
	path := filepath.Join(dir, "session.key")
	if b, err := os.ReadFile(path); err == nil && len(b) >= 32 {
		return b, nil
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return nil, fmt.Errorf("persist session key: %w", err)
	}
	return b, nil
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envBool(k string, def bool) bool {
	if v, err := strconv.ParseBool(os.Getenv(k)); err == nil {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil && v > 0 {
		return v
	}
	return def
}
