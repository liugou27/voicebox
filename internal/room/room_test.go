package room

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

const (
	roomA = "ABCDEFGH23"
	sessA = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	sessB = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	sessC = "cccccccc-cccc-cccc-cccc-cccccccccccc"
)

func ids(ps []Participant) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.ID)
	}
	return out
}

func mustJoin(t *testing.T, r *Registry, roomID, sess, id string) *Room {
	t.Helper()
	rm, _, err := r.Join(roomID, sess, Participant{ID: id, Nickname: id})
	if err != nil {
		t.Fatalf("join %s: %v", id, err)
	}
	return rm
}

func TestJoinReplacesSameSessionAndKeepsOrder(t *testing.T) {
	r := NewRegistry(8, 10, time.Minute)
	mustJoin(t, r, roomA, sessA, "a1")
	mustJoin(t, r, roomA, sessB, "b1")

	rm, replaced, err := r.Join(roomA, sessA, Participant{ID: "a2"})
	if err != nil {
		t.Fatal(err)
	}
	if replaced != "a1" {
		t.Fatalf("replaced = %q, want a1", replaced)
	}
	if got := rm.HostID(); got != "a2" {
		t.Fatalf("host = %q, want a2", got)
	}
	if got := ids(rm.Participants()); !slices.Equal(got, []string{"a2", "b1"}) {
		t.Fatalf("order = %v, want [a2 b1]", got)
	}
}

func TestLeaveTransfersHostAndDeletesEmptyRoom(t *testing.T) {
	r := NewRegistry(8, 10, time.Minute)
	mustJoin(t, r, roomA, sessA, "a1")
	mustJoin(t, r, roomA, sessB, "b1")

	rm, err := r.Leave(roomA, "a1")
	if err != nil {
		t.Fatal(err)
	}
	if got := rm.HostID(); got != "b1" {
		t.Fatalf("host = %q, want b1", got)
	}
	if _, err := r.Leave(roomA, "b1"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Leave(roomA, "b1"); !errors.Is(err, ErrRoomNotFound) {
		t.Fatalf("empty room still exists: %v", err)
	}
}

func TestLimits(t *testing.T) {
	r := NewRegistry(2, 1, time.Minute)
	mustJoin(t, r, roomA, sessA, "a1")
	mustJoin(t, r, roomA, sessB, "b1")
	if _, _, err := r.Join(roomA, sessC, Participant{ID: "c1"}); !errors.Is(err, ErrRoomFull) {
		t.Fatalf("want ErrRoomFull, got %v", err)
	}
	if _, _, err := r.Join("ZZZZZZZZZZ", sessC, Participant{ID: "c1"}); !errors.Is(err, ErrRoomsFull) {
		t.Fatalf("want ErrRoomsFull, got %v", err)
	}
}

func TestRejoinWithinWindowKeepsOrderAndHost(t *testing.T) {
	now := time.Unix(0, 0)
	r := NewRegistry(8, 10, time.Minute)
	r.now = func() time.Time { return now }
	mustJoin(t, r, roomA, sessA, "a1")
	mustJoin(t, r, roomA, sessB, "b1")

	if _, err := r.Leave(roomA, "a1"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(30 * time.Second)
	mustJoin(t, r, roomA, sessA, "a2")
	if host, ok := r.HostID(roomA); !ok || host != "a2" {
		t.Fatalf("host = %q, %v; want a2", host, ok)
	}

	if _, err := r.Leave(roomA, "b1"); err != nil {
		t.Fatal(err)
	}
	mustJoin(t, r, roomA, sessC, "c1")
	now = now.Add(61 * time.Second)
	rm, _, err := r.Join(roomA, sessB, Participant{ID: "b2"})
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(rm.Participants()); !slices.Equal(got, []string{"a2", "c1", "b2"}) {
		t.Fatalf("order = %v, want [a2 c1 b2]", got)
	}
}

func TestSetDeafenedLinksMute(t *testing.T) {
	r := NewRegistry(8, 10, time.Minute)
	rm := mustJoin(t, r, roomA, sessA, "a1")

	steps := []struct {
		fn              func() (*Room, error)
		muted, deafened bool
	}{
		{func() (*Room, error) { return r.SetDeafened(roomA, "a1", true) }, true, true},
		{func() (*Room, error) { return r.SetDeafened(roomA, "a1", false) }, true, false},
		{func() (*Room, error) { return r.SetMuted(roomA, "a1", false) }, false, false},
	}
	for i, s := range steps {
		if _, err := s.fn(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		p, _ := rm.Get("a1")
		if p.Muted != s.muted || p.Deafened != s.deafened {
			t.Fatalf("step %d: muted=%v deafened=%v, want %v/%v", i, p.Muted, p.Deafened, s.muted, s.deafened)
		}
	}
	if _, err := r.SetMuted(roomA, "nope", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestSummaryAndChatHistoryRing(t *testing.T) {
	r := NewRegistry(8, 10, time.Minute)
	if count, max, exists := r.Summary(roomA); exists || count != 0 || max != 8 {
		t.Fatalf("missing room summary = %d/%d/%v", count, max, exists)
	}
	rm := mustJoin(t, r, roomA, sessA, "a1")
	if count, max, exists := r.Summary(roomA); !exists || count != 1 || max != 8 {
		t.Fatalf("active room summary = %d/%d/%v", count, max, exists)
	}
	for i := 0; i < 60; i++ {
		if _, err := r.AppendChat(roomA, ChatEntry{
			ID:         fmt.Sprintf("m%d", i),
			SenderID:   "a1",
			SenderNick: "a1",
			Text:       fmt.Sprintf("msg-%d", i),
			TS:         int64(i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	hist := rm.ChatHistory()
	if len(hist) != maxChatHistory || hist[0].Text != "msg-10" || hist[len(hist)-1].Text != "msg-59" {
		t.Fatalf("history len=%d first=%q last=%q", len(hist), hist[0].Text, hist[len(hist)-1].Text)
	}
}
