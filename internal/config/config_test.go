package config

import (
	"slices"
	"testing"
)

func TestResolveTLS(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
		want ResolvedTLS
	}{
		{"off wins", Config{TLS: TLSOff, Domain: "a.com", CertFile: "c", KeyFile: "k"}, ResolvedOff},
		{"cert", Config{TLS: TLSCert, CertFile: "c", KeyFile: "k"}, ResolvedCert},
		{"acme", Config{TLS: TLSACME, Domain: "a.com"}, ResolvedACME},
		{"auto prefers cert", Config{TLS: TLSAuto, Domain: "a.com", CertFile: "c", KeyFile: "k"}, ResolvedCert},
		{"auto falls to acme", Config{TLS: TLSAuto, Domain: "a.com"}, ResolvedACME},
		{"auto falls to http", Config{TLS: TLSAuto}, ResolvedOff},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.ResolveTLS(); got != tc.want {
				t.Fatalf("ResolveTLS() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLoadDefaultsAndCORS(t *testing.T) {
	t.Setenv("VOICEBOX_CORS_ORIGINS", " https://app.example.com , http://localhost:5173 , ")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.TLS != TLSAuto || c.UDPPort != 8443 || c.MaxRoomSize != 8 || c.MaxRooms != 100 || c.JoinRate != 10 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	wantOrigins := []string{"https://app.example.com", "http://localhost:5173"}
	if !slices.Equal(c.CORSOrigins, wantOrigins) {
		t.Fatalf("CORSOrigins = %v, want %v", c.CORSOrigins, wantOrigins)
	}
}

func TestLoadRejectsBadValues(t *testing.T) {
	bad := map[string]string{
		"VOICEBOX_TLS":       "maybe",
		"VOICEBOX_UDP_PORT":  "70000",
		"VOICEBOX_MAX_ROOMS": "abc",
	}
	for key, val := range bad {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, val)
			if _, err := Load(); err == nil {
				t.Fatalf("want error for %s=%s", key, val)
			}
		})
	}
	t.Run("cert without files", func(t *testing.T) {
		t.Setenv("VOICEBOX_TLS", "cert")
		if _, err := Load(); err == nil {
			t.Fatal("want error when cert mode has no files")
		}
	})
}
