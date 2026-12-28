package router

import (
	"net/http"
	"testing"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
)

func TestLoadTrackerSteersAwayFromRateLimitExhaustionAndHighInFlight(t *testing.T) {
	now := time.Now().UTC()
	lt := NewLoadTracker()

	chs := []domain.Channel{
		{ID: "ch_a", Groups: []string{"enterprise"}, Models: []string{"gpt-5.2-codex"}, Status: domain.ChannelHealthy, Priority: 10, Weight: 100},
		{ID: "ch_b", Groups: []string{"enterprise"}, Models: []string{"gpt-5.2-codex"}, Status: domain.ChannelHealthy, Priority: 10, Weight: 100},
	}

	// Determine natural HRW winner first
	base, err := RankCandidates(chs, SelectRequest{
		Model: "gpt-5.2-codex", Group: "enterprise", StickyKey: "k1:gpt-5.2-codex", Now: now, Load: lt,
	})
	if err != nil {
		t.Fatalf("RankCandidates failed: %v", err)
	}
	winner := base[0].ID
	peer := base[1].ID

	// Signal that winner only has 2 requests remaining on upstream -> router must steer to peer BEFORE 429!
	hdr := make(http.Header)
	hdr.Set("x-ratelimit-remaining-requests", "2")
	lt.RecordRateLimitHeaders(winner, hdr, now)

	steered, err := RankCandidates(chs, SelectRequest{
		Model: "gpt-5.2-codex", Group: "enterprise", StickyKey: "k1:gpt-5.2-codex", Now: now, Load: lt,
	})
	if err != nil {
		t.Fatalf("steered RankCandidates failed: %v", err)
	}
	if steered[0].ID != peer {
		t.Fatalf("expected router to steer away from near-exhausted %s to %s, got %s", winner, peer, steered[0].ID)
	}

	// Verify Acquire/release concurrency counter accuracy
	rel1 := lt.Acquire(peer)
	rel2 := lt.Acquire(peer)
	if lt.InFlight(peer) != 2 {
		t.Fatalf("expected 2 in-flight on %s, got %d", peer, lt.InFlight(peer))
	}
	rel1()
	rel1() // idempotent
	if lt.InFlight(peer) != 1 {
		t.Fatalf("expected 1 in-flight after idempotent release, got %d", lt.InFlight(peer))
	}
	rel2()
	if lt.InFlight(peer) != 0 {
		t.Fatalf("expected 0 in-flight, got %d", lt.InFlight(peer))
	}
}
