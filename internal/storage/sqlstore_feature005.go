package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/security"
)

// ── Self-Registration, Atomic Invites & Referrals (Feature 005 US1) ──────────

// RegisterUserWithInvite atomically consumes an invite code (when provided), creates a developer user,
// credits signup_bonus_micros to the new user, and credits referral_bonus_micros to the inviter.
func (s *SQLStore) RegisterUserWithInvite(
	ctx context.Context,
	u domain.User,
	inviteCode string,
	signupBonusMicros, referralBonusMicros int64,
) (domain.User, string, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return domain.User{}, "", err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339Nano)
	var inviterID string
	normCode := strings.ToUpper(strings.TrimSpace(inviteCode))
	if normCode != "" {
		res, err := tx.ExecContext(ctx, s.q(`
			UPDATE invite_codes
			SET used_count = used_count + 1
			WHERE code = ? AND active = 1 AND used_count < max_uses`), normCode)
		if err != nil {
			return domain.User{}, "", err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return domain.User{}, "", ErrInviteInvalid
		}
		_ = tx.QueryRowContext(ctx, s.q(`SELECT created_by_user_id FROM invite_codes WHERE code = ?`), normCode).Scan(&inviterID)
	}

	u.Username = strings.ToLower(strings.TrimSpace(u.Username))
	u.Email = strings.ToLower(strings.TrimSpace(u.Email))
	u.Role = domain.RoleDeveloper
	if u.TenantGroup == "" {
		u.TenantGroup = "default"
	}
	if signupBonusMicros < 0 {
		signupBonusMicros = 0
	}
	u.BalanceMicros = signupBonusMicros
	u.BalanceUSD = domain.MicrosToUSD(signupBonusMicros)
	u.Active = true
	u.CreatedAt = now
	u.UpdatedAt = now

	_, err = tx.ExecContext(ctx, s.q(`
		INSERT INTO users (id, username, email, role, tenant_group, password_hash, balance_micros, spent_micros, quota_micros, active, created_at, updated_at)
		VALUES (?, ?, ?, 'developer', ?, ?, ?, 0, 0, 1, ?, ?)`),
		u.ID, u.Username, u.Email, u.TenantGroup, u.PasswordHash, u.BalanceMicros, nowStr, nowStr,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.User{}, "", ErrAlreadyExists
		}
		return domain.User{}, "", err
	}

	if signupBonusMicros > 0 {
		ref := "welcome_signup_bonus"
		if normCode != "" {
			ref = "invite:" + normCode
		}
		if _, err := tx.ExecContext(ctx, s.q(`
			INSERT INTO wallet_transactions (id, user_id, created_at, tx_type, reference, delta_micros, balance_micros)
			VALUES (?, ?, ?, 'signup_bonus', ?, ?, ?)`),
			security.GenerateID("tx"), u.ID, nowStr, ref, signupBonusMicros, signupBonusMicros,
		); err != nil {
			return domain.User{}, "", err
		}
	}

	if inviterID != "" && referralBonusMicros > 0 {
		if _, err := tx.ExecContext(ctx, s.q(`
			UPDATE users SET balance_micros = balance_micros + ?, updated_at = ? WHERE id = ?`),
			referralBonusMicros, nowStr, inviterID,
		); err != nil {
			return domain.User{}, "", err
		}
		var invBal int64
		if err := tx.QueryRowContext(ctx, s.q(`SELECT balance_micros FROM users WHERE id = ?`), inviterID).Scan(&invBal); err == nil {
			_, _ = tx.ExecContext(ctx, s.q(`
				INSERT INTO wallet_transactions (id, user_id, created_at, tx_type, reference, delta_micros, balance_micros)
				VALUES (?, ?, ?, 'referral_bonus', ?, ?, ?)`),
				security.GenerateID("tx"), inviterID, nowStr, "referred:"+u.Username, referralBonusMicros, invBal,
			)
		}
	}

	if err := tx.Commit(); err != nil {
		return domain.User{}, "", err
	}
	if s.ledger != nil && inviterID != "" && referralBonusMicros > 0 {
		s.ledger.CreditUser(inviterID, referralBonusMicros)
	}
	return u, inviterID, nil
}

func (s *SQLStore) ListInvites(ctx context.Context, userID string, includeAll bool) ([]domain.InviteCode, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if includeAll {
		rows, err = s.db.QueryContext(ctx, `
			SELECT code, created_by_user_id, created_by_name, max_uses, used_count, active, created_at
			FROM invite_codes ORDER BY created_at DESC LIMIT 100`)
	} else {
		rows, err = s.db.QueryContext(ctx, s.q(`
			SELECT code, created_by_user_id, created_by_name, max_uses, used_count, active, created_at
			FROM invite_codes WHERE created_by_user_id = ? ORDER BY created_at DESC LIMIT 100`), userID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.InviteCode, 0)
	for rows.Next() {
		var inv domain.InviteCode
		var act int
		var cAt string
		if err := rows.Scan(&inv.Code, &inv.CreatedByUserID, &inv.CreatedByName, &inv.MaxUses, &inv.UsedCount, &act, &cAt); err != nil {
			return nil, err
		}
		inv.Active = act != 0
		inv.CreatedAt, _ = time.Parse(time.RFC3339Nano, cAt)
		out = append(out, inv)
	}
	return out, rows.Err()
}

func (s *SQLStore) CreateInvite(ctx context.Context, inv domain.InviteCode) (domain.InviteCode, error) {
	if inv.MaxUses < 1 {
		inv.MaxUses = 1
	}
	if inv.CreatedAt.IsZero() {
		inv.CreatedAt = time.Now().UTC()
	}
	inv.Code = strings.ToUpper(strings.TrimSpace(inv.Code))
	inv.Active = true
	_, err := s.db.ExecContext(ctx, s.q(`
		INSERT INTO invite_codes (code, created_by_user_id, created_by_name, max_uses, used_count, active, created_at)
		VALUES (?, ?, ?, ?, 0, 1, ?)`),
		inv.Code, inv.CreatedByUserID, inv.CreatedByName, inv.MaxUses, inv.CreatedAt.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return domain.InviteCode{}, err
	}
	return inv, nil
}

func (s *SQLStore) DeactivateInvite(ctx context.Context, code, requesterID string, isAdmin bool) error {
	norm := strings.ToUpper(strings.TrimSpace(code))
	var res sql.Result
	var err error
	if isAdmin {
		res, err = s.db.ExecContext(ctx, s.q(`UPDATE invite_codes SET active = 0 WHERE code = ?`), norm)
	} else {
		res, err = s.db.ExecContext(ctx, s.q(`UPDATE invite_codes SET active = 0 WHERE code = ? AND created_by_user_id = ?`), norm, requesterID)
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ── OAuth2 / OIDC Identity Binding (Feature 005 US2) ─────────────────────────

func (s *SQLStore) FindUserByOAuthIdentity(ctx context.Context, provider, subject string) (domain.User, error) {
	var userID string
	err := s.db.QueryRowContext(ctx, s.q(`
		SELECT user_id FROM oauth_identities WHERE provider = ? AND provider_subject = ?`),
		strings.ToLower(strings.TrimSpace(provider)), strings.TrimSpace(subject),
	).Scan(&userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.User{}, ErrNotFound
		}
		return domain.User{}, err
	}
	return s.GetUserByID(ctx, userID)
}

func (s *SQLStore) BindOAuthIdentity(ctx context.Context, id domain.OAuthIdentity) error {
	if id.CreatedAt.IsZero() {
		id.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, s.q(`
		INSERT INTO oauth_identities (provider, provider_subject, user_id, email, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (provider, provider_subject) DO NOTHING`),
		strings.ToLower(strings.TrimSpace(id.Provider)), strings.TrimSpace(id.ProviderSubject),
		id.UserID, strings.ToLower(strings.TrimSpace(id.Email)), id.CreatedAt.UTC().Format(time.RFC3339Nano),
	)
	return err
}

// ── Online Payment Orders & ACID Idempotent Settlement (Feature 005 US3) ─────

func (s *SQLStore) CreatePaymentOrder(ctx context.Context, ord domain.PaymentOrder) (domain.PaymentOrder, error) {
	if ord.ID == "" {
		ord.ID = security.GenerateID("ord")
	}
	if ord.ExternalID == "" {
		ord.ExternalID = ord.ID
	}
	if ord.Currency == "" {
		ord.Currency = "usd"
	}
	if ord.Status == "" {
		ord.Status = "pending"
	}
	if ord.CreatedAt.IsZero() {
		ord.CreatedAt = time.Now().UTC()
	}
	ord.AmountUSD = domain.MicrosToUSD(ord.AmountMicros)
	_, err := s.db.ExecContext(ctx, s.q(`
		INSERT INTO payment_orders (id, external_id, user_id, provider, amount_micros, currency, status, checkout_url, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		ord.ID, ord.ExternalID, ord.UserID, ord.Provider, ord.AmountMicros, ord.Currency, ord.Status, ord.CheckoutURL,
		ord.CreatedAt.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return domain.PaymentOrder{}, err
	}
	return ord, nil
}

func (s *SQLStore) UpdatePaymentOrderCheckout(ctx context.Context, id, externalID, checkoutURL string) error {
	_, err := s.db.ExecContext(ctx, s.q(`
		UPDATE payment_orders SET external_id = ?, checkout_url = ? WHERE id = ?`),
		externalID, checkoutURL, id,
	)
	return err
}

func (s *SQLStore) ListPaymentOrders(ctx context.Context, userID string, includeAll bool, limit int) ([]domain.PaymentOrder, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	var (
		rows *sql.Rows
		err  error
	)
	if includeAll {
		rows, err = s.db.QueryContext(ctx, s.q(`
			SELECT id, external_id, user_id, provider, amount_micros, currency, status, checkout_url, created_at, paid_at
			FROM payment_orders ORDER BY created_at DESC LIMIT ?`), limit)
	} else {
		rows, err = s.db.QueryContext(ctx, s.q(`
			SELECT id, external_id, user_id, provider, amount_micros, currency, status, checkout_url, created_at, paid_at
			FROM payment_orders WHERE user_id = ? ORDER BY created_at DESC LIMIT ?`), userID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.PaymentOrder, 0)
	for rows.Next() {
		var (
			o   domain.PaymentOrder
			cAt string
			pAt sql.NullString
		)
		if err := rows.Scan(&o.ID, &o.ExternalID, &o.UserID, &o.Provider, &o.AmountMicros, &o.Currency, &o.Status, &o.CheckoutURL, &cAt, &pAt); err != nil {
			return nil, err
		}
		o.AmountUSD = domain.MicrosToUSD(o.AmountMicros)
		o.CreatedAt, _ = time.Parse(time.RFC3339Nano, cAt)
		if pAt.Valid && pAt.String != "" {
			if t, err := time.Parse(time.RFC3339Nano, pAt.String); err == nil {
				o.PaidAt = &t
			}
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// SettlePaymentOrderOnce guarantees mathematically zero double-credit under concurrent webhook replays.
// Returns (order, settledNow=true) on the single winning transition; returns (order, settledNow=false) on replays.
func (s *SQLStore) SettlePaymentOrderOnce(
	ctx context.Context,
	externalID, orderID, fallbackUserID, provider string,
	amountMicros int64,
) (domain.PaymentOrder, bool, error) {
	ext := strings.TrimSpace(externalID)
	oid := strings.TrimSpace(orderID)
	if ext == "" && oid == "" {
		return domain.PaymentOrder{}, false, errors.New("external_id or order_id is required")
	}
	if ext == "" {
		ext = oid
	}

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return domain.PaymentOrder{}, false, err
	}
	defer func() { _ = tx.Rollback() }()

	var (
		ord domain.PaymentOrder
		cAt string
		pAt sql.NullString
	)
	row := tx.QueryRowContext(ctx, s.q(`
		SELECT id, external_id, user_id, provider, amount_micros, currency, status, checkout_url, created_at, paid_at
		FROM payment_orders WHERE external_id = ? OR id = ? LIMIT 1`), ext, oid)
	err = row.Scan(&ord.ID, &ord.ExternalID, &ord.UserID, &ord.Provider, &ord.AmountMicros, &ord.Currency, &ord.Status, &ord.CheckoutURL, &cAt, &pAt)

	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339Nano)

	switch {
	case err == nil:
		ord.AmountUSD = domain.MicrosToUSD(ord.AmountMicros)
		ord.CreatedAt, _ = time.Parse(time.RFC3339Nano, cAt)
		if ord.Status == "paid" {
			return ord, false, nil // idempotent replay!
		}
		res, uErr := tx.ExecContext(ctx, s.q(`
			UPDATE payment_orders SET status = 'paid', external_id = ?, paid_at = ?
			WHERE id = ? AND status = 'pending'`), ext, nowStr, ord.ID)
		if uErr != nil {
			return domain.PaymentOrder{}, false, uErr
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return ord, false, nil // raced by concurrent webhook
		}
		ord.Status = "paid"
		ord.ExternalID = ext
		ord.PaidAt = &now

	case errors.Is(err, sql.ErrNoRows):
		if fallbackUserID == "" || amountMicros <= 0 {
			return domain.PaymentOrder{}, false, ErrNotFound
		}
		ord = domain.PaymentOrder{
			ID:           security.GenerateID("ord"),
			ExternalID:   ext,
			UserID:       fallbackUserID,
			Provider:     provider,
			AmountMicros: amountMicros,
			AmountUSD:    domain.MicrosToUSD(amountMicros),
			Currency:     "usd",
			Status:       "paid",
			CreatedAt:    now,
			PaidAt:       &now,
		}
		if _, insErr := tx.ExecContext(ctx, s.q(`
			INSERT INTO payment_orders (id, external_id, user_id, provider, amount_micros, currency, status, checkout_url, created_at, paid_at)
			VALUES (?, ?, ?, ?, ?, 'usd', 'paid', '', ?, ?)`),
			ord.ID, ord.ExternalID, ord.UserID, ord.Provider, ord.AmountMicros, nowStr, nowStr,
		); insErr != nil {
			if strings.Contains(strings.ToLower(insErr.Error()), "unique") {
				return ord, false, nil // idempotent race winner already committed
			}
			return domain.PaymentOrder{}, false, insErr
		}

	default:
		return domain.PaymentOrder{}, false, err
	}

	// Credit user balance + append immutable wallet_transactions entry inside the exact same ACID transaction
	uRes, err := tx.ExecContext(ctx, s.q(`UPDATE users SET balance_micros = balance_micros + ?, updated_at = ? WHERE id = ?`),
		ord.AmountMicros, nowStr, ord.UserID)
	if err != nil {
		return domain.PaymentOrder{}, false, err
	}
	if n, _ := uRes.RowsAffected(); n == 0 {
		return domain.PaymentOrder{}, false, ErrNotFound
	}
	var newBal int64
	if err := tx.QueryRowContext(ctx, s.q(`SELECT balance_micros FROM users WHERE id = ?`), ord.UserID).Scan(&newBal); err != nil {
		return domain.PaymentOrder{}, false, err
	}
	if _, err := tx.ExecContext(ctx, s.q(`
		INSERT INTO wallet_transactions (id, user_id, created_at, tx_type, reference, delta_micros, balance_micros)
		VALUES (?, ?, ?, 'online_topup', ?, ?, ?)`),
		security.GenerateID("tx"), ord.UserID, nowStr, ord.Provider+":"+ord.ExternalID, ord.AmountMicros, newBal,
	); err != nil {
		return domain.PaymentOrder{}, false, err
	}

	if err := tx.Commit(); err != nil {
		return domain.PaymentOrder{}, false, err
	}
	if s.ledger != nil && ord.AmountMicros > 0 {
		s.ledger.CreditUser(ord.UserID, ord.AmountMicros)
	}
	return ord, true, nil
}
