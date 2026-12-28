package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/security"
	"github.com/mixtusmax/norn-api/internal/storage"
)

// ── Self-Registration & Invite / Referral Codes (US1) ────────────────────────

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	initialized, err := s.store.IsInitialized(r.Context())
	if err != nil || !initialized {
		writeError(w, http.StatusForbidden, "workspace must be initialized before user registration")
		return
	}
	ws, err := s.store.GetSettings(r.Context())
	if err != nil || !ws.AllowSelfRegistration {
		writeError(w, http.StatusForbidden, "public self-registration is disabled by workspace administrator")
		return
	}

	ip := clientIP(r)
	if ok, _ := s.limiter.Allow("register-ip:"+ip, 10, 5, time.Now().UTC()); !ok {
		writeError(w, http.StatusTooManyRequests, "too many registration attempts; please wait")
		return
	}

	var body struct {
		Username   string `json:"username"`
		Email      string `json:"email"`
		Password   string `json:"password"`
		InviteCode string `json:"invite_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid registration payload")
		return
	}
	username := strings.ToLower(strings.TrimSpace(body.Username))
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if len(username) < 3 || len(username) > 48 || !strings.Contains(email, "@") {
		writeError(w, http.StatusBadRequest, "valid username (3-48 chars) and email are required")
		return
	}
	inviteCode := strings.TrimSpace(body.InviteCode)
	if ws.RequireInviteCode && inviteCode == "" {
		writeError(w, http.StatusBadRequest, "an invite code is required to register")
		return
	}
	passHash, err := security.HashPassword(body.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	user, inviterID, err := s.store.RegisterUserWithInvite(
		r.Context(),
		domain.User{
			ID:           security.GenerateID("usr"),
			Username:     username,
			Email:        email,
			TenantGroup:  "default",
			PasswordHash: passHash,
		},
		inviteCode,
		domain.USDToMicros(ws.SignupBonusUSD),
		domain.USDToMicros(ws.ReferralBonusUSD),
	)
	if err != nil {
		if errors.Is(err, storage.ErrAlreadyExists) {
			writeError(w, http.StatusConflict, "username or email already registered")
			return
		}
		if errors.Is(err, storage.ErrInviteInvalid) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "registration failed")
		return
	}

	if err := s.issueSessionCookie(w, r, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	_ = s.store.TouchUserLastSeen(r.Context(), user.ID)
	detail := fmt.Sprintf("Self-registered @%s (bonus=$%.2f)", user.Username, ws.SignupBonusUSD)
	if inviterID != "" {
		detail += fmt.Sprintf(" via invite %s", strings.ToUpper(inviteCode))
	}
	s.recordAudit(r.Context(), user, "auth", "user_registered", detail, ip)
	writeJSON(w, http.StatusCreated, map[string]any{"user": user})
}

func (s *Server) handleInvites(w http.ResponseWriter, r *http.Request) {
	u, _ := userFromContext(r.Context())
	switch r.Method {
	case http.MethodGet:
		items, err := s.store.ListInvites(r.Context(), u.ID, u.Role.IsAdmin())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to list invites")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})

	case http.MethodPost:
		var body struct {
			MaxUses int `json:"max_uses"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		maxUses := body.MaxUses
		if maxUses < 1 {
			maxUses = 1
		}
		if maxUses > 100 {
			maxUses = 100
		}
		code, err := security.GenerateVoucherCode("INV")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to generate invite code")
			return
		}
		inv, err := s.store.CreateInvite(r.Context(), domain.InviteCode{
			Code:            code,
			CreatedByUserID: u.ID,
			CreatedByName:   u.Username,
			MaxUses:         maxUses,
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to save invite code")
			return
		}
		s.recordAudit(r.Context(), u, "growth", "invite_created",
			fmt.Sprintf("Created invite %s (max_uses=%d)", inv.Code, inv.MaxUses), clientIP(r))
		writeJSON(w, http.StatusCreated, inv)

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleInviteByCode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	code := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/invites/"), "/")
	if code == "" {
		writeError(w, http.StatusBadRequest, "missing invite code")
		return
	}
	if err := s.store.DeactivateInvite(r.Context(), code, u.ID, u.Role.IsAdmin()); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusNotFound, "invite code not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to deactivate invite")
		return
	}
	s.recordAudit(r.Context(), u, "growth", "invite_revoked", fmt.Sprintf("Revoked invite %s", strings.ToUpper(code)), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true, "code": strings.ToUpper(code)})
}

// ── Online Top-Up Checkout & Idempotent Signed Webhooks (US3) ────────────────

func (s *Server) handleBillingOrders(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	orders, err := s.store.ListPaymentOrders(r.Context(), u.ID, u.Role.IsAdmin(), 40)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load payment orders")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"orders":                 orders,
		"stripe_enabled":         s.cfg.StripeSecretKey != "",
		"custom_webhook_enabled": s.cfg.PaymentWebhookSecret != "",
	})
}

func (s *Server) handleBillingCheckout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	var body struct {
		AmountUSD float64 `json:"amount_usd"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.AmountUSD < 1 || body.AmountUSD > 10_000 {
		writeError(w, http.StatusBadRequest, "amount_usd must be between 1 and 10000")
		return
	}
	provider := "custom"
	if s.cfg.StripeSecretKey != "" {
		provider = "stripe"
	}
	ord, err := s.store.CreatePaymentOrder(r.Context(), domain.PaymentOrder{
		ID:           security.GenerateID("ord"),
		UserID:       u.ID,
		Provider:     provider,
		AmountMicros: domain.USDToMicros(body.AmountUSD),
		Currency:     "usd",
		Status:       "pending",
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create payment order")
		return
	}

	if s.cfg.StripeSecretKey != "" {
		ws, _ := s.store.GetSettings(r.Context())
		origin := strings.TrimRight(ws.PublicOrigin, "/")
		if origin == "" {
			origin = s.cfg.PublicOrigin
		}
		cents := int64(body.AmountUSD * 100)
		form := url.Values{}
		form.Set("mode", "payment")
		form.Set("client_reference_id", ord.ID)
		form.Set("success_url", origin+"/?topup=success&order="+ord.ID)
		form.Set("cancel_url", origin+"/?topup=cancelled&order="+ord.ID)
		form.Set("line_items[0][quantity]", "1")
		form.Set("line_items[0][price_data][currency]", "usd")
		form.Set("line_items[0][price_data][unit_amount]", strconv.FormatInt(cents, 10))
		form.Set("line_items[0][price_data][product_data][name]", fmt.Sprintf("Norn API Prepaid Credit ($%.2f)", body.AmountUSD))
		form.Set("metadata[order_id]", ord.ID)
		form.Set("metadata[user_id]", u.ID)

		stReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost,
			s.cfg.StripeAPIBase+"/v1/checkout/sessions", strings.NewReader(form.Encode()))
		if err != nil {
			writeError(w, http.StatusBadGateway, "invalid stripe api url")
			return
		}
		stReq.Header.Set("Authorization", "Bearer "+s.cfg.StripeSecretKey)
		stReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		stReq.Header.Set("Idempotency-Key", ord.ID)

		resp, err := s.probeHTTP.Do(stReq)
		if err != nil {
			writeError(w, http.StatusBadGateway, "failed to contact Stripe API")
			return
		}
		defer resp.Body.Close()
		rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode >= 400 {
			writeError(w, http.StatusBadGateway, fmt.Sprintf("Stripe rejected checkout session (HTTP %d)", resp.StatusCode))
			return
		}
		var sess struct {
			ID  string `json:"id"`
			URL string `json:"url"`
		}
		if err := json.Unmarshal(rawResp, &sess); err != nil || sess.ID == "" {
			writeError(w, http.StatusBadGateway, "malformed Stripe checkout response")
			return
		}
		ord.ExternalID = sess.ID
		ord.CheckoutURL = sess.URL
		_ = s.store.UpdatePaymentOrderCheckout(r.Context(), ord.ID, sess.ID, sess.URL)
	}

	s.recordAudit(r.Context(), u, "billing", "checkout_created",
		fmt.Sprintf("Created %s top-up order %s ($%.2f)", ord.Provider, ord.ID, ord.AmountUSD), clientIP(r))
	writeJSON(w, http.StatusCreated, map[string]any{
		"order":        ord,
		"checkout_url": ord.CheckoutURL,
	})
}

func (s *Server) handleStripeWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.StripeWebhookSecret == "" {
		writeError(w, http.StatusServiceUnavailable, "Stripe webhook secret is not configured")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read webhook body")
		return
	}
	if !security.VerifyStripeSignature(r.Header.Get("Stripe-Signature"), raw, s.cfg.StripeWebhookSecret, time.Now().UTC()) {
		writeError(w, http.StatusUnauthorized, "invalid or expired Stripe webhook signature")
		return
	}

	var ev struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Data struct {
			Object struct {
				ID                string            `json:"id"`
				ClientReferenceID string            `json:"client_reference_id"`
				AmountTotal       int64             `json:"amount_total"` // cents
				PaymentStatus     string            `json:"payment_status"`
				Metadata          map[string]string `json:"metadata"`
			} `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil {
		writeError(w, http.StatusBadRequest, "invalid Stripe event JSON")
		return
	}
	if ev.Type != "checkout.session.completed" && ev.Type != "checkout.session.async_payment_succeeded" {
		writeJSON(w, http.StatusOK, map[string]any{"ignored": true, "type": ev.Type})
		return
	}
	obj := ev.Data.Object
	extID := obj.ID
	if extID == "" {
		extID = ev.ID
	}
	orderID := obj.Metadata["order_id"]
	if orderID == "" {
		orderID = obj.ClientReferenceID
	}
	userID := obj.Metadata["user_id"]
	amountMicros := obj.AmountTotal * (domain.MicrosPerUSD / 100) // cents -> micro-USD

	ord, settledNow, err := s.store.SettlePaymentOrderOnce(r.Context(), extID, orderID, userID, "stripe", amountMicros)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusNotFound, "matching order or user not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to settle payment order")
		return
	}
	if settledNow {
		if u, err := s.store.GetUserByID(r.Context(), ord.UserID); err == nil {
			s.recordAudit(r.Context(), u, "billing", "payment_settled",
				fmt.Sprintf("Stripe top-up settled +$%.2f (%s)", ord.AmountUSD, ord.ExternalID), clientIP(r))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settled":    settledNow,
		"idempotent": !settledNow,
		"order":      ord,
	})
}

func (s *Server) handleCustomPaymentWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.PaymentWebhookSecret == "" {
		writeError(w, http.StatusServiceUnavailable, "custom payment webhook secret is not configured")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read webhook body")
		return
	}
	if !security.VerifyCustomPaymentSignature(
		r.Header.Get("X-Norn-Payment-Timestamp"),
		r.Header.Get("X-Norn-Payment-Signature"),
		raw, s.cfg.PaymentWebhookSecret, time.Now().UTC(),
	) {
		writeError(w, http.StatusUnauthorized, "invalid or expired custom payment webhook signature")
		return
	}

	var body struct {
		ExternalID string  `json:"external_id"`
		OrderID    string  `json:"order_id"`
		UserID     string  `json:"user_id"`
		AmountUSD  float64 `json:"amount_usd"`
		Provider   string  `json:"provider"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid custom payment JSON")
		return
	}
	prov := strings.TrimSpace(body.Provider)
	if prov == "" {
		prov = "custom"
	}
	ord, settledNow, err := s.store.SettlePaymentOrderOnce(
		r.Context(), body.ExternalID, body.OrderID, body.UserID, prov, domain.USDToMicros(body.AmountUSD),
	)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusNotFound, "matching order or user not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if settledNow {
		if u, err := s.store.GetUserByID(r.Context(), ord.UserID); err == nil {
			s.recordAudit(r.Context(), u, "billing", "payment_settled",
				fmt.Sprintf("Payment (%s) settled +$%.2f (%s)", prov, ord.AmountUSD, ord.ExternalID), clientIP(r))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settled":    settledNow,
		"idempotent": !settledNow,
		"order":      ord,
	})
}
