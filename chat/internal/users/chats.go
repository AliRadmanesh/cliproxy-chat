package users

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// Optional cross-device chat sync: one JSON blob per conversation, last write
// wins by the client's `updated` time. `seq` is a per-owner counter assigned by
// the server on every write, so a device that was offline can still pull
// everything that changed since its cursor, whatever the clients' clocks say.
// Deletions are kept as tombstones so they propagate.

const (
	MaxChats     = 2000
	MaxChatBytes = 256 << 20 // per owner
	chatPage     = 25
)

var ErrQuota = errors.New("sync storage quota exceeded")

type ChatItem struct {
	ID      string          `json:"id"`
	Updated int64           `json:"updated"`
	Seq     int64           `json:"seq"`
	Deleted bool            `json:"deleted,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
}

const chatsSchema = `
CREATE TABLE IF NOT EXISTS chats(
  owner INTEGER NOT NULL,         -- user id, 0 = admin
  id TEXT NOT NULL,
  updated INTEGER NOT NULL,       -- client clock, ms
  seq INTEGER NOT NULL,           -- server counter per owner
  deleted INTEGER NOT NULL DEFAULT 0,
  data TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(owner,id)
);
CREATE INDEX IF NOT EXISTS chats_seq ON chats(owner,seq);`

// ChatsSince returns up to one page of changes after `since`, the cursor to
// continue from, and whether more remain. A cursor ahead of the server (e.g.
// the database was reset) restarts from zero.
func (s *Store) ChatsSince(owner, since int64) (items []ChatItem, cursor int64, more bool, err error) {
	var max int64
	if err = s.db.QueryRow(`SELECT COALESCE(MAX(seq),0) FROM chats WHERE owner=?`, owner).Scan(&max); err != nil {
		return
	}
	if since > max || since < 0 {
		since = 0
	}
	rows, err := s.db.Query(`SELECT id,updated,seq,deleted,data FROM chats WHERE owner=? AND seq>? ORDER BY seq LIMIT ?`,
		owner, since, chatPage+1)
	if err != nil {
		return
	}
	defer rows.Close()
	items, cursor = []ChatItem{}, since
	for rows.Next() {
		var it ChatItem
		var del int
		var data string
		if err = rows.Scan(&it.ID, &it.Updated, &it.Seq, &del, &data); err != nil {
			return
		}
		if len(items) == chatPage {
			more = true
			break
		}
		it.Deleted = del == 1
		if !it.Deleted {
			it.Data = json.RawMessage(data)
		}
		items = append(items, it)
		cursor = it.Seq
	}
	err = rows.Err()
	return
}

// PutChat stores data unless the server already holds something newer.
func (s *Store) PutChat(owner int64, id string, updated int64, data []byte) (applied bool, err error) {
	return s.writeChat(owner, id, updated, false, string(data))
}

// DeleteChat records a tombstone unless the server holds something newer.
func (s *Store) DeleteChat(owner int64, id string, updated int64) error {
	_, err := s.writeChat(owner, id, updated, true, "")
	return err
}

func (s *Store) writeChat(owner int64, id string, updated int64, deleted bool, data string) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var curUpdated int64
	err = tx.QueryRow(`SELECT updated FROM chats WHERE owner=? AND id=?`, owner, id).Scan(&curUpdated)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if exists && updated < curUpdated {
		return false, nil
	}
	if !deleted {
		var n, bytes int64
		if err := tx.QueryRow(`SELECT COUNT(*), COALESCE(SUM(LENGTH(data)),0) FROM chats WHERE owner=? AND deleted=0 AND id<>?`,
			owner, id).Scan(&n, &bytes); err != nil {
			return false, err
		}
		if n >= MaxChats || bytes+int64(len(data)) > MaxChatBytes {
			return false, ErrQuota
		}
	}
	del := 0
	if deleted {
		del = 1
	}
	_, err = tx.Exec(`INSERT INTO chats(owner,id,updated,seq,deleted,data)
VALUES(?,?,?,(SELECT COALESCE(MAX(seq),0)+1 FROM chats WHERE owner=?),?,?)
ON CONFLICT(owner,id) DO UPDATE SET updated=excluded.updated, seq=excluded.seq, deleted=excluded.deleted, data=excluded.data`,
		owner, id, updated, owner, del, data)
	if err != nil {
		return false, err
	}
	return true, tx.Commit()
}
