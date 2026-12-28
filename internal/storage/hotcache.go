package storage

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/router"
)

const hotCacheTTL = 5 * time.Second

// hotCache holds short-TTL read-through snapshots of read-heavy, write-rare gateway metadata
// (settings, channels, model pricing, active API key metadata) with instant invalidation on any mutation.
type hotCache struct {
	mu sync.RWMutex

	hasSettings bool
	settings    domain.WorkspaceSettings
	settingsExp time.Time

	hasChannels bool
	channels    []domain.Channel
	routeIndex  *router.ChannelIndex
	channelsExp time.Time

	hasModels bool
	models    map[string]domain.ModelPricing
	modelsExp time.Time

	apiKeys map[string]cachedAPIKey

	onPublish func(scope string)
}

type cachedAPIKey struct {
	key domain.APIKey
	exp time.Time
}

func newHotCache() *hotCache {
	return &hotCache{
		apiKeys: make(map[string]cachedAPIKey, 128),
	}
}

func (c *hotCache) setPublisher(fn func(scope string)) {
	c.mu.Lock()
	c.onPublish = fn
	c.mu.Unlock()
}

func (c *hotCache) publish(scope string) {
	c.mu.RLock()
	fn := c.onPublish
	c.mu.RUnlock()
	if fn != nil {
		fn(scope)
	}
}

// invalidateLocal clears local L1 cache entries without re-broadcasting (called by Pub/Sub listener).
func (c *hotCache) invalidateLocal(scope string) {
	c.mu.Lock()
	switch scope {
	case "settings":
		c.hasSettings = false
	case "channels":
		c.hasChannels = false
	case "models":
		c.hasModels = false
	case "keys":
		clear(c.apiKeys)
	case "all":
		c.hasSettings = false
		c.hasChannels = false
		c.hasModels = false
		clear(c.apiKeys)
	}
	c.mu.Unlock()
}

func (c *hotCache) invalidateSettings() {
	c.invalidateLocal("settings")
	c.publish("settings")
}

func (c *hotCache) invalidateChannels() {
	c.invalidateLocal("channels")
	c.publish("channels")
}

func (c *hotCache) invalidateModels() {
	c.invalidateLocal("models")
	c.publish("models")
}

func (c *hotCache) invalidateAllAPIKeys() {
	c.invalidateLocal("keys")
	c.publish("keys")
}

func (c *hotCache) getSettings(now time.Time) (domain.WorkspaceSettings, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.hasSettings && now.Before(c.settingsExp) {
		return c.settings, true
	}
	return domain.WorkspaceSettings{}, false
}

func (c *hotCache) setSettings(ws domain.WorkspaceSettings, now time.Time) {
	c.mu.Lock()
	c.settings = ws
	c.hasSettings = true
	c.settingsExp = now.Add(hotCacheTTL)
	c.mu.Unlock()
}

func (c *hotCache) getChannels(now time.Time) ([]domain.Channel, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.hasChannels && now.Before(c.channelsExp) {
		return c.channels, true
	}
	return nil, false
}

func (c *hotCache) getRouteIndex(now time.Time) (*router.ChannelIndex, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.hasChannels && c.routeIndex != nil && now.Before(c.channelsExp) {
		return c.routeIndex, true
	}
	return nil, false
}

func (c *hotCache) setChannels(chs []domain.Channel, now time.Time) *router.ChannelIndex {
	cp := make([]domain.Channel, len(chs))
	copy(cp, chs)
	idx := router.NewChannelIndex(cp)
	c.mu.Lock()
	c.channels = cp
	c.routeIndex = idx
	c.hasChannels = true
	c.channelsExp = now.Add(hotCacheTTL)
	c.mu.Unlock()
	return idx
}

func (c *hotCache) getModel(id string, now time.Time) (domain.ModelPricing, bool, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.hasModels || !now.Before(c.modelsExp) {
		return domain.ModelPricing{}, false, false
	}
	m, ok := c.models[strings.ToLower(strings.TrimSpace(id))]
	return m, ok, true
}

func (c *hotCache) setModels(items []domain.ModelPricing, now time.Time) {
	mp := make(map[string]domain.ModelPricing, len(items))
	for _, m := range items {
		mp[strings.ToLower(strings.TrimSpace(m.ID))] = m
	}
	c.mu.Lock()
	c.models = mp
	c.hasModels = true
	c.modelsExp = now.Add(hotCacheTTL)
	c.mu.Unlock()
}

func (c *hotCache) getAPIKey(hash string, now time.Time) (domain.APIKey, bool) {
	c.mu.RLock()
	entry, ok := c.apiKeys[hash]
	c.mu.RUnlock()
	if ok && now.Before(entry.exp) {
		return entry.key, true
	}
	return domain.APIKey{}, false
}

func (c *hotCache) setAPIKey(hash string, k domain.APIKey, now time.Time) {
	c.mu.Lock()
	if len(c.apiKeys) > 4096 {
		clear(c.apiKeys)
	}
	c.apiKeys[hash] = cachedAPIKey{key: k, exp: now.Add(hotCacheTTL)}
	c.mu.Unlock()
}

// ── Micro-Batched Ledger & Uncapped Settlement Flusher ───────────────────────

type pendingSettlement struct {
	keyID        string
	userID       string
	actualMicros int64
}

type writeBatcher struct {
	store *SQLStore

	mu          sync.Mutex
	logs        []domain.UsageLog
	settlements []pendingSettlement
	closed      bool

	flushReq chan struct{}
	done     chan struct{}
	flushMu  sync.Mutex
}

func newWriteBatcher(s *SQLStore) *writeBatcher {
	b := &writeBatcher{
		store:       s,
		logs:        make([]domain.UsageLog, 0, 256),
		settlements: make([]pendingSettlement, 0, 256),
		flushReq:    make(chan struct{}, 1),
		done:        make(chan struct{}),
	}
	go b.loop()
	return b
}

func (b *writeBatcher) enqueueLog(entry domain.UsageLog) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		_ = b.store.appendUsageLogDirect(context.Background(), entry)
		return
	}
	b.logs = append(b.logs, entry)
	shouldKick := len(b.logs) >= 128
	b.mu.Unlock()
	if shouldKick {
		select {
		case b.flushReq <- struct{}{}:
		default:
		}
	}
}

func (b *writeBatcher) enqueueSettlement(keyID, userID string, actualMicros int64) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		_ = b.store.settleKeyQuotaDirect(context.Background(), keyID, userID, 0, actualMicros)
		return
	}
	b.settlements = append(b.settlements, pendingSettlement{keyID: keyID, userID: userID, actualMicros: actualMicros})
	shouldKick := len(b.settlements) >= 128
	b.mu.Unlock()
	if shouldKick {
		select {
		case b.flushReq <- struct{}{}:
		default:
		}
	}
}

func (b *writeBatcher) loop() {
	defer close(b.done)
	ticker := time.NewTicker(15 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			b.Flush()
		case <-b.flushReq:
			b.Flush()
			b.mu.Lock()
			isClosed := b.closed
			b.mu.Unlock()
			if isClosed {
				return
			}
		}
	}
}

// Flush synchronously drains all buffered usage logs and uncapped settlements in a single SQL transaction,
// guaranteeing immediate read-after-write consistency on any read endpoint or shutdown.
func (b *writeBatcher) Flush() {
	b.flushMu.Lock()
	defer b.flushMu.Unlock()

	b.mu.Lock()
	if len(b.logs) == 0 && len(b.settlements) == 0 {
		b.mu.Unlock()
		return
	}
	logs := b.logs
	settlements := b.settlements
	b.logs = make([]domain.UsageLog, 0, 256)
	b.settlements = make([]pendingSettlement, 0, 256)
	b.mu.Unlock()

	_ = b.store.flushBatchTx(context.Background(), logs, settlements)
}

func (b *writeBatcher) Close() {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	select {
	case b.flushReq <- struct{}{}:
	default:
	}
	<-b.done
	b.Flush()
}
