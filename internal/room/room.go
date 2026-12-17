// Package room 维护房间、成员与瞬时聊天记录的纯逻辑状态。
package room

import (
	"cmp"
	"errors"
	"slices"
	"sync"
	"time"
)

const maxChatHistory = 50

type Participant struct {
	ID, Nickname    string
	Muted, Deafened bool
}

// ChatEntry 表示一条保存在房间内存中的文字消息。
type ChatEntry struct {
	ID         string `json:"id"`
	SenderID   string `json:"senderId"`
	SenderNick string `json:"senderNick"`
	Text       string `json:"text"`
	TS         int64  `json:"ts"`
}

var (
	ErrRoomFull     = errors.New("room full")
	ErrRoomsFull    = errors.New("rooms full")
	ErrRoomNotFound = errors.New("room not found")
	ErrNotFound     = errors.New("participant not found")
)

type member struct {
	Participant
	sessionID string
	order     uint64
}

// departed 记录刚离开的 session 的顺位，供 60 s 内重新加入时沿用。
type departed struct {
	order uint64
	at    time.Time
}

type Room struct {
	ID string

	mu      sync.Mutex
	next    uint64
	members map[string]*member
	bySess  map[string]*member
	recent  map[string]departed
	chats   []ChatEntry
}

type Registry struct {
	maxRoomSize int
	maxRooms    int
	rejoin      time.Duration
	now         func() time.Time

	mu    sync.Mutex
	rooms map[string]*Room
}

func NewRegistry(maxRoomSize, maxRooms int, rejoinWindow time.Duration) *Registry {
	return &Registry{
		maxRoomSize: maxRoomSize,
		maxRooms:    maxRooms,
		rejoin:      rejoinWindow,
		now:         time.Now,
		rooms:       map[string]*Room{},
	}
}

// Summary 返回房间当前在线人数、上限及是否存在，供进房前预览使用。
func (r *Registry) Summary(roomID string) (count, max int, exists bool) {
	r.mu.Lock()
	rm, ok := r.rooms[roomID]
	r.mu.Unlock()
	if !ok {
		return 0, r.maxRoomSize, false
	}
	rm.mu.Lock()
	n := len(rm.members)
	rm.mu.Unlock()
	return n, r.maxRoomSize, true
}

// Join 在房间不存在时创建房间。同一 sessionID 的成员仍在房间内时以新成员替换旧成员；
// 离开未满 rejoinWindow 时沿用原加入顺位，两种情况下原为房主即保留房主身份。
func (r *Registry) Join(roomID, sessionID string, p Participant) (rm *Room, replacedID string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	rm, ok := r.rooms[roomID]
	if !ok {
		if len(r.rooms) >= r.maxRooms {
			return nil, "", ErrRoomsFull
		}
		rm = &Room{
			ID:      roomID,
			members: map[string]*member{},
			bySess:  map[string]*member{},
			recent:  map[string]departed{},
		}
		r.rooms[roomID] = rm
	}

	rm.mu.Lock()
	defer rm.mu.Unlock()

	old := rm.bySess[sessionID]
	if old == nil && len(rm.members) >= r.maxRoomSize {
		return nil, "", ErrRoomFull
	}
	now := r.now()
	m := &member{Participant: p, sessionID: sessionID}
	switch d, recent := rm.recent[sessionID]; {
	case old != nil:
		m.order = old.order
		replacedID = old.ID
	case recent && now.Sub(d.at) <= r.rejoin:
		m.order = d.order
	default:
		rm.next++
		m.order = rm.next
	}
	delete(rm.members, replacedID)
	delete(rm.bySess, sessionID)
	for sid, d := range rm.recent {
		if now.Sub(d.at) > r.rejoin {
			delete(rm.recent, sid)
		}
	}
	delete(rm.recent, sessionID)
	rm.members[m.ID] = m
	rm.bySess[sessionID] = m
	return rm, replacedID, nil
}

func (r *Registry) Leave(roomID, id string) (*Room, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rm, ok := r.rooms[roomID]
	if !ok {
		return nil, ErrRoomNotFound
	}

	rm.mu.Lock()
	defer rm.mu.Unlock()
	m, ok := rm.members[id]
	if !ok {
		return nil, ErrNotFound
	}
	delete(rm.members, id)
	delete(rm.bySess, m.sessionID)
	rm.recent[m.sessionID] = departed{m.order, r.now()}
	if len(rm.members) == 0 {
		delete(r.rooms, roomID)
	}
	return rm, nil
}

func (r *Registry) SetMuted(roomID, id string, muted bool) (*Room, error) {
	return r.update(roomID, id, func(m *member) { m.Muted = muted })
}

// SetDeafened 原子地更新拒听状态：开启拒听时同时闭麦，关闭拒听时保持麦克风状态。
func (r *Registry) SetDeafened(roomID, id string, deafened bool) (*Room, error) {
	return r.update(roomID, id, func(m *member) {
		m.Deafened = deafened
		if deafened {
			m.Muted = true
		}
	})
}

// AppendChat 记录一条房间聊天消息，最多保留最近 maxChatHistory 条。
func (r *Registry) AppendChat(roomID string, entry ChatEntry) (*Room, error) {
	r.mu.Lock()
	rm, ok := r.rooms[roomID]
	r.mu.Unlock()
	if !ok {
		return nil, ErrRoomNotFound
	}

	rm.mu.Lock()
	defer rm.mu.Unlock()
	if _, ok := rm.members[entry.SenderID]; !ok {
		return nil, ErrNotFound
	}
	rm.chats = append(rm.chats, entry)
	if len(rm.chats) > maxChatHistory {
		rm.chats = append([]ChatEntry(nil), rm.chats[len(rm.chats)-maxChatHistory:]...)
	}
	return rm, nil
}

func (r *Registry) update(roomID, id string, fn func(*member)) (*Room, error) {
	r.mu.Lock()
	rm, ok := r.rooms[roomID]
	r.mu.Unlock()
	if !ok {
		return nil, ErrRoomNotFound
	}

	rm.mu.Lock()
	defer rm.mu.Unlock()
	m, ok := rm.members[id]
	if !ok {
		return nil, ErrNotFound
	}
	fn(m)
	return rm, nil
}

// HostID 返回房主的成员 id；房间不存在时 ok 为 false。
func (r *Registry) HostID(roomID string) (string, bool) {
	r.mu.Lock()
	rm, ok := r.rooms[roomID]
	r.mu.Unlock()
	if !ok {
		return "", false
	}
	return rm.HostID(), true
}

func (rm *Room) HostID() string {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	var best *member
	for _, m := range rm.members {
		if best == nil || m.order < best.order {
			best = m
		}
	}
	if best == nil {
		return ""
	}
	return best.ID
}

func (rm *Room) Participants() []Participant {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	ms := make([]*member, 0, len(rm.members))
	for _, m := range rm.members {
		ms = append(ms, m)
	}
	slices.SortFunc(ms, func(a, b *member) int { return cmp.Compare(a.order, b.order) })
	ps := make([]Participant, 0, len(ms))
	for _, m := range ms {
		ps = append(ps, m.Participant)
	}
	return ps
}

func (rm *Room) Get(id string) (Participant, bool) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	m, ok := rm.members[id]
	if !ok {
		return Participant{}, false
	}
	return m.Participant, true
}

func (rm *Room) ChatHistory() []ChatEntry {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	if len(rm.chats) == 0 {
		return nil
	}
	out := make([]ChatEntry, len(rm.chats))
	copy(out, rm.chats)
	return out
}
