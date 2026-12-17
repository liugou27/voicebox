package signal

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"voicebox/internal/room"
)

func startWS(t *testing.T, limits Limits) string {
	t.Helper()
	h := NewHub(room.NewRegistry(8, 10, time.Minute), newFakeEngine(), limits)
	srv := httptest.NewServer(WSHandler(h, limits,
		func(*http.Request) string { return "127.0.0.1" },
		func(*http.Request) bool { return true },
		slog.Default()))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func dial(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func sendWS(t *testing.T, c *websocket.Conn, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.WriteMessage(websocket.TextMessage, b); err != nil {
		t.Fatal(err)
	}
}

func readWS(t *testing.T, c *websocket.Conn) map[string]any {
	t.Helper()
	_, b, err := c.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func wsLimits() Limits {
	return Limits{
		MaxMessageBytes:  16 << 10,
		MaxRoomSize:      8,
		JoinRate:         100,
		JoinTimeout:      time.Minute,
		HeartbeatPing:    20 * time.Second,
		HeartbeatTimeout: 60 * time.Second,
	}
}

func TestWSJoinRoundTrip(t *testing.T) {
	url := startWS(t, wsLimits())
	c := dial(t, url)

	sendWS(t, c, map[string]any{"type": "join", "room": roomA, "nick": "甲", "session": sessA})
	if m := readWS(t, c); m["type"] != TypeJoined {
		t.Fatalf("message = %v", m)
	} else if servers, ok := m["iceServers"].([]any); !ok || len(servers) != 0 {
		t.Fatalf("iceServers = %v, want []", m["iceServers"])
	}

	sendWS(t, c, map[string]any{"type": "ping"})
	if m := readWS(t, c); m["type"] != TypePong {
		t.Fatalf("message = %v, want pong", m)
	}
}

func TestWSTakeoverClosesOldConnection(t *testing.T) {
	url := startWS(t, wsLimits())
	old := dial(t, url)
	sendWS(t, old, map[string]any{"type": "join", "room": roomA, "nick": "甲", "session": sessA})
	readWS(t, old)

	fresh := dial(t, url)
	sendWS(t, fresh, map[string]any{"type": "join", "room": roomA, "nick": "甲", "session": sessA})
	readWS(t, fresh)

	_ = old.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, _, err := old.ReadMessage()
	ce, ok := err.(*websocket.CloseError)
	if !ok || ce.Code != CloseReplaced {
		t.Fatalf("old connection error = %v, want close %d", err, CloseReplaced)
	}
}

func TestWSHeartbeatPing(t *testing.T) {
	limits := wsLimits()
	limits.HeartbeatPing = 20 * time.Millisecond
	limits.HeartbeatTimeout = 200 * time.Millisecond
	c := dial(t, startWS(t, limits))

	pings := make(chan struct{}, 1)
	// 不回应 Pong，验证服务器依赖协议层保活而不是客户端消息。
	c.SetPingHandler(func(string) error {
		select {
		case pings <- struct{}{}:
		default:
		}
		return nil
	})
	// 控制帧只在读取时被处理，所以保持读取直到服务器因读超时断开。
	go func() {
		for {
			if _, _, err := c.ReadMessage(); err != nil {
				return
			}
		}
	}()
	select {
	case <-pings:
	case <-time.After(2 * time.Second):
		t.Fatal("no heartbeat ping received")
	}
}

func TestWSKickFlushesKickedMessageBeforeClose(t *testing.T) {
	url := startWS(t, wsLimits())
	host := dial(t, url)
	sendWS(t, host, map[string]any{"type": "join", "room": roomA, "nick": "甲", "session": sessA})
	readWS(t, host)

	guest := dial(t, url)
	sendWS(t, guest, map[string]any{"type": "join", "room": roomA, "nick": "乙", "session": sessB})
	guestID := readWS(t, guest)["self"].(map[string]any)["id"].(string)
	readWS(t, host) // participant-joined

	sendWS(t, host, map[string]any{"type": "kick", "id": guestID})
	if m := readWS(t, guest); m["type"] != TypeKicked {
		t.Fatalf("first message on guest = %v, want kicked", m)
	}
	_, _, err := guest.ReadMessage()
	ce, ok := err.(*websocket.CloseError)
	if !ok || ce.Code != CloseKicked {
		t.Fatalf("close err = %v, want %d", err, CloseKicked)
	}
}
