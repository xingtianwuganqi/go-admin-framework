package security

import (
	"sync"
	"time"
)

// Limiter is a bounded fixed-window login rate limiter. Keys are never taken
// from untrusted proxy headers.
type Limiter struct {
	mu         sync.Mutex
	perAccount int
	perIP      int
	window     time.Duration
	capacity   int
	now        func() time.Time
	entries    map[string]*limitEntry
	ops        uint64
}

type limitEntry struct {
	count int
	reset time.Time
}

// LimiterOptions configures a Limiter.
type LimiterOptions struct {
	PerAccount int
	PerIP      int
	Window     time.Duration
	Capacity   int
	Now        func() time.Time
}

// NewLimiter creates a bounded fixed-window limiter.
func NewLimiter(opts LimiterOptions) *Limiter {
	if opts.Capacity <= 0 {
		opts.Capacity = 20000
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Limiter{
		perAccount: opts.PerAccount,
		perIP:      opts.PerIP,
		window:     opts.Window,
		capacity:   opts.Capacity,
		now:        opts.Now,
		entries:    make(map[string]*limitEntry),
	}
}

// Allow records an attempt for both keys and reports whether it may proceed.
// A false result must deny the login attempt regardless of credentials.
func (l *Limiter) Allow(account, ip string) bool {
	if l == nil {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.ops++
	if l.ops%256 == 0 {
		l.cleanup(now)
	}
	accountKey := "a:" + account
	ipKey := "i:" + ip
	accountOK := l.hit(accountKey, l.perAccount, now)
	ipOK := l.hit(ipKey, l.perIP, now)
	return accountOK && ipOK
}

func (l *Limiter) hit(key string, limit int, now time.Time) bool {
	e, ok := l.entries[key]
	if !ok || !now.Before(e.reset) {
		if !ok && len(l.entries) >= l.capacity {
			l.evict(now)
		}
		e = &limitEntry{reset: now.Add(l.window)}
		l.entries[key] = e
	}
	e.count++
	return limit <= 0 || e.count <= limit
}

func (l *Limiter) cleanup(now time.Time) {
	for key, e := range l.entries {
		if !now.Before(e.reset) {
			delete(l.entries, key)
		}
	}
}

func (l *Limiter) evict(now time.Time) {
	l.cleanup(now)
	if len(l.entries) < l.capacity {
		return
	}
	var oldestKey string
	var oldest time.Time
	first := true
	for key, e := range l.entries {
		if first || e.reset.Before(oldest) {
			oldestKey, oldest, first = key, e.reset, false
		}
	}
	if oldestKey != "" {
		delete(l.entries, oldestKey)
	}
}
