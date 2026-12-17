package signal

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNormalizeRoom(t *testing.T) {
	for in, want := range map[string]string{" abcdefgh23 ": "ABCDEFGH23", "ABCDEFGH23": "ABCDEFGH23"} {
		got, err := NormalizeRoom(in)
		if err != nil || got != want {
			t.Errorf("NormalizeRoom(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	// I、8 与 9 位长度都不在字母表或长度规则内。
	for _, bad := range []string{"", "ABCDEFGHIJ", "ABCDEFGH28", "ABCDEFGH2"} {
		if _, err := NormalizeRoom(bad); err == nil {
			t.Errorf("want error for %q", bad)
		}
	}
}

func TestNormalizeNick(t *testing.T) {
	if got, err := NormalizeNick(" \x00张三\x07 "); err != nil || got != "张三" {
		t.Fatalf("NormalizeNick() = %q, %v; want 张三", got, err)
	}
	if _, err := NormalizeNick(strings.Repeat("字", 24)); err != nil {
		t.Fatalf("24 runes rejected: %v", err)
	}
	for _, bad := range []string{"", "   ", strings.Repeat("字", 25)} {
		if _, err := NormalizeNick(bad); err == nil {
			t.Errorf("want error for %q", bad)
		}
	}
}

func TestValidSessionAndID(t *testing.T) {
	if !ValidSession("AAAAAAAA-AAAA-AAAA-AAAA-AAAAAAAAAAAA") || ValidSession("abc") {
		t.Fatal("ValidSession mismatch")
	}
	if !ValidID("ab12cd34") || ValidID("AB12CD34") || ValidID("ab12cd3") {
		t.Fatal("ValidID mismatch")
	}
}

func TestNormalizeChat(t *testing.T) {
	if got, err := NormalizeChat(" \x00hello\nworld\x07 "); err != nil || got != "hello\nworld" {
		t.Fatalf("NormalizeChat() = %q, %v", got, err)
	}
	for _, bad := range []string{"", "  \n ", strings.Repeat("a", 501)} {
		if _, err := NormalizeChat(bad); err == nil {
			t.Errorf("want error for %q", bad)
		}
	}
}

func TestJoinedJSONShape(t *testing.T) {
	b, err := json.Marshal(NewJoined(Participant{ID: "ab12cd34", Nick: "甲"}, "ab12cd34", nil, 8))
	want := `{"type":"joined","self":{"id":"ab12cd34","nick":"甲","muted":false,"deafened":false},"host":"ab12cd34","participants":[],"iceServers":[],"maxParticipants":8}`
	if err != nil || string(b) != want {
		t.Fatalf("json = %s, %v\nwant %s", b, err, want)
	}
}
