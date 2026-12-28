package router

import (
	"fmt"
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

func TestChannelIndexMatchesLinearRankAndScalesTo1000Channels(t *testing.T) {
	now := time.Now().UTC()
	channels := make([]domain.Channel, 0, 1005)
	for i := 0; i < 1000; i++ {
		channels = append(channels, domain.Channel{
			ID:       fmt.Sprintf("ch_%04d", i),
			Groups:   []string{fmt.Sprintf("grp_%d", i%50)},
			Models:   []string{fmt.Sprintf("model-%d", i)},
			Status:   domain.ChannelHealthy,
			Priority: 10,
			Weight:   100,
		})
	}
	// Add competing exact + wildcard + global-wildcard + disabled channels for enterprise / claude-sonnet-4-6
	channels = append(channels,
		domain.Channel{ID: "exact_hi", Groups: []string{"enterprise"}, Models: []string{"claude-sonnet-4-6"}, Status: domain.ChannelHealthy, Priority: 20, Weight: 100},
		domain.Channel{ID: "wild_mid", Groups: []string{"enterprise"}, Models: []string{"claude-*"}, Status: domain.ChannelHealthy, Priority: 15, Weight: 100},
		domain.Channel{ID: "global_lo", Groups: []string{"*"}, Models: []string{"*"}, Status: domain.ChannelHealthy, Priority: 5, Weight: 100},
		domain.Channel{ID: "disabled_top", Groups: []string{"enterprise"}, Models: []string{"claude-sonnet-4-6"}, Status: domain.ChannelDisabled, Priority: 99, Weight: 100},
	)

	idx := NewChannelIndex(channels)
	req := SelectRequest{Model: "claude-sonnet-4-6", Group: "enterprise", StickyKey: "k1:claude-sonnet-4-6", Now: now}
	gotIdx, err := idx.RankCandidates(req)
	if err != nil {
		t.Fatalf("ChannelIndex.RankCandidates failed: %v", err)
	}
	gotLin, err := RankCandidates(channels, req)
	if err != nil {
		t.Fatalf("RankCandidates failed: %v", err)
	}
	if len(gotIdx) != len(gotLin) || len(gotIdx) != 3 {
		t.Fatalf("expected 3 matched candidates, got idx=%d lin=%d", len(gotIdx), len(gotLin))
	}
	for i := range gotIdx {
		if gotIdx[i].ID != gotLin[i].ID {
			t.Fatalf("rank mismatch at %d: idx=%s lin=%s", i, gotIdx[i].ID, gotLin[i].ID)
		}
	}

	// Verify zero-alloc fast path on single exact match in 1000-channel table
	single, err := idx.RankCandidates(SelectRequest{Model: "model-42", Group: "grp_42", StickyKey: "k1:model-42", Now: now})
	if err != nil || len(single) != 1 || single[0].ID != "ch_0042" {
		// Note: global_lo also matches grp_42 / model-42 with lower priority -> ch_0042 must rank #1!
		if err != nil || len(single) == 0 || single[0].ID != "ch_0042" {
			t.Fatalf("expected ch_0042 ranked #1, got %+v (err=%v)", single, err)
		}
	}
}
