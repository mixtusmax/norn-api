package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"

	"github.com/mixtusmax/norn-api/internal/cluster"
	"github.com/mixtusmax/norn-api/internal/config"
	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/router"
)

// SQLStore implements Store over either zero-CGO SQLite (default) or PostgreSQL (when NORN_DATABASE_URL is set),
// with optional Redis cluster coordination and ClickHouse async log offloading for 1M+ RPM deployments.
type SQLStore struct {
	db          *sql.DB
	postgres    bool
	cache       *hotCache
	ledger      *quotaLedger
	batch       *writeBatcher
	chSink      *ClickHouseSink
	coord       *cluster.RedisCoordinator
	coordCancel context.CancelFunc
}

// Open initializes the configured database backend, applies idempotent migrations, and seeds defaults.
func Open(ctx context.Context, cfg config.Config) (*SQLStore, error) {
	var (
		db       *sql.DB
		postgres bool
		err      error
	)
	if cfg.DatabaseURL != "" {
		postgres = true
		db, err = sql.Open("pgx", cfg.DatabaseURL)
		if err != nil {
			return nil, fmt.Errorf("open postgres: %w", err)
		}
		db.SetMaxOpenConns(32)
		db.SetMaxIdleConns(8)
	} else {
		path := cfg.DataFile
		if path == "" {
			path = ":memory:"
		} else if path != ":memory:" {
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return nil, fmt.Errorf("create sqlite dir: %w", err)
			}
		}
		dsn := path
		if path != ":memory:" {
			dsn = path + "?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=cache_size(-32000)&_pragma=temp_store(MEMORY)&_pragma=mmap_size(268435456)"
		} else {
			dsn = "file::memory:?cache=shared&_pragma=foreign_keys(ON)"
		}
		db, err = sql.Open("sqlite", dsn)
		if err != nil {
			return nil, fmt.Errorf("open sqlite: %w", err)
		}
		// Single writer pool prevents SQLITE_BUSY under concurrent race tests while WAL + hotCache + writeBatcher handle ultra-high throughput.
		db.SetMaxOpenConns(1)
	}

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	s := &SQLStore{db: db, postgres: postgres, cache: newHotCache()}
	s.ledger = newQuotaLedger(s)
	if err := s.migrate(ctx, cfg); err != nil {
		_ = db.Close()
		return nil, err
	}
	if cfg.ClickHouseURL != "" {
		sink, err := NewClickHouseSink(ClickHouseConfig{
			Endpoint: cfg.ClickHouseURL,
			Table:    cfg.ClickHouseTable,
			User:     cfg.ClickHouseUser,
			Password: cfg.ClickHousePassword,
		})
		if err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("init clickhouse sink: %w", err)
		}
		s.chSink = sink
	}
	if cfg.RedisURL != "" {
		rc, err := cluster.NewRedisCoordinator(ctx, cfg.RedisURL)
		if err != nil {
			if s.chSink != nil {
				_ = s.chSink.Close()
			}
			_ = db.Close()
			return nil, fmt.Errorf("init redis coordinator: %w", err)
		}
		s.coord = rc
		subCtx, subCancel := context.WithCancel(context.Background())
		s.coordCancel = subCancel
		s.cache.setPublisher(func(scope string) {
			go func() {
				pCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = rc.PublishInvalidate(pCtx, scope)
			}()
		})
		rc.SubscribeInvalidations(subCtx, func(scope string) {
			s.cache.invalidateLocal(scope)
		})
	}
	s.batch = newWriteBatcher(s)
	return s, nil
}

// Coordinator returns the optional multi-node Redis coordinator when NORN_REDIS_URL is configured.
func (s *SQLStore) Coordinator() *cluster.RedisCoordinator {
	return s.coord
}

func (s *SQLStore) Close() error {
	if s.batch != nil {
		s.batch.Close()
	}
	if s.ledger != nil {
		s.ledger.ReturnAllLeases()
	}
	if s.chSink != nil {
		_ = s.chSink.Close()
	}
	if s.coordCancel != nil {
		s.coordCancel()
	}
	if s.coord != nil {
		_ = s.coord.Close()
	}
	return s.db.Close()
}
func (s *SQLStore) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }
func (s *SQLStore) Dialect() string {
	if s.postgres {
		return "postgresql"
	}
	return "sqlite"
}

// q rewrites '?' placeholders to '$1, $2, ...' when running against PostgreSQL.
func (s *SQLStore) q(query string) string {
	if !s.postgres {
		return query
	}
	var sb strings.Builder
	sb.Grow(len(query) + 16)
	idx := 1
	for i := 0; i < len(query); i++ {
		if query[i] == '?' {
			sb.WriteByte('$')
			sb.WriteString(strconv.Itoa(idx))
			idx++
		} else {
			sb.WriteByte(query[i])
		}
	}
	return sb.String()
}

func (s *SQLStore) migrate(ctx context.Context, cfg config.Config) error {
	int64Type := "INTEGER"
	if s.postgres {
		int64Type = "BIGINT"
	}
	stmts := []string{
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			username TEXT UNIQUE NOT NULL,
			email TEXT UNIQUE NOT NULL,
			role TEXT NOT NULL,
			tenant_group TEXT NOT NULL DEFAULT 'default',
			password_hash TEXT NOT NULL,
			balance_micros %s NOT NULL DEFAULT 0,
			spent_micros %s NOT NULL DEFAULT 0,
			active INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`, int64Type, int64Type),
		`CREATE TABLE IF NOT EXISTS auth_sessions (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			token_hash TEXT UNIQUE NOT NULL,
			user_agent TEXT NOT NULL DEFAULT '',
			ip_addr TEXT NOT NULL DEFAULT '',
			expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS channels (
			id TEXT PRIMARY KEY,
			name TEXT UNIQUE NOT NULL,
			provider TEXT NOT NULL,
			protocol TEXT NOT NULL,
			base_url TEXT NOT NULL,
			encrypted_key TEXT NOT NULL,
			key_hint TEXT NOT NULL,
			groups_json TEXT NOT NULL,
			models_json TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'healthy',
			status_detail TEXT NOT NULL DEFAULT 'Healthy',
			priority INTEGER NOT NULL DEFAULT 10,
			weight INTEGER NOT NULL DEFAULT 100,
			median_ttft_ms INTEGER NOT NULL DEFAULT 0,
			fail_streak INTEGER NOT NULL DEFAULT 0,
			cooldown_until TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS api_keys (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			name TEXT NOT NULL,
			prefix TEXT NOT NULL,
			key_hash TEXT UNIQUE NOT NULL,
			tenant_group TEXT NOT NULL DEFAULT 'default',
			allowed_models_json TEXT NOT NULL,
			spent_micros %s NOT NULL DEFAULT 0,
			reserved_micros %s NOT NULL DEFAULT 0,
			cap_micros %s NOT NULL DEFAULT 0,
			rpm_limit INTEGER NOT NULL DEFAULT 120,
			active INTEGER NOT NULL DEFAULT 1,
			last_used_at TEXT,
			created_at TEXT NOT NULL
		)`, int64Type, int64Type, int64Type),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS model_pricing (
			id TEXT PRIMARY KEY,
			provider TEXT NOT NULL,
			context_window TEXT NOT NULL,
			input_per_1m_micros %s NOT NULL,
			output_per_1m_micros %s NOT NULL,
			cache_read_per_1m_micros %s NOT NULL,
			cache_write_per_1m_micros %s NOT NULL,
			capabilities_json TEXT NOT NULL,
			protocols_json TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`, int64Type, int64Type, int64Type, int64Type),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS usage_logs (
			id TEXT PRIMARY KEY,
			created_at TEXT NOT NULL,
			user_id TEXT NOT NULL,
			api_key_id TEXT NOT NULL,
			api_key_name TEXT NOT NULL,
			model TEXT NOT NULL,
			channel_id TEXT NOT NULL,
			channel_name TEXT NOT NULL,
			inbound_protocol TEXT NOT NULL,
			status_code INTEGER NOT NULL,
			status_label TEXT NOT NULL,
			retried INTEGER NOT NULL DEFAULT 0,
			ttft_ms INTEGER NOT NULL DEFAULT 0,
			duration_ms INTEGER NOT NULL DEFAULT 0,
			input_tokens INTEGER NOT NULL DEFAULT 0,
			cache_read_tokens INTEGER NOT NULL DEFAULT 0,
			cache_write_tokens INTEGER NOT NULL DEFAULT 0,
			output_tokens INTEGER NOT NULL DEFAULT 0,
			cost_micros %s NOT NULL DEFAULT 0,
			error_summary TEXT NOT NULL DEFAULT ''
		)`, int64Type),
		`CREATE INDEX IF NOT EXISTS idx_usage_logs_created_at ON usage_logs (created_at DESC)`,
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS usage_hourly_rollups (
			bucket_ts TEXT NOT NULL,
			user_id TEXT NOT NULL,
			model TEXT NOT NULL,
			requests INTEGER NOT NULL DEFAULT 0,
			success_requests INTEGER NOT NULL DEFAULT 0,
			error_requests INTEGER NOT NULL DEFAULT 0,
			input_tokens %s NOT NULL DEFAULT 0,
			cache_read_tokens %s NOT NULL DEFAULT 0,
			cache_write_tokens %s NOT NULL DEFAULT 0,
			output_tokens %s NOT NULL DEFAULT 0,
			cost_micros %s NOT NULL DEFAULT 0,
			ttft_sum_ms %s NOT NULL DEFAULT 0,
			ttft_count INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (bucket_ts, user_id, model)
		)`, int64Type, int64Type, int64Type, int64Type, int64Type, int64Type),
		`CREATE INDEX IF NOT EXISTS idx_usage_hourly_user_bucket ON usage_hourly_rollups (user_id, bucket_ts DESC)`,
		`CREATE TABLE IF NOT EXISTS workspace_settings (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			site_name TEXT NOT NULL DEFAULT 'Norn API',
			public_origin TEXT NOT NULL,
			retry_budget INTEGER NOT NULL DEFAULT 2,
			sticky_window_sec INTEGER NOT NULL DEFAULT 900,
			enable_failover INTEGER NOT NULL DEFAULT 1,
			preserve_cache_breakpoints INTEGER NOT NULL DEFAULT 1,
			model_alias_rewrite INTEGER NOT NULL DEFAULT 1,
			strict_tool_schema INTEGER NOT NULL DEFAULT 1,
			strip_reasoning_legacy INTEGER NOT NULL DEFAULT 0,
			zero_log_pii_redaction INTEGER NOT NULL DEFAULT 1,
			model_aliases_json TEXT NOT NULL DEFAULT '{"claude-3-5-sonnet":"claude-sonnet-4-6","gpt-4o":"gpt-5.2-codex"}',
			updated_at TEXT NOT NULL
		)`,
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS wallet_transactions (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			created_at TEXT NOT NULL,
			tx_type TEXT NOT NULL,
			reference TEXT NOT NULL,
			delta_micros %s NOT NULL,
			balance_micros %s NOT NULL
		)`, int64Type, int64Type),
		`CREATE INDEX IF NOT EXISTS idx_wallet_tx_user_created ON wallet_transactions (user_id, created_at DESC)`,
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS vouchers (
			code TEXT PRIMARY KEY,
			value_micros %s NOT NULL CHECK (value_micros > 0),
			status TEXT NOT NULL DEFAULT 'unused',
			created_by TEXT NOT NULL,
			created_at TEXT NOT NULL,
			redeemed_by TEXT NOT NULL DEFAULT '',
			redeemed_at TEXT
		)`, int64Type),
		`CREATE TABLE IF NOT EXISTS security_audit_logs (
			id TEXT PRIMARY KEY,
			created_at TEXT NOT NULL,
			user_id TEXT NOT NULL,
			actor_name TEXT NOT NULL,
			category TEXT NOT NULL,
			action TEXT NOT NULL,
			detail TEXT NOT NULL DEFAULT '',
			ip_addr TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_logs_created ON security_audit_logs (created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS alert_deliveries (
			id TEXT PRIMARY KEY,
			created_at TEXT NOT NULL,
			event TEXT NOT NULL,
			target_url TEXT NOT NULL,
			status_code INTEGER NOT NULL DEFAULT 0,
			success INTEGER NOT NULL DEFAULT 0,
			summary TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_alert_deliveries_created ON alert_deliveries (created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS invite_codes (
			code TEXT PRIMARY KEY,
			created_by_user_id TEXT NOT NULL,
			created_by_name TEXT NOT NULL,
			max_uses INTEGER NOT NULL CHECK (max_uses >= 1),
			used_count INTEGER NOT NULL DEFAULT 0,
			active INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS oauth_identities (
			provider TEXT NOT NULL,
			provider_subject TEXT NOT NULL,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			email TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			PRIMARY KEY (provider, provider_subject)
		)`,
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS payment_orders (
			id TEXT PRIMARY KEY,
			external_id TEXT NOT NULL UNIQUE,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			provider TEXT NOT NULL,
			amount_micros %s NOT NULL CHECK (amount_micros > 0),
			currency TEXT NOT NULL DEFAULT 'usd',
			status TEXT NOT NULL DEFAULT 'pending',
			checkout_url TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			paid_at TEXT
		)`, int64Type),
		`CREATE INDEX IF NOT EXISTS idx_payment_orders_user_created ON payment_orders (user_id, created_at DESC)`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("migration failed: %w", err)
		}
	}

	// Backward-compatible idempotent column additions for existing Feature 001 databases
	alterCols := []string{
		fmt.Sprintf(`ALTER TABLE users ADD COLUMN quota_micros %s NOT NULL DEFAULT 0`, int64Type),
		`ALTER TABLE users ADD COLUMN totp_secret_enc TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE users ADD COLUMN totp_enabled INTEGER NOT NULL DEFAULT 0`,
		fmt.Sprintf(`ALTER TABLE users ADD COLUMN totp_last_step %s NOT NULL DEFAULT 0`, int64Type),
		`ALTER TABLE users ADD COLUMN last_seen_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE workspace_settings ADD COLUMN model_alias_rewrite INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE workspace_settings ADD COLUMN strict_tool_schema INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE workspace_settings ADD COLUMN strip_reasoning_legacy INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE workspace_settings ADD COLUMN zero_log_pii_redaction INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE workspace_settings ADD COLUMN model_aliases_json TEXT NOT NULL DEFAULT '{"claude-3-5-sonnet":"claude-sonnet-4-6","gpt-4o":"gpt-5.2-codex"}'`,
		`ALTER TABLE workspace_settings ADD COLUMN health_probe_interval_sec INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE workspace_settings ADD COLUMN alert_webhook_url TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE workspace_settings ADD COLUMN alert_webhook_secret_enc TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE workspace_settings ADD COLUMN alert_low_balance_usd REAL NOT NULL DEFAULT 0`,
		`ALTER TABLE workspace_settings ADD COLUMN allow_self_registration INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE workspace_settings ADD COLUMN require_invite_code INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE workspace_settings ADD COLUMN signup_bonus_usd REAL NOT NULL DEFAULT 0`,
		`ALTER TABLE workspace_settings ADD COLUMN referral_bonus_usd REAL NOT NULL DEFAULT 0`,
	}
	for _, stmt := range alterCols {
		_, _ = s.db.ExecContext(ctx, stmt) // ignore duplicate-column errors on already-migrated DBs
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx, s.q(`
		INSERT INTO workspace_settings (id, site_name, public_origin, retry_budget, sticky_window_sec, enable_failover, preserve_cache_breakpoints, updated_at)
		VALUES (1, ?, ?, ?, ?, 1, 1, ?)
		ON CONFLICT (id) DO NOTHING`),
		cfg.SiteName, cfg.PublicOrigin, cfg.FailoverBudget, cfg.StickyWindowSec, now,
	)
	if err != nil {
		return fmt.Errorf("seed workspace settings: %w", err)
	}

	return s.seedDefaultModels(ctx, now)
}

func (s *SQLStore) seedDefaultModels(ctx context.Context, now string) error {
	defaults := []domain.ModelPricing{
		// Anthropic
		{ID: "claude-opus-4-6", Provider: "Anthropic", ContextWindow: "200K", InputPer1MMicros: 15_000_000, OutputPer1MMicros: 75_000_000, CacheReadPer1MMicros: 1_500_000, CacheWritePer1MMicros: 18_750_000, Capabilities: []string{"Vision", "Tools", "Reasoning", "Coding", "Cache"}, Protocols: []string{"Anthropic Messages", "OpenAI Chat", "Responses"}},
		{ID: "claude-sonnet-4-6", Provider: "Anthropic", ContextWindow: "200K", InputPer1MMicros: 3_000_000, OutputPer1MMicros: 15_000_000, CacheReadPer1MMicros: 300_000, CacheWritePer1MMicros: 3_750_000, Capabilities: []string{"Vision", "Tools", "Reasoning", "Coding", "Cache"}, Protocols: []string{"Anthropic Messages", "OpenAI Chat", "Responses"}},
		{ID: "claude-haiku-4-5", Provider: "Anthropic", ContextWindow: "200K", InputPer1MMicros: 800_000, OutputPer1MMicros: 4_000_000, CacheReadPer1MMicros: 80_000, CacheWritePer1MMicros: 1_000_000, Capabilities: []string{"Vision", "Tools", "Cache"}, Protocols: []string{"Anthropic Messages", "OpenAI Chat"}},

		// OpenAI
		{ID: "gpt-5", Provider: "OpenAI", ContextWindow: "400K", InputPer1MMicros: 1_250_000, OutputPer1MMicros: 10_000_000, CacheReadPer1MMicros: 125_000, CacheWritePer1MMicros: 1_250_000, Capabilities: []string{"Vision", "Tools", "Reasoning", "Coding", "Cache"}, Protocols: []string{"OpenAI Responses", "OpenAI Chat"}},
		{ID: "gpt-5.2-codex", Provider: "OpenAI", ContextWindow: "400K", InputPer1MMicros: 2_500_000, OutputPer1MMicros: 10_000_000, CacheReadPer1MMicros: 250_000, CacheWritePer1MMicros: 2_500_000, Capabilities: []string{"Tools", "Reasoning", "Coding", "Cache"}, Protocols: []string{"OpenAI Responses", "OpenAI Chat"}},
		{ID: "gpt-4.1", Provider: "OpenAI", ContextWindow: "1M", InputPer1MMicros: 2_000_000, OutputPer1MMicros: 8_000_000, CacheReadPer1MMicros: 500_000, CacheWritePer1MMicros: 2_000_000, Capabilities: []string{"Vision", "Tools", "Coding", "Cache"}, Protocols: []string{"OpenAI Chat", "Responses"}},
		{ID: "gpt-4.1-mini", Provider: "OpenAI", ContextWindow: "1M", InputPer1MMicros: 400_000, OutputPer1MMicros: 1_600_000, CacheReadPer1MMicros: 100_000, CacheWritePer1MMicros: 400_000, Capabilities: []string{"Vision", "Tools", "Cache"}, Protocols: []string{"OpenAI Chat", "Responses"}},
		{ID: "o3", Provider: "OpenAI", ContextWindow: "200K", InputPer1MMicros: 2_000_000, OutputPer1MMicros: 8_000_000, CacheReadPer1MMicros: 500_000, CacheWritePer1MMicros: 2_000_000, Capabilities: []string{"Vision", "Tools", "Reasoning", "Cache"}, Protocols: []string{"OpenAI Responses", "OpenAI Chat"}},
		{ID: "o4-mini", Provider: "OpenAI", ContextWindow: "200K", InputPer1MMicros: 1_100_000, OutputPer1MMicros: 4_400_000, CacheReadPer1MMicros: 275_000, CacheWritePer1MMicros: 1_100_000, Capabilities: []string{"Vision", "Tools", "Reasoning", "Coding", "Cache"}, Protocols: []string{"OpenAI Responses", "OpenAI Chat"}},
		{ID: "text-embedding-3-small", Provider: "OpenAI", ContextWindow: "8K", InputPer1MMicros: 20_000, OutputPer1MMicros: 0, CacheReadPer1MMicros: 0, CacheWritePer1MMicros: 0, Capabilities: []string{"Embeddings"}, Protocols: []string{"OpenAI Embeddings"}},
		{ID: "text-embedding-3-large", Provider: "OpenAI", ContextWindow: "8K", InputPer1MMicros: 130_000, OutputPer1MMicros: 0, CacheReadPer1MMicros: 0, CacheWritePer1MMicros: 0, Capabilities: []string{"Embeddings"}, Protocols: []string{"OpenAI Embeddings"}},

		// Google
		{ID: "gemini-2.5-pro", Provider: "Google", ContextWindow: "1M", InputPer1MMicros: 1_250_000, OutputPer1MMicros: 10_000_000, CacheReadPer1MMicros: 310_000, CacheWritePer1MMicros: 1_250_000, Capabilities: []string{"Vision", "Tools", "Reasoning", "Coding", "Cache"}, Protocols: []string{"Gemini Native", "OpenAI Chat"}},
		{ID: "gemini-2.5-flash", Provider: "Google", ContextWindow: "1M", InputPer1MMicros: 150_000, OutputPer1MMicros: 600_000, CacheReadPer1MMicros: 37_500, CacheWritePer1MMicros: 150_000, Capabilities: []string{"Vision", "Tools", "Reasoning", "Cache"}, Protocols: []string{"Gemini Native", "OpenAI Chat"}},
		{ID: "gemini-embedding-001", Provider: "Google", ContextWindow: "2K", InputPer1MMicros: 150_000, OutputPer1MMicros: 0, CacheReadPer1MMicros: 0, CacheWritePer1MMicros: 0, Capabilities: []string{"Embeddings"}, Protocols: []string{"Gemini Native", "OpenAI Embeddings"}},

		// DeepSeek
		{ID: "deepseek-r1", Provider: "DeepSeek", ContextWindow: "128K", InputPer1MMicros: 550_000, OutputPer1MMicros: 2_190_000, CacheReadPer1MMicros: 140_000, CacheWritePer1MMicros: 550_000, Capabilities: []string{"Reasoning", "Coding", "Cache"}, Protocols: []string{"OpenAI Chat", "Anthropic Messages"}},
		{ID: "deepseek-chat", Provider: "DeepSeek", ContextWindow: "128K", InputPer1MMicros: 270_000, OutputPer1MMicros: 1_100_000, CacheReadPer1MMicros: 70_000, CacheWritePer1MMicros: 270_000, Capabilities: []string{"Tools", "Coding", "Cache"}, Protocols: []string{"OpenAI Chat", "Anthropic Messages"}},

		// xAI
		{ID: "grok-3", Provider: "xAI", ContextWindow: "131K", InputPer1MMicros: 3_000_000, OutputPer1MMicros: 15_000_000, CacheReadPer1MMicros: 750_000, CacheWritePer1MMicros: 3_000_000, Capabilities: []string{"Tools", "Reasoning", "Coding", "Cache"}, Protocols: []string{"OpenAI Chat"}},
		{ID: "grok-3-mini", Provider: "xAI", ContextWindow: "131K", InputPer1MMicros: 300_000, OutputPer1MMicros: 500_000, CacheReadPer1MMicros: 75_000, CacheWritePer1MMicros: 300_000, Capabilities: []string{"Tools", "Reasoning", "Cache"}, Protocols: []string{"OpenAI Chat"}},

		// Alibaba Qwen
		{ID: "qwen3-235b-a22b", Provider: "Alibaba", ContextWindow: "128K", InputPer1MMicros: 400_000, OutputPer1MMicros: 1_600_000, CacheReadPer1MMicros: 100_000, CacheWritePer1MMicros: 400_000, Capabilities: []string{"Tools", "Reasoning", "Coding", "Cache"}, Protocols: []string{"OpenAI Chat"}},
		{ID: "qwen-max", Provider: "Alibaba", ContextWindow: "128K", InputPer1MMicros: 1_600_000, OutputPer1MMicros: 6_400_000, CacheReadPer1MMicros: 400_000, CacheWritePer1MMicros: 1_600_000, Capabilities: []string{"Tools", "Vision", "Cache"}, Protocols: []string{"OpenAI Chat"}},
		{ID: "qwen-coder-plus", Provider: "Alibaba", ContextWindow: "128K", InputPer1MMicros: 500_000, OutputPer1MMicros: 2_000_000, CacheReadPer1MMicros: 125_000, CacheWritePer1MMicros: 500_000, Capabilities: []string{"Tools", "Coding", "Cache"}, Protocols: []string{"OpenAI Chat"}},
		{ID: "qwq-32b", Provider: "Alibaba", ContextWindow: "131K", InputPer1MMicros: 200_000, OutputPer1MMicros: 600_000, CacheReadPer1MMicros: 50_000, CacheWritePer1MMicros: 200_000, Capabilities: []string{"Reasoning", "Coding"}, Protocols: []string{"OpenAI Chat"}},

		// ByteDance Doubao
		{ID: "doubao-1.5-pro-256k", Provider: "ByteDance", ContextWindow: "256K", InputPer1MMicros: 700_000, OutputPer1MMicros: 1_250_000, CacheReadPer1MMicros: 140_000, CacheWritePer1MMicros: 700_000, Capabilities: []string{"Tools", "Vision", "Cache"}, Protocols: []string{"OpenAI Chat"}},
		{ID: "doubao-1.5-thinking-pro", Provider: "ByteDance", ContextWindow: "128K", InputPer1MMicros: 550_000, OutputPer1MMicros: 2_200_000, CacheReadPer1MMicros: 110_000, CacheWritePer1MMicros: 550_000, Capabilities: []string{"Tools", "Reasoning", "Coding", "Cache"}, Protocols: []string{"OpenAI Chat"}},

		// Zhipu GLM
		{ID: "glm-4.5", Provider: "Zhipu", ContextWindow: "128K", InputPer1MMicros: 600_000, OutputPer1MMicros: 2_200_000, CacheReadPer1MMicros: 120_000, CacheWritePer1MMicros: 600_000, Capabilities: []string{"Tools", "Reasoning", "Coding", "Cache"}, Protocols: []string{"OpenAI Chat", "Anthropic Messages"}},
		{ID: "glm-4-plus", Provider: "Zhipu", ContextWindow: "128K", InputPer1MMicros: 700_000, OutputPer1MMicros: 700_000, CacheReadPer1MMicros: 140_000, CacheWritePer1MMicros: 700_000, Capabilities: []string{"Tools", "Vision", "Cache"}, Protocols: []string{"OpenAI Chat"}},

		// Moonshot Kimi
		{ID: "kimi-k2", Provider: "Moonshot", ContextWindow: "128K", InputPer1MMicros: 600_000, OutputPer1MMicros: 2_500_000, CacheReadPer1MMicros: 150_000, CacheWritePer1MMicros: 600_000, Capabilities: []string{"Tools", "Coding", "Cache"}, Protocols: []string{"OpenAI Chat", "Anthropic Messages"}},
		{ID: "moonshot-v1-128k", Provider: "Moonshot", ContextWindow: "128K", InputPer1MMicros: 1_200_000, OutputPer1MMicros: 1_200_000, CacheReadPer1MMicros: 300_000, CacheWritePer1MMicros: 1_200_000, Capabilities: []string{"Tools", "Cache"}, Protocols: []string{"OpenAI Chat"}},

		// MiniMax
		{ID: "MiniMax-M1", Provider: "MiniMax", ContextWindow: "1M", InputPer1MMicros: 400_000, OutputPer1MMicros: 2_200_000, CacheReadPer1MMicros: 100_000, CacheWritePer1MMicros: 400_000, Capabilities: []string{"Tools", "Reasoning", "Coding", "Cache"}, Protocols: []string{"OpenAI Chat"}},

		// Mistral
		{ID: "mistral-large-latest", Provider: "Mistral", ContextWindow: "128K", InputPer1MMicros: 2_000_000, OutputPer1MMicros: 6_000_000, CacheReadPer1MMicros: 0, CacheWritePer1MMicros: 0, Capabilities: []string{"Tools", "Coding"}, Protocols: []string{"OpenAI Chat"}},
		{ID: "codestral-latest", Provider: "Mistral", ContextWindow: "256K", InputPer1MMicros: 300_000, OutputPer1MMicros: 900_000, CacheReadPer1MMicros: 0, CacheWritePer1MMicros: 0, Capabilities: []string{"Coding", "Tools"}, Protocols: []string{"OpenAI Chat"}},

		// Perplexity, Meta, Cohere, Jina
		{ID: "sonar-pro", Provider: "Perplexity", ContextWindow: "200K", InputPer1MMicros: 3_000_000, OutputPer1MMicros: 15_000_000, CacheReadPer1MMicros: 0, CacheWritePer1MMicros: 0, Capabilities: []string{"Search", "Reasoning"}, Protocols: []string{"OpenAI Chat"}},
		{ID: "llama-4-maverick", Provider: "Meta", ContextWindow: "1M", InputPer1MMicros: 220_000, OutputPer1MMicros: 880_000, CacheReadPer1MMicros: 0, CacheWritePer1MMicros: 0, Capabilities: []string{"Vision", "Tools", "Coding"}, Protocols: []string{"OpenAI Chat"}},
		{ID: "llama-3.3-70b-instruct", Provider: "Meta", ContextWindow: "128K", InputPer1MMicros: 590_000, OutputPer1MMicros: 790_000, CacheReadPer1MMicros: 0, CacheWritePer1MMicros: 0, Capabilities: []string{"Tools"}, Protocols: []string{"OpenAI Chat"}},
		{ID: "command-a-03-2025", Provider: "Cohere", ContextWindow: "256K", InputPer1MMicros: 2_500_000, OutputPer1MMicros: 10_000_000, CacheReadPer1MMicros: 0, CacheWritePer1MMicros: 0, Capabilities: []string{"Tools", "Reasoning"}, Protocols: []string{"OpenAI Chat"}},
		{ID: "jina-embeddings-v3", Provider: "Jina", ContextWindow: "8K", InputPer1MMicros: 20_000, OutputPer1MMicros: 0, CacheReadPer1MMicros: 0, CacheWritePer1MMicros: 0, Capabilities: []string{"Embeddings"}, Protocols: []string{"OpenAI Embeddings"}},
	}
	for _, m := range defaults {
		capsJSON, _ := json.Marshal(m.Capabilities)
		protosJSON, _ := json.Marshal(m.Protocols)
		_, err := s.db.ExecContext(ctx, s.q(`
			INSERT INTO model_pricing (id, provider, context_window, input_per_1m_micros, output_per_1m_micros, cache_read_per_1m_micros, cache_write_per_1m_micros, capabilities_json, protocols_json, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO NOTHING`),
			m.ID, m.Provider, m.ContextWindow, m.InputPer1MMicros, m.OutputPer1MMicros, m.CacheReadPer1MMicros, m.CacheWritePer1MMicros, string(capsJSON), string(protosJSON), now,
		)
		if err != nil {
			return fmt.Errorf("seed model %s: %w", m.ID, err)
		}
	}
	return nil
}

// ── Setup & Users ────────────────────────────────────────────────────────────

func (s *SQLStore) IsInitialized(ctx context.Context) (bool, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM users`).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

func (s *SQLStore) CreateRootAdminOnce(ctx context.Context, u domain.User, siteName, publicOrigin string) (domain.User, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return domain.User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var existing int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM users`).Scan(&existing); err != nil {
		return domain.User{}, err
	}
	if existing > 0 {
		return domain.User{}, ErrSetupCompleted
	}

	now := time.Now().UTC()
	u.Role = domain.RoleRootAdmin
	u.Active = true
	if u.TenantGroup == "" {
		u.TenantGroup = "enterprise"
	}
	u.CreatedAt = now
	u.UpdatedAt = now
	u.BalanceUSD = domain.MicrosToUSD(u.BalanceMicros)
	u.SpentUSD = domain.MicrosToUSD(u.SpentMicros)

	_, err = tx.ExecContext(ctx, s.q(`
		INSERT INTO users (id, username, email, role, tenant_group, password_hash, balance_micros, spent_micros, active, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)`),
		u.ID, strings.ToLower(u.Username), strings.ToLower(u.Email), string(u.Role), u.TenantGroup,
		u.PasswordHash, u.BalanceMicros, u.SpentMicros, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return domain.User{}, err
	}
	if siteName != "" || publicOrigin != "" {
		_, err = tx.ExecContext(ctx, s.q(`
			UPDATE workspace_settings SET site_name = COALESCE(NULLIF(?, ''), site_name), public_origin = COALESCE(NULLIF(?, ''), public_origin), updated_at = ? WHERE id = 1`),
			siteName, strings.TrimRight(publicOrigin, "/"), now.Format(time.RFC3339Nano),
		)
		if err != nil {
			return domain.User{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.User{}, err
	}
	s.cache.invalidateSettings()
	return u, nil
}

func (s *SQLStore) GetUserByID(ctx context.Context, id string) (domain.User, error) {
	if s.batch != nil {
		s.batch.Flush()
	}
	return s.scanUser(s.db.QueryRowContext(ctx, s.q(`
		SELECT id, username, email, role, tenant_group, password_hash, balance_micros, spent_micros, quota_micros,
		       active, totp_enabled, totp_secret_enc, totp_last_step, last_seen_at, created_at, updated_at
		FROM users WHERE id = ?`), id))
}

func (s *SQLStore) GetUserByLogin(ctx context.Context, login string) (domain.User, error) {
	norm := strings.ToLower(strings.TrimSpace(login))
	return s.scanUser(s.db.QueryRowContext(ctx, s.q(`
		SELECT id, username, email, role, tenant_group, password_hash, balance_micros, spent_micros, quota_micros,
		       active, totp_enabled, totp_secret_enc, totp_last_step, last_seen_at, created_at, updated_at
		FROM users WHERE username = ? OR email = ?`), norm, norm))
}

func (s *SQLStore) scanUser(sc rowScanner) (domain.User, error) {
	var (
		u                    domain.User
		roleStr              string
		activeInt, totpInt   int
		cAt, uAt             string
	)
	if err := sc.Scan(
		&u.ID, &u.Username, &u.Email, &roleStr, &u.TenantGroup, &u.PasswordHash,
		&u.BalanceMicros, &u.SpentMicros, &u.QuotaMicros,
		&activeInt, &totpInt, &u.TOTPSecretEnc, &u.TOTPLastStep, &u.LastSeenAt, &cAt, &uAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.User{}, ErrNotFound
		}
		return domain.User{}, err
	}
	u.Role = domain.UserRole(roleStr)
	u.Active = activeInt != 0
	u.TOTPEnabled = totpInt != 0
	u.BalanceUSD = domain.MicrosToUSD(u.BalanceMicros)
	u.SpentUSD = domain.MicrosToUSD(u.SpentMicros)
	u.QuotaUSD = domain.MicrosToUSD(u.QuotaMicros)
	u.CreatedAt, _ = time.Parse(time.RFC3339Nano, cAt)
	u.UpdatedAt, _ = time.Parse(time.RFC3339Nano, uAt)
	return u, nil
}

// ── Sessions ─────────────────────────────────────────────────────────────────

func (s *SQLStore) CreateSession(ctx context.Context, ses domain.AuthSession) error {
	_, err := s.db.ExecContext(ctx, s.q(`
		INSERT INTO auth_sessions (id, user_id, token_hash, user_agent, ip_addr, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`),
		ses.ID, ses.UserID, ses.TokenHash, ses.UserAgent, ses.IPAddr,
		ses.ExpiresAt.UTC().Format(time.RFC3339Nano), ses.CreatedAt.UTC().Format(time.RFC3339Nano),
	)
	return err
}

func (s *SQLStore) GetSessionByTokenHash(ctx context.Context, tokenHash string) (domain.AuthSession, error) {
	var (
		ses       domain.AuthSession
		exp, cAt  string
	)
	err := s.db.QueryRowContext(ctx, s.q(`
		SELECT id, user_id, token_hash, user_agent, ip_addr, expires_at, created_at
		FROM auth_sessions WHERE token_hash = ?`), tokenHash).
		Scan(&ses.ID, &ses.UserID, &ses.TokenHash, &ses.UserAgent, &ses.IPAddr, &exp, &cAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.AuthSession{}, ErrNotFound
		}
		return domain.AuthSession{}, err
	}
	ses.ExpiresAt, _ = time.Parse(time.RFC3339Nano, exp)
	ses.CreatedAt, _ = time.Parse(time.RFC3339Nano, cAt)
	return ses, nil
}

func (s *SQLStore) DeleteSessionByTokenHash(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, s.q(`DELETE FROM auth_sessions WHERE token_hash = ?`), tokenHash)
	return err
}

// ── Channels ─────────────────────────────────────────────────────────────────

func (s *SQLStore) ListChannels(ctx context.Context) ([]domain.Channel, error) {
	now := time.Now().UTC()
	if chs, ok := s.cache.getChannels(now); ok {
		return chs, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, provider, protocol, base_url, encrypted_key, key_hint, groups_json, models_json,
		       status, status_detail, priority, weight, median_ttft_ms, fail_streak, cooldown_until, created_at, updated_at
		FROM channels ORDER BY priority DESC, weight DESC, name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Channel, 0)
	for rows.Next() {
		ch, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ch)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.cache.setChannels(out, now)
	return out, nil
}

// ChannelIndex returns a pre-compiled immutable O(1) routing index snapshot for hot-path gateway selection.
func (s *SQLStore) ChannelIndex(ctx context.Context) (*router.ChannelIndex, error) {
	now := time.Now().UTC()
	if idx, ok := s.cache.getRouteIndex(now); ok {
		return idx, nil
	}
	chs, err := s.ListChannels(ctx)
	if err != nil {
		return nil, err
	}
	if idx, ok := s.cache.getRouteIndex(time.Now().UTC()); ok {
		return idx, nil
	}
	return router.NewChannelIndex(chs), nil
}

func (s *SQLStore) GetChannel(ctx context.Context, id string) (domain.Channel, error) {
	row := s.db.QueryRowContext(ctx, s.q(`
		SELECT id, name, provider, protocol, base_url, encrypted_key, key_hint, groups_json, models_json,
		       status, status_detail, priority, weight, median_ttft_ms, fail_streak, cooldown_until, created_at, updated_at
		FROM channels WHERE id = ?`), id)
	ch, err := scanChannel(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Channel{}, ErrNotFound
	}
	return ch, err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanChannel(sc rowScanner) (domain.Channel, error) {
	var (
		ch                                domain.Channel
		proto, status, grpJSON, mdlJSON   string
		cooldown                          sql.NullString
		cAt, uAt                          string
	)
	if err := sc.Scan(
		&ch.ID, &ch.Name, &ch.Provider, &proto, &ch.BaseURL, &ch.EncryptedKey, &ch.KeyHint,
		&grpJSON, &mdlJSON, &status, &ch.StatusDetail, &ch.Priority, &ch.Weight,
		&ch.MedianTTFTMs, &ch.FailStreak, &cooldown, &cAt, &uAt,
	); err != nil {
		return domain.Channel{}, err
	}
	ch.Protocol = domain.Protocol(proto)
	ch.Status = domain.ChannelStatus(status)
	_ = json.Unmarshal([]byte(grpJSON), &ch.Groups)
	_ = json.Unmarshal([]byte(mdlJSON), &ch.Models)
	if cooldown.Valid && cooldown.String != "" {
		if t, err := time.Parse(time.RFC3339Nano, cooldown.String); err == nil {
			ch.CooldownUntil = &t
		}
	}
	ch.CreatedAt, _ = time.Parse(time.RFC3339Nano, cAt)
	ch.UpdatedAt, _ = time.Parse(time.RFC3339Nano, uAt)
	return ch, nil
}

func (s *SQLStore) CreateChannel(ctx context.Context, ch domain.Channel) (domain.Channel, error) {
	now := time.Now().UTC()
	ch.CreatedAt = now
	ch.UpdatedAt = now
	grpJSON, _ := json.Marshal(ch.Groups)
	mdlJSON, _ := json.Marshal(ch.Models)
	_, err := s.db.ExecContext(ctx, s.q(`
		INSERT INTO channels (id, name, provider, protocol, base_url, encrypted_key, key_hint, groups_json, models_json,
		                      status, status_detail, priority, weight, median_ttft_ms, fail_streak, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`),
		ch.ID, ch.Name, ch.Provider, string(ch.Protocol), ch.BaseURL, ch.EncryptedKey, ch.KeyHint,
		string(grpJSON), string(mdlJSON), string(ch.Status), ch.StatusDetail, ch.Priority, ch.Weight,
		ch.MedianTTFTMs, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.Channel{}, ErrAlreadyExists
		}
		return domain.Channel{}, err
	}
	s.cache.invalidateChannels()
	return ch, nil
}

func (s *SQLStore) UpdateChannel(ctx context.Context, ch domain.Channel, preserveKey bool) (domain.Channel, error) {
	now := time.Now().UTC()
	grpJSON, _ := json.Marshal(ch.Groups)
	mdlJSON, _ := json.Marshal(ch.Models)

	var (
		res sql.Result
		err error
	)
	if preserveKey {
		res, err = s.db.ExecContext(ctx, s.q(`
			UPDATE channels
			SET name = ?, provider = ?, protocol = ?, base_url = ?, groups_json = ?, models_json = ?,
			    status = ?, status_detail = ?, priority = ?, weight = ?, updated_at = ?
			WHERE id = ?`),
			ch.Name, ch.Provider, string(ch.Protocol), ch.BaseURL, string(grpJSON), string(mdlJSON),
			string(ch.Status), ch.StatusDetail, ch.Priority, ch.Weight, now.Format(time.RFC3339Nano), ch.ID,
		)
	} else {
		res, err = s.db.ExecContext(ctx, s.q(`
			UPDATE channels
			SET name = ?, provider = ?, protocol = ?, base_url = ?, encrypted_key = ?, key_hint = ?,
			    groups_json = ?, models_json = ?, status = ?, status_detail = ?, priority = ?, weight = ?, updated_at = ?
			WHERE id = ?`),
			ch.Name, ch.Provider, string(ch.Protocol), ch.BaseURL, ch.EncryptedKey, ch.KeyHint,
			string(grpJSON), string(mdlJSON), string(ch.Status), ch.StatusDetail, ch.Priority, ch.Weight, now.Format(time.RFC3339Nano), ch.ID,
		)
	}
	if err != nil {
		return domain.Channel{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.Channel{}, ErrNotFound
	}
	s.cache.invalidateChannels()
	return s.GetChannel(ctx, ch.ID)
}

func (s *SQLStore) DeleteChannel(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, s.q(`DELETE FROM channels WHERE id = ?`), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.cache.invalidateChannels()
	return nil
}

func (s *SQLStore) UpdateChannelHealth(ctx context.Context, id string, status domain.ChannelStatus, detail string, ttftMs int, failStreak int, cooldownUntil *time.Time) error {
	var cd any
	if cooldownUntil != nil {
		cd = cooldownUntil.UTC().Format(time.RFC3339Nano)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx, s.q(`
		UPDATE channels
		SET status = CASE WHEN status = 'disabled' THEN 'disabled' ELSE ? END,
		    status_detail = CASE WHEN status = 'disabled' THEN status_detail ELSE ? END,
		    median_ttft_ms = CASE WHEN ? > 0 THEN ? ELSE median_ttft_ms END,
		    fail_streak = ?,
		    cooldown_until = ?,
		    updated_at = ?
		WHERE id = ?`),
		string(status), detail, ttftMs, ttftMs, failStreak, cd, now, id,
	)
	if err == nil {
		s.cache.invalidateChannels()
	}
	return err
}

// ── API Keys & Atomic Quota Reservation ──────────────────────────────────────

func (s *SQLStore) ListAPIKeys(ctx context.Context, userID string, includeAll bool) ([]domain.APIKey, error) {
	if s.batch != nil {
		s.batch.Flush()
	}
	var (
		rows *sql.Rows
		err  error
	)
	if includeAll {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, user_id, name, prefix, key_hash, tenant_group, allowed_models_json,
			       spent_micros, reserved_micros, cap_micros, rpm_limit, active, last_used_at, created_at
			FROM api_keys ORDER BY created_at DESC`)
	} else {
		rows, err = s.db.QueryContext(ctx, s.q(`
			SELECT id, user_id, name, prefix, key_hash, tenant_group, allowed_models_json,
			       spent_micros, reserved_micros, cap_micros, rpm_limit, active, last_used_at, created_at
			FROM api_keys WHERE user_id = ? ORDER BY created_at DESC`), userID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.APIKey, 0)
	for rows.Next() {
		k, err := scanAPIKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *SQLStore) LookupActiveAPIKeyByHash(ctx context.Context, keyHash string) (domain.APIKey, error) {
	now := time.Now().UTC()
	if cached, ok := s.cache.getAPIKey(keyHash, now); ok {
		return cached, nil
	}
	// Join users to guarantee suspended user accounts lose gateway access immediately with zero grace window (SC-002).
	row := s.db.QueryRowContext(ctx, s.q(`
		SELECT k.id, k.user_id, k.name, k.prefix, k.key_hash, k.tenant_group, k.allowed_models_json,
		       k.spent_micros, k.reserved_micros, k.cap_micros, k.rpm_limit, k.active, k.last_used_at, k.created_at
		FROM api_keys k
		INNER JOIN users u ON u.id = k.user_id
		WHERE k.key_hash = ? AND k.active = 1 AND u.active = 1`), keyHash)
	k, err := scanAPIKey(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.APIKey{}, ErrNotFound
	}
	if err == nil {
		s.cache.setAPIKey(keyHash, k, now)
	}
	return k, err
}

func scanAPIKey(sc rowScanner) (domain.APIKey, error) {
	var (
		k          domain.APIKey
		modelsJSON string
		activeInt  int
		lastUsed   sql.NullString
		cAt        string
	)
	if err := sc.Scan(
		&k.ID, &k.UserID, &k.Name, &k.Prefix, &k.KeyHash, &k.TenantGroup, &modelsJSON,
		&k.SpentMicros, &k.ReservedMicros, &k.CapMicros, &k.RPMLimit, &activeInt, &lastUsed, &cAt,
	); err != nil {
		return domain.APIKey{}, err
	}
	_ = json.Unmarshal([]byte(modelsJSON), &k.AllowedModels)
	k.Active = activeInt != 0
	k.SpentUSD = domain.MicrosToUSD(k.SpentMicros)
	k.CapUSD = domain.MicrosToUSD(k.CapMicros)
	if lastUsed.Valid && lastUsed.String != "" {
		if t, err := time.Parse(time.RFC3339Nano, lastUsed.String); err == nil {
			k.LastUsedAt = &t
		}
	}
	k.CreatedAt, _ = time.Parse(time.RFC3339Nano, cAt)
	return k, nil
}

func (s *SQLStore) CreateAPIKey(ctx context.Context, key domain.APIKey) (domain.APIKey, error) {
	now := time.Now().UTC()
	key.CreatedAt = now
	key.Active = true
	key.SpentUSD = domain.MicrosToUSD(key.SpentMicros)
	key.CapUSD = domain.MicrosToUSD(key.CapMicros)
	modelsJSON, _ := json.Marshal(key.AllowedModels)
	_, err := s.db.ExecContext(ctx, s.q(`
		INSERT INTO api_keys (id, user_id, name, prefix, key_hash, tenant_group, allowed_models_json,
		                      spent_micros, reserved_micros, cap_micros, rpm_limit, active, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?, 1, ?)`),
		key.ID, key.UserID, key.Name, key.Prefix, key.KeyHash, key.TenantGroup, string(modelsJSON),
		key.CapMicros, key.RPMLimit, now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return domain.APIKey{}, err
	}
	return key, nil
}

func (s *SQLStore) RevokeAPIKey(ctx context.Context, id string, requesterID string, isAdmin bool) error {
	var (
		res sql.Result
		err error
	)
	if isAdmin {
		res, err = s.db.ExecContext(ctx, s.q(`UPDATE api_keys SET active = 0 WHERE id = ?`), id)
	} else {
		res, err = s.db.ExecContext(ctx, s.q(`UPDATE api_keys SET active = 0 WHERE id = ? AND user_id = ?`), id, requesterID)
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.cache.invalidateAllAPIKeys()
	if s.ledger != nil {
		s.ledger.InvalidateKey(id)
	}
	return nil
}

// ReserveRequestQuota atomically pre-reserves funds in the 64-shard in-memory ledger for both user prepaid balance
// and (if capped) API key spend cap, rejecting concurrent overdraft with ErrInsufficientBalance or ErrSpendCapExceeded.
func (s *SQLStore) ReserveRequestQuota(ctx context.Context, keyID, userID string, capMicros, holdMicros int64) (QuotaReservation, error) {
	return s.ledger.Reserve(ctx, keyID, userID, capMicros, holdMicros)
}

// SettleRequestQuota atomically releases in-flight pre-holds, deducts actualMicros in memory, and enqueues
// micro-batched SQL persistence for both capped and uncapped keys.
func (s *SQLStore) SettleRequestQuota(ctx context.Context, res QuotaReservation, actualMicros int64) error {
	s.ledger.Settle(res, actualMicros)
	if s.batch != nil {
		s.batch.enqueueSettlement(res.KeyID, res.UserID, actualMicros)
		return nil
	}
	return s.settleKeyQuotaDirect(ctx, res.KeyID, res.UserID, 0, actualMicros)
}

// ReserveKeyQuota atomically checks spend cap and reserves micros for an in-flight request (prevents TOCTOU overspend).
func (s *SQLStore) ReserveKeyQuota(ctx context.Context, keyID string, reserveMicros int64) error {
	if reserveMicros < 0 {
		reserveMicros = 0
	}
	res, err := s.db.ExecContext(ctx, s.q(`
		UPDATE api_keys
		SET reserved_micros = reserved_micros + ?
		WHERE id = ? AND active = 1 AND (cap_micros = 0 OR spent_micros + reserved_micros + ? <= cap_micros)`),
		reserveMicros, keyID, reserveMicros,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSpendCapExceeded
	}
	return nil
}

// SettleKeyQuota releases reservation and adds exact settled micro-dollar cost atomically to api_keys and users
// (deducting prepaid balance_micros). Uncapped keys (reservedMicros == 0) flow through the micro-batch writer.
func (s *SQLStore) SettleKeyQuota(ctx context.Context, keyID string, userID string, reservedMicros int64, actualMicros int64) error {
	if s.ledger != nil && actualMicros > 0 {
		s.ledger.ApplyExternalSpend(keyID, userID, actualMicros)
	}
	if reservedMicros == 0 && s.batch != nil {
		s.batch.enqueueSettlement(keyID, userID, actualMicros)
		return nil
	}
	return s.settleKeyQuotaDirect(ctx, keyID, userID, reservedMicros, actualMicros)
}

func (s *SQLStore) settleKeyQuotaDirect(ctx context.Context, keyID string, userID string, reservedMicros int64, actualMicros int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	if keyID != "" && keyID != "playground" {
		_, err = tx.ExecContext(ctx, s.q(`
			UPDATE api_keys
			SET reserved_micros = CASE WHEN reserved_micros >= ? THEN reserved_micros - ? ELSE 0 END,
			    spent_micros = spent_micros + ?,
			    last_used_at = ?
			WHERE id = ?`),
			reservedMicros, reservedMicros, actualMicros, now, keyID,
		)
		if err != nil {
			return err
		}
	}
	if userID != "" && actualMicros > 0 {
		_, err = tx.ExecContext(ctx, s.q(`
			UPDATE users
			SET spent_micros = spent_micros + ?,
			    balance_micros = CASE WHEN balance_micros >= ? THEN balance_micros - ? ELSE 0 END,
			    updated_at = ?
			WHERE id = ?`),
			actualMicros, actualMicros, actualMicros, now, userID,
		)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

type hourlyRollupKey struct {
	bucketTS string
	userID   string
	model    string
}

type hourlyRollupAgg struct {
	requests     int
	successReqs  int
	errorReqs    int
	inputTokens  int64
	cacheRead    int64
	cacheWrite   int64
	outputTokens int64
	costMicros   int64
	ttftSumMs    int64
	ttftCount    int
}

const usageLogBulkChunkSize = 48 // 48 * 20 cols = 960 bind vars (safe on all SQLite & PostgreSQL builds)

func (s *SQLStore) flushBatchTx(ctx context.Context, logs []domain.UsageLog, settlements []pendingSettlement) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if len(logs) > 0 {
		rollups := make(map[hourlyRollupKey]*hourlyRollupAgg, 16)

		// 1. Multi-row bulk INSERT into usage_logs (skipped when offloaded to ClickHouse OLAP sink)
		if s.chSink == nil {
			for start := 0; start < len(logs); start += usageLogBulkChunkSize {
				end := start + usageLogBulkChunkSize
				if end > len(logs) {
					end = len(logs)
				}
				chunk := logs[start:end]
				var sb strings.Builder
				sb.Grow(256 + len(chunk)*64)
				sb.WriteString(`INSERT INTO usage_logs (id, created_at, user_id, api_key_id, api_key_name, model, channel_id, channel_name, inbound_protocol, status_code, status_label, retried, ttft_ms, duration_ms, input_tokens, cache_read_tokens, cache_write_tokens, output_tokens, cost_micros, error_summary) VALUES `)
				args := make([]any, 0, len(chunk)*20)
				for i, e := range chunk {
					if i > 0 {
						sb.WriteByte(',')
					}
					sb.WriteString("(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)")
					retried := 0
					if e.Retried {
						retried = 1
					}
					ts := e.CreatedAt
					if ts.IsZero() {
						ts = time.Now().UTC()
					} else {
						ts = ts.UTC()
					}
					args = append(args,
						e.ID, ts.Format(time.RFC3339Nano), e.UserID, e.APIKeyID, e.APIKeyName, e.Model, e.ChannelID, e.ChannelName,
						string(e.InboundProtocol), e.StatusCode, e.StatusLabel, retried, e.TTFTMs, e.DurationMs,
						e.InputTokens, e.CacheReadTokens, e.CacheWriteTokens, e.OutputTokens, e.CostMicros, e.ErrorSummary,
					)
				}
				if _, err := tx.ExecContext(ctx, s.q(sb.String()), args...); err != nil {
					return err
				}
			}
		}

		for _, e := range logs {
			ts := e.CreatedAt
			if ts.IsZero() {
				ts = time.Now().UTC()
			} else {
				ts = ts.UTC()
			}
			rk := hourlyRollupKey{
				bucketTS: ts.Truncate(time.Hour).Format(time.RFC3339),
				userID:   e.UserID,
				model:    e.Model,
			}
			agg := rollups[rk]
			if agg == nil {
				agg = &hourlyRollupAgg{}
				rollups[rk] = agg
			}
			agg.requests++
			if e.StatusCode >= 200 && e.StatusCode < 300 {
				agg.successReqs++
			} else if e.StatusCode >= 400 {
				agg.errorReqs++
			}
			agg.inputTokens += int64(e.InputTokens)
			agg.cacheRead += int64(e.CacheReadTokens)
			agg.cacheWrite += int64(e.CacheWriteTokens)
			agg.outputTokens += int64(e.OutputTokens)
			agg.costMicros += e.CostMicros
			if e.TTFTMs > 0 {
				agg.ttftSumMs += int64(e.TTFTMs)
				agg.ttftCount++
			}
		}

		// 2. Pre-aggregated hourly rollup UPSERTs (128 logs typically collapse to 1-3 UPSERTs)
		upsertSQL := s.q(`
			INSERT INTO usage_hourly_rollups (
				bucket_ts, user_id, model, requests, success_requests, error_requests,
				input_tokens, cache_read_tokens, cache_write_tokens, output_tokens, cost_micros, ttft_sum_ms, ttft_count
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (bucket_ts, user_id, model) DO UPDATE SET
				requests = usage_hourly_rollups.requests + excluded.requests,
				success_requests = usage_hourly_rollups.success_requests + excluded.success_requests,
				error_requests = usage_hourly_rollups.error_requests + excluded.error_requests,
				input_tokens = usage_hourly_rollups.input_tokens + excluded.input_tokens,
				cache_read_tokens = usage_hourly_rollups.cache_read_tokens + excluded.cache_read_tokens,
				cache_write_tokens = usage_hourly_rollups.cache_write_tokens + excluded.cache_write_tokens,
				output_tokens = usage_hourly_rollups.output_tokens + excluded.output_tokens,
				cost_micros = usage_hourly_rollups.cost_micros + excluded.cost_micros,
				ttft_sum_ms = usage_hourly_rollups.ttft_sum_ms + excluded.ttft_sum_ms,
				ttft_count = usage_hourly_rollups.ttft_count + excluded.ttft_count`)
		for rk, agg := range rollups {
			if _, err := tx.ExecContext(ctx, upsertSQL,
				rk.bucketTS, rk.userID, rk.model, agg.requests, agg.successReqs, agg.errorReqs,
				agg.inputTokens, agg.cacheRead, agg.cacheWrite, agg.outputTokens, agg.costMicros, agg.ttftSumMs, agg.ttftCount,
			); err != nil {
				return err
			}
		}
	}

	if len(settlements) > 0 {
		keyAgg := make(map[string]int64, 16)
		userAgg := make(map[string]int64, 16)
		for _, st := range settlements {
			if st.keyID != "" && st.keyID != "playground" {
				keyAgg[st.keyID] += st.actualMicros
			}
			if st.userID != "" && st.actualMicros > 0 {
				userAgg[st.userID] += st.actualMicros
			}
		}
		// Sort primary keys lexicographically before updating to prevent cross-node AB-BA row-lock deadlocks on PostgreSQL.
		keyIDs := make([]string, 0, len(keyAgg))
		for kid := range keyAgg {
			keyIDs = append(keyIDs, kid)
		}
		sort.Strings(keyIDs)
		userIDs := make([]string, 0, len(userAgg))
		for uid := range userAgg {
			userIDs = append(userIDs, uid)
		}
		sort.Strings(userIDs)

		now := time.Now().UTC().Format(time.RFC3339Nano)
		for _, kid := range keyIDs {
			_, _ = tx.ExecContext(ctx, s.q(`
				UPDATE api_keys SET spent_micros = spent_micros + ?, last_used_at = ? WHERE id = ?`),
				keyAgg[kid], now, kid,
			)
		}
		for _, uid := range userIDs {
			delta := userAgg[uid]
			_, _ = tx.ExecContext(ctx, s.q(`
				UPDATE users
				SET spent_micros = spent_micros + ?,
				    balance_micros = CASE WHEN balance_micros >= ? THEN balance_micros - ? ELSE 0 END,
				    updated_at = ?
				WHERE id = ?`),
				delta, delta, delta, now, uid,
			)
		}
	}

	return tx.Commit()
}

// ── Models, Usage Logs & Settings ────────────────────────────────────────────

func (s *SQLStore) ListModels(ctx context.Context) ([]domain.ModelPricing, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, provider, context_window, input_per_1m_micros, output_per_1m_micros,
		       cache_read_per_1m_micros, cache_write_per_1m_micros, capabilities_json, protocols_json, updated_at
		FROM model_pricing ORDER BY provider ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.ModelPricing, 0)
	for rows.Next() {
		m, err := scanModel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *SQLStore) GetModel(ctx context.Context, id string) (domain.ModelPricing, error) {
	now := time.Now().UTC()
	if m, found, cached := s.cache.getModel(id, now); cached {
		if !found {
			return domain.ModelPricing{}, ErrNotFound
		}
		return m, nil
	}
	if all, err := s.ListModels(ctx); err == nil {
		s.cache.setModels(all, now)
		if m, found, cached := s.cache.getModel(id, now); cached {
			if !found {
				return domain.ModelPricing{}, ErrNotFound
			}
			return m, nil
		}
	}
	row := s.db.QueryRowContext(ctx, s.q(`
		SELECT id, provider, context_window, input_per_1m_micros, output_per_1m_micros,
		       cache_read_per_1m_micros, cache_write_per_1m_micros, capabilities_json, protocols_json, updated_at
		FROM model_pricing WHERE LOWER(id) = LOWER(?)`), strings.TrimSpace(id))
	m, err := scanModel(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ModelPricing{}, ErrNotFound
	}
	return m, err
}

func scanModel(sc rowScanner) (domain.ModelPricing, error) {
	var (
		m                  domain.ModelPricing
		capsJSON, protJSON string
		uAt                string
	)
	if err := sc.Scan(
		&m.ID, &m.Provider, &m.ContextWindow, &m.InputPer1MMicros, &m.OutputPer1MMicros,
		&m.CacheReadPer1MMicros, &m.CacheWritePer1MMicros, &capsJSON, &protJSON, &uAt,
	); err != nil {
		return domain.ModelPricing{}, err
	}
	_ = json.Unmarshal([]byte(capsJSON), &m.Capabilities)
	_ = json.Unmarshal([]byte(protJSON), &m.Protocols)
	m.InputPer1MUSD = domain.MicrosToUSD(m.InputPer1MMicros)
	m.OutputPer1MUSD = domain.MicrosToUSD(m.OutputPer1MMicros)
	m.CacheReadPer1MUSD = domain.MicrosToUSD(m.CacheReadPer1MMicros)
	m.CacheWritePer1MUSD = domain.MicrosToUSD(m.CacheWritePer1MMicros)
	m.UpdatedAt, _ = time.Parse(time.RFC3339Nano, uAt)
	return m, nil
}

func (s *SQLStore) AppendUsageLog(ctx context.Context, e domain.UsageLog) error {
	if s.chSink != nil {
		s.chSink.Enqueue(e)
	}
	if s.batch != nil {
		s.batch.enqueueLog(e)
		return nil
	}
	return s.appendUsageLogDirect(ctx, e)
}

func (s *SQLStore) appendUsageLogDirect(ctx context.Context, e domain.UsageLog) error {
	return s.flushBatchTx(ctx, []domain.UsageLog{e}, nil)
}

func (s *SQLStore) ListUsageLogs(ctx context.Context, userID string, includeAll bool, modelFilter string, limit int) ([]domain.UsageLog, error) {
	if s.batch != nil {
		s.batch.Flush()
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var (
		conds []string
		args  []any
	)
	if !includeAll {
		conds = append(conds, "user_id = ?")
		args = append(args, userID)
	}
	if m := strings.TrimSpace(modelFilter); m != "" {
		conds = append(conds, "LOWER(model) LIKE LOWER(?)")
		args = append(args, "%"+m+"%")
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, s.q(fmt.Sprintf(`
		SELECT id, created_at, user_id, api_key_id, api_key_name, model, channel_id, channel_name,
		       inbound_protocol, status_code, status_label, retried, ttft_ms, duration_ms,
		       input_tokens, cache_read_tokens, cache_write_tokens, output_tokens, cost_micros, error_summary
		FROM usage_logs %s ORDER BY created_at DESC LIMIT ?`, where)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.UsageLog, 0)
	for rows.Next() {
		var (
			e          domain.UsageLog
			cAt, proto string
			retriedInt int
		)
		if err := rows.Scan(
			&e.ID, &cAt, &e.UserID, &e.APIKeyID, &e.APIKeyName, &e.Model, &e.ChannelID, &e.ChannelName,
			&proto, &e.StatusCode, &e.StatusLabel, &retriedInt, &e.TTFTMs, &e.DurationMs,
			&e.InputTokens, &e.CacheReadTokens, &e.CacheWriteTokens, &e.OutputTokens, &e.CostMicros, &e.ErrorSummary,
		); err != nil {
			return nil, err
		}
		e.CreatedAt, _ = time.Parse(time.RFC3339Nano, cAt)
		e.InboundProtocol = domain.Protocol(proto)
		e.Retried = retriedInt != 0
		e.CostUSD = domain.MicrosToUSD(e.CostMicros)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *SQLStore) GetOverviewStats(ctx context.Context, since time.Time) (OverviewStats, error) {
	if s.batch != nil {
		s.batch.Flush()
	}
	// Fast O(hours) query against pre-aggregated hourly rollups (remains <1ms even with 10M+ raw usage_logs)
	var (
		st        OverviewStats
		ttftSum   sql.NullInt64
		ttftCount sql.NullInt64
		reqs      sql.NullInt64
		succ      sql.NullInt64
		spend     sql.NullInt64
	)
	bucketSince := since.UTC().Truncate(time.Hour).Format(time.RFC3339)
	err := s.db.QueryRowContext(ctx, s.q(`
		SELECT COALESCE(SUM(requests), 0), COALESCE(SUM(success_requests), 0),
		       COALESCE(SUM(cost_micros), 0), COALESCE(SUM(ttft_sum_ms), 0), COALESCE(SUM(ttft_count), 0)
		FROM usage_hourly_rollups WHERE bucket_ts >= ?`), bucketSince).Scan(&reqs, &succ, &spend, &ttftSum, &ttftCount)
	if err == nil && reqs.Int64 > 0 {
		st.Requests24h = int(reqs.Int64)
		st.Success24h = int(succ.Int64)
		st.Spend24hMic = spend.Int64
		if ttftCount.Int64 > 0 {
			st.MedianTTFTMs = int(ttftSum.Int64 / ttftCount.Int64)
		}
		return st, nil
	}

	// Fallback for legacy pre-rollup databases
	rows, err := s.db.QueryContext(ctx, s.q(`
		SELECT status_code, ttft_ms, cost_micros FROM usage_logs WHERE created_at >= ?`),
		since.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return OverviewStats{}, err
	}
	defer rows.Close()

	var ttfts []int
	for rows.Next() {
		var (
			code, ttft int
			cost       int64
		)
		if err := rows.Scan(&code, &ttft, &cost); err != nil {
			return OverviewStats{}, err
		}
		st.Requests24h++
		if code >= 200 && code < 300 {
			st.Success24h++
		}
		st.Spend24hMic += cost
		if ttft > 0 {
			ttfts = append(ttfts, ttft)
		}
	}
	if len(ttfts) > 0 {
		sort.Ints(ttfts)
		st.MedianTTFTMs = ttfts[len(ttfts)/2]
	}
	return st, rows.Err()
}

func (s *SQLStore) GetSettings(ctx context.Context) (domain.WorkspaceSettings, error) {
	now := time.Now().UTC()
	if ws, ok := s.cache.getSettings(now); ok {
		return ws, nil
	}
	var (
		ws                                                                        domain.WorkspaceSettings
		failInt, cachInt, aliasInt, strictInt, stripInt, piiInt, regInt, invInt   int
		aliasesJSON, uAt                                                          string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT site_name, public_origin, retry_budget, sticky_window_sec, enable_failover, preserve_cache_breakpoints,
		       model_alias_rewrite, strict_tool_schema, strip_reasoning_legacy, zero_log_pii_redaction, model_aliases_json,
		       health_probe_interval_sec, alert_webhook_url, alert_webhook_secret_enc, alert_low_balance_usd,
		       allow_self_registration, require_invite_code, signup_bonus_usd, referral_bonus_usd, updated_at
		FROM workspace_settings WHERE id = 1`).
		Scan(&ws.SiteName, &ws.PublicOrigin, &ws.RetryBudget, &ws.StickyWindowSec, &failInt, &cachInt,
			&aliasInt, &strictInt, &stripInt, &piiInt, &aliasesJSON,
			&ws.HealthProbeIntervalSec, &ws.AlertWebhookURL, &ws.AlertWebhookSecretEnc, &ws.AlertLowBalanceUSD,
			&regInt, &invInt, &ws.SignupBonusUSD, &ws.ReferralBonusUSD, &uAt)
	if err != nil {
		return domain.WorkspaceSettings{}, err
	}
	ws.EnableFailover = failInt != 0
	ws.PreserveCacheBreakpoints = cachInt != 0
	ws.ModelAliasRewrite = aliasInt != 0
	ws.StrictToolSchema = strictInt != 0
	ws.StripReasoningLegacy = stripInt != 0
	ws.ZeroLogPIIRedaction = piiInt != 0
	ws.AllowSelfRegistration = regInt != 0
	ws.RequireInviteCode = invInt != 0
	ws.AlertWebhookSecretSet = ws.AlertWebhookSecretEnc != ""
	ws.ModelAliases = make(map[string]string)
	_ = json.Unmarshal([]byte(aliasesJSON), &ws.ModelAliases)
	ws.UpdatedAt, _ = time.Parse(time.RFC3339Nano, uAt)
	s.cache.setSettings(ws, now)
	return ws, nil
}

func (s *SQLStore) UpdateSettings(ctx context.Context, ws domain.WorkspaceSettings) (domain.WorkspaceSettings, error) {
	if ws.RetryBudget < 0 {
		ws.RetryBudget = 0
	}
	if ws.RetryBudget > 5 {
		ws.RetryBudget = 5
	}
	if ws.StickyWindowSec < 0 {
		ws.StickyWindowSec = 0
	}
	if ws.HealthProbeIntervalSec < 0 {
		ws.HealthProbeIntervalSec = 0
	}
	if ws.HealthProbeIntervalSec > 0 && ws.HealthProbeIntervalSec < 15 {
		ws.HealthProbeIntervalSec = 15
	}
	if ws.HealthProbeIntervalSec > 86400 {
		ws.HealthProbeIntervalSec = 86400
	}
	if ws.AlertLowBalanceUSD < 0 {
		ws.AlertLowBalanceUSD = 0
	}
	if ws.SignupBonusUSD < 0 {
		ws.SignupBonusUSD = 0
	}
	if ws.ReferralBonusUSD < 0 {
		ws.ReferralBonusUSD = 0
	}
	if ws.ModelAliases == nil {
		ws.ModelAliases = map[string]string{}
	}
	aliasesJSON, _ := json.Marshal(ws.ModelAliases)
	b2i := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	now := time.Now().UTC()
	_, err := s.db.ExecContext(ctx, s.q(`
		UPDATE workspace_settings
		SET site_name = ?, public_origin = ?, retry_budget = ?, sticky_window_sec = ?,
		    enable_failover = ?, preserve_cache_breakpoints = ?,
		    model_alias_rewrite = ?, strict_tool_schema = ?, strip_reasoning_legacy = ?, zero_log_pii_redaction = ?,
		    model_aliases_json = ?, health_probe_interval_sec = ?, alert_webhook_url = ?,
		    alert_webhook_secret_enc = ?, alert_low_balance_usd = ?,
		    allow_self_registration = ?, require_invite_code = ?, signup_bonus_usd = ?, referral_bonus_usd = ?, updated_at = ?
		WHERE id = 1`),
		strings.TrimSpace(ws.SiteName), strings.TrimRight(strings.TrimSpace(ws.PublicOrigin), "/"),
		ws.RetryBudget, ws.StickyWindowSec,
		b2i(ws.EnableFailover), b2i(ws.PreserveCacheBreakpoints),
		b2i(ws.ModelAliasRewrite), b2i(ws.StrictToolSchema), b2i(ws.StripReasoningLegacy), b2i(ws.ZeroLogPIIRedaction),
		string(aliasesJSON), ws.HealthProbeIntervalSec, strings.TrimSpace(ws.AlertWebhookURL),
		ws.AlertWebhookSecretEnc, ws.AlertLowBalanceUSD,
		b2i(ws.AllowSelfRegistration), b2i(ws.RequireInviteCode), ws.SignupBonusUSD, ws.ReferralBonusUSD, now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return domain.WorkspaceSettings{}, err
	}
	s.cache.invalidateSettings()
	return s.GetSettings(ctx)
}
