package httpapi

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
	"voicebox/internal/signal"
)

func apiLimits() signal.Limits {
	return signal.Limits{
		MaxMessageBytes:  16 << 10,
		MaxRoomSize:      8,
		JoinRate:         100,
		JoinTimeout:      time.Minute,
		HeartbeatPing:    20 * time.Second,
		HeartbeatTimeout: 60 * time.Second,
	}
}

func TestRoutesAndRoomSummary(t *testing.T) {
	rooms := room.NewRegistry(8, 10, time.Minute)
	_, _, _ = rooms.Join("ABCDEFGH23", "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", room.Participant{ID: "p1", Nickname: "甲"})
	h := New(signal.NewHub(rooms, nil, apiLimits()), rooms, apiLimits(), Options{
		CORSOrigins: []string{"http://localhost:5173"},
	}, slog.Default())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Fatalf("healthz = %d cors=%q", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/rooms/abcdefgh23", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("summary status = %d", rec.Code)
	}
	var sum roomSummaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &sum); err != nil || !sum.Exists || sum.ParticipantCount != 1 || sum.MaxRoomSize != 8 || sum.Full {
		t.Fatalf("summary = %+v, err=%v", sum, err)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/rooms/bad", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad room status = %d, want 400", rec.Code)
	}

	rec = httptest.NewRecorder()
	pre := httptest.NewRequest(http.MethodOptions, "/api/rooms/ABCDEFGH23", nil)
	pre.Header.Set("Origin", "http://localhost:5173")
	h.ServeHTTP(rec, pre)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("preflight = %d, want 204", rec.Code)
	}
}

func TestWSOriginCheck(t *testing.T) {
	opts := Options{Domain: "v.example.com", CORSOrigins: []string{"https://v.example.com", "https://app.example.com"}}
	rooms := room.NewRegistry(8, 10, time.Minute)
	h := New(signal.NewHub(rooms, nil, apiLimits()), rooms, apiLimits(), opts, slog.Default())
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	for _, tc := range []struct {
		origin string
		wantOK bool
	}{
		{"https://v.example.com", true},
		{"https://app.example.com", true},
		{"https://evil.example.com", false},
	} {
		header := http.Header{}
		header.Set("Origin", tc.origin)
		c, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", header)
		if err == nil {
			_ = c.Close()
		}
		if tc.wantOK && err != nil {
			t.Errorf("origin %s: %v", tc.origin, err)
		}
		if !tc.wantOK && (err == nil || resp == nil || resp.StatusCode != http.StatusForbidden) {
			t.Errorf("origin %s: want 403, got resp=%v err=%v", tc.origin, resp, err)
		}
	}
}
