package router

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/security"
)

var ErrNoEligibleChannel = errors.New("no eligible healthy upstream channel for requested model and group")

// SelectRequest carries routing parameters for deterministic channel ranking.
type SelectRequest struct {
	Model         string
	Group         string
	StickyKey     string
	ExcludeIDs    map[string]bool
	Now           time.Time
	MaxCandidates int
}

// RankCandidates filters and orders eligible upstream channels by health, priority tier, and weighted HRW affinity.
func RankCandidates(channels []domain.Channel, req SelectRequest) ([]domain.Channel, error) {
	now := req.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	eligible := make([]domain.Channel, 0, len(channels))
	for _, ch := range channels {
		if req.ExcludeIDs != nil && req.ExcludeIDs[ch.ID] {
			continue
		}
		if ch.Status == domain.ChannelDisabled {
			continue
		}
		if ch.CooldownUntil != nil && ch.CooldownUntil.After(now) {
			continue
		}
		if req.Group != "" && !containsFold(ch.Groups, req.Group) {
			continue
		}
		if req.Model != "" && !security.MatchPattern(ch.Models, req.Model) {
			continue
		}
		eligible = append(eligible, ch)
	}

	if len(eligible) == 0 {
		return nil, ErrNoEligibleChannel
	}

	sort.SliceStable(eligible, func(i, j int) bool {
		a, b := eligible[i], eligible[j]
		aHealthy := a.Status == domain.ChannelHealthy
		bHealthy := b.Status == domain.ChannelHealthy
		if aHealthy != bHealthy {
			return aHealthy
		}
		if a.Priority != b.Priority {
			return a.Priority > b.Priority
		}
		if req.StickyKey != "" {
			sa := hrwScore(req.StickyKey, a.ID, a.Weight)
			sb := hrwScore(req.StickyKey, b.ID, b.Weight)
			if sa != sb {
				return sa > sb
			}
		}
		if a.Weight != b.Weight {
			return a.Weight > b.Weight
		}
		return a.MedianTTFTMs < b.MedianTTFTMs
	})

	if req.MaxCandidates > 0 && len(eligible) > req.MaxCandidates {
		eligible = eligible[:req.MaxCandidates]
	}
	return eligible, nil
}

// CooldownDuration computes exponential backoff with full jitter: 15s -> 30s -> 60s -> 120s -> 300s cap.
func CooldownDuration(failStreak int) time.Duration {
	if failStreak < 1 {
		failStreak = 1
	}
	base := 15 * time.Second
	for i := 1; i < failStreak && base < 300*time.Second; i++ {
		base *= 2
	}
	if base > 300*time.Second {
		base = 300 * time.Second
	}
	// Full jitter in [base/2, base] so recovery never triggers thundering herds while always enforcing meaningful cooldown.
	var b [8]byte
	_, _ = rand.Read(b[:])
	r := float64(binary.BigEndian.Uint64(b[:])) / float64(^uint64(0))
	half := base / 2
	return half + time.Duration(r*float64(half))
}

func hrwScore(stickyKey, channelID string, weight int) float64 {
	if weight <= 0 {
		weight = 1
	}
	h := sha256.Sum256([]byte(stickyKey + "::" + channelID))
	u := binary.BigEndian.Uint64(h[:8])
	norm := (float64(u) + 1.0) / float64(^uint64(0))
	return norm * float64(weight)
}

func containsFold(items []string, target string) bool {
	for _, it := range items {
		if strings.EqualFold(strings.TrimSpace(it), strings.TrimSpace(target)) || it == "*" {
			return true
		}
	}
	return false
}
