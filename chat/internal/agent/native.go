package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"cliproxy-chat/internal/search"
)

// ---- Level 1: Claude native web_search server tool via POST /v1/messages.
// Anthropic runs the multi-search loop server-side inside one streamed
// response; we only translate its stream into our event contract.
//
// Known limitations (v1): history is text-only, so prior encrypted search
// blocks are not replayed on later turns, and `pause_turn` is not resumed.

const nativeMaxTokens = 8192

func toClaude(msgs []Message) []map[string]any {
	out := []map[string]any{}
	for _, m := range msgs {
		blocks := []map[string]any{}
		for _, p := range m.Content {
			switch {
			case p.Type == "image":
				blocks = append(blocks, map[string]any{"type": "image",
					"source": map[string]any{"type": "base64", "media_type": p.MediaType, "data": p.Data}})
			case strings.TrimSpace(p.Text) != "":
				blocks = append(blocks, map[string]any{"type": "text", "text": p.Text})
			}
		}
		if len(blocks) > 0 {
			out = append(out, map[string]any{"role": m.Role, "content": blocks})
		}
	}
	return out
}

// runNative returns wroteText so the caller knows whether falling back is safe.
func (a *Agent) runNative(ctx context.Context, req *Request, emit Emitter) (u Usage, wroteText bool, err error) {
	body := map[string]any{
		"model": req.Model, "max_tokens": nativeMaxTokens, "stream": true,
		"system":   systemPrompt(req.System, true, time.Now().Format("2006-01-02")),
		"messages": toClaude(req.Messages),
		"tools": []map[string]any{{"type": "web_search_20250305", "name": "web_search",
			"max_uses": a.SearchBudget}},
	}
	resp, err := a.Up.Post(ctx, "/v1/messages", body)
	if err != nil {
		return u, false, errors.New("upstream unreachable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return u, false, upstreamError(resp)
	}

	type block struct {
		id, kind string
		json     strings.Builder // accumulates server_tool_use input
	}
	blocks := map[int]*block{}
	err = scanSSE(resp.Body, func(data []byte) error {
		var ev struct {
			Type         string `json:"type"`
			Index        int    `json:"index"`
			ContentBlock struct {
				Type    string          `json:"type"`
				ID      string          `json:"id"`
				ToolUse string          `json:"tool_use_id"`
				Content json.RawMessage `json:"content"`
			} `json:"content_block"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				PartialJSON string `json:"partial_json"`
				Citation    struct {
					URL   string `json:"url"`
					Title string `json:"title"`
				} `json:"citation"`
			} `json:"delta"`
			Message struct {
				Usage struct {
					In int `json:"input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Usage struct {
				Out int `json:"output_tokens"`
			} `json:"usage"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &ev) != nil {
			return nil
		}
		switch ev.Type {
		case "message_start":
			u.In = ev.Message.Usage.In
		case "message_delta":
			u.Out = ev.Usage.Out
		case "error":
			return errors.New(ev.Error.Message)
		case "content_block_start":
			cb := ev.ContentBlock
			blocks[ev.Index] = &block{id: cb.ID, kind: cb.Type}
			if cb.Type == "web_search_tool_result" {
				emit(nativeResult(cb.ToolUse, cb.Content))
			}
		case "content_block_delta":
			switch ev.Delta.Type {
			case "text_delta":
				wroteText = true
				emit(Event{Type: "delta", Text: ev.Delta.Text})
			case "input_json_delta":
				if b := blocks[ev.Index]; b != nil {
					b.json.WriteString(ev.Delta.PartialJSON)
				}
			case "citations_delta":
				emit(Event{Type: "citation", URL: ev.Delta.Citation.URL, Title: ev.Delta.Citation.Title})
			}
		case "content_block_stop":
			// The query is only complete once its JSON fragments are all in.
			if b := blocks[ev.Index]; b != nil && b.kind == "server_tool_use" {
				var in struct{ Query string }
				json.Unmarshal([]byte(b.json.String()), &in)
				emit(Event{Type: "search_start", ID: b.id, Tool: "web_search", Input: in.Query, Provider: "claude_native"})
			}
		}
		return nil
	})
	return u, wroteText, err
}

// nativeResult maps a web_search_tool_result block to our search_result event.
func nativeResult(id string, content json.RawMessage) Event {
	ev := Event{Type: "search_result", ID: id, Provider: "claude_native"}
	var items []struct {
		Title string `json:"title"`
		URL   string `json:"url"`
	}
	if json.Unmarshal(content, &items) == nil {
		for _, it := range items {
			ev.Results = append(ev.Results, search.Result{Title: it.Title, URL: it.URL})
		}
		return ev
	}
	ev.Error = "search unavailable" // {"type":"web_search_tool_result_error",...}
	return ev
}
