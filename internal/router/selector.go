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
	Load          *LoadTracker
}

// ChannelIndex is a read-only, pre-compiled O(1) routing snapshot built once per channel cache refresh.
// It eliminates per-request full-table scans when routing across hundreds or thousands of channels.
type ChannelIndex struct {
	enabled             []domain.Channel
	byGroupExact        map[string]map[string][]domain.Channel
	byGroupWildcard     map[string][]domain.Channel
	globalWildcardGroup []domain.Channel
}

// NewChannelIndex compiles enabled/degraded channels into O(1) (group, model) exact and wildcard lookup buckets.
func NewChannelIndex(channels []domain.Channel) *ChannelIndex {
	idx := &ChannelIndex{
		enabled:         make([]domain.Channel, 0, len(channels)),
		byGroupExact:    make(map[string]map[string][]domain.Channel),
		byGroupWildcard: make(map[string][]domain.Channel),
	}
	for _, ch := range channels {
		if ch.Status == domain.ChannelDisabled {
			continue
		}
		idx.enabled = append(idx.enabled, ch)

		hasWildcardGroup := false
		for _, g := range ch.Groups {
			if strings.TrimSpace(g) == "*" {
				hasWildcardGroup = true
				break
			}
		}
		if hasWildcardGroup {
			idx.globalWildcardGroup = append(idx.globalWildcardGroup, ch)
			continue
		}

		for _, rawG := range ch.Groups {
			g := strings.ToLower(strings.TrimSpace(rawG))
			if g == "" {
				continue
			}
			hasWildcardModel := false
			for _, rawM := range ch.Models {
				m := strings.ToLower(strings.TrimSpace(rawM))
				if m == "" {
					continue
				}
				if m == "*" || strings.HasSuffix(m, "*") {
					hasWildcardModel = true
					continue
				}
				mMap := idx.byGroupExact[g]
				if mMap == nil {
					mMap = make(map[string][]domain.Channel)
					idx.byGroupExact[g] = mMap
				}
				mMap[m] = append(mMap[m], ch)
			}
			if hasWildcardModel {
				idx.byGroupWildcard[g] = append(idx.byGroupWildcard[g], ch)
			}
		}
	}
	return idx
}

// RankCandidates performs O(1) index lookup + health/cooldown filtering + weighted HRW sticky ranking.
func (idx *ChannelIndex) RankCandidates(req SelectRequest) ([]domain.Channel, error) {
	if idx == nil || len(idx.enabled) == 0 {
		return nil, ErrNoEligibleChannel
	}
	if req.Group == "" || req.Model == "" {
		return RankCandidates(idx.enabled, req)
	}

	now := req.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	lg := strings.ToLower(strings.TrimSpace(req.Group))
	lm := strings.ToLower(strings.TrimSpace(req.Model))

	var exact []domain.Channel
	if mMap := idx.byGroupExact[lg]; mMap != nil {
		exact = mMap[lm]
	}
	wild := idx.byGroupWildcard[lg]
	global := idx.globalWildcardGroup

	// Zero-allocation fast path when exactly 1 pre-indexed exact channel matches and no wildcard buckets apply.
	if len(exact) == 1 && len(wild) == 0 && len(global) == 0 {
		ch := exact[0]
		if (req.ExcludeIDs == nil || !req.ExcludeIDs[ch.ID]) && (ch.CooldownUntil == nil || !ch.CooldownUntil.After(now)) {
			return exact, nil
		}
		return nil, ErrNoEligibleChannel
	}
	// Fast path when only 1 wildcard channel matches and no exact/global buckets apply.
	if len(exact) == 0 && len(wild) == 1 && len(global) == 0 {
		ch := wild[0]
		if (req.ExcludeIDs == nil || !req.ExcludeIDs[ch.ID]) &&
			(ch.CooldownUntil == nil || !ch.CooldownUntil.After(now)) &&
			security.MatchPattern(ch.Models, req.Model) {
			return wild, nil
		}
		return nil, ErrNoEligibleChannel
	}

	eligible := make([]domain.Channel, 0, len(exact)+len(wild)+len(global))
	var seen map[string]struct{}
	needDedup := len(exact) > 0 && (len(wild) > 0 || len(global) > 0)
	if needDedup {
		seen = make(map[string]struct{}, len(exact)+len(wild))
	}

	for _, ch := range exact {
		if req.ExcludeIDs != nil && req.ExcludeIDs[ch.ID] {
			continue
		}
		if ch.CooldownUntil != nil && ch.CooldownUntil.After(now) {
			continue
		}
		if needDedup {
			seen[ch.ID] = struct{}{}
		}
		eligible = append(eligible, ch)
	}
	for _, ch := range wild {
		if needDedup {
			if _, dup := seen[ch.ID]; dup {
				continue
			}
		}
		if req.ExcludeIDs != nil && req.ExcludeIDs[ch.ID] {
			continue
		}
		if ch.CooldownUntil != nil && ch.CooldownUntil.After(now) {
			continue
		}
		if !security.MatchPattern(ch.Models, req.Model) {
			continue
		}
		if needDedup {
			seen[ch.ID] = struct{}{}
		}
		eligible = append(eligible, ch)
	}
	for _, ch := range global {
		if needDedup {
			if _, dup := seen[ch.ID]; dup {
				continue
			}
		}
		if req.ExcludeIDs != nil && req.ExcludeIDs[ch.ID] {
			continue
		}
		if ch.CooldownUntil != nil && ch.CooldownUntil.After(now) {
			continue
		}
		if !security.MatchPattern(ch.Models, req.Model) {
			continue
		}
		eligible = append(eligible, ch)
	}

	if len(eligible) == 0 {
		return nil, ErrNoEligibleChannel
	}
	return orderEligible(eligible, req), nil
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
	return orderEligible(eligible, req), nil
}

type scoredChannel struct {
	ch    domain.Channel
	score float64
}

func orderEligible(eligible []domain.Channel, req SelectRequest) []domain.Channel {
	if len(eligible) <= 1 {
		return eligible
	}
	now := req.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	scored := make([]scoredChannel, len(eligible))
	for i, ch := range eligible {
		sc := float64(ch.Weight)
		if sc <= 0 {
			sc = 1
		}
		if req.StickyKey != "" {
			sc = hrwScore(req.StickyKey, ch.ID, ch.Weight)
		}
		if req.Load != nil {
			sc *= req.Load.PressureMultiplier(ch.ID, ch.Weight, now)
		}
		scored[i] = scoredChannel{ch: ch, score: sc}
	}

	sort.SliceStable(scored, func(i, j int) bool {
		a, b := scored[i].ch, scored[j].ch
		aHealthy := a.Status == domain.ChannelHealthy
		bHealthy := b.Status == domain.ChannelHealthy
		if aHealthy != bHealthy {
			return aHealthy
		}
		if a.Priority != b.Priority {
			return a.Priority > b.Priority
		}
		if (req.StickyKey != "" || req.Load != nil) && scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		if a.Weight != b.Weight {
			return a.Weight > b.Weight
		}
		return a.MedianTTFTMs < b.MedianTTFTMs
	})

	limit := len(scored)
	if req.MaxCandidates > 0 && limit > req.MaxCandidates {
		limit = req.MaxCandidates
	}
	out := eligible[:limit]
	for i := 0; i < limit; i++ {
		out[i] = scored[i].ch
	}
	return out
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
