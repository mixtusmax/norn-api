package security

import (
	"sync"
	"time"
)

const gcraShardCount = 64

type gcraShard struct {
	mu   sync.Mutex
	tats map[string]time.Time
}

// GCRALimiter implements a 64-shard lock-striped Generic Cell Rate Algorithm limiter
// (smooth leaky-bucket rate limiting without window spikes or single-mutex contention).
type GCRALimiter struct {
	shards [gcraShardCount]gcraShard
}

// NewGCRALimiter creates an in-memory sharded GCRA limiter.
func NewGCRALimiter() *GCRALimiter {
	g := &GCRALimiter{}
	for i := range g.shards {
		g.shards[i].tats = make(map[string]time.Time, 64)
	}
	return g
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

	sh := &g.shards[fnv1aShard(key)]
	sh.mu.Lock()
	defer sh.mu.Unlock()

	tat, ok := sh.tats[key]
	if !ok || tat.Before(now) {
		tat = now
	}
	allowAt := tat.Add(-delayTolerance)
	if now.Before(allowAt) {
		return false, allowAt.Sub(now)
	}
	sh.tats[key] = tat.Add(emissionInterval)

	if len(sh.tats) > 512 {
		cutoff := now.Add(-5 * time.Minute)
		for k, v := range sh.tats {
			if v.Before(cutoff) {
				delete(sh.tats, k)
			}
		}
	}
	return true, 0
}

func fnv1aShard(s string) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	var h uint64 = offset64
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= prime64
	}
	return h & (gcraShardCount - 1)
}
