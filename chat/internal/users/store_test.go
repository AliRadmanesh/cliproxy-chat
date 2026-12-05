package users

import (
	"errors"
	"strings"
	"testing"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir() + "/t.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestCreateLookupAndKeyNotStored(t *testing.T) {
	s := open(t)
	u, key, err := s.Create("alice", []string{"m1"})
	if err != nil || !strings.HasPrefix(key, "ccp_") || !u.Active || !u.Allows("m1") || u.Allows("m2") {
		t.Fatalf("%+v %q %v", u, key, err)
	}
	got, err := s.ByKey(key)
	if err != nil || got.ID != u.ID {
		t.Fatalf("ByKey: %+v %v", got, err)
	}
	if _, err := s.ByKey(key + "x"); !errors.Is(err, ErrNotFound) {
		t.Error("wrong key accepted")
	}
	var plain int
	s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE key_hash=?`, key).Scan(&plain)
	if plain != 0 {
		t.Error("plaintext key stored")
	}
	if _, _, err := s.Create("alice", nil); !errors.Is(err, ErrExists) {
		t.Errorf("duplicate name: %v", err)
	}
}

func TestAllowlistNilMeansAll(t *testing.T) {
	s := open(t)
	u, _, _ := s.Create("bob", nil)
	if u.AllowedModels != nil || !u.Allows("anything") {
		t.Fatal("nil allowlist should allow all")
	}
	s.SetAllowed(u.ID, []string{"a"})
	u, _ = s.ByID(u.ID)
	if u.Allows("b") || !u.Allows("a") {
		t.Fatal("allowlist not applied")
	}
	s.SetAllowed(u.ID, []string{}) // empty list = no models, distinct from nil
	u, _ = s.ByID(u.ID)
	if u.AllowedModels == nil || u.Allows("a") {
		t.Fatal("empty allowlist should allow nothing")
	}
	s.SetAllowed(u.ID, nil)
	u, _ = s.ByID(u.ID)
	if u.AllowedModels != nil {
		t.Fatal("nil should restore all-models")
	}
}

func TestActiveUsageAndDelete(t *testing.T) {
	s := open(t)
	u, _, _ := s.Create("carol", nil)
	s.Create("dave", nil)
	s.RecordUsage(u.ID, "m", 10, 3)
	s.RecordUsage(u.ID, "m", 1, 1)
	s.SetActive(u.ID, false)
	u, _ = s.ByID(u.ID)
	if u.Active || u.Requests != 2 || u.InputTokens != 11 || u.OutputTokens != 4 || u.LastUsed == 0 {
		t.Fatalf("%+v", u)
	}
	list, _ := s.List()
	if len(list) != 2 || list[1].Requests != 0 {
		t.Fatalf("list: %+v", list)
	}
	if err := s.Delete(u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ByID(u.ID); !errors.Is(err, ErrNotFound) {
		t.Error("not deleted")
	}
	if err := s.SetActive(999, true); !errors.Is(err, ErrNotFound) {
		t.Error("missing user should be ErrNotFound")
	}
}
