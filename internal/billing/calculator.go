package billing

import "github.com/mixtusmax/norn-api/internal/domain"

// Usage captures granular prompt & completion token counts from an upstream response.
type Usage struct {
	InputTokens      int
	CacheReadTokens  int
	CacheWriteTokens int
	OutputTokens     int
}

// GroupMultiplierBps returns the tenant group pricing multiplier in basis points (10000 = 1.00x).
func GroupMultiplierBps(group string) int64 {
	switch group {
	case "enterprise":
		return 8500 // 0.85x
	default:
		return 10000 // 1.00x
	}
}

// CalculateCostMicros computes exact int64 micro-dollar cost using integer arithmetic (zero float drift).
// Formula: round( (uncached*inRate + cacheRead*readRate + cacheWrite*writeRate + out*outRate) / 1_000_000 * bps / 10_000 ).
func CalculateCostMicros(pricing domain.ModelPricing, u Usage, group string) int64 {
	inTok := clampZero(u.InputTokens)
	readTok := clampZero(u.CacheReadTokens)
	writeTok := clampZero(u.CacheWriteTokens)
	outTok := clampZero(u.OutputTokens)

	uncached := inTok - readTok - writeTok
	if uncached < 0 {
		uncached = 0
	}

	// Each rate is micro-dollars per 1,000,000 tokens.
	// Sum of (tokens * rate) has scale 10^6 micro-dollars (i.e. pico-dollars).
	rawPico := int64(uncached)*pricing.InputPer1MMicros +
		int64(readTok)*pricing.CacheReadPer1MMicros +
		int64(writeTok)*pricing.CacheWritePer1MMicros +
		int64(outTok)*pricing.OutputPer1MMicros

	// Round half-up when dividing by 1,000,000 to convert pico-dollars to micro-dollars.
	baseMicros := (rawPico + 500_000) / 1_000_000
	bps := GroupMultiplierBps(group)
	return (baseMicros*bps + 5_000) / 10_000
}

func clampZero(n int) int {
	if n < 0 {
		return 0
	}
	return n
}
