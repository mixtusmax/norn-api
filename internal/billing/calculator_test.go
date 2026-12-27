package billing

import (
	"testing"

	"github.com/mixtusmax/norn-api/internal/domain"
)

func TestCalculateCostMicrosExactPromptCache(t *testing.T) {
	pricing := domain.ModelPricing{
		ID:                    "claude-sonnet-4-6",
		InputPer1MMicros:      3_000_000, // $3.00 / 1M
		OutputPer1MMicros:     15_000_000, // $15.00 / 1M
		CacheReadPer1MMicros:  300_000, // $0.30 / 1M
		CacheWritePer1MMicros: 3_750_000, // $3.75 / 1M
	}

	// 1M input (800k cache read, 100k cache write, 100k uncached) + 100k output:
	// uncached: 0.1 * 3.00 = $0.30 (300,000)
	// cache_read: 0.8 * 0.30 = $0.24 (240,000)
	// cache_write: 0.1 * 3.75 = $0.375 (375,000)
	// output: 0.1 * 15.00 = $1.50 (1,500,000)
	// total = $2.415 = 2,415,000 micros
	got := CalculateCostMicros(pricing, Usage{
		InputTokens:      1_000_000,
		CacheReadTokens:  800_000,
		CacheWriteTokens: 100_000,
		OutputTokens:     100_000,
	}, "default")
	if got != 2_415_000 {
		t.Fatalf("expected 2,415,000 micros, got %d", got)
	}

	// Enterprise 0.85x: 2,415,000 * 0.85 = 2,052,750 micros
	ent := CalculateCostMicros(pricing, Usage{
		InputTokens:      1_000_000,
		CacheReadTokens:  800_000,
		CacheWriteTokens: 100_000,
		OutputTokens:     100_000,
	}, "enterprise")
	if ent != 2_052_750 {
		t.Fatalf("expected 2,052,750 enterprise micros, got %d", ent)
	}
}

func TestCalculateCostMicrosClampsProviderQuirks(t *testing.T) {
	pricing := domain.ModelPricing{
		InputPer1MMicros:     3_000_000,
		CacheReadPer1MMicros: 300_000,
		OutputPer1MMicros:    15_000_000,
	}
	// CacheRead > Input and negative Output must never produce negative cost
	got := CalculateCostMicros(pricing, Usage{
		InputTokens:     100,
		CacheReadTokens: 1_000,
		OutputTokens:    -50,
	}, "default")
	if got != 300 {
		t.Fatalf("expected clamped cost 300 micros (1000 cache read @ $0.30/1M), got %d", got)
	}
}
