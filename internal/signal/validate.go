package signal

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	roomRe    = regexp.MustCompile(`^[A-HJ-KM-NP-Z2-7]{10}$`)
	sessionRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	idRe      = regexp.MustCompile(`^[a-z0-9]{8}$`)
	controlRe = regexp.MustCompile(`\p{Cc}`)
)

// NormalizeRoom 转大写后校验房间码。
func NormalizeRoom(s string) (string, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if !roomRe.MatchString(s) {
		return "", errors.New("room 须为 10 位房间码")
	}
	return s, nil
}

// NormalizeNick 去除控制字符与首尾空白后校验 1–24 个字符。
func NormalizeNick(s string) (string, error) {
	s = strings.TrimSpace(controlRe.ReplaceAllString(s, ""))
	if n := utf8.RuneCountInString(s); n < 1 || n > 24 {
		return "", errors.New("nick 须为 1–24 个字符")
	}
	return s, nil
}

// NormalizeChat 保留换行、过滤其他控制字符并限制为 1–500 个字符。
func NormalizeChat(s string) (string, error) {
	cleaned := strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	cleaned = strings.TrimSpace(cleaned)
	if n := utf8.RuneCountInString(cleaned); n < 1 || n > 500 {
		return "", errors.New("chat 须为 1–500 个字符")
	}
	return cleaned, nil
}

func ValidSession(s string) bool { return sessionRe.MatchString(s) }

func ValidID(s string) bool { return idRe.MatchString(s) }
