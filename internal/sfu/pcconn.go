package sfu

import (
	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// pcConn 是 engine 用到的 PeerConnection 能力子集，单元测试用假实现替换。
type pcConn interface {
	AddTrack(webrtc.TrackLocal) (*webrtc.RTPSender, error)
	RemoveTrack(*webrtc.RTPSender) error
	CreateOffer(*webrtc.OfferOptions) (webrtc.SessionDescription, error)
	CreateAnswer(*webrtc.AnswerOptions) (webrtc.SessionDescription, error)
	SetLocalDescription(webrtc.SessionDescription) error
	SetRemoteDescription(webrtc.SessionDescription) error
	LocalDescription() *webrtc.SessionDescription
	OnICECandidate(func(*webrtc.ICECandidate))
	OnTrack(func(trackReader))
	OnICEConnectionStateChange(func(webrtc.ICEConnectionState))
	Close() error
}

// trackReader 是转发协程需要的上行音轨能力，*webrtc.TrackRemote 满足它。
type trackReader interface {
	ReadRTP() (*rtp.Packet, interceptor.Attributes, error)
	SSRC() webrtc.SSRC
	Codec() webrtc.RTPCodecParameters
}
