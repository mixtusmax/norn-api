package storage

import (
	"context"
	"errors"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
)

var (
	ErrNotFound         = errors.New("record not found")
	ErrAlreadyExists    = errors.New("record already exists")
	ErrSetupCompleted   = errors.New("initial setup already completed")
	ErrSpendCapExceeded = errors.New("api key spend cap exceeded")
)

// Store defines the persistence boundary implemented by the dual SQLite/PostgreSQL SQLStore.
type Store interface {
	Close() error
	Ping(ctx context.Context) error
	Dialect() string

	// Setup & Users (US1)
	IsInitialized(ctx context.Context) (bool, error)
	CreateRootAdminOnce(ctx context.Context, u domain.User, siteName, publicOrigin string) (domain.User, error)
	GetUserByID(ctx context.Context, id string) (domain.User, error)
	GetUserByLogin(ctx context.Context, login string) (domain.User, error)

	// Sessions (US1)
	CreateSession(ctx context.Context, s domain.AuthSession) error
	GetSessionByTokenHash(ctx context.Context, tokenHash string) (domain.AuthSession, error)
	DeleteSessionByTokenHash(ctx context.Context, tokenHash string) error

	// Channels (US2)
	ListChannels(ctx context.Context) ([]domain.Channel, error)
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

	// Models, Usage Logs & Settings (US5)
	ListModels(ctx context.Context) ([]domain.ModelPricing, error)
	GetModel(ctx context.Context, id string) (domain.ModelPricing, error)
	AppendUsageLog(ctx context.Context, entry domain.UsageLog) error
	ListUsageLogs(ctx context.Context, userID string, includeAll bool, modelFilter string, limit int) ([]domain.UsageLog, error)
	GetOverviewStats(ctx context.Context, since time.Time) (OverviewStats, error)
	GetSettings(ctx context.Context) (domain.WorkspaceSettings, error)
	UpdateSettings(ctx context.Context, s domain.WorkspaceSettings) (domain.WorkspaceSettings, error)
}

type OverviewStats struct {
	Requests24h  int   `json:"requests_24h"`
	Success24h   int   `json:"success_24h"`
	Spend24hMic  int64 `json:"spend_24h_micros"`
	MedianTTFTMs int   `json:"median_ttft_ms"`
}
