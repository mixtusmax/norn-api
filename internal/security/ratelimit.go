package security

import (
	"sync"
	"time"
)

// GCRALimiter implements the Generic Cell Rate Algorithm (smooth leaky-bucket rate limiting without window spikes).
type GCRALimiter struct {
	mu   sync.Mutex
	tats map[string]time.Time
}

// NewGCRALimiter creates an in-memory GCRA limiter.
func NewGCRALimiter() *GCRALimiter {
	return &GCRALimiter{tats: make(map[string]time.Time)}
}

// Allow checks whether key may perform one request at ratePerMinute with burst capacity.
// Returns (allowed, retryAfter).
func (g *GCRALimiter) Allow(key string, ratePerMinute int, burst int, now time.Time) (bool, time.Duration) {
	if ratePerMinute <= 0 {
		return true, 0
	}
	if burst < 1 {
		burst = 1
	}
	if now.IsZero() {
		now = time.Now()
	}

	emissionInterval := time.Minute / time.Duration(ratePerMinute)
	delayTolerance := emissionInterval * time.Duration(burst-1)

	g.mu.Lock()
	defer g.mu.Unlock()

	tat, ok := g.tats[key]
	if !ok || tat.Before(now) {
		tat = now
	}
	allowAt := tat.Add(-delayTolerance)
	if now.Before(allowAt) {
		return false, allowAt.Sub(now)
	}
	g.tats[key] = tat.Add(emissionInterval)

	// Opportunistic pruning when map grows large
	if len(g.tats) > 10_000 {
		cutoff := now.Add(-5 * time.Minute)
		for k, v := range g.tats {
			if v.Before(cutoff) {
				delete(g.tats, k)
			}
		}
	}
	return true, 0
}
