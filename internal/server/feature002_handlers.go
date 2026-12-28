package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/security"
	"github.com/mixtusmax/norn-api/internal/storage"
	"github.com/mixtusmax/norn-api/internal/version"
)

func (s *Server) recordAudit(ctx context.Context, actor domain.User, category, action, detail, ip string) {
	ws, err := s.store.GetSettings(ctx)
	if err == nil && ws.ZeroLogPIIRedaction {
		detail = security.RedactPII(detail)
	}
	_ = s.store.AppendAuditLog(ctx, domain.SecurityAuditLog{
		ID:        security.GenerateID("aud"),
		CreatedAt: time.Now().UTC(),
		UserID:    actor.ID,
		ActorName: actor.Username,
		Category:  category,
		Action:    action,
		Detail:    detail,
		IPAddr:    ip,
	})
}

func resolveModelAlias(model string, ws domain.WorkspaceSettings) string {
	if !ws.ModelAliasRewrite || len(ws.ModelAliases) == 0 {
		return model
	}
	if mapped, ok := ws.ModelAliases[model]; ok {
		mapped = strings.TrimSpace(mapped)
		if mapped != "" && security.ValidateModelID(mapped) == nil {
			return mapped
		}
	}
	return model
}

// ── Users & Tenant Groups (US1) ──────────────────────────────────────────────

func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request) {
	actor, _ := userFromContext(r.Context())
	switch r.Method {
	case http.MethodGet:
		items, err := s.store.ListUsers(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to list users")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})

	case http.MethodPost:
		var body struct {
			Username          string          `json:"username"`
			Email             string          `json:"email"`
			Password          string          `json:"password"`
			Role              domain.UserRole `json:"role"`
			TenantGroup       string          `json:"tenant_group"`
			QuotaUSD          float64         `json:"quota_usd"`
			InitialBalanceUSD float64         `json:"initial_balance_usd"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid user payload")
			return
		}
		username := strings.ToLower(strings.TrimSpace(body.Username))
		email := strings.ToLower(strings.TrimSpace(body.Email))
		if len(username) < 3 || len(username) > 48 || !strings.Contains(email, "@") {
			writeError(w, http.StatusBadRequest, "valid username (3-48 chars) and email are required")
			return
		}
		if body.QuotaUSD < 0 || body.InitialBalanceUSD < 0 {
			writeError(w, http.StatusBadRequest, "quota and initial balance must be >= 0")
			return
		}
		role := normalizeRole(body.Role)
		if role == "" {
			writeError(w, http.StatusBadRequest, "invalid role; expected root_admin, admin, or developer")
			return
		}
		group := normalizeTenantGroup(body.TenantGroup)
		passHash, err := security.HashPassword(body.Password)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		created, err := s.store.CreateUser(r.Context(), domain.User{
			ID:            security.GenerateID("usr"),
			Username:      username,
			Email:         email,
			Role:          role,
			TenantGroup:   group,
			PasswordHash:  passHash,
			BalanceMicros: domain.USDToMicros(body.InitialBalanceUSD),
			QuotaMicros:   domain.USDToMicros(body.QuotaUSD),
		})
		if err != nil {
			if errors.Is(err, storage.ErrAlreadyExists) {
				writeError(w, http.StatusConflict, "username or email already exists")
				return
			}
			writeError(w, http.StatusInternalServerError, "failed to create user")
			return
		}
		s.recordAudit(r.Context(), actor, "governance", "user_created",
			fmt.Sprintf("Created %s (%s, group=%s, initial=$%.2f)", created.Username, created.Role, created.TenantGroup, created.BalanceUSD),
			clientIP(r))
		writeJSON(w, http.StatusCreated, created)

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleUserByID(w http.ResponseWriter, r *http.Request) {
	actor, _ := userFromContext(r.Context())
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/users/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusBadRequest, "missing user id")
		return
	}
	id := parts[0]

	// POST /api/v1/users/{id}/credit
	if len(parts) == 2 && parts[1] == "credit" {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			AmountUSD float64 `json:"amount_usd"`
			Reference string  `json:"reference"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.AmountUSD <= 0 {
			writeError(w, http.StatusBadRequest, "amount_usd must be > 0")
			return
		}
		ref := strings.TrimSpace(body.Reference)
		if ref == "" {
			ref = "admin_credit_grant"
		}
		updated, wt, err := s.store.GrantUserCredit(r.Context(), id, domain.USDToMicros(body.AmountUSD), "credit_grant", ref)
		if err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				writeError(w, http.StatusNotFound, "user not found")
				return
			}
			writeError(w, http.StatusInternalServerError, "failed to grant credit")
			return
		}
		s.recordAudit(r.Context(), actor, "billing", "credit_granted",
			fmt.Sprintf("Granted +$%.2f to %s (ref=%s)", wt.DeltaUSD, updated.Username, ref),
			clientIP(r))
		writeJSON(w, http.StatusOK, map[string]any{"user": updated, "transaction": wt})
		return
	}

	if r.Method != http.MethodPut {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Role        domain.UserRole `json:"role"`
		TenantGroup string          `json:"tenant_group"`
		QuotaUSD    float64         `json:"quota_usd"`
		Active      *bool           `json:"active"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid user update payload")
		return
	}
	existing, err := s.store.GetUserByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	role := existing.Role
	if body.Role != "" {
		role = normalizeRole(body.Role)
		if role == "" {
			writeError(w, http.StatusBadRequest, "invalid role")
			return
		}
	}
	group := existing.TenantGroup
	if strings.TrimSpace(body.TenantGroup) != "" {
		group = normalizeTenantGroup(body.TenantGroup)
	}
	quotaMicros := existing.QuotaMicros
	if body.QuotaUSD >= 0 {
		quotaMicros = domain.USDToMicros(body.QuotaUSD)
	}
	active := existing.Active
	if body.Active != nil {
		active = *body.Active
	}

	updated, err := s.store.UpdateUser(r.Context(), id, role, group, quotaMicros, active)
	if err != nil {
		if errors.Is(err, storage.ErrLastRootProtected) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to update user")
		return
	}

	action := "user_updated"
	if !active && existing.Active {
		action = "user_suspended"
	} else if active && !existing.Active {
		action = "user_reactivated"
	}
	s.recordAudit(r.Context(), actor, "governance", action,
		fmt.Sprintf("Updated %s (role=%s, group=%s, active=%t)", updated.Username, updated.Role, updated.TenantGroup, updated.Active),
		clientIP(r))
	writeJSON(w, http.StatusOK, updated)
}

func normalizeRole(r domain.UserRole) domain.UserRole {
	switch domain.UserRole(strings.ToLower(strings.TrimSpace(string(r)))) {
	case "":
		return domain.RoleDeveloper
	case domain.RoleRootAdmin:
		return domain.RoleRootAdmin
	case domain.RoleAdmin:
		return domain.RoleAdmin
	case domain.RoleDeveloper:
		return domain.RoleDeveloper
	default:
		return ""
	}
}

func normalizeTenantGroup(g string) string {
	switch strings.ToLower(strings.TrimSpace(g)) {
	case "pro", "enterprise", "vip", "default":
		return strings.ToLower(strings.TrimSpace(g))
	default:
		return "default"
	}
}

// ── Wallet & Redemption Vouchers (US2 & US3) ─────────────────────────────────

func (s *Server) handleWallet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	txs, err := s.store.ListWalletTransactions(r.Context(), u.ID, 60)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load wallet ledger")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"balance_usd":  u.BalanceUSD,
		"spent_usd":    u.SpentUSD,
		"quota_usd":    u.QuotaUSD,
		"tenant_group": u.TenantGroup,
		"transactions": txs,
	})
}

func (s *Server) handleWalletRedeem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Code) == "" {
		writeError(w, http.StatusBadRequest, "voucher code is required")
		return
	}
	updated, wt, err := s.store.RedeemVoucher(r.Context(), u.ID, u.Username, body.Code)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusNotFound, "voucher code not found")
			return
		}
		if errors.Is(err, storage.ErrVoucherUsed) {
			writeError(w, http.StatusConflict, "voucher has already been redeemed or voided")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to redeem voucher")
		return
	}
	s.recordAudit(r.Context(), u, "billing", "voucher_redeemed",
		fmt.Sprintf("Redeemed voucher %s (+$%.2f)", wt.Reference, wt.DeltaUSD),
		clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"balance_usd": updated.BalanceUSD,
		"user":        updated,
		"transaction": wt,
	})
}

func (s *Server) handleVouchers(w http.ResponseWriter, r *http.Request) {
	actor, _ := userFromContext(r.Context())
	switch r.Method {
	case http.MethodGet:
		status := r.URL.Query().Get("status")
		items, err := s.store.ListVouchers(r.Context(), status)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to list vouchers")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})

	case http.MethodPost:
		var body struct {
			Prefix   string  `json:"prefix"`
			ValueUSD float64 `json:"value_usd"`
			Quantity int     `json:"quantity"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid voucher batch payload")
			return
		}
		if body.ValueUSD <= 0 || body.ValueUSD > 100_000 {
			writeError(w, http.StatusBadRequest, "value_usd must be between 0.01 and 100000")
			return
		}
		if body.Quantity < 1 || body.Quantity > 50 {
			writeError(w, http.StatusBadRequest, "quantity must be between 1 and 50")
			return
		}
		now := time.Now().UTC()
		valMicros := domain.USDToMicros(body.ValueUSD)
		batch := make([]domain.Voucher, 0, body.Quantity)
		for i := 0; i < body.Quantity; i++ {
			code, err := security.GenerateVoucherCode(body.Prefix)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "failed to generate voucher entropy")
				return
			}
			batch = append(batch, domain.Voucher{
				Code:        code,
				ValueMicros: valMicros,
				ValueUSD:    domain.MicrosToUSD(valMicros),
				Status:      "unused",
				CreatedBy:   actor.Username,
				CreatedAt:   now,
			})
		}
		if err := s.store.CreateVouchersBatch(r.Context(), batch); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to persist voucher batch")
			return
		}
		s.recordAudit(r.Context(), actor, "billing", "vouchers_generated",
			fmt.Sprintf("Generated %d vouchers of $%.2f each", len(batch), body.ValueUSD),
			clientIP(r))
		writeJSON(w, http.StatusCreated, map[string]any{"items": batch})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleVoucherByCode(w http.ResponseWriter, r *http.Request) {
	actor, _ := userFromContext(r.Context())
	code := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/vouchers/"), "/")
	if code == "" {
		writeError(w, http.StatusBadRequest, "missing voucher code")
		return
	}
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if err := s.store.VoidVoucher(r.Context(), code); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusNotFound, "voucher not found")
			return
		}
		if errors.Is(err, storage.ErrVoucherUsed) {
			writeError(w, http.StatusConflict, "only unused vouchers can be voided")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to void voucher")
		return
	}
	s.recordAudit(r.Context(), actor, "billing", "voucher_voided",
		fmt.Sprintf("Voided voucher %s", strings.ToUpper(code)),
		clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"voided": true, "code": strings.ToUpper(code)})
}

// ── Security, RFC 6238 TOTP & Sessions (US4) ─────────────────────────────────

func (s *Server) handleSecurityOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	curHash := currentSessionTokenHash(r)
	sessions, err := s.store.ListUserSessions(r.Context(), u.ID, curHash)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load sessions")
		return
	}
	logs, err := s.store.ListAuditLogs(r.Context(), u.ID, u.Role.IsAdmin(), 40)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load audit logs")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"totp_enabled": u.TOTPEnabled,
		"sessions":     sessions,
		"audit_logs":   logs,
	})
}

func (s *Server) handleTOTPEnroll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	secret, err := security.GenerateTOTPSecret()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate TOTP secret")
		return
	}
	enc, err := s.box.Encrypt(secret)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encrypt TOTP secret")
		return
	}
	if err := s.store.SetUserTOTPPending(r.Context(), u.ID, enc); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store TOTP secret")
		return
	}
	ws, _ := s.store.GetSettings(r.Context())
	uri := security.FormatTOTPURI(ws.SiteName, u.Email, secret)
	s.recordAudit(r.Context(), u, "security", "totp_enroll_started", "Generated new RFC 6238 TOTP secret", clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"secret":      secret,
		"otpauth_uri": uri,
	})
}

func (s *Server) handleTOTPVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	now := time.Now().UTC()
	if ok, _ := s.limiter.Allow("totp:"+u.ID, 5, 5, now); !ok {
		writeError(w, http.StatusTooManyRequests, "too many TOTP verification attempts; please wait")
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Code) == "" {
		writeError(w, http.StatusBadRequest, "6-digit TOTP code is required")
		return
	}
	fresh, err := s.store.GetUserByID(r.Context(), u.ID)
	if err != nil || fresh.TOTPSecretEnc == "" {
		writeError(w, http.StatusBadRequest, "no pending TOTP enrollment found; start enrollment first")
		return
	}
	secret, err := s.box.Decrypt(fresh.TOTPSecretEnc)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to decrypt TOTP secret")
		return
	}
	ok, step := security.VerifyTOTP(secret, body.Code, now, 0)
	if !ok {
		s.recordAudit(r.Context(), u, "security", "totp_verify_failed", "Invalid 6-digit TOTP enrollment code", clientIP(r))
		writeError(w, http.StatusUnauthorized, "invalid TOTP code")
		return
	}
	if err := s.store.ActivateUserTOTP(r.Context(), u.ID, step); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to activate TOTP")
		return
	}
	s.recordAudit(r.Context(), u, "security", "totp_enabled", "Two-factor authentication activated", clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"totp_enabled": true})
}

func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	var body struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "password or TOTP code is required")
		return
	}
	fresh, err := s.store.GetUserByID(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}

	verified := false
	if strings.TrimSpace(body.Password) != "" && security.VerifyPassword(body.Password, fresh.PasswordHash) {
		verified = true
	} else if strings.TrimSpace(body.Code) != "" && fresh.TOTPSecretEnc != "" {
		now := time.Now().UTC()
		if ok, _ := s.limiter.Allow("totp:"+u.ID, 5, 5, now); !ok {
			writeError(w, http.StatusTooManyRequests, "too many TOTP attempts")
			return
		}
		if secret, err := s.box.Decrypt(fresh.TOTPSecretEnc); err == nil {
			if ok, _ := security.VerifyTOTP(secret, body.Code, now, fresh.TOTPLastStep); ok {
				verified = true
			}
		}
	}
	if !verified {
		writeError(w, http.StatusUnauthorized, "re-authentication with current password or valid TOTP code failed")
		return
	}
	if err := s.store.DisableUserTOTP(r.Context(), u.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to disable TOTP")
		return
	}
	s.recordAudit(r.Context(), u, "security", "totp_disabled", "Two-factor authentication disabled", clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"totp_enabled": false})
}

func (s *Server) handleSecuritySessionByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/security/sessions/"), "/")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing session id")
		return
	}
	err := s.store.RevokeUserSession(r.Context(), u.ID, id, currentSessionTokenHash(r))
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusNotFound, "session not found")
			return
		}
		if strings.Contains(err.Error(), "current active session") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to revoke session")
		return
	}
	s.recordAudit(r.Context(), u, "security", "session_revoked", fmt.Sprintf("Revoked session %s", id), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true, "id": id})
}

// ── Analytics & System Telemetry (US5) ───────────────────────────────────────

func (s *Server) handleAnalytics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	report, err := s.store.GetAnalytics(r.Context(), u.ID, u.Role.IsAdmin(), r.URL.Query().Get("range"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to aggregate usage analytics")
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	ws, _ := s.store.GetSettings(r.Context())
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	allocMB := math.Round(float64(ms.Alloc)/(1024*1024)*10) / 10

	matrix := []map[string]any{
		{"inbound": "OpenAI /v1/chat/completions", "openai": "Native Pass-Through", "anthropic": "Full Translation + Cache", "gemini": "Canonical SSE Bridge"},
		{"inbound": "OpenAI /v1/responses", "openai": "Native Pass-Through", "anthropic": "Canonical Messages Bridge", "gemini": "Canonical Content Bridge"},
		{"inbound": "Anthropic /v1/messages", "openai": "System + Usage Bridge", "anthropic": "Native Pass-Through", "gemini": "SystemInstruction Bridge"},
		{"inbound": "Gemini /v1beta/models", "openai": "Candidate SSE Bridge", "anthropic": "Content Block Bridge", "gemini": "Native Pass-Through"},
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"version":         version.Version,
		"commit":          version.Commit,
		"go_version":      runtime.Version(),
		"goroutines":      runtime.NumGoroutine(),
		"alloc_mb":        allocMB,
		"uptime_seconds":  int(time.Since(s.startedAt).Seconds()),
		"dialect":         s.store.Dialect(),
		"protocol_matrix": matrix,
		"settings":        ws,
	})
}
