// Command voicebox 运行开黑语音房服务：HTTPS 页面、WSS 信令与 SFU 音频转发。
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/crypto/acme/autocert"

	"voicebox/internal/config"
	"voicebox/internal/httpapi"
	"voicebox/internal/room"
	"voicebox/internal/sfu"
	signaling "voicebox/internal/signal"
	"voicebox/web"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)
	if err := run(log); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("exit", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// SFU 的 ICE 失败回调要回到 Hub，而 Hub 需要 Engine，所以用闭包衔接。
	var hub *signaling.Hub
	engine, err := sfu.New(sfu.Config{UDPPort: cfg.UDPPort, NAT1To1IP: cfg.NAT1To1IP}, func(roomID, peerID string) {
		hub.HandlePeerClosed(roomID, peerID)
	})
	if err != nil {
		return err
	}
	limits := signaling.Limits{
		MaxMessageBytes:  16 << 10,
		MaxRoomSize:      cfg.MaxRoomSize,
		JoinRate:         cfg.JoinRate,
		JoinTimeout:      30 * time.Second,
		HeartbeatPing:    20 * time.Second,
		HeartbeatTimeout: 60 * time.Second,
	}
	hub = signaling.NewHub(room.NewRegistry(cfg.MaxRoomSize, cfg.MaxRooms, 60*time.Second), engine, limits)

	dist, err := web.FS()
	if err != nil {
		return err
	}
	opts := httpapi.Options{Domain: cfg.Domain, TrustProxy: cfg.TrustProxy}
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           httpapi.New(hub, dist, limits, opts, log),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errs := make(chan error, 2)
	mode := cfg.ResolveTLS()
	var acme *autocert.Manager
	var httpSrv *http.Server
	switch mode {
	case config.ResolvedOff:
		log.Info("listening", "addr", cfg.Listen, "tls", "off")
		go func() { errs <- srv.ListenAndServe() }()
	case config.ResolvedCert:
		log.Info("listening", "addr", cfg.Listen, "tls", "cert")
	case config.ResolvedACME:
		acme = &autocert.Manager{
			Prompt:     autocert.AcceptTOS,
			HostPolicy: autocert.HostWhitelist(cfg.Domain),
			Cache:      autocert.DirCache(cfg.ACMECacheDir),
			Email:      cfg.ACMEEmail,
		}
		srv.TLSConfig = acme.TLSConfig()
		log.Info("listening", "addr", cfg.Listen, "http", cfg.HTTPListen, "tls", "acme")
	}
	if mode != config.ResolvedOff {
		// 80 端口负责 ACME HTTP-01 验证，其余请求跳转到 HTTPS。
		var redirect http.Handler = http.HandlerFunc(redirectHTTPS)
		if acme != nil {
			redirect = acme.HTTPHandler(redirect)
		}
		httpSrv = &http.Server{Addr: cfg.HTTPListen, Handler: redirect, ReadHeaderTimeout: 10 * time.Second}
		go func() { errs <- httpSrv.ListenAndServe() }()
		go func() { errs <- srv.ListenAndServeTLS(cfg.CertFile, cfg.KeyFile) }()
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	// 先以 1001 关闭全部 WebSocket，客户端据此自动重连。
	hub.Shutdown()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if httpSrv != nil {
		_ = httpSrv.Shutdown(shutdownCtx)
	}
	return srv.Shutdown(shutdownCtx)
}

func redirectHTTPS(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "https://"+r.Host+r.URL.RequestURI(), http.StatusFound)
}
