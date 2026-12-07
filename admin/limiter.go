package admin

import (
	"sync"
	"time"
)

type rateWindow struct {
	start time.Time
	count int
}
type loginLimiter struct {
	mu      sync.Mutex
	config  LoginRateLimitConfig
	windows map[string]rateWindow
}

func newLoginLimiter(cfg LoginRateLimitConfig) *loginLimiter {
	if cfg.MaxAttempts == 0 {
		cfg.MaxAttempts = 10
	}
	if cfg.Window == 0 {
		cfg.Window = time.Minute
	}
	if cfg.MaxTrackedEmails == 0 {
		cfg.MaxTrackedEmails = 10000
	}
	return &loginLimiter{config: cfg, windows: make(map[string]rateWindow)}
}
func (l *loginLimiter) allow(email string, now time.Time) bool {
	if l.config.Disabled {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	w, ok := l.windows[email]
	if !ok && len(l.windows) >= l.config.MaxTrackedEmails {
		for key, item := range l.windows {
			if now.Sub(item.start) >= l.config.Window {
				delete(l.windows, key)
			}
		}
		if len(l.windows) >= l.config.MaxTrackedEmails {
			return false
		}
	}
	if !ok || now.Sub(w.start) >= l.config.Window {
		w = rateWindow{start: now}
	}
	if w.count >= l.config.MaxAttempts {
		return false
	}
	w.count++
	l.windows[email] = w
	return true
}
