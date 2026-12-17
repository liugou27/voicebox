package sfu

import (
	"sync"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// opusFrameSamples 是 48 kHz 下一个 20 ms Opus 包的采样数。
const opusFrameSamples = 960

// packetWriter 由 *webrtc.TrackLocalStaticRTP 实现。
type packetWriter interface {
	WriteRTP(*rtp.Packet) error
}

// forwarder 持有一条 (publisher, subscriber) 绑定的发送状态，使每个订阅者有独立的暂停与接续控制。
type forwarder struct {
	local  packetWriter
	sub    *peer
	sender *webrtc.RTPSender

	mu      sync.Mutex
	muted   bool // 发布者被静音
	deaf    bool // 订阅者拒听
	resume  bool // 暂停后的首个包需要接续到上次发送之后
	started bool
	seqOff  uint16
	tsOff   uint32
	lastSeq uint16
	lastTS  uint32
}

func newForwarder(local packetWriter, sub *peer) *forwarder {
	return &forwarder{local: local, sub: sub}
}

func (f *forwarder) setMuted(on bool) {
	f.mu.Lock()
	f.muted = on
	f.mu.Unlock()
}

func (f *forwarder) setDeaf(on bool) {
	f.mu.Lock()
	f.deaf = on
	f.mu.Unlock()
}

// write 写入一个上游包：暂停期间丢弃；恢复时序号接续上次发送加 1、时间戳接续一个帧长并置 Marker，
// 之后保持上游增量，使接收端看到的流连续。
func (f *forwarder) write(pkt *rtp.Packet) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.muted || f.deaf {
		if f.started {
			f.resume = true
		}
		return nil
	}
	out := *pkt
	switch {
	case !f.started:
		f.started = true
	case f.resume:
		f.seqOff = f.lastSeq + 1 - pkt.SequenceNumber
		f.tsOff = f.lastTS + opusFrameSamples - pkt.Timestamp
		f.resume = false
		out.Header.Marker = true
	}
	out.Header.SequenceNumber = pkt.SequenceNumber + f.seqOff
	out.Header.Timestamp = pkt.Timestamp + f.tsOff
	f.lastSeq = out.Header.SequenceNumber
	f.lastTS = out.Header.Timestamp
	return f.local.WriteRTP(&out)
}
