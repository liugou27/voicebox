package httpapi

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gorilla/websocket"

	"voicebox/internal/room"
	"voicebox/internal/signal"
)

func testFS() fstest.MapFS {
	return fstest.MapFS{
		"index.html":    {Data: []byte("<html>voicebox</html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
}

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

func TestRoutes(t *testing.T) {
	h := New(signal.NewHub(room.NewRegistry(8, 10, time.Minute), nil, apiLimits()), testFS(), apiLimits(), Options{}, slog.Default())

	for _, tc := range []struct {
		path, body string
		status     int
	}{
		{"/healthz", "", http.StatusOK},
		{"/", "<html>voicebox</html>", http.StatusOK},
		{"/r/ABCDEFGH23", "<html>voicebox</html>", http.StatusOK},
		{"/assets", "<html>voicebox</html>", http.StatusOK},
		{"/assets/app.js", "console.log(1)", http.StatusOK},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.body) {
			t.Errorf("GET %s = %d %q; want %d containing %q", tc.path, rec.Code, rec.Body.String(), tc.status, tc.body)
		}
	}
}

func TestWSOriginCheck(t *testing.T) {
	opts := Options{Domain: "v.example.com"}
	h := New(signal.NewHub(room.NewRegistry(8, 10, time.Minute), nil, apiLimits()), testFS(), apiLimits(), opts, slog.Default())
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	for _, tc := range []struct {
		origin string
		wantOK bool
	}{{"https://v.example.com", true}, {"https://evil.example.com", false}} {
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
