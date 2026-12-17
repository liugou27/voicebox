package signal

import (
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// ipLimiter 按 IP 限制入房频率：每分钟 perMinute 次，允许突发。
type ipLimiter struct {
	perMinute int

	mu      sync.Mutex
	entries map[string]*ipEntry
}

type ipEntry struct {
	lim  *rate.Limiter
	seen time.Time
}

func newIPLimiter(perMinute int) *ipLimiter {
	return &ipLimiter{perMinute: perMinute, entries: map[string]*ipEntry{}}
}

func (l *ipLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[ip]
	if !ok {
		e = &ipEntry{lim: rate.NewLimiter(rate.Every(time.Minute/time.Duration(l.perMinute)), l.perMinute)}
		l.entries[ip] = e
	}
	e.seen = time.Now()
	if len(l.entries) > 4096 {
		// 表过大时清理长时间未出现的来源，避免被随机来源地址撑大内存。
		cutoff := time.Now().Add(-10 * time.Minute)
		for k, v := range l.entries {
			if v.seen.Before(cutoff) {
				delete(l.entries, k)
			}
		}
	}
	return e.lim.Allow()
}
