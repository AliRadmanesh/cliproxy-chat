package agent

import (
	"context"
	"log"
	"strings"
	"sync/atomic"
	"time"

	"cliproxy-chat/internal/search"
	"cliproxy-chat/internal/upstream"
)

// nativeCooloff: after level 1 fails we skip it for this long (docs/web-search.md).
const nativeCooloff = 10 * time.Minute

type Agent struct {
	Up           *upstream.Client
	Chain        search.Chain // levels 2-4, already in configured order
	Fetcher      *search.Fetcher
	NativeOK     bool // "claude_native" is in the configured order
	MaxSteps     int
	SearchBudget int

	nativeDownUntil atomic.Int64 // unix seconds
}

// Providers lists the search levels available to the UI.
func (a *Agent) Providers() []string {
	var out []string
	if a.NativeOK {
		out = append(out, "claude_native")
	}
	return append(out, a.Chain.Names()...)
}

func isClaude(model string) bool { return strings.HasPrefix(strings.ToLower(model), "claude") }

// Run executes one turn. It walks the ladder:
//  1. Claude native web_search (Claude models only, if not cooling off)
//     2-4. client-side tool loop over the Chain (works for any model)
//
// Falling from 1 to 2 only happens if level 1 failed before any text reached
// the user, so output is never duplicated.
func (a *Agent) Run(ctx context.Context, req *Request, emit Emitter) (Usage, error) {
	if req.Search && a.NativeOK && isClaude(req.Model) && time.Now().Unix() >= a.nativeDownUntil.Load() {
		u, wroteText, err := a.runNative(ctx, req, emit)
		if err == nil || wroteText || ctx.Err() != nil {
			return u, err
		}
		log.Printf("agent: claude_native failed (%v); cooling off %s", err, nativeCooloff)
		a.nativeDownUntil.Store(time.Now().Add(nativeCooloff).Unix())
	}
	return a.runLoop(ctx, req, emit, req.Search && len(a.Chain) > 0)
}
