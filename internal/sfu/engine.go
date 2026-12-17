package sfu

import (
	"errors"
	"log/slog"
	"sync"

	"github.com/pion/webrtc/v4"
)

// ErrPeerNotFound 表示房间里没有这个成员。
var ErrPeerNotFound = errors.New("peer not found")

type Config struct {
	UDPPort   int
	NAT1To1IP string
}

// Engine 是 Hub 需要的 SFU 能力。
type Engine interface {
	AddPeer(roomID, peerID string, sendOffer func(sdp string)) error
	RemovePeer(roomID, peerID string) error
	// HandleOffer 处理客户端发来的 offer；处于 glare（服务端已有在途 offer）时返回 ("", nil) 静默忽略。
	HandleOffer(roomID, peerID, sdp string) (answer string, err error)
	// MarkReadyAndSubscribe 在 Hub 发出首个 answer 之后调用，将 Peer 置为 ready 并订阅既有音轨。
	MarkReadyAndSubscribe(roomID, peerID string) error
	HandleAnswer(roomID, peerID, sdp string) error
	SetMuted(roomID, peerID string, muted bool) error
	SetDeafened(roomID, peerID string, deafened bool) error
}

type engine struct {
	cfg      Config
	log      *slog.Logger
	newPC    func() (pcConn, error)
	onClosed func(roomID, peerID string)

	mu    sync.Mutex
	rooms map[string]*sroom
}

// sroom 是一个房间的媒体状态。
type sroom struct {
	mu    sync.Mutex
	peers map[string]*peer
}

// published 是一个成员发布的上行音轨，以及向各订阅者的转发绑定。
type published struct {
	owner string
	ssrc  webrtc.SSRC
	codec webrtc.RTPCodecCapability

	mu   sync.Mutex
	subs map[string]*forwarder // 订阅者 id → 转发绑定
}

func (e *engine) AddPeer(roomID, peerID string, sendOffer func(sdp string)) error {
	pc, err := e.newPC()
	if err != nil {
		return err
	}
	p := newPeer(roomID, peerID, pc, sendOffer, e.log)
	p.onFail = e.onClosed
	pc.OnTrack(func(tr trackReader) { e.onTrack(roomID, p, tr) })
	pc.OnICEConnectionStateChange(func(s webrtc.ICEConnectionState) {
		if s == webrtc.ICEConnectionStateFailed && e.onClosed != nil {
			e.log.Info("ice failed", "room", roomID, "peer", peerID)
			e.onClosed(roomID, peerID)
		}
	})

	e.mu.Lock()
	defer e.mu.Unlock()
	r, ok := e.rooms[roomID]
	if !ok {
		r = &sroom{peers: map[string]*peer{}}
		e.rooms[roomID] = r
	}
	r.mu.Lock()
	r.peers[peerID] = p
	r.mu.Unlock()
	return nil
}

func (e *engine) RemovePeer(roomID, peerID string) error {
	e.mu.Lock()
	r, ok := e.rooms[roomID]
	if !ok {
		e.mu.Unlock()
		return ErrPeerNotFound
	}
	r.mu.Lock()
	p, ok := r.peers[peerID]
	if !ok {
		r.mu.Unlock()
		e.mu.Unlock()
		return ErrPeerNotFound
	}
	delete(r.peers, peerID)
	if len(r.peers) == 0 {
		delete(e.rooms, roomID)
	}
	// 该成员作为订阅者：从各发布者处解绑。
	for _, other := range r.peers {
		if other.pub != nil {
			other.pub.mu.Lock()
			delete(other.pub.subs, peerID)
			other.pub.mu.Unlock()
		}
	}
	// 该成员作为发布者：收集需要取消的订阅。
	var stale []*forwarder
	if p.pub != nil {
		p.pub.mu.Lock()
		for _, f := range p.pub.subs {
			stale = append(stale, f)
		}
		p.pub.mu.Unlock()
	}
	r.mu.Unlock()
	e.mu.Unlock()

	p.close()
	for _, f := range stale {
		_ = f.sub.pc.RemoveTrack(f.sender)
		f.sub.requestNegotiate()
	}
	return nil
}

func (e *engine) HandleOffer(roomID, peerID, sdp string) (string, error) {
	_, p, err := e.roomPeer(roomID, peerID)
	if err != nil {
		return "", err
	}
	return p.handleOffer(sdp)
}

func (e *engine) HandleAnswer(roomID, peerID, sdp string) error {
	_, p, err := e.roomPeer(roomID, peerID)
	if err != nil {
		return err
	}
	return p.handleAnswer(sdp)
}

func (e *engine) MarkReadyAndSubscribe(roomID, peerID string) error {
	r, p, err := e.roomPeer(roomID, peerID)
	if err != nil {
		return err
	}
	p.setReady()

	type pubItem struct {
		pub   *published
		muted bool
	}
	r.mu.Lock()
	subDeaf := p.deafened
	var pubs []pubItem
	for id, other := range r.peers {
		if id != peerID && other.pub != nil {
			pubs = append(pubs, pubItem{pub: other.pub, muted: other.muted})
		}
	}
	r.mu.Unlock()
	for _, item := range pubs {
		e.subscribe(item.pub, p, item.muted, subDeaf)
	}
	return nil
}

func (e *engine) SetMuted(roomID, peerID string, muted bool) error {
	r, p, err := e.roomPeer(roomID, peerID)
	if err != nil {
		return err
	}
	r.mu.Lock()
	p.muted = muted
	pub := p.pub
	r.mu.Unlock()
	if pub == nil {
		return nil
	}
	pub.mu.Lock()
	for _, f := range pub.subs {
		f.setMuted(muted)
	}
	pub.mu.Unlock()
	return nil
}

func (e *engine) SetDeafened(roomID, peerID string, deafened bool) error {
	r, p, err := e.roomPeer(roomID, peerID)
	if err != nil {
		return err
	}
	r.mu.Lock()
	p.deafened = deafened
	var pubs []*published
	for _, other := range r.peers {
		if other.pub != nil {
			pubs = append(pubs, other.pub)
		}
	}
	r.mu.Unlock()
	for _, pub := range pubs {
		pub.mu.Lock()
		if f := pub.subs[peerID]; f != nil {
			f.setDeaf(deafened)
		}
		pub.mu.Unlock()
	}
	return nil
}

func (e *engine) roomPeer(roomID, peerID string) (*sroom, *peer, error) {
	e.mu.Lock()
	r, ok := e.rooms[roomID]
	e.mu.Unlock()
	if !ok {
		return nil, nil, ErrPeerNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.peers[peerID]
	if !ok {
		return nil, nil, ErrPeerNotFound
	}
	return r, p, nil
}

// onTrack 在成员的上行音轨可用时建立转发，并让房间里其余 ready 成员订阅它。
func (e *engine) onTrack(roomID string, p *peer, tr trackReader) {
	e.mu.Lock()
	r, ok := e.rooms[roomID]
	e.mu.Unlock()
	if !ok {
		return
	}
	type subItem struct {
		sub  *peer
		deaf bool
	}
	r.mu.Lock()
	if _, alive := r.peers[p.id]; !alive || r.peers[p.id] != p {
		r.mu.Unlock()
		return
	}
	if p.pub != nil && p.pub.ssrc == tr.SSRC() {
		r.mu.Unlock()
		return
	}
	var stale []*forwarder
	if old := p.pub; old != nil {
		// 重新协商产生了新的上行音轨：先撤掉旧音轨在各订阅者身上的绑定。
		old.mu.Lock()
		for _, f := range old.subs {
			stale = append(stale, f)
		}
		old.mu.Unlock()
	}
	pub := newPublished(p.id, tr)
	p.pub = pub
	pubMuted := p.muted
	var subs []subItem
	for id, other := range r.peers {
		if id != p.id && other.isReady() {
			subs = append(subs, subItem{sub: other, deaf: other.deafened})
		}
	}
	r.mu.Unlock()

	for _, f := range stale {
		_ = f.sub.pc.RemoveTrack(f.sender)
		f.sub.requestNegotiate()
	}
	for _, s := range subs {
		e.subscribe(pub, s.sub, pubMuted, s.deaf)
	}
	go pub.forwardLoop(tr)
}

// subscribe 把 publisher 的音轨加到 subscriber 的 PeerConnection 上并触发协商。
func (e *engine) subscribe(pub *published, sub *peer, pubMuted, subDeaf bool) {
	local := pub.newLocal()
	f := newForwarder(local, sub)
	f.setMuted(pubMuted)
	f.setDeaf(subDeaf)
	sender, err := sub.pc.AddTrack(local)
	if err != nil {
		e.log.Error("add track", "room", sub.room, "peer", sub.id, "err", err)
		return
	}
	f.sender = sender
	pub.mu.Lock()
	pub.subs[sub.id] = f
	pub.mu.Unlock()
	sub.requestNegotiate()
}

func newPublished(owner string, tr trackReader) *published {
	return &published{
		owner: owner,
		ssrc:  tr.SSRC(),
		codec: tr.Codec().RTPCodecCapability,
		subs:  map[string]*forwarder{},
	}
}

func (pub *published) newLocal() *webrtc.TrackLocalStaticRTP {
	// NewTrackLocalStaticRTP 只在编解码参数非法时返回错误，这里的参数来自已协商的轨道。
	local, _ := webrtc.NewTrackLocalStaticRTP(pub.codec, pub.owner, pub.owner)
	return local
}

// forwardLoop 把上游 RTP 分发给各订阅者，直到音轨结束或发布者离开。
func (pub *published) forwardLoop(tr trackReader) {
	for {
		pkt, _, err := tr.ReadRTP()
		if err != nil {
			return
		}
		pub.mu.Lock()
		for _, f := range pub.subs {
			// 订阅端连接异常时只丢弃当前包，绑定由成员离开流程移除。
			_ = f.write(pkt)
		}
		pub.mu.Unlock()
	}
}
