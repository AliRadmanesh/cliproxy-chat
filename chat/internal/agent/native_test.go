package agent

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"cliproxy-chat/internal/upstream"
)

func claudeStream(w http.ResponseWriter, frames ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, f := range frames {
		fmt.Fprintf(w, "event: x\ndata: %s\n\n", f)
	}
}

func collect() (Emitter, func() []Event) {
	var mu sync.Mutex
	var evs []Event
	return func(e Event) { mu.Lock(); evs = append(evs, e); mu.Unlock() },
		func() []Event { mu.Lock(); defer mu.Unlock(); return evs }
}

func TestNativeTranslatesClaudeStream(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), "web_search_20250305") {
			t.Error("native tool not requested")
		}
		claudeStream(w,
			`{"type":"message_start","message":{"usage":{"input_tokens":11}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"s1","name":"web_search"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"query\":"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"\"go\"}"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"web_search_tool_result","tool_use_id":"s1","content":[{"type":"web_search_result","title":"Go","url":"https://go.dev"}]}}`,
			`{"type":"content_block_start","index":2,"content_block":{"type":"text"}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"Hello"}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"citations_delta","citation":{"url":"https://go.dev","title":"Go"}}}`,
			`{"type":"message_delta","usage":{"output_tokens":4}}`)
	}))
	defer up.Close()
	a := &Agent{Up: upstream.New(up.URL, "k"), NativeOK: true, SearchBudget: 3, MaxSteps: 3}
	emit, got := collect()
	u, wrote, err := a.runNative(t.Context(), &Request{Model: "claude-x", Messages: []Message{{Role: "user", Content: Content{{Type: "text", Text: "hi"}}}}}, emit)
	if err != nil || !wrote || u.In != 11 || u.Out != 4 {
		t.Fatalf("%+v %v %v", u, wrote, err)
	}
	var kinds []string
	for _, e := range got() {
		kinds = append(kinds, e.Type)
		if e.Type == "search_start" && (e.Input != "go" || e.ID != "s1") {
			t.Errorf("bad search_start %+v", e)
		}
	}
	if strings.Join(kinds, ",") != "search_start,search_result,delta,citation" {
		t.Errorf("events: %v", kinds)
	}
}

func TestFallsBackFromNativeBeforeAnyText(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/messages" {
			http.Error(w, `{"error":"tool not supported"}`, 400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"plain\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer up.Close()
	a := &Agent{Up: upstream.New(up.URL, "k"), NativeOK: true, SearchBudget: 3, MaxSteps: 3}
	emit, got := collect()
	req := &Request{Model: "claude-x", Search: true, Messages: []Message{{Role: "user", Content: Content{{Type: "text", Text: "hi"}}}}}
	if _, err := a.Run(t.Context(), req, emit); err != nil {
		t.Fatal(err)
	}
	if ev := got(); len(ev) != 1 || ev[0].Text != "plain" {
		t.Fatalf("fallback output: %+v", ev)
	}
	if a.nativeDownUntil.Load() == 0 {
		t.Error("native should be cooling off")
	}
}
