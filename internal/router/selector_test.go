package router

import (
	"testing"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
)

func TestRankCandidatesHealthPriorityCooldownAndHRW(t *testing.T) {
	now := time.Now().UTC()
	future := now.Add(2 * time.Minute)
	past := now.Add(-1 * time.Minute)

	channels := []domain.Channel{
		{ID: "disabled", Groups: []string{"default"}, Models: []string{"claude-*"}, Status: domain.ChannelDisabled, Priority: 20, Weight: 100},
		{ID: "cooled", Groups: []string{"default"}, Models: []string{"claude-*"}, Status: domain.ChannelHealthy, Priority: 15, Weight: 100, CooldownUntil: &future},
		{ID: "degraded-expired", Groups: []string{"default"}, Models: []string{"claude-*"}, Status: domain.ChannelDegraded, Priority: 10, Weight: 100, CooldownUntil: &past},
		{ID: "healthy-a", Groups: []string{"default"}, Models: []string{"claude-*"}, Status: domain.ChannelHealthy, Priority: 10, Weight: 100},
		{ID: "healthy-b", Groups: []string{"default"}, Models: []string{"claude-*"}, Status: domain.ChannelHealthy, Priority: 10, Weight: 100},
	}

	r1, err := RankCandidates(channels, SelectRequest{
		Model: "claude-sonnet-4-6", Group: "default", StickyKey: "key_1:claude-sonnet-4-6", Now: now,
	})
	if err != nil {
		t.Fatalf("RankCandidates failed: %v", err)
	}
	if len(r1) != 3 {
		t.Fatalf("expected 3 eligible channels, got %d", len(r1))
	}
	if r1[2].ID != "degraded-expired" {
		t.Fatalf("expected degraded channel ranked last, got %s", r1[2].ID)
	}

	// Deterministic HRW sticky affinity
	r2, _ := RankCandidates(channels, SelectRequest{
		Model: "claude-sonnet-4-6", Group: "default", StickyKey: "key_1:claude-sonnet-4-6", Now: now,
	})
	if r1[0].ID != r2[0].ID {
		t.Fatalf("expected deterministic sticky selection, got %s then %s", r1[0].ID, r2[0].ID)
	}
}

func TestCooldownDurationBounds(t *testing.T) {
	d1 := CooldownDuration(1)
	if d1 < 7*time.Second || d1 > 15*time.Second {
		t.Fatalf("unexpected streak-1 cooldown: %v", d1)
	}
	dMax := CooldownDuration(10)
	if dMax < 150*time.Second || dMax > 300*time.Second {
		t.Fatalf("unexpected capped cooldown: %v", dMax)
	}
}
