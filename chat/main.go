// Command chat is the single public listener: embedded chat UI + auth +
// agentic search + gated /v1 proxy in front of CLIProxyAPI.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"cliproxy-chat/internal/agent"
	"cliproxy-chat/internal/config"
	"cliproxy-chat/internal/search"
	"cliproxy-chat/internal/server"
	"cliproxy-chat/internal/supervisor"
	"cliproxy-chat/internal/upstream"
	"cliproxy-chat/internal/users"
	"cliproxy-chat/web"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	st, err := users.Open(filepath.Join(cfg.DataDir, "chat.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if cfg.ChildBin != "" {
		go supervisor.Run(ctx, cfg.ChildBin, cfg.ChildConfig)
	}

	up := upstream.New(cfg.UpstreamURL, cfg.UpstreamKey)
	ag := buildAgent(cfg, up)
	log.Printf("search providers: %v", ag.Providers())

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           server.New(cfg, st, up, ag).Handler(web.FS()),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		// No WriteTimeout: chat responses are long-lived SSE streams.
	}
	go func() {
		<-ctx.Done()
		sctx, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		srv.Shutdown(sctx)
	}()
	log.Printf("listening on %s", cfg.Addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// buildAgent turns SEARCH_ORDER into the ladder. Names whose credentials are
// missing are skipped, so the order only ever lists usable providers.
func buildAgent(cfg *config.Config, up *upstream.Client) *agent.Agent {
	ag := &agent.Agent{Up: up, Fetcher: search.NewFetcher(), MaxSteps: cfg.MaxSteps, SearchBudget: cfg.SearchBudget}
	for _, name := range cfg.SearchOrder {
		switch {
		case name == "claude_native":
			ag.NativeOK = true
		case name == "tavily" && cfg.TavilyKey != "":
			ag.Chain = append(ag.Chain, search.Tavily{Key: cfg.TavilyKey})
		case name == "brave" && cfg.BraveKey != "":
			ag.Chain = append(ag.Chain, search.Brave{Key: cfg.BraveKey})
		case name == "searxng" && cfg.SearxURL != "":
			ag.Chain = append(ag.Chain, search.SearXNG{Base: cfg.SearxURL})
		case name == "ddg":
			ag.Chain = append(ag.Chain, search.DDG{})
		}
	}
	return ag
}
