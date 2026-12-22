package auth

import (
	"sync"
	"time"
)

// Limiter blocks a key (an IP, a username) after Max counted events inside Window.
// It lives in memory: a restart forgets it, which is acceptable for one small server.
type Limiter struct {
	Max    int
	Window time.Duration

	mu   sync.Mutex
	hits map[string]*bucket
}

type bucket struct {
	count int
	start time.Time
}

func NewLimiter(max int, window time.Duration) *Limiter {
	return &Limiter{Max: max, Window: window, hits: map[string]*bucket{}}
}

// Allow reports whether key is still under the limit.
func (l *Limiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.hits[key]
	return b == nil || now.Sub(b.start) >= l.Window || b.count < l.Max
}

// Count records one event for key.
func (l *Limiter) Count(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.hits) > 10000 { // bound memory: drop the windows that already ended
		for k, b := range l.hits {
			if now.Sub(b.start) >= l.Window {
				delete(l.hits, k)
			}
		}
	}
	b := l.hits[key]
	if b == nil || now.Sub(b.start) >= l.Window {
		b = &bucket{start: now}
		l.hits[key] = b
	}
	b.count++
}

// Reset forgets key, for example after a successful login.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.hits, key)
}
