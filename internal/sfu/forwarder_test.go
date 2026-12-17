package sfu

import (
	"testing"

	"github.com/pion/rtp"
)

type recorder struct{ pkts []*rtp.Packet }

func (r *recorder) WriteRTP(p *rtp.Packet) error {
	c := *p
	c.Payload = nil
	r.pkts = append(r.pkts, &c)
	return nil
}

func pkt(seq uint16, ts uint32) *rtp.Packet {
	return &rtp.Packet{
		Header:  rtp.Header{Version: 2, SequenceNumber: seq, Timestamp: ts, PayloadType: 111, SSRC: 1},
		Payload: []byte{0xf8, 0xff, 0xfe},
	}
}

func writeAll(t *testing.T, f *forwarder, pkts ...*rtp.Packet) {
	t.Helper()
	for _, p := range pkts {
		if err := f.write(p); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
}

func check(t *testing.T, name string, got *rtp.Packet, seq uint16, ts uint32, marker bool) {
	t.Helper()
	if got.SequenceNumber != seq || got.Timestamp != ts || got.Marker != marker {
		t.Fatalf("%s = seq %d ts %d marker %v; want %d/%d/%v", name, got.SequenceNumber, got.Timestamp, got.Marker, seq, ts, marker)
	}
}

func TestForwarderPassesThroughWhileContinuous(t *testing.T) {
	out := &recorder{}
	f := newForwarder(out, nil)
	writeAll(t, f, pkt(100, 1000), pkt(101, 1960))
	check(t, "first", out.pkts[0], 100, 1000, false)
	check(t, "second", out.pkts[1], 101, 1960, false)
}

func TestForwarderRemapsAfterMute(t *testing.T) {
	out := &recorder{}
	f := newForwarder(out, nil)
	writeAll(t, f, pkt(100, 1000), pkt(101, 1960))
	f.setMuted(true)
	writeAll(t, f, pkt(102, 2920), pkt(103, 3880))
	f.setMuted(false)
	writeAll(t, f, pkt(104, 4880), pkt(105, 5840))

	if len(out.pkts) != 4 {
		t.Fatalf("wrote %d packets, want 4", len(out.pkts))
	}
	check(t, "resume", out.pkts[2], 102, 2920, true)
	check(t, "next", out.pkts[3], 103, 3880, false)
}

func TestForwarderKeepsUpstreamDeltaAfterResume(t *testing.T) {
	out := &recorder{}
	f := newForwarder(out, nil)
	writeAll(t, f, pkt(10, 9600))
	f.setDeaf(true)
	writeAll(t, f, pkt(11, 10560))
	f.setDeaf(false)
	// 上游进入不连续发送：序号 +20、时间戳 +19200。
	writeAll(t, f, pkt(31, 29760), pkt(51, 48960))

	if len(out.pkts) != 3 {
		t.Fatalf("wrote %d packets, want 3", len(out.pkts))
	}
	check(t, "resume", out.pkts[1], 11, 10560, true)
	check(t, "gapped", out.pkts[2], 31, 29760, false)
}

func TestForwarderStartWhileMutedInitializesFromFirstForwardedPacket(t *testing.T) {
	out := &recorder{}
	f := newForwarder(out, nil)
	f.setMuted(true)
	writeAll(t, f, pkt(50, 4800))
	f.setMuted(false)
	writeAll(t, f, pkt(51, 5760), pkt(52, 6720))

	if len(out.pkts) != 2 {
		t.Fatalf("wrote %d packets, want 2", len(out.pkts))
	}
	check(t, "first-unmuted", out.pkts[0], 51, 5760, false)
	check(t, "second-unmuted", out.pkts[1], 52, 6720, false)
}
