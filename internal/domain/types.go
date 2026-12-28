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
	QuotaMicros   int64     `json:"quota_micros"`
	BalanceUSD    float64   `json:"balance_usd"`
	SpentUSD      float64   `json:"spent_usd"`
	QuotaUSD      float64   `json:"quota_usd"`
	Active        bool      `json:"active"`
	TOTPEnabled   bool      `json:"totp_enabled"`
	TOTPSecretEnc string    `json:"-"`
	TOTPLastStep  int64     `json:"-"`
	LastSeenAt    string    `json:"last_seen_at,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type AuthSession struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	TokenHash string    `json:"-"`
	UserAgent string    `json:"user_agent"`
	IPAddr    string    `json:"ip_addr"`
	Current   bool      `json:"current"`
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
	SiteName                 string            `json:"site_name"`
	PublicOrigin             string            `json:"public_origin"`
	RetryBudget              int               `json:"retry_budget"`
	StickyWindowSec          int               `json:"sticky_window_sec"`
	EnableFailover           bool              `json:"enable_failover"`
	PreserveCacheBreakpoints bool              `json:"preserve_cache_breakpoints"`
	ModelAliasRewrite        bool              `json:"model_alias_rewrite"`
	StrictToolSchema         bool              `json:"strict_tool_schema"`
	StripReasoningLegacy     bool              `json:"strip_reasoning_legacy"`
	ZeroLogPIIRedaction      bool              `json:"zero_log_pii_redaction"`
	ModelAliases             map[string]string `json:"model_aliases"`
	HealthProbeIntervalSec   int               `json:"health_probe_interval_sec"`
	AlertWebhookURL          string            `json:"alert_webhook_url"`
	AlertWebhookSecretEnc    string            `json:"-"`
	AlertWebhookSecretSet    bool              `json:"alert_webhook_secret_set"`
	AlertLowBalanceUSD       float64           `json:"alert_low_balance_usd"`
	AllowSelfRegistration    bool              `json:"allow_self_registration"`
	RequireInviteCode        bool              `json:"require_invite_code"`
	SignupBonusUSD           float64           `json:"signup_bonus_usd"`
	ReferralBonusUSD         float64           `json:"referral_bonus_usd"`
	UpdatedAt                time.Time         `json:"updated_at"`
}

type InviteCode struct {
	Code            string    `json:"code"`
	CreatedByUserID string    `json:"created_by_user_id"`
	CreatedByName   string    `json:"created_by_name"`
	MaxUses         int       `json:"max_uses"`
	UsedCount       int       `json:"used_count"`
	Active          bool      `json:"active"`
	CreatedAt       time.Time `json:"created_at"`
}

type OAuthIdentity struct {
	Provider        string    `json:"provider"`
	ProviderSubject string    `json:"provider_subject"`
	UserID          string    `json:"user_id"`
	Email           string    `json:"email"`
	CreatedAt       time.Time `json:"created_at"`
}

type PaymentOrder struct {
	ID           string     `json:"id"`
	ExternalID   string     `json:"external_id"`
	UserID       string     `json:"user_id"`
	Provider     string     `json:"provider"`
	AmountMicros int64      `json:"amount_micros"`
	AmountUSD    float64    `json:"amount_usd"`
	Currency     string     `json:"currency"`
	Status       string     `json:"status"` // "pending" | "paid" | "failed"
	CheckoutURL  string     `json:"checkout_url,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	PaidAt       *time.Time `json:"paid_at,omitempty"`
}

type AlertDelivery struct {
	ID         string    `json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	Event      string    `json:"event"`
	TargetURL  string    `json:"target_url"`
	StatusCode int       `json:"status_code"`
	Success    bool      `json:"success"`
	Summary    string    `json:"summary"`
}

type WalletTransaction struct {
	ID            string    `json:"id"`
	UserID        string    `json:"user_id"`
	CreatedAt     time.Time `json:"created_at"`
	TxType        string    `json:"tx_type"`
	Reference     string    `json:"reference"`
	DeltaMicros   int64     `json:"delta_micros"`
	BalanceMicros int64     `json:"balance_micros"`
	DeltaUSD      float64   `json:"delta_usd"`
	BalanceUSD    float64   `json:"balance_usd"`
}

type Voucher struct {
	Code        string     `json:"code"`
	ValueMicros int64      `json:"value_micros"`
	ValueUSD    float64    `json:"value_usd"`
	Status      string     `json:"status"` // "unused" | "redeemed" | "voided"
	CreatedBy   string     `json:"created_by"`
	CreatedAt   time.Time  `json:"created_at"`
	RedeemedBy  string     `json:"redeemed_by,omitempty"`
	RedeemedAt  *time.Time `json:"redeemed_at,omitempty"`
}

type SecurityAuditLog struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UserID    string    `json:"user_id"`
	ActorName string    `json:"actor_name"`
	Category  string    `json:"category"`
	Action    string    `json:"action"`
	Detail    string    `json:"detail"`
	IPAddr    string    `json:"ip_addr"`
}

type DailySpendPoint struct {
	Day      string  `json:"day"`
	Claude   float64 `json:"claude"`
	GPT      float64 `json:"gpt"`
	Gemini   float64 `json:"gemini"`
	DeepSeek float64 `json:"deepseek"`
	Other    float64 `json:"other"`
	TotalUSD float64 `json:"total_usd"`
}

type ModelAttribution struct {
	Model           string  `json:"model"`
	Requests        int     `json:"requests"`
	InputTokens     int64   `json:"input_tokens"`
	CacheReadTokens int64   `json:"cache_read_tokens"`
	OutputTokens    int64   `json:"output_tokens"`
	CostUSD         float64 `json:"cost_usd"`
}

type AnalyticsReport struct {
	Range          string             `json:"range"`
	TotalRequests  int                `json:"total_requests"`
	TotalTokens    int64              `json:"total_tokens"`
	CacheHitRatio  float64            `json:"cache_hit_ratio"`
	TotalSpendUSD  float64            `json:"total_spend_usd"`
	PeakRPM        int                `json:"peak_rpm"`
	ErrorRatePct   float64            `json:"error_rate_pct"`
	DailySeries    []DailySpendPoint  `json:"daily_series"`
	ModelBreakdown []ModelAttribution `json:"model_breakdown"`
}
