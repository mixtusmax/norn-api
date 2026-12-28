package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/security"
	"github.com/mixtusmax/norn-api/internal/storage"
)

type ctxKey string

const ctxUserKey ctxKey = "auth_user"

func userFromContext(ctx context.Context) (domain.User, bool) {
	u, ok := ctx.Value(ctxUserKey).(domain.User)
	return u, ok
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.authenticateSession(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		ctx := context.WithValue(r.Context(), ctxUserKey, u)
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		u, _ := userFromContext(r.Context())
		if !u.Role.IsAdmin() {
			writeError(w, http.StatusForbidden, "administrator role required")
			return
		}
		next(w, r)
	})
}

func currentSessionTokenHash(r *http.Request) string {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return ""
	}
	return security.SHA256Hex(c.Value)
}

func (s *Server) authenticateSession(r *http.Request) (domain.User, bool) {
	tokHash := currentSessionTokenHash(r)
	if tokHash == "" {
		return domain.User{}, false
	}
	ses, err := s.store.GetSessionByTokenHash(r.Context(), tokHash)
	if err != nil || time.Now().UTC().After(ses.ExpiresAt) {
		return domain.User{}, false
	}
	u, err := s.store.GetUserByID(r.Context(), ses.UserID)
	if err != nil || !u.Active {
		return domain.User{}, false
	}
	return u, true
}

func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	initialized, err := s.store.IsInitialized(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check initialization state")
		return
	}
	ws, _ := s.store.GetSettings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"initialized":             initialized,
		"site_name":               ws.SiteName,
		"allow_self_registration": ws.AllowSelfRegistration,
		"require_invite_code":     ws.RequireInviteCode,
		"oauth_providers":         s.configuredOAuthProviders(),
		"stripe_enabled":          s.cfg.StripeSecretKey != "",
	})
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Username     string `json:"username"`
		Email        string `json:"email"`
		Password     string `json:"password"`
		SiteName     string `json:"site_name"`
		PublicOrigin string `json:"public_origin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid setup payload")
		return
	}
	username := strings.ToLower(strings.TrimSpace(body.Username))
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if len(username) < 3 || len(username) > 48 || !strings.Contains(email, "@") {
		writeError(w, http.StatusBadRequest, "valid username (3-48 chars) and email are required")
		return
	}
	passHash, err := security.HashPassword(body.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	user, err := s.store.CreateRootAdminOnce(r.Context(), domain.User{
		ID:            security.GenerateID("usr"),
		Username:      username,
		Email:         email,
		TenantGroup:   "enterprise",
		PasswordHash:  passHash,
		BalanceMicros: 100 * domain.MicrosPerUSD,
	}, strings.TrimSpace(body.SiteName), strings.TrimSpace(body.PublicOrigin))
	if err != nil {
		if errors.Is(err, storage.ErrSetupCompleted) {
			writeError(w, http.StatusForbidden, "initial setup has already been completed")
			return
		}
		writeError(w, http.StatusInternalServerError, "setup failed")
		return
	}

	if err := s.issueSessionCookie(w, r, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	_ = s.store.TouchUserLastSeen(r.Context(), user.ID)
	s.recordAudit(r.Context(), user, "auth", "root_initialized", "Root administrator account initialized", clientIP(r))
	writeJSON(w, http.StatusCreated, map[string]any{"user": user})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Login    string `json:"login"`
		Password string `json:"password"`
		TOTPCode string `json:"totp_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid login payload")
		return
	}

	ip := clientIP(r)
	now := time.Now().UTC()
	if ok, _ := s.limiter.Allow("login-ip:"+ip, 20, 5, now); !ok {
		writeError(w, http.StatusTooManyRequests, "too many login attempts; please wait")
		return
	}
	loginNorm := strings.ToLower(strings.TrimSpace(body.Login))
	if ok, _ := s.limiter.Allow("login-acct:"+loginNorm, 10, 5, now); !ok {
		writeError(w, http.StatusTooManyRequests, "too many login attempts; please wait")
		return
	}

	user, err := s.store.GetUserByLogin(r.Context(), loginNorm)
	if err != nil || !user.Active || !security.VerifyPassword(body.Password, user.PasswordHash) {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}

	if user.TOTPEnabled {
		if strings.TrimSpace(body.TOTPCode) == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": map[string]any{
					"code":          http.StatusUnauthorized,
					"message":       "TOTP code required",
					"totp_required": true,
				},
			})
			return
		}
		if ok, _ := s.limiter.Allow("totp:"+user.ID, 5, 5, now); !ok {
			writeError(w, http.StatusTooManyRequests, "too many TOTP attempts; please wait")
			return
		}
		secret, err := s.box.Decrypt(user.TOTPSecretEnc)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to verify TOTP state")
			return
		}
		ok, step := security.VerifyTOTP(secret, body.TOTPCode, now, user.TOTPLastStep)
		if !ok {
			s.recordAudit(r.Context(), user, "auth", "totp_login_failed", "Rejected invalid or replayed TOTP code during login", ip)
			writeError(w, http.StatusUnauthorized, "invalid or replayed TOTP code")
			return
		}
		_ = s.store.RecordTOTPStep(r.Context(), user.ID, step)
	}

	if err := s.issueSessionCookie(w, r, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	_ = s.store.TouchUserLastSeen(r.Context(), user.ID)
	detail := "Console session created"
	if user.TOTPEnabled {
		detail = "Console session created (TOTP verified)"
	}
	s.recordAudit(r.Context(), user, "auth", "login_success", detail, ip)
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		_ = s.store.DeleteSessionByTokenHash(r.Context(), security.SHA256Hex(c.Value))
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r, s.cfg.PublicOrigin),
	})
	writeJSON(w, http.StatusOK, map[string]any{"logged_out": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) issueSessionCookie(w http.ResponseWriter, r *http.Request, userID string) error {
	rawToken, tokenHash, err := security.GenerateSessionToken()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	exp := now.Add(7 * 24 * time.Hour)
	if err := s.store.CreateSession(r.Context(), domain.AuthSession{
		ID:        security.GenerateID("ses"),
		UserID:    userID,
		TokenHash: tokenHash,
		UserAgent: truncate(r.UserAgent(), 200),
		IPAddr:    clientIP(r),
		ExpiresAt: exp,
		CreatedAt: now,
	}); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    rawToken,
		Path:     "/",
		Expires:  exp,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r, s.cfg.PublicOrigin),
	})
	return nil
}

const ctxClientIPKey ctxKey = "client_ip"

func clientIP(r *http.Request) string {
	if ip, ok := r.Context().Value(ctxClientIPKey).(string); ok && ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) resolveClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if len(s.cfg.TrustedProxies) == 0 {
		return host
	}
	remoteAddr, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil || !isTrustedProxy(remoteAddr, s.cfg.TrustedProxies) {
		return host
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			cand := strings.TrimSpace(parts[i])
			if addr, err := netip.ParseAddr(cand); err == nil && !isTrustedProxy(addr, s.cfg.TrustedProxies) {
				return addr.Unmap().String()
			}
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		if addr, err := netip.ParseAddr(xri); err == nil {
			return addr.Unmap().String()
		}
	}
	return host
}

func isTrustedProxy(addr netip.Addr, trusted []netip.Prefix) bool {
	addr = addr.Unmap()
	for _, pfx := range trusted {
		if pfx.Contains(addr) {
			return true
		}
	}
	return false
}

func isHTTPS(r *http.Request, origin string) bool {
	return r.TLS != nil || strings.HasPrefix(strings.ToLower(origin), "https://")
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
