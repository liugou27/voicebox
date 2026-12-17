package signal

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"voicebox/internal/room"
	"voicebox/internal/sfu"
)

// Limits 是 Hub 与 WebSocket 会话使用的上限与超时。
type Limits struct {
	MaxMessageBytes  int64
	MaxRoomSize      int
	JoinRate         int           // 单 IP 每分钟入房次数
	JoinTimeout      time.Duration // 入房后完成首个 offer/answer 的期限
	HeartbeatPing    time.Duration
	HeartbeatTimeout time.Duration
}

// Session 是一条客户端连接在 Hub 眼中的样子。
type Session interface {
	Send(msg OutMessage)
	Close(code int, reason string)
	RemoteIP() string
}

type connState struct {
	session   Session
	ip        string
	room      string // 非空表示已入房
	id        string
	nick      string
	sessionID string
	ready     bool
	joinTimer *time.Timer
}

type Hub struct {
	rooms   *room.Registry
	engine  sfu.Engine
	limiter *ipLimiter
	limits  Limits
	log     *slog.Logger

	mu     sync.Mutex
	conns  map[Session]*connState
	byPeer map[string]*connState // room+"/"+id → 连接状态
}

func NewHub(rooms *room.Registry, engine sfu.Engine, limits Limits) *Hub {
	return &Hub{
		rooms:   rooms,
		engine:  engine,
		limiter: newIPLimiter(limits.JoinRate),
		limits:  limits,
		log:     slog.Default(),
		conns:   map[Session]*connState{},
		byPeer:  map[string]*connState{},
	}
}

func peerKey(roomID, id string) string { return roomID + "/" + id }

func newPeerID() string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

// HandleMessage 处理一条客户端消息；同一连接的消息由调用方串行交付。
func (h *Hub) HandleMessage(s Session, raw []byte) {
	var in InMessage
	if err := json.Unmarshal(raw, &in); err != nil {
		h.reject(s, CodeInvalidMessage, "JSON 解析失败")
		return
	}
	st := h.state(s)
	if st.room == "" && in.Type != TypeJoin {
		h.reject(s, CodeNotJoined, "请先加入房间")
		return
	}
	switch in.Type {
	case TypeJoin:
		h.join(st, &in)
	case TypeOffer:
		h.offer(st, &in)
	case TypeAnswer:
		h.answer(st, &in)
	case TypeMute:
		h.mute(st, &in)
	case TypeDeafen:
		h.deafen(st, &in)
	case TypeKick:
		h.kick(st, &in)
	case TypeChat:
		h.chat(st, &in)
	case TypePing:
		s.Send(NewPong())
	default:
		h.reject(s, CodeInvalidMessage, "未知消息类型")
	}
}

// state 返回连接状态，不存在时创建。
func (h *Hub) state(s Session) *connState {
	h.mu.Lock()
	defer h.mu.Unlock()
	st, ok := h.conns[s]
	if !ok {
		st = &connState{session: s, ip: s.RemoteIP()}
		h.conns[s] = st
	}
	return st
}

func (h *Hub) reject(s Session, code, msg string) { s.Send(NewError(code, msg)) }

func (h *Hub) join(st *connState, in *InMessage) {
	if st.room != "" {
		h.reject(st.session, CodeAlreadyJoined, "已加入房间")
		return
	}
	roomID, err := NormalizeRoom(in.Room)
	if err == nil {
		in.Nick, err = NormalizeNick(in.Nick)
	}
	if err == nil && !ValidSession(in.Session) {
		err = errors.New("session 须为 UUID")
	}
	if err != nil {
		h.reject(st.session, CodeInvalidMessage, err.Error())
		return
	}
	if !h.limiter.allow(st.ip) {
		h.log.Info("join rate limited", "ip", st.ip)
		st.session.Close(ClosePolicy, "join rate limited")
		return
	}

	id := newPeerID()
	rm, replaced, err := h.rooms.Join(roomID, in.Session, room.Participant{ID: id, Nickname: in.Nick})
	switch {
	case errors.Is(err, room.ErrRoomFull):
		h.reject(st.session, CodeRoomFull, "房间已满")
		return
	case errors.Is(err, room.ErrRoomsFull):
		h.reject(st.session, CodeRoomsFull, "服务器房间已满")
		return
	case err != nil:
		h.log.Error("room join", "err", err)
		st.session.Close(ClosePolicy, "join failed")
		return
	}
	if replaced != "" {
		// 同一 session 的新连接顶替旧连接；旧连接的状态被注销，其关闭回调随之失效。
		if old := h.lookup(roomID, replaced); old != nil {
			h.removeReplaced(old, CloseReplaced, "replaced")
		}
		h.broadcast(rm, id, NewParticipantLeft(replaced))
	}
	if err := h.engine.AddPeer(roomID, id, func(sdp string) { st.session.Send(NewOffer(sdp)) }); err != nil {
		h.log.Error("add peer", "err", err)
		_, _ = h.rooms.Leave(roomID, id)
		st.session.Close(ClosePolicy, "join failed")
		return
	}

	self, _ := rm.Get(id)
	h.mu.Lock()
	st.room, st.id, st.nick, st.sessionID = roomID, id, in.Nick, in.Session
	h.byPeer[peerKey(roomID, id)] = st
	h.mu.Unlock()
	h.log.Info("join", "room", roomID, "peer", id, "ip", st.ip)

	st.session.Send(NewJoined(toSignal(self), rm.HostID(), without(toSignals(rm.Participants()), id), h.limits.MaxRoomSize))
	if hist := rm.ChatHistory(); len(hist) > 0 {
		st.session.Send(NewChatHistory(hist))
	}
	h.broadcast(rm, id, NewParticipantJoined(toSignal(self)))
	if rm.HostID() == id {
		h.broadcast(rm, id, NewHostChanged(id))
	}

	h.mu.Lock()
	st.joinTimer = time.AfterFunc(h.limits.JoinTimeout, func() {
		if !h.isReady(st) {
			h.log.Info("join timeout", "room", roomID, "peer", id)
			st.session.Close(CloseJoinTimeout, "join timeout")
		}
	})
	h.mu.Unlock()
}

// removeReplaced 清理被同 session 顶替的旧连接：房间层已在 Join 原位替换，这里只清理媒体和旧会话。
func (h *Hub) removeReplaced(old *connState, code int, reason string) {
	h.mu.Lock()
	if old.room == "" {
		h.mu.Unlock()
		return
	}
	roomID, id := old.room, old.id
	old.room = ""
	if old.joinTimer != nil {
		old.joinTimer.Stop()
	}
	delete(h.byPeer, peerKey(roomID, id))
	h.mu.Unlock()

	_ = h.engine.RemovePeer(roomID, id)
	if code != 0 {
		old.session.Close(code, reason)
	}
}

// offer 回复客户端的发布 offer，并在首个 offer 之后把成员置为 ready。
func (h *Hub) offer(st *connState, in *InMessage) {
	if in.SDP == "" {
		h.reject(st.session, CodeInvalidMessage, "sdp 不能为空")
		return
	}
	answer, err := h.engine.HandleOffer(st.room, st.id, in.SDP)
	if err != nil {
		h.negotiationError(st, err)
		return
	}
	if answer == "" {
		// 服务器 offer 在途：客户端是 polite peer，会回滚并在应答后重发。
		return
	}
	st.session.Send(NewAnswer(answer))
	if h.isReady(st) {
		return
	}
	if err := h.engine.MarkReadyAndSubscribe(st.room, st.id); err != nil {
		h.negotiationError(st, err)
		return
	}
	h.setReady(st, true)
}

func (h *Hub) answer(st *connState, in *InMessage) {
	if in.SDP == "" {
		h.reject(st.session, CodeInvalidMessage, "sdp 不能为空")
		return
	}
	if err := h.engine.HandleAnswer(st.room, st.id, in.SDP); err != nil {
		h.negotiationError(st, err)
	}
}

// negotiationError 把协商错误映射为 error 消息或连接关闭。
func (h *Hub) negotiationError(st *connState, err error) {
	if errors.Is(err, sfu.ErrInvalidState) {
		h.reject(st.session, CodeInvalidState, "协商状态不允许该消息")
		return
	}
	h.log.Error("negotiation", "room", st.room, "peer", st.id, "err", err)
	h.remove(st, CloseMediaFailed, "negotiation failed")
}

// mute 处理 mute：省略 id 表示自己，带 id 为房主静音他人。
func (h *Hub) mute(st *connState, in *InMessage) {
	if in.On == nil {
		h.reject(st.session, CodeInvalidMessage, "mute 需要 on")
		return
	}
	target := st.id
	if in.ID != "" {
		if !h.requireHost(st, in.ID) {
			return
		}
		target = in.ID
	}
	rm, err := h.rooms.SetMuted(st.room, target, *in.On)
	if err != nil {
		h.reject(st.session, CodeNoSuchParticipant, "成员不存在")
		return
	}
	if err := h.engine.SetMuted(st.room, target, *in.On); err != nil {
		h.log.Error("set muted", "room", st.room, "peer", target, "err", err)
	}
	h.publish(rm, target)
}

func (h *Hub) deafen(st *connState, in *InMessage) {
	if in.On == nil {
		h.reject(st.session, CodeInvalidMessage, "deafen 需要 on")
		return
	}
	rm, err := h.rooms.SetDeafened(st.room, st.id, *in.On)
	if err != nil {
		h.reject(st.session, CodeNoSuchParticipant, "成员不存在")
		return
	}
	if err := h.engine.SetDeafened(st.room, st.id, *in.On); err != nil {
		h.log.Error("set deafened", "room", st.room, "peer", st.id, "err", err)
	}
	if *in.On {
		if err := h.engine.SetMuted(st.room, st.id, true); err != nil {
			h.log.Error("set muted on deafen", "room", st.room, "peer", st.id, "err", err)
		}
	}
	h.publish(rm, st.id)
}

func (h *Hub) kick(st *connState, in *InMessage) {
	if !h.requireHost(st, in.ID) {
		return
	}
	target := h.lookup(st.room, in.ID)
	target.session.Send(NewKicked("kicked-by-host"))
	h.remove(target, CloseKicked, "kicked by host")
}

func (h *Hub) chat(st *connState, in *InMessage) {
	text, err := NormalizeChat(in.Text)
	if err != nil {
		h.reject(st.session, CodeInvalidMessage, err.Error())
		return
	}
	entry := room.ChatEntry{
		ID:         newPeerID(),
		SenderID:   st.id,
		SenderNick: st.nick,
		Text:       text,
		TS:         time.Now().UnixMilli(),
	}
	rm, err := h.rooms.AppendChat(st.room, entry)
	if err != nil {
		h.reject(st.session, CodeNoSuchParticipant, "成员不存在")
		return
	}
	h.broadcast(rm, "", NewChat(entry))
}

// requireHost 校验当前连接是房主且目标成员在房间里；不满足时已发送 error 并返回 false。
func (h *Hub) requireHost(st *connState, target string) bool {
	host, ok := h.rooms.HostID(st.room)
	if !ok || host != st.id {
		h.reject(st.session, CodeNotHost, "只有房主可以操作")
		return false
	}
	if !ValidID(target) {
		h.reject(st.session, CodeInvalidMessage, "id 格式无效")
		return false
	}
	if h.lookup(st.room, target) == nil {
		h.reject(st.session, CodeNoSuchParticipant, "成员不存在")
		return false
	}
	return true
}

// publish 向全体成员同步某成员的最新状态。
func (h *Hub) publish(rm *room.Room, id string) {
	if p, ok := rm.Get(id); ok {
		h.broadcast(rm, "", NewParticipantUpdate(toSignal(p)))
	}
}

func (h *Hub) lookup(roomID, id string) *connState {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.byPeer[peerKey(roomID, id)]
}

// broadcast 向房间内除 except 以外的成员发送消息。
func (h *Hub) broadcast(rm *room.Room, except string, msg OutMessage) {
	for _, p := range rm.Participants() {
		if p.ID == except {
			continue
		}
		if st := h.lookup(rm.ID, p.ID); st != nil {
			st.session.Send(msg)
		}
	}
}

func (h *Hub) isReady(st *connState) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return st.ready
}

func (h *Hub) setReady(st *connState, ready bool) {
	h.mu.Lock()
	st.ready = ready
	if ready && st.joinTimer != nil {
		st.joinTimer.Stop()
	}
	h.mu.Unlock()
}

// remove 让成员离房并以 code 关闭连接；重复调用、成员未入房或 st 为 nil 时不做任何事。
// code 为 0 表示连接已经断开，只做清理。
func (h *Hub) remove(st *connState, code int, reason string) {
	if st == nil {
		return
	}
	h.mu.Lock()
	if st.room == "" {
		h.mu.Unlock()
		return
	}
	roomID, id := st.room, st.id
	st.room = ""
	if st.joinTimer != nil {
		st.joinTimer.Stop()
	}
	delete(h.byPeer, peerKey(roomID, id))
	h.mu.Unlock()

	hostBefore, _ := h.rooms.HostID(roomID)
	rm, err := h.rooms.Leave(roomID, id)
	_ = h.engine.RemovePeer(roomID, id)
	if err == nil {
		h.broadcast(rm, id, NewParticipantLeft(id))
		if after := rm.HostID(); after != "" && after != hostBefore {
			h.broadcast(rm, "", NewHostChanged(after))
		}
	}
	h.log.Info("leave", "room", roomID, "peer", id, "code", code, "reason", reason)
	if code != 0 {
		st.session.Close(code, reason)
	}
}

// HandleClosed 在连接关闭后调用；已被顶替的旧连接查不到状态，直接忽略。
func (h *Hub) HandleClosed(s Session) {
	h.mu.Lock()
	st := h.conns[s]
	delete(h.conns, s)
	h.mu.Unlock()
	h.remove(st, 0, "closed")
}

// HandlePeerClosed 由 SFU 在 ICE 失败或协商超时时调用。
func (h *Hub) HandlePeerClosed(roomID, peerID string) {
	if st := h.lookup(roomID, peerID); st != nil {
		h.remove(st, CloseMediaFailed, "media failed")
	}
}

// Shutdown 以 1001 关闭全部连接。
func (h *Hub) Shutdown() {
	h.mu.Lock()
	all := slices.Collect(maps.Values(h.conns))
	h.mu.Unlock()
	for _, st := range all {
		h.mu.Lock()
		joined := st.room != ""
		h.mu.Unlock()
		if joined {
			h.remove(st, CloseGoingAway, "server shutdown")
		} else {
			st.session.Close(CloseGoingAway, "server shutdown")
		}
	}
}

func toSignal(p room.Participant) Participant {
	return Participant{ID: p.ID, Nick: p.Nickname, Muted: p.Muted, Deafened: p.Deafened}
}

func toSignals(ps []room.Participant) []Participant {
	out := make([]Participant, 0, len(ps))
	for _, p := range ps {
		out = append(out, toSignal(p))
	}
	return out
}

func without(ps []Participant, id string) []Participant {
	return slices.DeleteFunc(ps, func(p Participant) bool { return p.ID == id })
}
