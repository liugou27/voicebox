package signal

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"voicebox/internal/room"
)

// fakeEngine 记录 Hub 对 SFU 的调用。
type fakeEngine struct {
	offers      map[string]func(string)
	ready       map[string]bool
	muted       map[string]bool
	deafened    map[string]bool
	ignoreOffer bool
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{
		offers:   map[string]func(string){},
		ready:    map[string]bool{},
		muted:    map[string]bool{},
		deafened: map[string]bool{},
	}
}

func (f *fakeEngine) AddPeer(roomID, peerID string, sendOffer func(sdp string)) error {
	f.offers[peerID] = sendOffer
	return nil
}

func (f *fakeEngine) RemovePeer(roomID, peerID string) error {
	delete(f.offers, peerID)
	return nil
}

func (f *fakeEngine) HandleOffer(roomID, peerID, sdp string) (string, error) {
	if f.ignoreOffer {
		return "", nil
	}
	return "server-answer", nil
}

func (f *fakeEngine) MarkReadyAndSubscribe(roomID, peerID string) error {
	f.ready[peerID] = true
	return nil
}

func (f *fakeEngine) HandleAnswer(roomID, peerID, sdp string) error { return nil }

func (f *fakeEngine) SetMuted(roomID, peerID string, muted bool) error {
	f.muted[peerID] = muted
	return nil
}

func (f *fakeEngine) SetDeafened(roomID, peerID string, deafened bool) error {
	f.deafened[peerID] = deafened
	return nil
}

// fakeSession 记录 Hub 发给连接的消息与关闭码。定时器可能在其他 goroutine 里关闭连接，所以关闭码加锁。
type fakeSession struct {
	ip   string
	sent []OutMessage

	mu     sync.Mutex
	closed int
	reason string
}

func (f *fakeSession) Send(m OutMessage) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, m)
}

func (f *fakeSession) Close(code int, reason string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed, f.reason = code, reason
}

func (f *fakeSession) RemoteIP() string { return f.ip }

func (f *fakeSession) closeCode() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

const (
	roomA = "ABCDEFGH23"
	sessA = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	sessB = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
)

func newTestHub(maxRoomSize, joinRate int, joinTimeout time.Duration) (*Hub, *fakeEngine) {
	eng := newFakeEngine()
	h := NewHub(room.NewRegistry(maxRoomSize, 10, time.Minute), eng,
		Limits{MaxRoomSize: maxRoomSize, JoinRate: joinRate, JoinTimeout: joinTimeout})
	return h, eng
}

func joinAs(t *testing.T, h *Hub, ip, nick, sess string) *fakeSession {
	t.Helper()
	s := &fakeSession{ip: ip}
	h.HandleMessage(s, []byte(fmt.Sprintf(`{"type":"join","room":%q,"nick":%q,"session":%q}`, roomA, nick, sess)))
	return s
}

func publish(t *testing.T, h *Hub, s *fakeSession) {
	t.Helper()
	h.HandleMessage(s, []byte(`{"type":"offer","sdp":"client-offer"}`))
}

func peerID(s *fakeSession) string {
	for _, m := range s.sent {
		if j, ok := m.(*Joined); ok {
			return j.Self.ID
		}
	}
	return ""
}

func last(msgs []OutMessage) OutMessage { return msgs[len(msgs)-1] }

func hasCode(s *fakeSession, code string) bool {
	for _, m := range s.sent {
		if e, ok := m.(*Error); ok && e.Code == code {
			return true
		}
	}
	return false
}

func TestJoinThenOfferCompletesPublish(t *testing.T) {
	h, eng := newTestHub(8, 100, time.Minute)
	a := joinAs(t, h, "1.1.1.1", "甲", sessA)

	j, ok := a.sent[0].(*Joined)
	if !ok || j.Host != j.Self.ID || len(j.Participants) != 0 || len(j.ICEServers) != 0 || j.MaxParticipants != 8 {
		t.Fatalf("joined = %+v", a.sent[0])
	}
	if eng.ready[j.Self.ID] {
		t.Fatal("marked ready before the first offer")
	}
	publish(t, h, a)
	if m, ok := a.sent[1].(*SDP); !ok || m.Type != TypeAnswer {
		t.Fatalf("second message = %+v, want answer", a.sent[1])
	}
	if !eng.ready[j.Self.ID] {
		t.Fatal("not marked ready after the first offer")
	}
}

func TestMessagesBeforeJoinAreRejected(t *testing.T) {
	h, _ := newTestHub(8, 100, time.Minute)
	s := &fakeSession{ip: "1.1.1.1"}
	h.HandleMessage(s, []byte(`{"type":"offer","sdp":"x"}`))
	if !hasCode(s, CodeNotJoined) {
		t.Fatal("want not-joined")
	}
	h.HandleMessage(s, []byte(`not json`))
	if !hasCode(s, CodeInvalidMessage) {
		t.Fatal("want invalid-message")
	}
}

func TestRoomFullAndJoinRateLimit(t *testing.T) {
	h, _ := newTestHub(1, 100, time.Minute)
	joinAs(t, h, "1.1.1.1", "甲", sessA)
	b := joinAs(t, h, "2.2.2.2", "乙", sessB)
	if !hasCode(b, CodeRoomFull) {
		t.Fatal("want room-full")
	}

	h2, _ := newTestHub(8, 1, time.Minute)
	joinAs(t, h2, "3.3.3.3", "丙", sessA)
	d := joinAs(t, h2, "3.3.3.3", "丁", sessB)
	if d.closeCode() != ClosePolicy {
		t.Fatalf("closed = %d, want %d", d.closeCode(), ClosePolicy)
	}
}

func TestTakeoverClosesOldSessionAndIgnoresItsClose(t *testing.T) {
	h, eng := newTestHub(8, 100, time.Minute)
	old := joinAs(t, h, "1.1.1.1", "甲", sessA)
	oldID := peerID(old)
	fresh := joinAs(t, h, "1.1.1.1", "甲", sessA)

	if old.closeCode() != CloseReplaced {
		t.Fatalf("old closed = %d, want %d", old.closeCode(), CloseReplaced)
	}
	if _, ok := eng.offers[oldID]; ok {
		t.Fatal("old peer still registered in engine")
	}

	// 旧连接的关闭回调不能影响新会话。
	h.HandleClosed(old)
	newID := peerID(fresh)
	if _, ok := eng.offers[newID]; !ok {
		t.Fatal("new peer removed by the old session's close")
	}
	if host, _ := h.rooms.HostID(roomA); host != newID {
		t.Fatalf("host = %s, want %s", host, newID)
	}
}

func TestKickAndMuteOtherRequireHost(t *testing.T) {
	h, eng := newTestHub(8, 100, time.Minute)
	host := joinAs(t, h, "1.1.1.1", "甲", sessA)
	guest := joinAs(t, h, "2.2.2.2", "乙", sessB)
	hostID, guestID := peerID(host), peerID(guest)

	h.HandleMessage(guest, []byte(fmt.Sprintf(`{"type":"kick","id":%q}`, hostID)))
	h.HandleMessage(guest, []byte(fmt.Sprintf(`{"type":"mute","id":%q,"on":true}`, hostID)))
	if !hasCode(guest, CodeNotHost) {
		t.Fatal("non-host operations must be rejected")
	}
	if _, ok := eng.muted[hostID]; ok {
		t.Fatal("rejected mute reached the engine")
	}

	h.HandleMessage(host, []byte(fmt.Sprintf(`{"type":"mute","id":%q,"on":true}`, guestID)))
	if !eng.muted[guestID] {
		t.Fatal("host mute did not reach the engine")
	}
	if u, ok := last(guest.sent).(*ParticipantUpdate); !ok || u.ID != guestID || !u.Muted {
		t.Fatalf("guest update = %+v", last(guest.sent))
	}

	h.HandleMessage(host, []byte(fmt.Sprintf(`{"type":"kick","id":%q}`, guestID)))
	if _, ok := last(guest.sent).(*Kicked); !ok {
		t.Fatalf("last guest message = %+v, want kicked", last(guest.sent))
	}
	if guest.closeCode() != CloseKicked {
		t.Fatalf("guest closed = %d, want %d", guest.closeCode(), CloseKicked)
	}
	if l, ok := last(host.sent).(*ParticipantLeft); !ok || l.ID != guestID {
		t.Fatalf("last host message = %+v, want participant-left", last(host.sent))
	}
}

func TestSelfDeafenMutes(t *testing.T) {
	h, eng := newTestHub(8, 100, time.Minute)
	a := joinAs(t, h, "1.1.1.1", "甲", sessA)
	id := peerID(a)

	h.HandleMessage(a, []byte(`{"type":"deafen","on":true}`))
	if u, ok := last(a.sent).(*ParticipantUpdate); !ok || !u.Deafened || !u.Muted {
		t.Fatalf("deafen update = %+v", last(a.sent))
	}
	if !eng.deafened[id] || !eng.muted[id] {
		t.Fatalf("engine state deafened=%v muted=%v, want true/true", eng.deafened[id], eng.muted[id])
	}
	h.HandleMessage(a, []byte(`{"type":"deafen","on":false}`))
	if u, ok := last(a.sent).(*ParticipantUpdate); !ok || u.Deafened || !u.Muted {
		t.Fatalf("undeafen must keep muted: %+v", last(a.sent))
	}
}

func TestJoinTimeoutClosesSilentSession(t *testing.T) {
	h, _ := newTestHub(8, 100, 30*time.Millisecond)
	silent := joinAs(t, h, "1.1.1.1", "甲", sessA)
	active := joinAs(t, h, "2.2.2.2", "乙", sessB)
	publish(t, h, active)

	time.Sleep(100 * time.Millisecond)
	if silent.closeCode() != CloseJoinTimeout {
		t.Fatalf("silent closed = %d, want %d", silent.closeCode(), CloseJoinTimeout)
	}
	if active.closeCode() != 0 {
		t.Fatalf("active closed = %d, want 0", active.closeCode())
	}
}

func TestServerOfferIsDeliveredAndGlareSendsNoAnswer(t *testing.T) {
	h, eng := newTestHub(8, 100, time.Minute)
	eng.ignoreOffer = true
	a := joinAs(t, h, "1.1.1.1", "甲", sessA)
	id := peerID(a)

	eng.offers[id]("server-offer")
	if m, ok := last(a.sent).(*SDP); !ok || m.SDP != "server-offer" {
		t.Fatalf("last message = %+v, want server offer", last(a.sent))
	}
	n := len(a.sent)
	publish(t, h, a)
	if len(a.sent) != n {
		t.Fatalf("glare must not send an answer: %+v", a.sent[n:])
	}
	if eng.ready[id] {
		t.Fatal("glared offer must not mark ready")
	}
}

func TestChatBroadcastsAndReplaysHistoryOnJoin(t *testing.T) {
	h, _ := newTestHub(8, 100, time.Minute)
	a := joinAs(t, h, "1.1.1.1", "甲", sessA)
	h.HandleMessage(a, []byte(`{"type":"chat","text":" 游戏房间 12345 "}`))

	chatMsg, ok := last(a.sent).(*Chat)
	if !ok || chatMsg.Text != "游戏房间 12345" || chatMsg.SenderNick != "甲" {
		t.Fatalf("last = %+v, want chat", last(a.sent))
	}

	b := joinAs(t, h, "2.2.2.2", "乙", sessB)
	var hist *ChatHistory
	for _, m := range b.sent {
		if ch, ok := m.(*ChatHistory); ok {
			hist = ch
		}
	}
	if hist == nil || len(hist.Messages) != 1 || hist.Messages[0].Text != "游戏房间 12345" {
		t.Fatalf("history = %+v", hist)
	}
}
