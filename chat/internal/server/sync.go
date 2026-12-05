package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"cliproxy-chat/internal/users"
)

// Cross-device chat sync (see users/chats.go). Cookie-authenticated like the rest
// of /api; every query is scoped to the caller's own id, so one user can never
// read or overwrite another's conversations.

const maxSyncBody = 32 << 20

var chatID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// clampTime stops a client from pinning an item in the far future, which would
// make every later (honest) write lose the last-write-wins comparison.
func clampTime(ms int64) int64 {
	if max := time.Now().Add(24 * time.Hour).UnixMilli(); ms > max {
		return max
	}
	return ms
}

func (s *Server) handleSyncPull(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	items, cursor, more, err := s.chatStore.ChatsSince(principalFrom(r.Context()).UserID(), since)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "cursor": cursor, "more": more})
}

func (s *Server) handleSyncPut(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !chatID.MatchString(id) {
		writeErr(w, http.StatusBadRequest, "bad id")
		return
	}
	var body struct {
		Updated int64           `json:"updated"`
		Data    json.RawMessage `json:"data"`
	}
	if !decode(w, r, &body, maxSyncBody) {
		return
	}
	var probe map[string]json.RawMessage
	if body.Updated <= 0 || json.Unmarshal(body.Data, &probe) != nil {
		writeErr(w, http.StatusBadRequest, "updated and a JSON object in data are required")
		return
	}
	applied, err := s.chatStore.PutChat(principalFrom(r.Context()).UserID(), id, clampTime(body.Updated), body.Data)
	switch {
	case errors.Is(err, users.ErrQuota):
		writeErr(w, http.StatusRequestEntityTooLarge, err.Error())
	case err != nil:
		writeErr(w, http.StatusInternalServerError, "database error")
	default:
		writeJSON(w, 200, map[string]bool{"applied": applied})
	}
}

func (s *Server) handleSyncDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	updated, _ := strconv.ParseInt(r.URL.Query().Get("updated"), 10, 64)
	if !chatID.MatchString(id) || updated <= 0 {
		writeErr(w, http.StatusBadRequest, "bad id or updated")
		return
	}
	if err := s.chatStore.DeleteChat(principalFrom(r.Context()).UserID(), id, clampTime(updated)); err != nil {
		writeErr(w, http.StatusInternalServerError, "database error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
