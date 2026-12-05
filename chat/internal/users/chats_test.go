package users

import (
	"errors"
	"fmt"
	"testing"
)

func TestChatSyncLastWriteWinsAndTombstones(t *testing.T) {
	s := open(t)
	ok, err := s.PutChat(1, "a", 100, []byte(`{"v":1}`))
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	// older write is ignored, newer wins
	if ok, _ := s.PutChat(1, "a", 50, []byte(`{"v":0}`)); ok {
		t.Error("older write applied")
	}
	if ok, _ := s.PutChat(1, "a", 200, []byte(`{"v":2}`)); !ok {
		t.Error("newer write refused")
	}
	items, cur, more, err := s.ChatsSince(1, 0)
	if err != nil || more || len(items) != 1 || string(items[0].Data) != `{"v":2}` || cur != items[0].Seq {
		t.Fatalf("%+v %d %v %v", items, cur, more, err)
	}
	// owners are isolated
	if other, _, _, _ := s.ChatsSince(2, 0); len(other) != 0 {
		t.Error("owner 2 can see owner 1's chat")
	}
	// nothing new since the cursor
	if items, _, _, _ := s.ChatsSince(1, cur); len(items) != 0 {
		t.Error("expected no changes")
	}
	// a stale delete loses, a newer one leaves a tombstone without data
	s.DeleteChat(1, "a", 150)
	if items, _, _, _ := s.ChatsSince(1, 0); items[0].Deleted {
		t.Error("stale delete applied")
	}
	s.DeleteChat(1, "a", 300)
	items, _, _, _ = s.ChatsSince(1, cur)
	if len(items) != 1 || !items[0].Deleted || items[0].Data != nil {
		t.Fatalf("tombstone missing: %+v", items)
	}
}

func TestChatSyncPagingAndCursorReset(t *testing.T) {
	s := open(t)
	for i := 0; i < chatPage+5; i++ {
		s.PutChat(0, fmt.Sprint("c", i), int64(i+1), []byte(`{}`))
	}
	items, cur, more, _ := s.ChatsSince(0, 0)
	if len(items) != chatPage || !more {
		t.Fatalf("page 1: %d more=%v", len(items), more)
	}
	items, _, more, _ = s.ChatsSince(0, cur)
	if len(items) != 5 || more {
		t.Fatalf("page 2: %d more=%v", len(items), more)
	}
	// a cursor from a previous database restarts from zero
	if items, _, _, _ := s.ChatsSince(0, 9999); len(items) != chatPage {
		t.Errorf("cursor ahead of server should reset, got %d", len(items))
	}
}

func TestChatSyncQuotaAndUserDelete(t *testing.T) {
	s := open(t)
	u, _, _ := s.Create("bob", nil)
	if _, err := s.PutChat(u.ID, "big", 1, make([]byte, MaxChatBytes+1)); !errors.Is(err, ErrQuota) {
		t.Errorf("quota not enforced: %v", err)
	}
	s.PutChat(u.ID, "x", 1, []byte(`{}`))
	s.Delete(u.ID)
	if items, _, _, _ := s.ChatsSince(u.ID, 0); len(items) != 0 {
		t.Error("deleting a user must delete their synced chats")
	}
}
