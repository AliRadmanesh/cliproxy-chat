package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"cliproxy-chat/internal/agent"
	"cliproxy-chat/internal/users"
)

// ---- models

// allowedModels lists upstream models filtered by the caller's allowlist.
func (s *Server) allowedModels(ctx context.Context, p *Principal) ([]string, error) {
	all, err := s.up.Models(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, m := range all {
		if p.Allows(m) {
			out = append(out, m)
		}
	}
	return out, nil
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	ms, err := s.allowedModels(r.Context(), principalFrom(r.Context()))
	if err != nil {
		writeErr(w, http.StatusBadGateway, "could not load models")
		return
	}
	type m struct {
		ID string `json:"id"`
	}
	out := []m{}
	for _, id := range ms {
		out = append(out, m{id})
	}
	writeJSON(w, 200, map[string]any{"models": out})
}

// handleV1Models answers GET /v1/models in OpenAI shape, filtered per user.
func (s *Server) handleV1Models(w http.ResponseWriter, r *http.Request) {
	ms, err := s.allowedModels(r.Context(), principalFrom(r.Context()))
	if err != nil {
		writeErr(w, http.StatusBadGateway, "could not load models")
		return
	}
	data := []map[string]string{}
	for _, id := range ms {
		data = append(data, map[string]string{"id": id, "object": "model"})
	}
	writeJSON(w, 200, map[string]any{"object": "list", "data": data})
}

// ---- /v1/* reverse proxy

const maxProxyBody = 32 << 20

// proxyHandler forwards to CLIProxyAPI after checking the caller and the
// requested model. The caller's credentials are stripped and replaced by the
// single server-side key, which never leaves this process.
func (s *Server) proxyHandler() http.HandlerFunc {
	target, _ := url.Parse(s.cfg.UpstreamURL)
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			h := pr.Out.Header
			for _, k := range []string{"Cookie", "Authorization", "X-Api-Key", "X-Goog-Api-Key", "X-Forwarded-For", "Forwarded"} {
				h.Del(k)
			}
			h.Set("Authorization", "Bearer "+s.cfg.UpstreamKey)
		},
		FlushInterval: -1, // flush every write: SSE must not be buffered
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			writeErr(w, http.StatusBadGateway, "upstream unavailable")
		},
	}
	return func(w http.ResponseWriter, r *http.Request) {
		p := principalFrom(r.Context())
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxProxyBody))
			if err != nil {
				writeErr(w, http.StatusRequestEntityTooLarge, "request too large")
				return
			}
			model, ok := requestModel(body)
			// Fail closed: a restricted user must name exactly one allowed model.
			// Unrestricted callers may send any body (usage just records no model).
			if !p.Allows(model) || (!ok && p.AllowedModels() != nil) {
				writeErr(w, http.StatusForbidden, "model not allowed")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			r.ContentLength = int64(len(body))
			s.users.RecordUsage(p.UserID(), model, 0, 0)
		}
		rp.ServeHTTP(w, r)
	}
}

// requestModel extracts the top-level "model" of a JSON body for the allowlist
// check. It is deliberately strict: Go's decoder takes the LAST duplicate key and
// matches case-insensitively, whereas CLIProxyAPI (gjson) takes the FIRST exact
// match, so `{"model":"blocked","model":"allowed"}` would pass a lenient check
// and still run "blocked". Any ambiguity (duplicate or differently-cased
// "model" keys, non-object body) is rejected. Bodies without a model give "".
func requestModel(body []byte) (string, bool) {
	dec := json.NewDecoder(bytes.NewReader(body))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return "", false
	}
	model, seen := "", false
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return "", false
		}
		key, _ := kt.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return "", false
		}
		if !strings.EqualFold(key, "model") {
			continue
		}
		if seen || key != "model" {
			return "", false
		}
		seen = true
		if err := json.Unmarshal(raw, &model); err != nil {
			return "", false
		}
	}
	if t, err := dec.Token(); err != nil || t != json.Delim('}') {
		return "", false // truncated / malformed
	}
	return model, true
}

// ---- /api/chat (SSE)

const maxChatBody = 32 << 20

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	var req agent.Request
	if !decode(w, r, &req, maxChatBody) {
		return
	}
	if err := req.Validate(); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !p.Allows(req.Model) {
		writeErr(w, http.StatusForbidden, "model not allowed")
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	// Each turn can fan out into many upstream calls: cap concurrent turns per caller.
	if !s.chats.acquire(p.UserID()) {
		writeErr(w, http.StatusTooManyRequests, "too many chats running at once, wait for one to finish")
		return
	}
	defer s.chats.release(p.UserID())

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("X-Accel-Buffering", "no") // nginx-style ingress: don't buffer
	w.WriteHeader(http.StatusOK)

	// emit is called from several goroutines (parallel tools), so serialise writes.
	var mu sync.Mutex
	write := func(s string) {
		mu.Lock()
		defer mu.Unlock()
		io.WriteString(w, s)
		fl.Flush()
	}
	emit := func(e agent.Event) {
		b, _ := json.Marshal(e)
		write("data: " + string(b) + "\n\n")
	}

	// Heartbeat comments keep idle proxies from closing the stream during slow tool steps.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				write(": ping\n\n")
			}
		}
	}()

	u, err := s.agent.Run(ctx, &req, emit)
	s.users.RecordUsage(p.UserID(), req.Model, u.In, u.Out)
	if u.In+u.Out > 0 {
		b, _ := json.Marshal(map[string]any{"type": "usage", "input": u.In, "output": u.Out})
		write("data: " + string(b) + "\n\n")
	}
	if err != nil && ctx.Err() == nil {
		log.Printf("chat: %s: %v", p.Name(), err)
		emit(agent.Event{Type: "error", Message: err.Error()})
	}
	emit(agent.Event{Type: "done"})
}

// ---- admin: users

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	us, err := s.users.List()
	if err != nil {
		writeErr(w, 500, "database error")
		return
	}
	writeJSON(w, 200, us)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name          string   `json:"name"`
		AllowedModels []string `json:"allowedModels"`
	}
	if !decode(w, r, &body, 16<<10) {
		return
	}
	u, key, err := s.users.Create(body.Name, body.AllowedModels)
	switch {
	case errors.Is(err, users.ErrExists):
		writeErr(w, http.StatusConflict, err.Error())
	case err != nil:
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusCreated, map[string]any{"user": u, "key": key}) // key is shown once
	}
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	// RawMessage lets us tell "field absent" from "allowedModels: null" (= all models).
	var body struct {
		Active        *bool           `json:"active"`
		AllowedModels json.RawMessage `json:"allowedModels"`
	}
	if !decode(w, r, &body, 16<<10) {
		return
	}
	if body.Active != nil {
		err = s.users.SetActive(id, *body.Active)
	}
	if err == nil && body.AllowedModels != nil {
		var models []string
		if err = json.Unmarshal(body.AllowedModels, &models); err == nil {
			err = s.users.SetAllowed(id, models)
		}
	}
	s.replyUser(w, id, err)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	if err := s.users.Delete(id); err != nil {
		s.replyUser(w, id, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) replyUser(w http.ResponseWriter, id int64, err error) {
	if errors.Is(err, users.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	u, err := s.users.ByID(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	writeJSON(w, 200, u)
}
