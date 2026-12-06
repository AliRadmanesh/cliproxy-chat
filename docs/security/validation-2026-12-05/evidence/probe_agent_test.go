package agent

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"cliproxy-chat/internal/upstream"
)

// Lead 9 mechanism: a caller-caused upstream 400 sets the process-wide cooloff.
func TestProbeLead9(t *testing.T) {
	var native, chat atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/messages":
			native.Add(1)
			http.Error(w, `{"error":"bad request"}`, 400)
		default:
			chat.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\ndata: [DONE]\n\n"))
		}
	}))
	defer up.Close()
	a := &Agent{Up: upstream.New(up.URL, "k"), NativeOK: true, SearchBudget: 3, MaxSteps: 3}
	msg := []Message{{Role: "user", Content: Content{{Type: "text", Text: "hi"}}}}
	emit, _ := collect()
	_, err := a.Run(t.Context(), &Request{Model: "claude-x", Search: true, Messages: msg}, emit)
	t.Logf("LEAD9 user A bad request: err=%v native calls=%d cooloffUntil=+%v", err, native.Load(), time.Until(time.Unix(a.nativeDownUntil.Load(), 0)).Round(time.Second))
	_, err = a.Run(t.Context(), &Request{Model: "claude-x", Search: true, Messages: msg}, emit)
	t.Logf("LEAD9 user B normal: err=%v native calls=%d (still 1 => skipped) chat/completions calls=%d", err, native.Load(), chat.Load())
}
