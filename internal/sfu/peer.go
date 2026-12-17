package sfu

import (
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

// ErrInvalidState 表示信令消息与当前协商状态不符。
var ErrInvalidState = errors.New("invalid negotiation state")

type peerState int

const (
	stateJoining peerState = iota
	stateReady
	stateClosed
)

// peer 是一个成员在服务端的 PeerConnection，以及它的协商、发布与订阅状态。
type peer struct {
	id            string
	room          string
	pc            pcConn
	sendOffer     func(sdp string)
	log           *slog.Logger
	onFail        func(roomID, peerID string)
	answerTimeout time.Duration
	gatherTimeout time.Duration
	gatherDone    chan struct{}
	closedCh      chan struct{}
	closeOnce     sync.Once

	mu    sync.Mutex
	state peerState

	// pub、muted、deafened 由所在 sroom 的 mu 保护。
	pub      *published
	muted    bool
	deafened bool

	negMu    sync.Mutex
	pending  bool
	running  bool
	inflight bool
	answered chan struct{}
}

func newPeer(room, id string, pc pcConn, sendOffer func(sdp string), log *slog.Logger) *peer {
	p := &peer{
		id:            id,
		room:          room,
		pc:            pc,
		sendOffer:     sendOffer,
		log:           log,
		answerTimeout: 10 * time.Second,
		gatherTimeout: 3 * time.Second,
		gatherDone:    make(chan struct{}),
		closedCh:      make(chan struct{}),
	}
	var once sync.Once
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			once.Do(func() { close(p.gatherDone) })
		}
	})
	return p
}

func (p *peer) isReady() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state == stateReady
}

func (p *peer) setReady() {
	p.mu.Lock()
	if p.state == stateJoining {
		p.state = stateReady
	}
	p.mu.Unlock()
}

func (p *peer) close() {
	p.mu.Lock()
	p.state = stateClosed
	p.mu.Unlock()
	p.closeOnce.Do(func() { close(p.closedCh) })
	_ = p.pc.Close()
}

// handleOffer 处理客户端发来的 offer。服务器 offer 在途时返回空 answer 表示忽略：
// 服务端是 impolite peer，由客户端回滚并在应答完服务器 offer 后重发。
func (p *peer) handleOffer(sdp string) (string, error) {
	p.negMu.Lock()
	defer p.negMu.Unlock()
	if p.inflight {
		return "", nil
	}
	if err := p.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: sdp}); err != nil {
		return "", err
	}
	answer, err := p.pc.CreateAnswer(nil)
	if err != nil {
		return "", err
	}
	if err := p.pc.SetLocalDescription(answer); err != nil {
		return "", err
	}
	p.waitGathered()
	return p.pc.LocalDescription().SDP, nil
}

// handleAnswer 应用客户端对服务器 offer 的 answer；没有在途 offer 时返回 ErrInvalidState。
func (p *peer) handleAnswer(sdp string) error {
	p.negMu.Lock()
	defer p.negMu.Unlock()
	if !p.inflight || p.answered == nil {
		return ErrInvalidState
	}
	if err := p.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: sdp}); err != nil {
		return err
	}
	close(p.answered)
	p.answered = nil
	return nil
}

// requestNegotiate 标记需要重新协商。每个 Peer 同一时刻只有一个服务器 offer 在途，
// 在途期间的多次变更合并进下一轮。
func (p *peer) requestNegotiate() {
	p.negMu.Lock()
	defer p.negMu.Unlock()
	p.pending = true
	if p.running {
		return
	}
	p.running = true
	go p.negotiateLoop()
}

func (p *peer) negotiateLoop() {
	for {
		p.negMu.Lock()
		if !p.pending {
			p.running, p.inflight = false, false
			p.negMu.Unlock()
			return
		}
		p.pending, p.inflight = false, true
		p.answered = make(chan struct{})
		err := p.offerLocked()
		answered := p.answered
		p.negMu.Unlock()

		if err != nil {
			p.fail("create offer", err)
			return
		}
		select {
		case <-answered:
		case <-p.closedCh:
			return
		case <-time.After(p.answerTimeout):
			p.fail("answer timeout", nil)
			return
		}
	}
}

// offerLocked 生成带完整候选的 offer 并交给 sendOffer。
// pion 只在首次 SetLocalDescription 时收集一次候选，之后 waitGathered 立即返回。
func (p *peer) offerLocked() error {
	offer, err := p.pc.CreateOffer(nil)
	if err != nil {
		return err
	}
	if err := p.pc.SetLocalDescription(offer); err != nil {
		return err
	}
	p.waitGathered()
	p.sendOffer(p.pc.LocalDescription().SDP)
	return nil
}

func (p *peer) waitGathered() {
	select {
	case <-p.gatherDone:
	case <-p.closedCh:
	case <-time.After(p.gatherTimeout):
	}
}

func (p *peer) fail(msg string, err error) {
	p.log.Error(msg, "room", p.room, "peer", p.id, "err", err)
	p.mu.Lock()
	closed := p.state == stateClosed
	p.mu.Unlock()
	if !closed && p.onFail != nil {
		p.onFail(p.room, p.id)
	}
}
