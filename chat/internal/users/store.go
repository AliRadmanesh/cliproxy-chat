// Package users is the tiny "named API key" user model (see docs/architecture.md#users):
// name, hashed key, active flag, optional model allowlist, plus usage counters.
// No roles, budgets or billing.
package users

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver, keeps CGO off
)

type User struct {
	ID            int64    `json:"id"`
	Name          string   `json:"name"`
	Active        bool     `json:"active"`
	AllowedModels []string `json:"allowedModels"` // nil = all models
	CreatedAt     int64    `json:"createdAt"`
	Requests      int64    `json:"requests"`
	InputTokens   int64    `json:"inputTokens"`
	OutputTokens  int64    `json:"outputTokens"`
	LastUsed      int64    `json:"lastUsed"`
}

// Allows reports whether the user may use model. A nil allowlist means all.
func (u *User) Allows(model string) bool {
	return u.AllowedModels == nil || slices.Contains(u.AllowedModels, model)
}

type Store struct{ db *sql.DB }

var (
	ErrNotFound = errors.New("user not found")
	ErrExists   = errors.New("a user with that name already exists")
)

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // sqlite: one writer; plenty for this workload
	_, err = db.Exec(`
CREATE TABLE IF NOT EXISTS users(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL UNIQUE,
  key_hash TEXT NOT NULL UNIQUE,
  active INTEGER NOT NULL DEFAULT 1,
  allowed_models TEXT,            -- JSON array, NULL = all
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS usage(
  user_id INTEGER NOT NULL,       -- 0 = admin
  ts INTEGER NOT NULL,
  model TEXT NOT NULL,
  input_tokens INTEGER NOT NULL,
  output_tokens INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS usage_user ON usage(user_id);` + chatsSchema)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// HashKey: keys are 256-bit random, so a plain SHA-256 is sufficient (no
// password stretching needed) and keeps lookups indexable.
func HashKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

func newKey() string {
	b := make([]byte, 32)
	rand.Read(b)
	return "ccp_" + base64.RawURLEncoding.EncodeToString(b)
}

// Create returns the user and the plaintext key. The key is NOT stored.
func (s *Store) Create(name string, allowed []string) (*User, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 64 {
		return nil, "", errors.New("name must be 1-64 characters")
	}
	key := newKey()
	now := time.Now().Unix()
	res, err := s.db.Exec(`INSERT INTO users(name,key_hash,active,allowed_models,created_at) VALUES(?,?,1,?,?)`,
		name, HashKey(key), encodeModels(allowed), now)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, "", ErrExists
		}
		return nil, "", err
	}
	id, _ := res.LastInsertId()
	u, err := s.ByID(id)
	return u, key, err
}

const selectUser = `
SELECT u.id,u.name,u.active,u.allowed_models,u.created_at,
  COUNT(g.ts), COALESCE(SUM(g.input_tokens),0), COALESCE(SUM(g.output_tokens),0), COALESCE(MAX(g.ts),0)
FROM users u LEFT JOIN usage g ON g.user_id=u.id `

func scan(r interface{ Scan(...any) error }) (*User, error) {
	var u User
	var models sql.NullString
	var active int
	if err := r.Scan(&u.ID, &u.Name, &active, &models, &u.CreatedAt, &u.Requests, &u.InputTokens, &u.OutputTokens, &u.LastUsed); err != nil {
		return nil, err
	}
	u.Active = active == 1
	if models.Valid {
		json.Unmarshal([]byte(models.String), &u.AllowedModels)
		if u.AllowedModels == nil {
			u.AllowedModels = []string{}
		}
	}
	return &u, nil
}

func (s *Store) ByID(id int64) (*User, error) {
	u, err := scan(s.db.QueryRow(selectUser+`WHERE u.id=? GROUP BY u.id`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

// ByKey looks a user up by plaintext key (hash comparison happens in SQL on
// the hash of the attacker-supplied value, so there is no timing oracle on the key).
func (s *Store) ByKey(key string) (*User, error) {
	u, err := scan(s.db.QueryRow(selectUser+`WHERE u.key_hash=? GROUP BY u.id`, HashKey(key)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

func (s *Store) List() ([]*User, error) {
	rows, err := s.db.Query(selectUser + `GROUP BY u.id ORDER BY u.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*User{}
	for rows.Next() {
		u, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) SetActive(id int64, active bool) error {
	return s.affect(s.db.Exec(`UPDATE users SET active=? WHERE id=?`, active, id))
}

// SetAllowed with nil means "all models".
func (s *Store) SetAllowed(id int64, models []string) error {
	return s.affect(s.db.Exec(`UPDATE users SET allowed_models=? WHERE id=?`, encodeModels(models), id))
}

func (s *Store) Delete(id int64) error {
	s.db.Exec(`DELETE FROM usage WHERE user_id=?`, id)
	s.db.Exec(`DELETE FROM chats WHERE owner=?`, id) // synced chats go with the user
	return s.affect(s.db.Exec(`DELETE FROM users WHERE id=?`, id))
}

func (s *Store) RecordUsage(userID int64, model string, in, out int) {
	s.db.Exec(`INSERT INTO usage(user_id,ts,model,input_tokens,output_tokens) VALUES(?,?,?,?,?)`,
		userID, time.Now().Unix(), model, in, out)
}

func (s *Store) affect(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func encodeModels(m []string) any {
	if m == nil {
		return nil
	}
	b, _ := json.Marshal(m)
	return string(b)
}
