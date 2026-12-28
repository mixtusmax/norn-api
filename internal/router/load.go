package router

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type channelLoad struct {
	inFlight      atomic.Int64
	remReqs       atomic.Int64 // -1 means unknown
	remTokens     atomic.Int64 // -1 means unknown
	observedUntil atomic.Int64 // unix nanos until rate-limit feedback expires
}

func newChannelLoad() *channelLoad {
	c := &channelLoad{}
	c.remReqs.Store(-1)
	c.remTokens.Store(-1)
	return c
}

// LoadTracker tracks lock-free per-channel live concurrency and upstream rate-limit header feedback
// (x-ratelimit-remaining-*, anthropic-ratelimit-*) so routing steers traffic away from saturated
// channels before hitting upstream 429s.
type LoadTracker struct {
	channels sync.Map // channelID string -> *channelLoad
}

func NewLoadTracker() *LoadTracker {
	return &LoadTracker{}
}

func (t *LoadTracker) getOrCreate(channelID string) *channelLoad {
	if v, ok := t.channels.Load(channelID); ok {
		return v.(*channelLoad)
	}
	v, _ := t.channels.LoadOrStore(channelID, newChannelLoad())
	return v.(*channelLoad)
}

// Acquire increments the channel's live in-flight stream count and returns an idempotent release func.
func (t *LoadTracker) Acquire(channelID string) func() {
	if t == nil || channelID == "" {
		return func() {}
	}
	st := t.getOrCreate(channelID)
	st.inFlight.Add(1)
	var once sync.Once
	return func() {
		once.Do(func() {
			if st.inFlight.Add(-1) < 0 {
				st.inFlight.Store(0)
			}
		})
	}
}

// InFlight returns the current number of active streams routed to channelID.
func (t *LoadTracker) InFlight(channelID string) int64 {
	if t == nil || channelID == "" {
		return 0
	}
	if v, ok := t.channels.Load(channelID); ok {
		return v.(*channelLoad).inFlight.Load()
	}
	return 0
}

// RecordRateLimitHeaders parses OpenAI / Anthropic remaining request & token headers from upstream responses.
func (t *LoadTracker) RecordRateLimitHeaders(channelID string, h http.Header, now time.Time) {
	if t == nil || channelID == "" || h == nil {
		return
	}
	remReq, hasReq := parseFirstNonNegInt64(h,
		"x-ratelimit-remaining-requests",
		"anthropic-ratelimit-requests-remaining",
	)
	remTok, hasTok := parseFirstNonNegInt64(h,
		"x-ratelimit-remaining-tokens",
		"anthropic-ratelimit-tokens-remaining",
	)
	if !hasReq && !hasTok {
		return
	}
	st := t.getOrCreate(channelID)
	if hasReq {
		st.remReqs.Store(remReq)
	}
	if hasTok {
		st.remTokens.Store(remTok)
	}
	st.observedUntil.Store(now.Add(15 * time.Second).UnixNano())
}

// PressureMultiplier returns a score multiplier in (0, 1] reflecting upstream rate-limit headroom
// and live in-flight saturation relative to channel weight.
func (t *LoadTracker) PressureMultiplier(channelID string, weight int, now time.Time) float64 {
	if t == nil || channelID == "" {
		return 1.0
	}
	v, ok := t.channels.Load(channelID)
	if !ok {
		return 1.0
	}
	st := v.(*channelLoad)

	mult := 1.0
	if until := st.observedUntil.Load(); until > 0 && now.UnixNano() < until {
		rr := st.remReqs.Load()
		rt := st.remTokens.Load()
		if (rr >= 0 && rr <= 5) || (rt >= 0 && rt < 2000) {
			mult = 0.05 // near exhaustion: strongly steer away before triggering 429
		} else if (rr >= 0 && rr <= 20) || (rt >= 0 && rt < 10000) {
			mult = 0.35
		}
	}

	if active := st.inFlight.Load(); active > 0 {
		capHint := float64(weight)
		if capHint < 10 {
			capHint = 10
		}
		mult /= 1.0 + float64(active)/capHint
	}
	return mult
}

func parseFirstNonNegInt64(h http.Header, keys ...string) (int64, bool) {
	for _, k := range keys {
		raw := strings.TrimSpace(h.Get(k))
		if raw == "" {
			continue
		}
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n >= 0 {
			return n, true
		}
	}
	return 0, false
}
