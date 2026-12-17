// Package httpapi 提供静态页面、健康检查与 WebSocket 入口。
package httpapi

import (
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path"
	"strings"

	"voicebox/internal/signal"
)

// Options 是部署环境相关的 HTTP 选项。
type Options struct {
	Domain     string // 非空时 WebSocket 只接受来自 https://<Domain> 的请求
	TrustProxy bool   // 位于可信反向代理之后时，客户端地址取 X-Forwarded-For 的第一项
}

func New(hub *signal.Hub, static fs.FS, limits signal.Limits, opts Options, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.Handle("GET /ws", signal.WSHandler(hub, limits, clientIP(opts.TrustProxy), checkOrigin(opts.Domain), log))
	mux.Handle("GET /", staticHandler(static))
	return mux
}

// staticHandler 提供前端文件；前端按路径区分首页与邀请页，未命中的路径或目录回退到入口文件。
func staticHandler(static fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if info, err := fs.Stat(static, name); err != nil || info.IsDir() {
			name = "index.html"
		}
		if name == "index.html" {
			w.Header().Set("Cache-Control", "no-cache")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.ServeFileFS(w, r, static, name)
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

func checkOrigin(domain string) func(*http.Request) bool {
	if domain == "" {
		return func(*http.Request) bool { return true }
	}
	allowed := "https://" + domain
	return func(r *http.Request) bool { return r.Header.Get("Origin") == allowed }
}
