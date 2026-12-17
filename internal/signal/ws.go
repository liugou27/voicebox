package signal

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type closeReq struct {
	code   int
	reason string
}

// WSHandler 升级 WebSocket 并把连接接入 Hub。clientIP 提取限流用的客户端地址；
// checkOrigin 用于只放行指定来源。
func WSHandler(hub *Hub, limits Limits, clientIP func(*http.Request) string, checkOrigin func(*http.Request) bool, log *slog.Logger) http.Handler {
	up := websocket.Upgrader{CheckOrigin: checkOrigin}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		conn.SetReadLimit(limits.MaxMessageBytes)
		s := &wsSession{
			conn:        conn,
			ip:          clientIP(r),
			send:        make(chan []byte, 64),
			done:        make(chan struct{}),
			closeCh:     make(chan closeReq, 1),
			pingEvery:   limits.HeartbeatPing,
			readTimeout: limits.HeartbeatTimeout,
			log:         log,
		}
		go s.writeLoop()
		s.readLoop(hub)
	})
}

// wsSession 用 gorilla/websocket 实现 Session。
type wsSession struct {
	conn        *websocket.Conn
	ip          string
	send        chan []byte
	done        chan struct{}
	closeCh     chan closeReq
	once        sync.Once
	pingEvery   time.Duration
	readTimeout time.Duration
	log         *slog.Logger
}

func (s *wsSession) RemoteIP() string { return s.ip }

func (s *wsSession) Send(msg OutMessage) {
	b, err := json.Marshal(msg)
	if err != nil {
		return
	}
	select {
	case <-s.done:
		return
	default:
	}
	select {
	case s.send <- b:
	case <-s.done:
	default:
		// 客户端读取过慢导致积压：断开后由客户端重连恢复。
		s.Close(ClosePolicy, "slow consumer")
	}
}

// Close 通知 writeLoop 先排空已入队消息再发送关闭帧并断开连接；code 为 0 表示连接已断，立即清理。
func (s *wsSession) Close(code int, reason string) {
	s.once.Do(func() {
		close(s.done)
		if code == 0 {
			_ = s.conn.Close()
			return
		}
		select {
		case s.closeCh <- closeReq{code: code, reason: reason}:
		default:
		}
	})
}

// readLoop 串行地把消息交给 Hub。浏览器在后台会节流 JS 定时器，
// 所以读超时依赖协议层 Pong 续期，而不是客户端的 ping 消息。
func (s *wsSession) readLoop(hub *Hub) {
	defer hub.HandleClosed(s)
	s.extendDeadline()
	s.conn.SetPongHandler(func(string) error { return s.conn.SetReadDeadline(time.Now().Add(s.readTimeout)) })
	for {
		_, msg, err := s.conn.ReadMessage()
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				s.Close(CloseGoingAway, "heartbeat timeout")
			}
			return
		}
		s.extendDeadline()
		hub.HandleMessage(s, msg)
	}
}

func (s *wsSession) extendDeadline() {
	_ = s.conn.SetReadDeadline(time.Now().Add(s.readTimeout))
}

func (s *wsSession) writeLoop() {
	ticker := time.NewTicker(s.pingEvery)
	defer ticker.Stop()
	defer func() { _ = s.conn.Close() }()
	for {
		select {
		case req := <-s.closeCh:
			s.drainSend()
			_ = s.conn.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(req.code, req.reason), time.Now().Add(5*time.Second))
			return
		case <-ticker.C:
			if err := s.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(10*time.Second)); err != nil {
				s.Close(0, "")
				return
			}
		case msg := <-s.send:
			_ = s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := s.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				s.Close(0, "")
				return
			}
		}
	}
}

func (s *wsSession) drainSend() {
	for {
		select {
		case msg := <-s.send:
			_ = s.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
			if err := s.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		default:
			return
		}
	}
}
