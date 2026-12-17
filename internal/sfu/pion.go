package sfu

import (
	"fmt"
	"log/slog"
	"net"
	"strings"

	"github.com/pion/interceptor"
	"github.com/pion/logging"
	"github.com/pion/webrtc/v4"
)

// New 创建使用 pion 的 Engine：全部 PeerConnection 经 UDPMux 共用一个 UDP 端口。
// ICE 进入 failed 时调用 onClosed。
func New(cfg Config, onClosed func(roomID, peerID string)) (Engine, error) {
	conn, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", cfg.UDPPort))
	if err != nil {
		return nil, fmt.Errorf("listen udp %d: %w", cfg.UDPPort, err)
	}

	me := &webrtc.MediaEngine{}
	if err := me.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: opusCapability(),
		PayloadType:        111,
	}, webrtc.RTPCodecTypeAudio); err != nil {
		_ = conn.Close()
		return nil, err
	}
	ir := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(me, ir); err != nil {
		_ = conn.Close()
		return nil, err
	}

	se := webrtc.SettingEngine{}
	se.SetICEUDPMux(webrtc.NewICEUDPMux(logging.NewDefaultLoggerFactory().NewLogger("ice"), conn))
	se.SetInterfaceFilter(func(name string) bool {
		// 配置了 1:1 映射时，loopback 地址也会被改写成公网 IP，生成连不上的重复候选。
		return keepInterface(name) && (cfg.NAT1To1IP == "" || !strings.HasPrefix(name, "lo"))
	})
	if cfg.NAT1To1IP != "" {
		se.SetNAT1To1IPs([]string{cfg.NAT1To1IP}, webrtc.ICECandidateTypeHost)
		// 1:1 映射只覆盖这一个 IPv4 地址，保留其他地址族会生成不可达的候选。
		se.SetIPFilter(func(ip net.IP) bool { return ip.To4() != nil })
	}
	api := webrtc.NewAPI(
		webrtc.WithMediaEngine(me),
		webrtc.WithInterceptorRegistry(ir),
		webrtc.WithSettingEngine(se),
	)

	e := &engine{cfg: cfg, log: slog.Default(), onClosed: onClosed, rooms: map[string]*sroom{}}
	e.newPC = func() (pcConn, error) {
		pc, err := api.NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			return nil, err
		}
		return pionPC{pc}, nil
	}
	return e, nil
}

// opusCapability 是浏览器默认的 Opus 参数。
func opusCapability() webrtc.RTPCodecCapability {
	return webrtc.RTPCodecCapability{
		MimeType:    webrtc.MimeTypeOpus,
		ClockRate:   48000,
		Channels:    2,
		SDPFmtpLine: "minptime=10;useinbandfec=1",
	}
}

// keepInterface 排除容器与虚拟机网桥。
func keepInterface(name string) bool {
	for _, prefix := range []string{"docker", "veth", "br-", "vmnet", "vEthernet", "virbr"} {
		if strings.HasPrefix(name, prefix) {
			return false
		}
	}
	return true
}

// pionPC 让 *webrtc.PeerConnection 满足 pcConn。
type pionPC struct{ *webrtc.PeerConnection }

func (p pionPC) OnTrack(f func(trackReader)) {
	p.PeerConnection.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) { f(tr) })
}
