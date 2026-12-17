// Package signal 定义信令消息，并由 Hub 把 WebSocket 消息转成房间与 SFU 操作。
package signal

import "voicebox/internal/room"

// 客户端 → 服务端与服务端 → 客户端的消息类型。
const (
	TypeJoin              = "join"
	TypeOffer             = "offer"
	TypeAnswer            = "answer"
	TypeMute              = "mute"
	TypeDeafen            = "deafen"
	TypeKick              = "kick"
	TypeChat              = "chat"
	TypePing              = "ping"
	TypeJoined            = "joined"
	TypeParticipantJoined = "participant-joined"
	TypeParticipantLeft   = "participant-left"
	TypeParticipantUpdate = "participant-update"
	TypeHostChanged       = "host-changed"
	TypeChatHistory       = "chat-history"
	TypeKicked            = "kicked"
	TypeError             = "error"
	TypePong              = "pong"
)

// error 消息的 code。
const (
	CodeInvalidMessage    = "invalid-message"
	CodeNotJoined         = "not-joined"
	CodeAlreadyJoined     = "already-joined"
	CodeRoomFull          = "room-full"
	CodeRoomsFull         = "rooms-full"
	CodeNotHost           = "not-host"
	CodeNoSuchParticipant = "no-such-participant"
	CodeInvalidState      = "invalid-state"
)

// WebSocket 关闭码。
const (
	CloseGoingAway   = 1001
	ClosePolicy      = 1008
	CloseMediaFailed = 4000
	CloseKicked      = 4003
	CloseJoinTimeout = 4008
	CloseReplaced    = 4009
)

type Participant struct {
	ID       string `json:"id"`
	Nick     string `json:"nick"`
	Muted    bool   `json:"muted"`
	Deafened bool   `json:"deafened"`
}

// ICEServer 的 URL 列表在 v1 为空，留作日后下发 STUN 与 TURN。
type ICEServer struct {
	URLs []string `json:"urls"`
}

// InMessage 是客户端发来的扁平 JSON 对象，按 Type 取用字段。
type InMessage struct {
	Type    string `json:"type"`
	Room    string `json:"room"`
	Nick    string `json:"nick"`
	Session string `json:"session"`
	SDP     string `json:"sdp"`
	On      *bool  `json:"on"`
	ID      string `json:"id"`
	Text    string `json:"text"`
}

// OutMessage 由全部服务端消息类型实现。
type OutMessage interface{ outMessage() }

type Joined struct {
	Type            string        `json:"type"`
	Self            Participant   `json:"self"`
	Host            string        `json:"host"`
	Participants    []Participant `json:"participants"`
	ICEServers      []ICEServer   `json:"iceServers"`
	MaxParticipants int           `json:"maxParticipants"`
}

type ParticipantJoined struct {
	Type        string      `json:"type"`
	Participant Participant `json:"participant"`
}

type ParticipantLeft struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type ParticipantUpdate struct {
	Type     string `json:"type"`
	ID       string `json:"id"`
	Muted    bool   `json:"muted"`
	Deafened bool   `json:"deafened"`
}

type HostChanged struct {
	Type string `json:"type"`
	Host string `json:"host"`
}

type Chat struct {
	Type       string `json:"type"`
	ID         string `json:"id"`
	SenderID   string `json:"senderId"`
	SenderNick string `json:"senderNick"`
	Text       string `json:"text"`
	TS         int64  `json:"ts"`
}

type ChatHistory struct {
	Type     string           `json:"type"`
	Messages []room.ChatEntry `json:"messages"`
}

// SDP 用于 offer 与 answer 两种消息。
type SDP struct {
	Type string `json:"type"`
	SDP  string `json:"sdp"`
}

type Kicked struct {
	Type   string `json:"type"`
	Reason string `json:"reason"`
}

type Error struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Pong struct {
	Type string `json:"type"`
}

func (Joined) outMessage()            {}
func (ParticipantJoined) outMessage() {}
func (ParticipantLeft) outMessage()   {}
func (ParticipantUpdate) outMessage() {}
func (HostChanged) outMessage()       {}
func (Chat) outMessage()              {}
func (ChatHistory) outMessage()       {}
func (SDP) outMessage()               {}
func (Kicked) outMessage()            {}
func (Error) outMessage()             {}
func (Pong) outMessage()              {}

func NewJoined(self Participant, host string, others []Participant, max int) *Joined {
	if others == nil {
		others = []Participant{}
	}
	return &Joined{TypeJoined, self, host, others, []ICEServer{}, max}
}

func NewParticipantJoined(p Participant) *ParticipantJoined {
	return &ParticipantJoined{TypeParticipantJoined, p}
}

func NewParticipantLeft(id string) *ParticipantLeft { return &ParticipantLeft{TypeParticipantLeft, id} }

func NewParticipantUpdate(p Participant) *ParticipantUpdate {
	return &ParticipantUpdate{TypeParticipantUpdate, p.ID, p.Muted, p.Deafened}
}

func NewHostChanged(host string) *HostChanged { return &HostChanged{TypeHostChanged, host} }

func NewChat(entry room.ChatEntry) *Chat {
	return &Chat{
		Type:       TypeChat,
		ID:         entry.ID,
		SenderID:   entry.SenderID,
		SenderNick: entry.SenderNick,
		Text:       entry.Text,
		TS:         entry.TS,
	}
}

func NewChatHistory(msgs []room.ChatEntry) *ChatHistory {
	return &ChatHistory{Type: TypeChatHistory, Messages: msgs}
}

func NewOffer(sdp string) *SDP { return &SDP{TypeOffer, sdp} }

func NewAnswer(sdp string) *SDP { return &SDP{TypeAnswer, sdp} }

func NewKicked(reason string) *Kicked { return &Kicked{TypeKicked, reason} }

func NewError(code, msg string) *Error { return &Error{TypeError, code, msg} }

func NewPong() *Pong { return &Pong{TypePong} }
