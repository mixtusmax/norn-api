package storage

import (
	"context"
	"errors"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/router"
)

var (
	ErrNotFound            = errors.New("record not found")
	ErrAlreadyExists       = errors.New("record already exists")
	ErrSetupCompleted      = errors.New("initial setup already completed")
	ErrSpendCapExceeded    = errors.New("api key spend cap exceeded")
	ErrInsufficientBalance = errors.New("insufficient account balance")
	ErrLastRootProtected   = errors.New("cannot suspend or demote the sole active root administrator")
	ErrVoucherUsed         = errors.New("voucher already redeemed or voided")
	ErrInviteInvalid       = errors.New("invite code is invalid, revoked, or exhausted")
	ErrOrderAlreadyPaid    = errors.New("payment order already settled")
)

// Store defines the persistence boundary implemented by the dual SQLite/PostgreSQL SQLStore.
type Store interface {
	Close() error
	Ping(ctx context.Context) error
	Dialect() string

	// Setup & Users (US1 + Feature 002 US1)
	IsInitialized(ctx context.Context) (bool, error)
	CreateRootAdminOnce(ctx context.Context, u domain.User, siteName, publicOrigin string) (domain.User, error)
	GetUserByID(ctx context.Context, id string) (domain.User, error)
	GetUserByLogin(ctx context.Context, login string) (domain.User, error)
	ListUsers(ctx context.Context) ([]domain.User, error)
	CreateUser(ctx context.Context, u domain.User) (domain.User, error)
	UpdateUser(ctx context.Context, id string, role domain.UserRole, group string, quotaMicros int64, active bool) (domain.User, error)
	TouchUserLastSeen(ctx context.Context, userID string) error

	// Sessions & Security Audit (Feature 002 US4)
	CreateSession(ctx context.Context, s domain.AuthSession) error
	GetSessionByTokenHash(ctx context.Context, tokenHash string) (domain.AuthSession, error)
	DeleteSessionByTokenHash(ctx context.Context, tokenHash string) error
	ListUserSessions(ctx context.Context, userID, currentTokenHash string) ([]domain.AuthSession, error)
	RevokeUserSession(ctx context.Context, userID, sessionID, currentTokenHash string) error
	SetUserTOTPPending(ctx context.Context, userID, encryptedSecret string) error
	ActivateUserTOTP(ctx context.Context, userID string, step int64) error
	DisableUserTOTP(ctx context.Context, userID string) error
	RecordTOTPStep(ctx context.Context, userID string, step int64) error
	AppendAuditLog(ctx context.Context, e domain.SecurityAuditLog) error
	ListAuditLogs(ctx context.Context, userID string, includeAll bool, limit int) ([]domain.SecurityAuditLog, error)

	// Wallet & Vouchers (Feature 002 US2 & US3)
	ListWalletTransactions(ctx context.Context, userID string, limit int) ([]domain.WalletTransaction, error)
	GrantUserCredit(ctx context.Context, userID string, deltaMicros int64, txType, reference string) (domain.User, domain.WalletTransaction, error)
	ListVouchers(ctx context.Context, statusFilter string) ([]domain.Voucher, error)
	CreateVouchersBatch(ctx context.Context, items []domain.Voucher) error
	VoidVoucher(ctx context.Context, code string) error
	RedeemVoucher(ctx context.Context, userID, username, code string) (domain.User, domain.WalletTransaction, error)

	// Channels (US2)
	ListChannels(ctx context.Context) ([]domain.Channel, error)
	ChannelIndex(ctx context.Context) (*router.ChannelIndex, error)
	GetChannel(ctx context.Context, id string) (domain.Channel, error)
	CreateChannel(ctx context.Context, ch domain.Channel) (domain.Channel, error)
	UpdateChannel(ctx context.Context, ch domain.Channel, preserveKey bool) (domain.Channel, error)
	DeleteChannel(ctx context.Context, id string) error
	UpdateChannelHealth(ctx context.Context, id string, status domain.ChannelStatus, detail string, ttftMs int, failStreak int, cooldownUntil *time.Time) error

	// API Keys & Atomic Quota Reservation (US3)
	ListAPIKeys(ctx context.Context, userID string, includeAll bool) ([]domain.APIKey, error)
	LookupActiveAPIKeyByHash(ctx context.Context, keyHash string) (domain.APIKey, error)
	CreateAPIKey(ctx context.Context, key domain.APIKey) (domain.APIKey, error)
	RevokeAPIKey(ctx context.Context, id string, requesterID string, isAdmin bool) error
	ReserveKeyQuota(ctx context.Context, keyID string, reserveMicros int64) error
	SettleKeyQuota(ctx context.Context, keyID string, userID string, reservedMicros int64, actualMicros int64) error
	ReserveRequestQuota(ctx context.Context, keyID, userID string, capMicros, holdMicros int64) (QuotaReservation, error)
	SettleRequestQuota(ctx context.Context, res QuotaReservation, actualMicros int64) error

	// Models, Usage Logs & Settings (US5 + Feature 004)
	ListModels(ctx context.Context) ([]domain.ModelPricing, error)
	GetModel(ctx context.Context, id string) (domain.ModelPricing, error)
	CreateModel(ctx context.Context, m domain.ModelPricing) (domain.ModelPricing, error)
	UpdateModel(ctx context.Context, m domain.ModelPricing) (domain.ModelPricing, error)
	DeleteModel(ctx context.Context, id string) error
	AppendUsageLog(ctx context.Context, entry domain.UsageLog) error
	ListUsageLogs(ctx context.Context, userID string, includeAll bool, modelFilter string, limit int) ([]domain.UsageLog, error)
	GetOverviewStats(ctx context.Context, since time.Time) (OverviewStats, error)
	GetAnalytics(ctx context.Context, userID string, includeAll bool, window string) (domain.AnalyticsReport, error)
	GetSettings(ctx context.Context) (domain.WorkspaceSettings, error)
	UpdateSettings(ctx context.Context, s domain.WorkspaceSettings) (domain.WorkspaceSettings, error)
	AppendAlertDelivery(ctx context.Context, d domain.AlertDelivery) error
	ListAlertDeliveries(ctx context.Context, limit int) ([]domain.AlertDelivery, error)

	// Commercialization: Self-Registration, Invites, OAuth & Idempotent Payments (Feature 005)
	RegisterUserWithInvite(ctx context.Context, u domain.User, inviteCode string, signupBonusMicros, referralBonusMicros int64) (domain.User, string, error)
	ListInvites(ctx context.Context, userID string, includeAll bool) ([]domain.InviteCode, error)
	CreateInvite(ctx context.Context, inv domain.InviteCode) (domain.InviteCode, error)
	DeactivateInvite(ctx context.Context, code, requesterID string, isAdmin bool) error
	FindUserByOAuthIdentity(ctx context.Context, provider, subject string) (domain.User, error)
	BindOAuthIdentity(ctx context.Context, id domain.OAuthIdentity) error
	CreatePaymentOrder(ctx context.Context, ord domain.PaymentOrder) (domain.PaymentOrder, error)
	UpdatePaymentOrderCheckout(ctx context.Context, id, externalID, checkoutURL string) error
	ListPaymentOrders(ctx context.Context, userID string, includeAll bool, limit int) ([]domain.PaymentOrder, error)
	SettlePaymentOrderOnce(ctx context.Context, externalID, orderID, fallbackUserID, provider string, amountMicros int64) (order domain.PaymentOrder, settledNow bool, err error)
}

type OverviewStats struct {
	Requests24h  int   `json:"requests_24h"`
	Success24h   int   `json:"success_24h"`
	Spend24hMic  int64 `json:"spend_24h_micros"`
	MedianTTFTMs int   `json:"median_ttft_ms"`
}
