// Package httpapi 提供纯后端 REST 接口、健康检查、CORS 中间件与 WebSocket 信令入口。
package httpapi

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"

	"voicebox/internal/room"
	"voicebox/internal/signal"
)

// Options 是部署环境相关的 HTTP 选项。
type Options struct {
	Domain      string   // 非空时作为默认允许的 https://<Domain> 来源
	CORSOrigins []string // 非空时显式允许这些跨域前端 Origin
	TrustProxy  bool     // 位于可信反向代理之后时，客户端地址取 X-Forwarded-For 的第一项
}

type roomSummaryResponse struct {
	Room             string `json:"room"`
	Exists           bool   `json:"exists"`
	ParticipantCount int    `json:"participantCount"`
	MaxRoomSize      int    `json:"maxRoomSize"`
	Full             bool   `json:"full"`
}

func New(hub *signal.Hub, rooms *room.Registry, limits signal.Limits, opts Options, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/rooms/{code}", func(w http.ResponseWriter, r *http.Request) {
		code, err := signal.NormalizeRoom(r.PathValue("code"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error":   "invalid-room",
				"message": err.Error(),
			})
			return
		}
		count, max, exists := rooms.Summary(code)
		writeJSON(w, http.StatusOK, roomSummaryResponse{
			Room:             code,
			Exists:           exists,
			ParticipantCount: count,
			MaxRoomSize:      max,
			Full:             count >= max,
		})
	})
	mux.Handle("GET /ws", signal.WSHandler(hub, limits, clientIP(opts.TrustProxy), checkOrigin(opts), log))
	return withCORS(mux, opts)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func withCORS(next http.Handler, opts Options) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" {
			if len(opts.CORSOrigins) == 0 && opts.Domain == "" {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			} else if isAllowedOrigin(origin, opts) {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func clientIP(trustProxy bool) func(*http.Request) string {
	return func(r *http.Request) string {
		if trustProxy {
			if v := r.Header.Get("X-Forwarded-For"); v != "" {
				return strings.TrimSpace(strings.Split(v, ",")[0])
			}
		}
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			return r.RemoteAddr
		}
		return host
	}
}

func isAllowedOrigin(origin string, opts Options) bool {
	if len(opts.CORSOrigins) > 0 {
		return slices.Contains(opts.CORSOrigins, origin)
	}
	if opts.Domain == "" {
		return true
	}
	return origin == "https://"+opts.Domain
}

func checkOrigin(opts Options) func(*http.Request) bool {
	return func(r *http.Request) bool {
		return isAllowedOrigin(r.Header.Get("Origin"), opts)
	}
}
