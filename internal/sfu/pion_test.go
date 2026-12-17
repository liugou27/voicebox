package sfu

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// stream 是 client 收到的一路远端音频，按发布者 id 区分。
type stream struct {
	packets chan *rtp.Packet
	mu      sync.Mutex
	last    *rtp.Packet
}

func (s *stream) lastPacket() *rtp.Packet {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

// client 用 pion PeerConnection 模拟一个浏览器成员。
type client struct {
	t       *testing.T
	pc      *webrtc.PeerConnection
	track   *webrtc.TrackLocalStaticRTP
	offers  atomic.Int32
	mu      sync.Mutex
	streams map[string]*stream
}

func testAPI() *webrtc.API {
	me := &webrtc.MediaEngine{}
	me.RegisterDefaultCodecs()
	ir := &interceptor.Registry{}
	webrtc.RegisterDefaultInterceptors(me, ir)
	return webrtc.NewAPI(webrtc.WithMediaEngine(me), webrtc.WithInterceptorRegistry(ir))
}

func newClient(t *testing.T, api *webrtc.API, publish bool) *client {
	t.Helper()
	pc, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	c := &client{t: t, pc: pc, streams: map[string]*stream{}}
	if publish {
		if c.track, err = webrtc.NewTrackLocalStaticRTP(testOpusCapability(), "mic", "mic"); err != nil {
			t.Fatal(err)
		}
		if _, err := pc.AddTrack(c.track); err != nil {
			t.Fatal(err)
		}
	} else if _, err := pc.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio, webrtc.RTPTransceiverInit{
		Direction: webrtc.RTPTransceiverDirectionRecvonly,
	}); err != nil {
		t.Fatal(err)
	}
	pc.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		s := c.streamOf(tr.StreamID())
		for {
			pkt, _, err := tr.ReadRTP()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.last = pkt
			s.mu.Unlock()
			select {
			case s.packets <- pkt:
			default:
			}
		}
	})
	return c
}

func (c *client) streamOf(id string) *stream {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.streams[id]
	if !ok {
		s = &stream{packets: make(chan *rtp.Packet, 1000)}
		c.streams[id] = s
	}
	return s
}

// local 设置本地描述并等待候选收集完成。
func (c *client) local(desc webrtc.SessionDescription) {
	if err := c.pc.SetLocalDescription(desc); err != nil {
		c.t.Fatal(err)
	}
	select {
	case <-webrtc.GatheringCompletePromise(c.pc):
	case <-time.After(3 * time.Second):
	}
}

// answerServerOffers 是传给 Engine.AddPeer 的 sendOffer：处理服务器发起的订阅 offer。
func (c *client) answerServerOffers(eng Engine, room, id string) func(string) {
	return func(sdp string) {
		c.offers.Add(1)
		go func() {
			offer := webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: sdp}
			if err := c.pc.SetRemoteDescription(offer); err != nil {
				c.t.Error(err)
				return
			}
			answer, err := c.pc.CreateAnswer(nil)
			if err != nil {
				c.t.Error(err)
				return
			}
			c.local(answer)
			if err := eng.HandleAnswer(room, id, c.pc.LocalDescription().SDP); err != nil {
				c.t.Error(err)
			}
		}()
	}
}

// exchange 把本地的发布 offer 交给 Engine 并应用返回的 answer。
func (c *client) exchange(eng Engine, room, id string) {
	offer, err := c.pc.CreateOffer(nil)
	if err != nil {
		c.t.Fatal(err)
	}
	c.local(offer)
	answer, err := eng.HandleOffer(room, id, c.pc.LocalDescription().SDP)
	if err != nil || answer == "" {
		c.t.Fatalf("HandleOffer() = %q, %v", answer, err)
	}
	desc := webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}
	if err := c.pc.SetRemoteDescription(desc); err != nil {
		c.t.Fatal(err)
	}
}

// join 走完入房：AddPeer、发发布 offer、进入 ready。
func (c *client) join(eng Engine, room, id string, sendOffer func(string)) {
	if err := eng.AddPeer(room, id, sendOffer); err != nil {
		c.t.Fatal(err)
	}
	c.exchange(eng, room, id)
	if err := eng.MarkReadyAndSubscribe(room, id); err != nil {
		c.t.Fatal(err)
	}
}

// startMic 让仅收听的成员中途开麦。
func (c *client) startMic(eng Engine, room, id string) {
	track, err := webrtc.NewTrackLocalStaticRTP(testOpusCapability(), "mic", "mic")
	if err != nil {
		c.t.Fatal(err)
	}
	// AddTrack 复用还没有发送器的 recvonly transceiver 并把方向改为 sendrecv，与浏览器行为一致。
	if _, err := c.pc.AddTrack(track); err != nil {
		c.t.Fatal(err)
	}
	c.track = track
	c.exchange(eng, room, id)
}

// sendForever 每 5 ms 发一个 20 ms 的 Opus 包，直到测试结束。
func (c *client) sendForever() {
	stop := make(chan struct{})
	c.t.Cleanup(func() { close(stop) })
	go func() {
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for i := uint32(0); ; i++ {
			select {
			case <-stop:
				return
			case <-ticker.C:
				_ = c.track.WriteRTP(pkt(uint16(i), i*960))
			}
		}
	}()
}

func expectPackets(t *testing.T, s *stream, n int) []*rtp.Packet {
	t.Helper()
	var out []*rtp.Packet
	deadline := time.After(15 * time.Second)
	for len(out) < n {
		select {
		case p := <-s.packets:
			out = append(out, p)
		case <-deadline:
			t.Fatalf("received %d packets, want %d", len(out), n)
		}
	}
	return out
}

// expectSilence 先排空在途的包，再断言 500 ms 内没有新包。
func expectSilence(t *testing.T, s *stream) {
	t.Helper()
	drain := time.After(300 * time.Millisecond)
draining:
	for {
		select {
		case <-s.packets:
		case <-drain:
			break draining
		}
	}
	select {
	case p := <-s.packets:
		t.Fatalf("unexpected packet seq=%d", p.SequenceNumber)
	case <-time.After(500 * time.Millisecond):
	}
}

func waitOffers(t *testing.T, c *client, n int32) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for c.offers.Load() < n {
		if time.Now().After(deadline) {
			t.Fatalf("server offers = %d, want %d", c.offers.Load(), n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestPionForwarding(t *testing.T) {
	eng, err := New(Config{UDPPort: 0}, func(roomID, peerID string) {})
	if err != nil {
		t.Fatal(err)
	}
	api := testAPI()

	p := newClient(t, api, true)
	p.join(eng, "R", "p", p.answerServerOffers(eng, "R", "p"))
	s1 := newClient(t, api, false)
	s1.join(eng, "R", "s1", s1.answerServerOffers(eng, "R", "s1"))
	s2 := newClient(t, api, false)
	s2.join(eng, "R", "s2", s2.answerServerOffers(eng, "R", "s2"))
	var s3 *client
	p.sendForever()

	t.Run("all subscribers receive", func(t *testing.T) {
		expectPackets(t, s1.streamOf("p"), 20)
		expectPackets(t, s2.streamOf("p"), 20)
	})

	t.Run("late joiner receives existing track", func(sub *testing.T) {
		// s3 用外层 t 创建：它的连接要活到后面的子测试。
		s3 = newClient(t, api, false)
		s3.join(eng, "R", "s3", s3.answerServerOffers(eng, "R", "s3"))
		expectPackets(sub, s3.streamOf("p"), 20)
	})

	t.Run("mute pauses and resume continues the stream", func(t *testing.T) {
		if err := eng.SetMuted("R", "p", true); err != nil {
			t.Fatal(err)
		}
		expectSilence(t, s1.streamOf("p"))
		before := s1.streamOf("p").lastPacket()

		if err := eng.SetMuted("R", "p", false); err != nil {
			t.Fatal(err)
		}
		got := expectPackets(t, s1.streamOf("p"), 2)
		first, next := got[0], got[1]
		if first.SequenceNumber != before.SequenceNumber+1 || first.Timestamp != before.Timestamp+opusFrameSamples || !first.Marker {
			t.Fatalf("resume = seq %d ts %d marker %v; want %d/%d/true",
				first.SequenceNumber, first.Timestamp, first.Marker,
				before.SequenceNumber+1, before.Timestamp+opusFrameSamples)
		}
		if next.SequenceNumber != first.SequenceNumber+1 || next.Marker {
			t.Fatalf("next = seq %d marker %v; want %d/false", next.SequenceNumber, next.Marker, first.SequenceNumber+1)
		}
	})

	t.Run("deafen stops only that subscriber", func(t *testing.T) {
		if err := eng.SetDeafened("R", "s2", true); err != nil {
			t.Fatal(err)
		}
		expectSilence(t, s2.streamOf("p"))
		expectPackets(t, s1.streamOf("p"), 2)
	})

	// 到这里房间里只有 p 发布过音轨，p 自己不应收到任何服务器 offer。
	if got := p.offers.Load(); got != 0 {
		t.Fatalf("publisher received %d server offers before anyone else published", got)
	}

	t.Run("recvonly member starts its microphone", func(t *testing.T) {
		s3.startMic(eng, "R", "s3")
		s3.sendForever()
		expectPackets(t, s1.streamOf("s3"), 5)
	})

	t.Run("publisher leaving triggers renegotiation and stops media", func(t *testing.T) {
		before := s1.offers.Load()
		if err := eng.RemovePeer("R", "p"); err != nil {
			t.Fatal(err)
		}
		waitOffers(t, s1, before+1)
		expectSilence(t, s1.streamOf("p"))
	})
}
