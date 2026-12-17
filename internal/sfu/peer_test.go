package sfu

import (
	"testing"
	"time"
)

func TestNegotiateCoalescesChangesWhileInFlight(t *testing.T) {
	p, _, offers := newTestPeer(t)
	p.requestNegotiate()
	waitCount(t, offers, 1)

	for i := 0; i < 3; i++ {
		p.requestNegotiate()
	}
	if err := p.handleAnswer("a1"); err != nil {
		t.Fatal(err)
	}
	waitCount(t, offers, 2)
	if err := p.handleAnswer("a2"); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, p)
	if got := offers.count(); got != 2 {
		t.Fatalf("offers = %d, want 2", got)
	}
}

func TestHandleOfferIgnoredWhileOfferInFlight(t *testing.T) {
	p, pc, offers := newTestPeer(t)
	p.requestNegotiate()
	waitCount(t, offers, 1)

	answer, err := p.handleOffer("client-offer")
	if err != nil || answer != "" {
		t.Fatalf("handleOffer() = %q, %v; want empty answer", answer, err)
	}
	if got := pc.remoteCount(); got != 0 {
		t.Fatalf("remote descriptions = %d, want 0", got)
	}
}

func TestHandleOfferAnswersWhenIdle(t *testing.T) {
	p, pc, _ := newTestPeer(t)

	answer, err := p.handleOffer("client-offer")
	if err != nil || answer != "server-answer" {
		t.Fatalf("handleOffer() = %q, %v", answer, err)
	}
	if got := pc.remoteCount(); got != 1 {
		t.Fatalf("remote descriptions = %d, want 1", got)
	}
	if p.isReady() {
		t.Fatal("peer must stay joining until MarkReadyAndSubscribe")
	}
}

func TestHandleAnswerWithoutOfferInFlight(t *testing.T) {
	p, _, _ := newTestPeer(t)
	if err := p.handleAnswer("a"); err != ErrInvalidState {
		t.Fatalf("handleAnswer() = %v, want ErrInvalidState", err)
	}
}

func TestAnswerTimeoutFailsPeer(t *testing.T) {
	p, _, _ := newTestPeer(t)
	p.answerTimeout = 20 * time.Millisecond
	failed := make(chan struct{}, 1)
	p.onFail = func(roomID, peerID string) { failed <- struct{}{} }

	p.requestNegotiate()
	select {
	case <-failed:
	case <-time.After(2 * time.Second):
		t.Fatal("onFail not called")
	}
}
