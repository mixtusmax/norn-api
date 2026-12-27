package storage

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/mixtusmax/norn-api/internal/config"
	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/security"
)

func openTestStore(t *testing.T) *SQLStore {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "norn-test.db")
	st, err := Open(context.Background(), config.Config{
		SiteName:        "Norn API",
		PublicOrigin:    "http://localhost:3080",
		DataFile:        dbPath,
		FailoverBudget:  2,
		StickyWindowSec: 900,
	})
	if err != nil {
		t.Fatalf("Open test store failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestAtomicRootSetupConcurrencyLock(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	initBefore, err := st.IsInitialized(ctx)
	if err != nil || initBefore {
		t.Fatalf("expected uninitialized store, got init=%v err=%v", initBefore, err)
	}

	hash, _ := security.HashPassword("AdminPass123!")
	var successes int32
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := st.CreateRootAdminOnce(ctx, domain.User{
				ID:           security.GenerateID("usr"),
				Username:     "rootadmin",
				Email:        "root@norn.dev",
				PasswordHash: hash,
			}, "Norn Prod", "https://api.norn.dev")
			if err == nil {
				atomic.AddInt32(&successes, 1)
			}
		}(i)
	}
	wg.Wait()

	if successes != 1 {
		t.Fatalf("expected exactly 1 root setup success under concurrency, got %d", successes)
	}
	initAfter, _ := st.IsInitialized(ctx)
	if !initAfter {
		t.Fatal("expected initialized=true after setup")
	}
}

func TestAtomicConcurrentQuotaReservationNoOverspend(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	hash, _ := security.HashPassword("AdminPass123!")
	u, err := st.CreateRootAdminOnce(ctx, domain.User{
		ID: "usr_1", Username: "admin", Email: "admin@norn.dev", PasswordHash: hash,
	}, "Norn", "http://localhost:3080")
	if err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	_, masked, digest, _ := security.GenerateAPIKey()
	// Hard cap = $0.10 (100,000 micros). Each reservation = $0.03 (30,000 micros) -> at most 3 concurrent must succeed!
	key, err := st.CreateAPIKey(ctx, domain.APIKey{
		ID:            "key_cap",
		UserID:        u.ID,
		Name:          "capped-key",
		Prefix:        masked,
		KeyHash:       digest,
		TenantGroup:   "default",
		AllowedModels: []string{"*"},
		CapMicros:     100_000,
		RPMLimit:      600,
	})
	if err != nil {
		t.Fatalf("CreateAPIKey failed: %v", err)
	}

	var allowed int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := st.ReserveKeyQuota(ctx, key.ID, 30_000); err == nil {
				atomic.AddInt32(&allowed, 1)
			}
		}()
	}
	wg.Wait()

	if allowed != 3 {
		t.Fatalf("expected exactly 3 reservations within 100k micro cap (3x30k=90k), got %d", allowed)
	}

	// Settle one reservation with actual 10k micros -> frees 20k micros -> total 70k -> 1 more 30k reservation now fits!
	if err := st.SettleKeyQuota(ctx, key.ID, u.ID, 30_000, 10_000); err != nil {
		t.Fatalf("SettleKeyQuota failed: %v", err)
	}
	if err := st.ReserveKeyQuota(ctx, key.ID, 30_000); err != nil {
		t.Fatalf("expected reservation to succeed after partial refund settlement: %v", err)
	}
}

func TestChannelPreserveEncryptedKeyOnBlankEdit(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	ch, err := st.CreateChannel(ctx, domain.Channel{
		ID:           "chn_1",
		Name:         "anthropic-primary",
		Provider:     "anthropic",
		Protocol:     domain.ProtocolAnthropic,
		BaseURL:      "https://api.anthropic.com",
		EncryptedKey: "v1:aabb:ccdd",
		KeyHint:      "••••9999",
		Groups:       []string{"default"},
		Models:       []string{"claude-*"},
		Status:       domain.ChannelHealthy,
		StatusDetail: "Healthy",
		Priority:     10,
		Weight:       100,
	})
	if err != nil {
		t.Fatalf("CreateChannel failed: %v", err)
	}

	ch.Weight = 50
	ch.EncryptedKey = ""
	updated, err := st.UpdateChannel(ctx, ch, true)
	if err != nil {
		t.Fatalf("UpdateChannel preserveKey=true failed: %v", err)
	}
	if updated.EncryptedKey != "v1:aabb:ccdd" || updated.Weight != 50 {
		t.Fatalf("expected preserved key and updated weight=50, got key=%q weight=%d", updated.EncryptedKey, updated.Weight)
	}
}
