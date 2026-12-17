package sfu

import (
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

var errTrackClosed = errors.New("track closed")

func testOpusCapability() webrtc.RTPCodecCapability {
	return webrtc.RTPCodecCapability{
		MimeType:    webrtc.MimeTypeOpus,
		ClockRate:   48000,
		Channels:    2,
		SDPFmtpLine: "minptime=10;useinbandfec=1",
	}
}

// fakePC 是单元测试用的 PeerConnection。
type fakePC struct {
	mu      sync.Mutex
	remote  []webrtc.SessionDescription
	local   *webrtc.SessionDescription
	candCb  func(*webrtc.ICECandidate)
	trackCb func(trackReader)
	added   []webrtc.TrackLocal
	removed []*webrtc.RTPSender
}

func (f *fakePC) AddTrack(t webrtc.TrackLocal) (*webrtc.RTPSender, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.added = append(f.added, t)
	return &webrtc.RTPSender{}, nil
}

func (f *fakePC) RemoveTrack(s *webrtc.RTPSender) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, s)
	return nil
}

func (f *fakePC) CreateOffer(*webrtc.OfferOptions) (webrtc.SessionDescription, error) {
	return webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: "server-offer"}, nil
}

func (f *fakePC) CreateAnswer(*webrtc.AnswerOptions) (webrtc.SessionDescription, error) {
	return webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: "server-answer"}, nil
}

func (f *fakePC) SetLocalDescription(d webrtc.SessionDescription) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.local = &d
	return nil
}

func (f *fakePC) SetRemoteDescription(d webrtc.SessionDescription) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.remote = append(f.remote, d)
	return nil
}

func (f *fakePC) LocalDescription() *webrtc.SessionDescription {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.local
}

func (f *fakePC) OnICECandidate(cb func(*webrtc.ICECandidate)) { f.candCb = cb }

func (f *fakePC) OnTrack(cb func(trackReader)) { f.trackCb = cb }

func (f *fakePC) OnICEConnectionStateChange(func(webrtc.ICEConnectionState)) {}

func (f *fakePC) Close() error { return nil }

// finishGather 模拟候选收集完成。
func (f *fakePC) finishGather() { f.candCb(nil) }

func (f *fakePC) remoteCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.remote)
}

func (f *fakePC) addedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.added)
}

func (f *fakePC) removedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.removed)
}

// fakeTrack 是单元测试用的上行音轨。
type fakeTrack struct {
	packets chan *rtp.Packet
	done    chan struct{}
}

func newFakeTrack() *fakeTrack {
	return &fakeTrack{packets: make(chan *rtp.Packet, 64), done: make(chan struct{})}
}

func (t *fakeTrack) ReadRTP() (*rtp.Packet, interceptor.Attributes, error) {
	select {
	case p := <-t.packets:
		return p, nil, nil
	case <-t.done:
		return nil, nil, errTrackClosed
	}
}

func (t *fakeTrack) SSRC() webrtc.SSRC { return 1111 }

func (t *fakeTrack) Codec() webrtc.RTPCodecParameters {
	return webrtc.RTPCodecParameters{RTPCodecCapability: testOpusCapability(), PayloadType: 111}
}

type offerRecorder struct {
	mu     sync.Mutex
	offers []string
}

func (r *offerRecorder) add(sdp string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.offers = append(r.offers, sdp)
}

func (r *offerRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.offers)
}

func newTestPeer(t *testing.T) (*peer, *fakePC, *offerRecorder) {
	t.Helper()
	pc := &fakePC{}
	offers := &offerRecorder{}
	p := newPeer("R", "p", pc, offers.add, slog.Default())
	p.gatherTimeout = 50 * time.Millisecond
	pc.finishGather()
	return p, pc, offers
}

func waitCount(t *testing.T, r *offerRecorder, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for r.count() < n {
		if time.Now().After(deadline) {
			t.Fatalf("offers = %d, want %d", r.count(), n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitIdle(t *testing.T, p *peer) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		p.negMu.Lock()
		idle := !p.running
		p.negMu.Unlock()
		if idle {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("negotiation loop still running")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
