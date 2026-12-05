package server

import (
	"strings"
	"sync"

	"cliproxy-chat/internal/users"
)

// memStore is an in-memory UserStore so server tests don't need SQLite.
type memStore struct {
	mu    sync.Mutex
	next  int64
	users map[int64]*users.User
	keys  map[string]int64
}

func newMemStore() *memStore {
	return &memStore{users: map[int64]*users.User{}, keys: map[string]int64{}}
}

func (m *memStore) Create(name string, allowed []string) (*users.User, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.next++
	u := &users.User{ID: m.next, Name: name, Active: true, AllowedModels: allowed}
	m.users[u.ID] = u
	key := "ccp_test" + strings.Repeat("k", int(m.next))
	m.keys[key] = u.ID
	return u, key, nil
}
func (m *memStore) get(id int64) (*users.User, error) {
	if u, ok := m.users[id]; ok {
		c := *u
		return &c, nil
	}
	return nil, users.ErrNotFound
}
func (m *memStore) ByID(id int64) (*users.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.get(id)
}
func (m *memStore) ByKey(k string) (*users.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id, ok := m.keys[k]; ok {
		return m.get(id)
	}
	return nil, users.ErrNotFound
}
func (m *memStore) List() ([]*users.User, error) { return nil, nil }
func (m *memStore) SetActive(id int64, a bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.users[id]; ok {
		u.Active = a
		return nil
	}
	return users.ErrNotFound
}
func (m *memStore) SetAllowed(id int64, ms []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.users[id]; ok {
		u.AllowedModels = ms
		return nil
	}
	return users.ErrNotFound
}
func (m *memStore) Delete(id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.users, id)
	return nil
}
func (m *memStore) RecordUsage(int64, string, int, int) {}

// ---- ChatStore (in-memory): same last-write-wins contract as users.Store.
type memChat struct {
	updated, seq int64
	deleted      bool
	data         []byte
}

var memChats = struct {
	sync.Mutex
	m map[*memStore]map[string]*memChat
}{m: map[*memStore]map[string]*memChat{}}

func (m *memStore) ChatsSince(owner, since int64) ([]users.ChatItem, int64, bool, error) {
	memChats.Lock()
	defer memChats.Unlock()
	out := []users.ChatItem{}
	cursor := since
	for id, c := range memChats.m[m] {
		if id[:len(itoa(owner))+1] != itoa(owner)+":" || c.seq <= since {
			continue
		}
		it := users.ChatItem{ID: id[len(itoa(owner))+1:], Updated: c.updated, Seq: c.seq, Deleted: c.deleted}
		if !c.deleted {
			it.Data = c.data
		}
		out = append(out, it)
		if c.seq > cursor {
			cursor = c.seq
		}
	}
	return out, cursor, false, nil
}
func (m *memStore) PutChat(owner int64, id string, updated int64, data []byte) (bool, error) {
	return m.write(owner, id, updated, false, data), nil
}
func (m *memStore) DeleteChat(owner int64, id string, updated int64) error {
	m.write(owner, id, updated, true, nil)
	return nil
}
func (m *memStore) write(owner int64, id string, updated int64, del bool, data []byte) bool {
	memChats.Lock()
	defer memChats.Unlock()
	if memChats.m[m] == nil {
		memChats.m[m] = map[string]*memChat{}
	}
	k := itoa(owner) + ":" + id
	if c, ok := memChats.m[m][k]; ok && updated < c.updated {
		return false
	}
	var seq int64
	for _, c := range memChats.m[m] {
		if c.seq > seq {
			seq = c.seq
		}
	}
	memChats.m[m][k] = &memChat{updated: updated, seq: seq + 1, deleted: del, data: data}
	return true
}
