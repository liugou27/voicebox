package sfu

import (
	"log/slog"
	"sync"
	"testing"
)

// fakeSFU 用假 PeerConnection 装配 engine。
type fakeSFU struct {
	eng *engine
	mu  sync.Mutex
	pcs []*fakePC
}

func newFakeSFU() *fakeSFU {
	f := &fakeSFU{}
	f.eng = &engine{log: slog.Default(), rooms: map[string]*sroom{}}
	f.eng.newPC = func() (pcConn, error) {
		pc := &fakePC{}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.pcs = append(f.pcs, pc)
		return pc, nil
	}
	return f
}

// readyPeer 走完入房：AddPeer、HandleOffer、MarkReadyAndSubscribe。
func (f *fakeSFU) readyPeer(t *testing.T, room, id string, sendOffer func(string)) *fakePC {
	t.Helper()
	if err := f.eng.AddPeer(room, id, sendOffer); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	pc := f.pcs[len(f.pcs)-1]
	f.mu.Unlock()
	pc.finishGather()
	if _, err := f.eng.HandleOffer(room, id, "client-offer"); err != nil {
		t.Fatal(err)
	}
	if err := f.eng.MarkReadyAndSubscribe(room, id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.eng.RemovePeer(room, id) })
	return pc
}

func TestEngineRoutesPublishedTrack(t *testing.T) {
	f := newFakeSFU()
	noop := func(string) {}
	p := f.readyPeer(t, "R", "p", noop)
	s1 := f.readyPeer(t, "R", "s1", noop)
	s2 := f.readyPeer(t, "R", "s2", noop)
	if s1.addedCount() != 0 || s2.addedCount() != 0 {
		t.Fatal("peers must not receive tracks before anything is published")
	}

	p.trackCb(newFakeTrack())
	if s1.addedCount() != 1 || s2.addedCount() != 1 {
		t.Fatalf("subscribers got %d and %d tracks, want 1 each", s1.addedCount(), s2.addedCount())
	}

	// 同一 SSRC 重复触发时忽略。
	p.trackCb(newFakeTrack())
	if s1.addedCount() != 1 {
		t.Fatalf("duplicate OnTrack added a track: %d", s1.addedCount())
	}

	// 中途 ready 的成员订阅既有音轨。
	s3 := f.readyPeer(t, "R", "s3", noop)
	if s3.addedCount() != 1 {
		t.Fatalf("late peer got %d tracks, want 1", s3.addedCount())
	}
}

func TestEngineRemovePeerUnsubscribesOthers(t *testing.T) {
	f := newFakeSFU()
	noop := func(string) {}
	p := f.readyPeer(t, "R", "p", noop)
	s1 := f.readyPeer(t, "R", "s1", noop)
	p.trackCb(newFakeTrack())

	if err := f.eng.RemovePeer("R", "p"); err != nil {
		t.Fatal(err)
	}
	if s1.removedCount() != 1 {
		t.Fatalf("RemoveTrack calls = %d, want 1", s1.removedCount())
	}
	if err := f.eng.RemovePeer("R", "p"); err != ErrPeerNotFound {
		t.Fatalf("second RemovePeer = %v, want ErrPeerNotFound", err)
	}
}

func TestEngineMuteAndDeafenReachForwarder(t *testing.T) {
	f := newFakeSFU()
	noop := func(string) {}
	p := f.readyPeer(t, "R", "p", noop)
	f.readyPeer(t, "R", "s1", noop)
	f.readyPeer(t, "R", "s2", noop)
	p.trackCb(newFakeTrack())

	if err := f.eng.SetMuted("R", "p", true); err != nil {
		t.Fatal(err)
	}
	if err := f.eng.SetDeafened("R", "s2", true); err != nil {
		t.Fatal(err)
	}
	if err := f.eng.RemovePeer("R", "s2"); err != nil {
		t.Fatal(err)
	}

	// 后加入并进入 ready 的 s3 也应继承发布者 p 的静音状态。
	f.readyPeer(t, "R", "s3", noop)

	_, pubPeer, err := f.eng.roomPeer("R", "p")
	if err != nil {
		t.Fatal(err)
	}
	pub := pubPeer.pub
	pub.mu.Lock()
	defer pub.mu.Unlock()
	toS1, toS2, toS3 := pub.subs["s1"], pub.subs["s2"], pub.subs["s3"]
	if toS1 == nil || toS2 != nil || toS3 == nil {
		t.Fatalf("bindings: s1=%v s2=%v s3=%v", toS1 != nil, toS2 != nil, toS3 != nil)
	}
	if !toS1.muted || toS1.deaf || !toS3.muted {
		t.Fatalf("bindings = s1(muted=%v,deaf=%v) s3(muted=%v)", toS1.muted, toS1.deaf, toS3.muted)
	}
}
