// Package config 从环境变量读取运行配置。
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// TLSMode 是 VOICEBOX_TLS 的取值。
type TLSMode string

const (
	TLSAuto TLSMode = "auto"
	TLSCert TLSMode = "cert"
	TLSACME TLSMode = "acme"
	TLSOff  TLSMode = "off"
)

// ResolvedTLS 是 ResolveTLS 的判定结果。
type ResolvedTLS string

const (
	ResolvedOff  ResolvedTLS = "off"
	ResolvedCert ResolvedTLS = "cert"
	ResolvedACME ResolvedTLS = "acme"
)

type Config struct {
	Domain       string
	CORSOrigins  []string
	TLS          TLSMode
	ACMEEmail    string
	ACMECacheDir string
	Listen       string
	HTTPListen   string
	CertFile     string
	KeyFile      string
	UDPPort      int
	NAT1To1IP    string
	MaxRoomSize  int
	MaxRooms     int
	JoinRate     int
	TrustProxy   bool
}

func Load() (Config, error) {
	c := Config{
		Domain:       strings.TrimSpace(os.Getenv("VOICEBOX_DOMAIN")),
		CORSOrigins:  splitCSV(os.Getenv("VOICEBOX_CORS_ORIGINS")),
		TLS:          TLSMode(env("VOICEBOX_TLS", string(TLSAuto))),
		ACMEEmail:    strings.TrimSpace(os.Getenv("VOICEBOX_ACME_EMAIL")),
		ACMECacheDir: env("VOICEBOX_ACME_CACHE_DIR", "/var/lib/voicebox/certs"),
		Listen:       env("VOICEBOX_LISTEN", ":443"),
		HTTPListen:   env("VOICEBOX_HTTP_LISTEN", ":80"),
		CertFile:     strings.TrimSpace(os.Getenv("VOICEBOX_CERT_FILE")),
		KeyFile:      strings.TrimSpace(os.Getenv("VOICEBOX_KEY_FILE")),
		NAT1To1IP:    strings.TrimSpace(os.Getenv("VOICEBOX_NAT_1TO1_IP")),
		TrustProxy:   strings.EqualFold(strings.TrimSpace(os.Getenv("VOICEBOX_TRUST_PROXY")), "true"),
	}
	for _, f := range []struct {
		key string
		def int
		dst *int
	}{
		{"VOICEBOX_UDP_PORT", 8443, &c.UDPPort},
		{"VOICEBOX_MAX_ROOM_SIZE", 8, &c.MaxRoomSize},
		{"VOICEBOX_MAX_ROOMS", 100, &c.MaxRooms},
		{"VOICEBOX_JOIN_RATE", 10, &c.JoinRate},
	} {
		v, err := envInt(f.key, f.def)
		if err != nil {
			return c, err
		}
		*f.dst = v
	}
	return c, c.Validate()
}

func (c Config) Validate() error {
	switch c.TLS {
	case TLSAuto, TLSOff:
	case TLSCert:
		if c.CertFile == "" || c.KeyFile == "" {
			return errors.New("VOICEBOX_TLS=cert 需要 VOICEBOX_CERT_FILE 与 VOICEBOX_KEY_FILE")
		}
	case TLSACME:
		if c.Domain == "" {
			return errors.New("VOICEBOX_TLS=acme 需要 VOICEBOX_DOMAIN")
		}
	default:
		return fmt.Errorf("VOICEBOX_TLS 取值无效: %q", c.TLS)
	}
	if c.UDPPort < 0 || c.UDPPort > 65535 {
		return errors.New("VOICEBOX_UDP_PORT 须在 0–65535")
	}
	if c.MaxRoomSize < 1 || c.MaxRooms < 1 || c.JoinRate < 1 {
		return errors.New("VOICEBOX_MAX_ROOM_SIZE、VOICEBOX_MAX_ROOMS、VOICEBOX_JOIN_RATE 须大于 0")
	}
	return nil
}

// ResolveTLS 按设计文档第 6 节的优先级判定 TLS 模式。
func (c Config) ResolveTLS() ResolvedTLS {
	switch c.TLS {
	case TLSOff:
		return ResolvedOff
	case TLSCert:
		return ResolvedCert
	case TLSACME:
		return ResolvedACME
	}
	if c.CertFile != "" && c.KeyFile != "" {
		return ResolvedCert
	}
	if c.Domain != "" {
		return ResolvedACME
	}
	return ResolvedOff
}

func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) (int, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s 须为整数: %q", key, v)
	}
	return n, nil
}
