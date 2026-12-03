package portalweb

import (
	"sync"
	"time"
)

type bucket struct {
	count int
	reset time.Time
}

// RateLimiter is a small fixed-window limiter for unauthenticated bootstrap
// and login endpoints. It uses process memory only; multi-instance
// deployments should enforce the same limit at the reverse proxy.
type RateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	limit   int
	window  time.Duration
}

func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	if limit <= 0 {
		limit = 60
	}
	if window <= 0 {
		window = time.Minute
	}
	return &RateLimiter{buckets: make(map[string]*bucket), limit: limit, window: window}
}

// Allow consumes one request slot for the given key.
func (r *RateLimiter) Allow(key string) bool {
	now := time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.buckets[key]
	if !ok || now.After(b.reset) {
		b = &bucket{reset: now.Add(r.window)}
		r.buckets[key] = b
	}
	if b.count >= r.limit {
		return false
	}
	b.count++
	if len(r.buckets) > 10000 {
		for k, v := range r.buckets {
			if now.After(v.reset) {
				delete(r.buckets, k)
			}
		}
	}
	return true
}
