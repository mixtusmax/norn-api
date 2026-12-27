package domain

import (
	"math"
	"time"
)

// MicrosPerUSD is the exact fixed-point monetary unit (1 USD = 1,000,000 micro-dollars).
const MicrosPerUSD int64 = 1_000_000

// USDToMicros converts a decimal USD amount to rounded int64 micro-dollars.
func USDToMicros(usd float64) int64 {
	return int64(math.Round(usd * float64(MicrosPerUSD)))
}

// MicrosToUSD converts int64 micro-dollars to USD for UI presentation only.
func MicrosToUSD(micros int64) float64 {
	return float64(micros) / float64(MicrosPerUSD)
}

type Protocol string

const (
	ProtocolOpenAIChat      Protocol = "openai_chat"
	ProtocolOpenAIResponses Protocol = "openai_responses"
	ProtocolAnthropic       Protocol = "anthropic_messages"
	ProtocolGemini          Protocol = "gemini_native"
)

type ChannelStatus string

const (
	ChannelHealthy  ChannelStatus = "healthy"
	ChannelDegraded ChannelStatus = "degraded"
	ChannelDisabled ChannelStatus = "disabled"
)

type UserRole string

const (
	RoleRootAdmin UserRole = "root_admin"
	RoleAdmin     UserRole = "admin"
	RoleDeveloper UserRole = "developer"
)

func (r UserRole) IsAdmin() bool {
	return r == RoleRootAdmin || r == RoleAdmin
}

type User struct {
	ID            string    `json:"id"`
	Username      string    `json:"username"`
	Email         string    `json:"email"`
	Role          UserRole  `json:"role"`
	TenantGroup   string    `json:"tenant_group"`
	PasswordHash  string    `json:"-"`
	BalanceMicros int64     `json:"balance_micros"`
	SpentMicros   int64     `json:"spent_micros"`
	BalanceUSD    float64   `json:"balance_usd"`
	SpentUSD      float64   `json:"spent_usd"`
	Active        bool      `json:"active"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type AuthSession struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	TokenHash string    `json:"-"`
	UserAgent string    `json:"user_agent"`
	IPAddr    string    `json:"ip_addr"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}

type Channel struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	Provider      string        `json:"provider"`
	Protocol      Protocol      `json:"protocol"`
	BaseURL       string        `json:"base_url"`
	EncryptedKey  string        `json:"-"`
	KeyHint       string        `json:"key_hint"`
	Groups        []string      `json:"groups"`
	Models        []string      `json:"models"`
	Status        ChannelStatus `json:"status"`
	StatusDetail  string        `json:"status_detail"`
	Priority      int           `json:"priority"`
	Weight        int           `json:"weight"`
	MedianTTFTMs  int           `json:"median_ttft_ms"`
	FailStreak    int           `json:"fail_streak"`
	CooldownUntil *time.Time    `json:"cooldown_until,omitempty"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

type APIKey struct {
	ID             string     `json:"id"`
	UserID         string     `json:"user_id"`
	Name           string     `json:"name"`
	Prefix         string     `json:"prefix"`
	KeyHash        string     `json:"-"`
	TenantGroup    string     `json:"tenant_group"`
	AllowedModels  []string   `json:"allowed_models"`
	SpentMicros    int64      `json:"spent_micros"`
	ReservedMicros int64      `json:"reserved_micros"`
	CapMicros      int64      `json:"cap_micros"`
	SpentUSD       float64    `json:"spent_usd"`
	CapUSD         float64    `json:"cap_usd"`
	RPMLimit       int        `json:"rpm_limit"`
	Active         bool       `json:"active"`
	LastUsedAt     *time.Time `json:"last_used_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type ModelPricing struct {
	ID                     string    `json:"id"`
	Provider               string    `json:"provider"`
	ContextWindow          string    `json:"context_window"`
	InputPer1MMicros       int64     `json:"input_per_1m_micros"`
	OutputPer1MMicros      int64     `json:"output_per_1m_micros"`
	CacheReadPer1MMicros   int64     `json:"cache_read_per_1m_micros"`
	CacheWritePer1MMicros  int64     `json:"cache_write_per_1m_micros"`
	InputPer1MUSD          float64   `json:"input_per_1m_usd"`
	OutputPer1MUSD         float64   `json:"output_per_1m_usd"`
	CacheReadPer1MUSD      float64   `json:"cache_read_per_1m_usd"`
	CacheWritePer1MUSD     float64   `json:"cache_write_per_1m_usd"`
	Capabilities           []string  `json:"capabilities"`
	Protocols              []string  `json:"protocols"`
	UpdatedAt              time.Time `json:"updated_at"`
}

type UsageLog struct {
	ID               string    `json:"id"`
	CreatedAt        time.Time `json:"created_at"`
	UserID           string    `json:"user_id"`
	APIKeyID         string    `json:"api_key_id"`
	APIKeyName       string    `json:"api_key_name"`
	Model            string    `json:"model"`
	ChannelID        string    `json:"channel_id"`
	ChannelName      string    `json:"channel_name"`
	InboundProtocol  Protocol  `json:"inbound_protocol"`
	StatusCode       int       `json:"status_code"`
	StatusLabel      string    `json:"status_label"`
	Retried          bool      `json:"retried"`
	TTFTMs           int       `json:"ttft_ms"`
	DurationMs       int       `json:"duration_ms"`
	InputTokens      int       `json:"input_tokens"`
	CacheReadTokens  int       `json:"cache_read_tokens"`
	CacheWriteTokens int       `json:"cache_write_tokens"`
	OutputTokens     int       `json:"output_tokens"`
	CostMicros       int64     `json:"cost_micros"`
	CostUSD          float64   `json:"cost_usd"`
	ErrorSummary     string    `json:"error_summary,omitempty"`
}

type WorkspaceSettings struct {
	SiteName                 string    `json:"site_name"`
	PublicOrigin             string    `json:"public_origin"`
	RetryBudget              int       `json:"retry_budget"`
	StickyWindowSec          int       `json:"sticky_window_sec"`
	EnableFailover           bool      `json:"enable_failover"`
	PreserveCacheBreakpoints bool      `json:"preserve_cache_breakpoints"`
	UpdatedAt                time.Time `json:"updated_at"`
}
