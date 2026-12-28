package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config holds runtime configuration for Norn API.
type Config struct {
	Addr                   string
	PublicOrigin           string
	SiteName               string
	Env                    string
	DataFile               string
	DatabaseURL            string
	MasterKey              string
	AllowPrivateUpstreams  []netip.Prefix
	TrustedProxies         []netip.Prefix
	FailoverBudget           int
	StickyWindowSec          int
	MaxBodyBytes             int64
	UpstreamHeaderTimeoutSec int
	SSEPingIntervalSec       int
	MaxInFlight              int
	MaxHeapMB                int
	RedisURL                 string
	ClickHouseURL            string
	ClickHouseTable          string
	ClickHouseUser           string
	ClickHousePassword       string
	WebDir                   string
	MetricsToken             string

	// OAuth2 / OIDC SSO (Feature 005)
	OAuthGitHubClientID     string
	OAuthGitHubClientSecret string
	OAuthGitHubAuthURL      string
	OAuthGitHubTokenURL     string
	OAuthGitHubAPIURL       string

	OAuthGoogleClientID     string
	OAuthGoogleClientSecret string
	OAuthGoogleAuthURL      string
	OAuthGoogleTokenURL     string
	OAuthGoogleUserInfoURL  string

	OIDCName         string
	OIDCClientID     string
	OIDCClientSecret string
	OIDCAuthURL      string
	OIDCTokenURL     string
	OIDCUserInfoURL  string

	// Payments (Feature 005)
	StripeSecretKey      string
	StripeWebhookSecret  string
	StripeAPIBase        string
	PaymentWebhookSecret string
}

// Load reads environment variables, applies safe defaults, and ensures a master key is available.
func Load() (Config, error) {
	cfg := Config{
		Addr:            envString("NORN_ADDR", "127.0.0.1:3080"),
		PublicOrigin:    strings.TrimRight(envString("NORN_PUBLIC_ORIGIN", "http://localhost:3080"), "/"),
		SiteName:        envString("NORN_SITE_NAME", "Norn API"),
		Env:             strings.ToLower(envString("NORN_ENV", "development")),
		DataFile:        envString("NORN_DATA_FILE", "./data/norn.db"),
		DatabaseURL:     strings.TrimSpace(os.Getenv("NORN_DATABASE_URL")),
		MasterKey:       strings.TrimSpace(os.Getenv("NORN_MASTER_KEY")),
		FailoverBudget:           envInt("NORN_FAILOVER_BUDGET", 2),
		StickyWindowSec:          envInt("NORN_STICKY_WINDOW_SEC", 900),
		MaxBodyBytes:             envInt64("NORN_MAX_BODY_BYTES", 10<<20), // 10 MiB
		UpstreamHeaderTimeoutSec: envInt("NORN_UPSTREAM_HEADER_TIMEOUT_SEC", 120),
		SSEPingIntervalSec:       envInt("NORN_SSE_PING_INTERVAL_SEC", 15),
		MaxInFlight:              envInt("NORN_MAX_INFLIGHT", 0),
		MaxHeapMB:                envInt("NORN_MAX_HEAP_MB", 0),
		RedisURL:                 strings.TrimSpace(os.Getenv("NORN_REDIS_URL")),
		ClickHouseURL:            strings.TrimSpace(os.Getenv("NORN_CLICKHOUSE_URL")),
		ClickHouseTable:          envString("NORN_CLICKHOUSE_TABLE", "norn_usage_logs"),
		ClickHouseUser:           strings.TrimSpace(os.Getenv("NORN_CLICKHOUSE_USER")),
		ClickHousePassword:       strings.TrimSpace(os.Getenv("NORN_CLICKHOUSE_PASSWORD")),
		WebDir:                   envString("NORN_WEB_DIR", "./web/dist"),
		MetricsToken:             strings.TrimSpace(os.Getenv("NORN_METRICS_TOKEN")),

		OAuthGitHubClientID:     strings.TrimSpace(os.Getenv("NORN_OAUTH_GITHUB_CLIENT_ID")),
		OAuthGitHubClientSecret: strings.TrimSpace(os.Getenv("NORN_OAUTH_GITHUB_CLIENT_SECRET")),
		OAuthGitHubAuthURL:      envString("NORN_OAUTH_GITHUB_AUTH_URL", "https://github.com/login/oauth/authorize"),
		OAuthGitHubTokenURL:     envString("NORN_OAUTH_GITHUB_TOKEN_URL", "https://github.com/login/oauth/access_token"),
		OAuthGitHubAPIURL:       strings.TrimRight(envString("NORN_OAUTH_GITHUB_API_URL", "https://api.github.com"), "/"),

		OAuthGoogleClientID:     strings.TrimSpace(os.Getenv("NORN_OAUTH_GOOGLE_CLIENT_ID")),
		OAuthGoogleClientSecret: strings.TrimSpace(os.Getenv("NORN_OAUTH_GOOGLE_CLIENT_SECRET")),
		OAuthGoogleAuthURL:      envString("NORN_OAUTH_GOOGLE_AUTH_URL", "https://accounts.google.com/o/oauth2/v2/auth"),
		OAuthGoogleTokenURL:     envString("NORN_OAUTH_GOOGLE_TOKEN_URL", "https://oauth2.googleapis.com/token"),
		OAuthGoogleUserInfoURL:  envString("NORN_OAUTH_GOOGLE_USERINFO_URL", "https://openidconnect.googleapis.com/v1/userinfo"),

		OIDCName:         envString("NORN_OIDC_NAME", "SSO"),
		OIDCClientID:     strings.TrimSpace(os.Getenv("NORN_OIDC_CLIENT_ID")),
		OIDCClientSecret: strings.TrimSpace(os.Getenv("NORN_OIDC_CLIENT_SECRET")),
		OIDCAuthURL:      strings.TrimSpace(os.Getenv("NORN_OIDC_AUTH_URL")),
		OIDCTokenURL:     strings.TrimSpace(os.Getenv("NORN_OIDC_TOKEN_URL")),
		OIDCUserInfoURL:  strings.TrimSpace(os.Getenv("NORN_OIDC_USERINFO_URL")),

		StripeSecretKey:      strings.TrimSpace(os.Getenv("NORN_STRIPE_SECRET_KEY")),
		StripeWebhookSecret:  strings.TrimSpace(os.Getenv("NORN_STRIPE_WEBHOOK_SECRET")),
		StripeAPIBase:        strings.TrimRight(envString("NORN_STRIPE_API_BASE", "https://api.stripe.com"), "/"),
		PaymentWebhookSecret: strings.TrimSpace(os.Getenv("NORN_PAYMENT_WEBHOOK_SECRET")),
	}

	if rawCIDRs := strings.TrimSpace(os.Getenv("NORN_ALLOW_PRIVATE_UPSTREAMS")); rawCIDRs != "" {
		prefixes, err := ParseCIDRList(rawCIDRs)
		if err != nil {
			return Config{}, fmt.Errorf("invalid NORN_ALLOW_PRIVATE_UPSTREAMS: %w", err)
		}
		cfg.AllowPrivateUpstreams = prefixes
	}
	if rawProxies := strings.TrimSpace(os.Getenv("NORN_TRUSTED_PROXIES")); rawProxies != "" {
		prefixes, err := ParseCIDRList(rawProxies)
		if err != nil {
			return Config{}, fmt.Errorf("invalid NORN_TRUSTED_PROXIES: %w", err)
		}
		cfg.TrustedProxies = prefixes
	}

	if cfg.MasterKey == "" {
		if cfg.Env == "production" {
			return Config{}, fmt.Errorf("NORN_MASTER_KEY is required when NORN_ENV=production")
		}
		key, err := loadOrCreateDevMasterKey(filepath.Dir(cfg.DataFile))
		if err != nil {
			return Config{}, err
		}
		cfg.MasterKey = key
	}

	return cfg, nil
}

// ParseCIDRList parses a comma-separated list of IP prefixes (or bare IPs normalized to /32 or /128).
func ParseCIDRList(raw string) ([]netip.Prefix, error) {
	parts := strings.Split(raw, ",")
	out := make([]netip.Prefix, 0, len(parts))
	for _, p := range parts {
		s := strings.TrimSpace(p)
		if s == "" {
			continue
		}
		if strings.Contains(s, "/") {
			pfx, err := netip.ParsePrefix(s)
			if err != nil {
				return nil, fmt.Errorf("parse CIDR %q: %w", s, err)
			}
			out = append(out, pfx.Masked())
			continue
		}
		addr, err := netip.ParseAddr(s)
		if err != nil {
			return nil, fmt.Errorf("parse IP %q: %w", s, err)
		}
		addr = addr.Unmap()
		out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return out, nil
}

func loadOrCreateDevMasterKey(dir string) (string, error) {
	if dir == "" || dir == "." {
		dir = "./data"
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create data dir: %w", err)
	}
	keyPath := filepath.Join(dir, ".master.key")
	if raw, err := os.ReadFile(keyPath); err == nil {
		if k := strings.TrimSpace(string(raw)); len(k) >= 32 {
			return k, nil
		}
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate dev master key: %w", err)
	}
	encoded := hex.EncodeToString(buf)
	if err := os.WriteFile(keyPath, []byte(encoded+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("write dev master key: %w", err)
	}
	return encoded, nil
}

func envString(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

func envInt64(key string, fallback int64) int64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}
