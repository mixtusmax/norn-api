package storage

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/security"
)

// ── Multi-User Governance (US1) ──────────────────────────────────────────────

func (s *SQLStore) ListUsers(ctx context.Context) ([]domain.User, error) {
	if s.batch != nil {
		s.batch.Flush()
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, username, email, role, tenant_group, password_hash, balance_micros, spent_micros, quota_micros,
		       active, totp_enabled, totp_secret_enc, totp_last_step, last_seen_at, created_at, updated_at
		FROM users ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.User, 0)
	for rows.Next() {
		u, err := s.scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *SQLStore) CreateUser(ctx context.Context, u domain.User) (domain.User, error) {
	now := time.Now().UTC()
	u.Username = strings.ToLower(strings.TrimSpace(u.Username))
	u.Email = strings.ToLower(strings.TrimSpace(u.Email))
	if u.TenantGroup == "" {
		u.TenantGroup = "default"
	}
	if u.Role == "" {
		u.Role = domain.RoleDeveloper
	}
	u.Active = true
	u.CreatedAt = now
	u.UpdatedAt = now
	u.BalanceUSD = domain.MicrosToUSD(u.BalanceMicros)
	u.QuotaUSD = domain.MicrosToUSD(u.QuotaMicros)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, s.q(`
		INSERT INTO users (id, username, email, role, tenant_group, password_hash, balance_micros, spent_micros, quota_micros, active, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, 1, ?, ?)`),
		u.ID, u.Username, u.Email, string(u.Role), u.TenantGroup, u.PasswordHash,
		u.BalanceMicros, u.QuotaMicros, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.User{}, ErrAlreadyExists
		}
		return domain.User{}, err
	}
	if u.BalanceMicros > 0 {
		_, err = tx.ExecContext(ctx, s.q(`
			INSERT INTO wallet_transactions (id, user_id, created_at, tx_type, reference, delta_micros, balance_micros)
			VALUES (?, ?, ?, 'credit_grant', 'initial_balance', ?, ?)`),
			security.GenerateID("tx"), u.ID, now.Format(time.RFC3339Nano), u.BalanceMicros, u.BalanceMicros,
		)
		if err != nil {
			return domain.User{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.User{}, err
	}
	return u, nil
}

func (s *SQLStore) UpdateUser(ctx context.Context, id string, role domain.UserRole, group string, quotaMicros int64, active bool) (domain.User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var curRole string
	var curActive int
	if err := tx.QueryRowContext(ctx, s.q(`SELECT role, active FROM users WHERE id = ?`), id).Scan(&curRole, &curActive); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.User{}, ErrNotFound
		}
		return domain.User{}, err
	}

	// Protect sole active root_admin from accidental suspension or demotion
	if curRole == string(domain.RoleRootAdmin) && curActive == 1 && (!active || role != domain.RoleRootAdmin) {
		var activeRoots int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM users WHERE role = 'root_admin' AND active = 1`).Scan(&activeRoots); err != nil {
			return domain.User{}, err
		}
		if activeRoots <= 1 {
			return domain.User{}, ErrLastRootProtected
		}
	}

	activeInt := 0
	if active {
		activeInt = 1
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = tx.ExecContext(ctx, s.q(`
		UPDATE users SET role = ?, tenant_group = ?, quota_micros = ?, active = ?, updated_at = ? WHERE id = ?`),
		string(role), group, quotaMicros, activeInt, now, id,
	)
	if err != nil {
		return domain.User{}, err
	}

	// Instant session revocation on suspension (SC-002)
	if !active {
		if _, err := tx.ExecContext(ctx, s.q(`DELETE FROM auth_sessions WHERE user_id = ?`), id); err != nil {
			return domain.User{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return domain.User{}, err
	}
	s.cache.invalidateAllAPIKeys()
	return s.GetUserByID(ctx, id)
}

func (s *SQLStore) TouchUserLastSeen(ctx context.Context, userID string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx, s.q(`UPDATE users SET last_seen_at = ? WHERE id = ?`), now, userID)
	return err
}

// ── Wallet & Atomic Redemption Vouchers (US2 & US3) ──────────────────────────

func (s *SQLStore) ListWalletTransactions(ctx context.Context, userID string, limit int) ([]domain.WalletTransaction, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, s.q(`
		SELECT id, user_id, created_at, tx_type, reference, delta_micros, balance_micros
		FROM wallet_transactions WHERE user_id = ? ORDER BY created_at DESC LIMIT ?`), userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.WalletTransaction, 0)
	for rows.Next() {
		var tx domain.WalletTransaction
		var cAt string
		if err := rows.Scan(&tx.ID, &tx.UserID, &cAt, &tx.TxType, &tx.Reference, &tx.DeltaMicros, &tx.BalanceMicros); err != nil {
			return nil, err
		}
		tx.CreatedAt, _ = time.Parse(time.RFC3339Nano, cAt)
		tx.DeltaUSD = domain.MicrosToUSD(tx.DeltaMicros)
		tx.BalanceUSD = domain.MicrosToUSD(tx.BalanceMicros)
		out = append(out, tx)
	}
	return out, rows.Err()
}

func (s *SQLStore) GrantUserCredit(ctx context.Context, userID string, deltaMicros int64, txType, reference string) (domain.User, domain.WalletTransaction, error) {
	if deltaMicros <= 0 {
		return domain.User{}, domain.WalletTransaction{}, errors.New("credit delta must be positive")
	}
	if s.batch != nil {
		s.batch.Flush()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.User{}, domain.WalletTransaction{}, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UTC()
	res, err := tx.ExecContext(ctx, s.q(`UPDATE users SET balance_micros = balance_micros + ?, updated_at = ? WHERE id = ?`),
		deltaMicros, now.Format(time.RFC3339Nano), userID)
	if err != nil {
		return domain.User{}, domain.WalletTransaction{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.User{}, domain.WalletTransaction{}, ErrNotFound
	}

	var newBal int64
	if err := tx.QueryRowContext(ctx, s.q(`SELECT balance_micros FROM users WHERE id = ?`), userID).Scan(&newBal); err != nil {
		return domain.User{}, domain.WalletTransaction{}, err
	}

	wt := domain.WalletTransaction{
		ID:            security.GenerateID("tx"),
		UserID:        userID,
		CreatedAt:     now,
		TxType:        txType,
		Reference:     reference,
		DeltaMicros:   deltaMicros,
		BalanceMicros: newBal,
		DeltaUSD:      domain.MicrosToUSD(deltaMicros),
		BalanceUSD:    domain.MicrosToUSD(newBal),
	}
	_, err = tx.ExecContext(ctx, s.q(`
		INSERT INTO wallet_transactions (id, user_id, created_at, tx_type, reference, delta_micros, balance_micros)
		VALUES (?, ?, ?, ?, ?, ?, ?)`),
		wt.ID, wt.UserID, now.Format(time.RFC3339Nano), wt.TxType, wt.Reference, wt.DeltaMicros, wt.BalanceMicros,
	)
	if err != nil {
		return domain.User{}, domain.WalletTransaction{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.User{}, domain.WalletTransaction{}, err
	}
	if s.ledger != nil {
		s.ledger.CreditUser(userID, deltaMicros)
	}
	u, err := s.GetUserByID(ctx, userID)
	return u, wt, err
}

func (s *SQLStore) ListVouchers(ctx context.Context, statusFilter string) ([]domain.Voucher, error) {
	var (
		rows *sql.Rows
		err  error
	)
	st := strings.ToLower(strings.TrimSpace(statusFilter))
	if st == "" || st == "all" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT code, value_micros, status, created_by, created_at, redeemed_by, redeemed_at
			FROM vouchers ORDER BY created_at DESC LIMIT 200`)
	} else {
		rows, err = s.db.QueryContext(ctx, s.q(`
			SELECT code, value_micros, status, created_by, created_at, redeemed_by, redeemed_at
			FROM vouchers WHERE status = ? ORDER BY created_at DESC LIMIT 200`), st)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Voucher, 0)
	for rows.Next() {
		var (
			v   domain.Voucher
			cAt string
			rAt sql.NullString
		)
		if err := rows.Scan(&v.Code, &v.ValueMicros, &v.Status, &v.CreatedBy, &cAt, &v.RedeemedBy, &rAt); err != nil {
			return nil, err
		}
		v.ValueUSD = domain.MicrosToUSD(v.ValueMicros)
		v.CreatedAt, _ = time.Parse(time.RFC3339Nano, cAt)
		if rAt.Valid && rAt.String != "" {
			if t, err := time.Parse(time.RFC3339Nano, rAt.String); err == nil {
				v.RedeemedAt = &t
			}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *SQLStore) CreateVouchersBatch(ctx context.Context, items []domain.Voucher) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, v := range items {
		_, err := tx.ExecContext(ctx, s.q(`
			INSERT INTO vouchers (code, value_micros, status, created_by, created_at, redeemed_by)
			VALUES (?, ?, 'unused', ?, ?, '')`),
			strings.ToUpper(strings.TrimSpace(v.Code)), v.ValueMicros, v.CreatedBy, v.CreatedAt.UTC().Format(time.RFC3339Nano),
		)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *SQLStore) VoidVoucher(ctx context.Context, code string) error {
	norm := strings.ToUpper(strings.TrimSpace(code))
	var curStatus string
	if err := s.db.QueryRowContext(ctx, s.q(`SELECT status FROM vouchers WHERE code = ?`), norm).Scan(&curStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if curStatus != "unused" {
		return ErrVoucherUsed
	}
	res, err := s.db.ExecContext(ctx, s.q(`UPDATE vouchers SET status = 'voided' WHERE code = ? AND status = 'unused'`), norm)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrVoucherUsed
	}
	return nil
}

// RedeemVoucher atomically claims an unused voucher using conditional SQL update (guarantees SC-001 under concurrency).
func (s *SQLStore) RedeemVoucher(ctx context.Context, userID, username, code string) (domain.User, domain.WalletTransaction, error) {
	if s.batch != nil {
		s.batch.Flush()
	}
	norm := strings.ToUpper(strings.TrimSpace(code))
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return domain.User{}, domain.WalletTransaction{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var valueMicros int64
	var curStatus string
	if err := tx.QueryRowContext(ctx, s.q(`SELECT value_micros, status FROM vouchers WHERE code = ?`), norm).Scan(&valueMicros, &curStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.User{}, domain.WalletTransaction{}, ErrNotFound
		}
		return domain.User{}, domain.WalletTransaction{}, err
	}
	if curStatus != "unused" {
		return domain.User{}, domain.WalletTransaction{}, ErrVoucherUsed
	}

	now := time.Now().UTC()
	res, err := tx.ExecContext(ctx, s.q(`
		UPDATE vouchers SET status = 'redeemed', redeemed_by = ?, redeemed_at = ?
		WHERE code = ? AND status = 'unused'`),
		username, now.Format(time.RFC3339Nano), norm,
	)
	if err != nil {
		return domain.User{}, domain.WalletTransaction{}, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return domain.User{}, domain.WalletTransaction{}, ErrVoucherUsed
	}

	if _, err := tx.ExecContext(ctx, s.q(`UPDATE users SET balance_micros = balance_micros + ?, updated_at = ? WHERE id = ?`),
		valueMicros, now.Format(time.RFC3339Nano), userID); err != nil {
		return domain.User{}, domain.WalletTransaction{}, err
	}
	var newBal int64
	if err := tx.QueryRowContext(ctx, s.q(`SELECT balance_micros FROM users WHERE id = ?`), userID).Scan(&newBal); err != nil {
		return domain.User{}, domain.WalletTransaction{}, err
	}

	wt := domain.WalletTransaction{
		ID:            security.GenerateID("tx"),
		UserID:        userID,
		CreatedAt:     now,
		TxType:        "voucher_redeem",
		Reference:     norm,
		DeltaMicros:   valueMicros,
		BalanceMicros: newBal,
		DeltaUSD:      domain.MicrosToUSD(valueMicros),
		BalanceUSD:    domain.MicrosToUSD(newBal),
	}
	if _, err := tx.ExecContext(ctx, s.q(`
		INSERT INTO wallet_transactions (id, user_id, created_at, tx_type, reference, delta_micros, balance_micros)
		VALUES (?, ?, ?, ?, ?, ?, ?)`),
		wt.ID, wt.UserID, now.Format(time.RFC3339Nano), wt.TxType, wt.Reference, wt.DeltaMicros, wt.BalanceMicros,
	); err != nil {
		return domain.User{}, domain.WalletTransaction{}, err
	}

	if err := tx.Commit(); err != nil {
		return domain.User{}, domain.WalletTransaction{}, err
	}
	if s.ledger != nil {
		s.ledger.CreditUser(userID, valueMicros)
	}
	u, err := s.GetUserByID(ctx, userID)
	return u, wt, err
}

// ── TOTP, Active Sessions & Security Audit Log (US4) ─────────────────────────

func (s *SQLStore) ListUserSessions(ctx context.Context, userID, currentTokenHash string) ([]domain.AuthSession, error) {
	rows, err := s.db.QueryContext(ctx, s.q(`
		SELECT id, user_id, token_hash, user_agent, ip_addr, expires_at, created_at
		FROM auth_sessions WHERE user_id = ? ORDER BY created_at DESC`), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now().UTC()
	out := make([]domain.AuthSession, 0)
	for rows.Next() {
		var ses domain.AuthSession
		var exp, cAt string
		if err := rows.Scan(&ses.ID, &ses.UserID, &ses.TokenHash, &ses.UserAgent, &ses.IPAddr, &exp, &cAt); err != nil {
			return nil, err
		}
		ses.ExpiresAt, _ = time.Parse(time.RFC3339Nano, exp)
		ses.CreatedAt, _ = time.Parse(time.RFC3339Nano, cAt)
		if ses.ExpiresAt.Before(now) {
			continue
		}
		ses.Current = currentTokenHash != "" && ses.TokenHash == currentTokenHash
		out = append(out, ses)
	}
	return out, rows.Err()
}

func (s *SQLStore) RevokeUserSession(ctx context.Context, userID, sessionID, currentTokenHash string) error {
	var tokHash string
	if err := s.db.QueryRowContext(ctx, s.q(`SELECT token_hash FROM auth_sessions WHERE id = ? AND user_id = ?`), sessionID, userID).Scan(&tokHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if currentTokenHash != "" && tokHash == currentTokenHash {
		return errors.New("cannot revoke current active session; use sign out instead")
	}
	_, err := s.db.ExecContext(ctx, s.q(`DELETE FROM auth_sessions WHERE id = ? AND user_id = ?`), sessionID, userID)
	return err
}

func (s *SQLStore) SetUserTOTPPending(ctx context.Context, userID, encryptedSecret string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx, s.q(`UPDATE users SET totp_secret_enc = ?, updated_at = ? WHERE id = ?`), encryptedSecret, now, userID)
	return err
}

func (s *SQLStore) ActivateUserTOTP(ctx context.Context, userID string, step int64) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx, s.q(`UPDATE users SET totp_enabled = 1, totp_last_step = ?, updated_at = ? WHERE id = ?`), step, now, userID)
	return err
}

func (s *SQLStore) DisableUserTOTP(ctx context.Context, userID string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx, s.q(`UPDATE users SET totp_enabled = 0, totp_secret_enc = '', totp_last_step = 0, updated_at = ? WHERE id = ?`), now, userID)
	return err
}

func (s *SQLStore) RecordTOTPStep(ctx context.Context, userID string, step int64) error {
	_, err := s.db.ExecContext(ctx, s.q(`UPDATE users SET totp_last_step = ? WHERE id = ? AND totp_last_step < ?`), step, userID, step)
	return err
}

func (s *SQLStore) AppendAuditLog(ctx context.Context, e domain.SecurityAuditLog) error {
	if e.ID == "" {
		e.ID = security.GenerateID("aud")
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, s.q(`
		INSERT INTO security_audit_logs (id, created_at, user_id, actor_name, category, action, detail, ip_addr)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`),
		e.ID, e.CreatedAt.UTC().Format(time.RFC3339Nano), e.UserID, e.ActorName, e.Category, e.Action, e.Detail, e.IPAddr,
	)
	return err
}

func (s *SQLStore) ListAuditLogs(ctx context.Context, userID string, includeAll bool, limit int) ([]domain.SecurityAuditLog, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	var (
		rows *sql.Rows
		err  error
	)
	if includeAll {
		rows, err = s.db.QueryContext(ctx, s.q(`
			SELECT id, created_at, user_id, actor_name, category, action, detail, ip_addr
			FROM security_audit_logs ORDER BY created_at DESC LIMIT ?`), limit)
	} else {
		rows, err = s.db.QueryContext(ctx, s.q(`
			SELECT id, created_at, user_id, actor_name, category, action, detail, ip_addr
			FROM security_audit_logs WHERE user_id = ? ORDER BY created_at DESC LIMIT ?`), userID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.SecurityAuditLog, 0)
	for rows.Next() {
		var a domain.SecurityAuditLog
		var cAt string
		if err := rows.Scan(&a.ID, &cAt, &a.UserID, &a.ActorName, &a.Category, &a.Action, &a.Detail, &a.IPAddr); err != nil {
			return nil, err
		}
		a.CreatedAt, _ = time.Parse(time.RFC3339Nano, cAt)
		out = append(out, a)
	}
	return out, rows.Err()
}

// ── Usage Analytics Aggregation (US5) ────────────────────────────────────────

func (s *SQLStore) GetAnalytics(ctx context.Context, userID string, includeAll bool, window string) (domain.AnalyticsReport, error) {
	if s.batch != nil {
		s.batch.Flush()
	}
	days := 7
	switch strings.ToUpper(strings.TrimSpace(window)) {
	case "24H":
		window = "24H"
		days = 1
	case "30D":
		window = "30D"
		days = 30
	default:
		window = "7D"
		days = 7
	}

	now := time.Now().UTC()
	since := now.Add(-time.Duration(days) * 24 * time.Hour)

	// Seed daily buckets so chart always renders smooth chronological timeline even on empty DB
	numBuckets := days
	if numBuckets == 1 {
		numBuckets = 7 // keep a clean 7-day trend bar view or single-day summary
	}
	if numBuckets > 14 {
		numBuckets = 14
	}
	dayMap := make(map[string]*domain.DailySpendPoint, numBuckets)
	dayOrder := make([]string, 0, numBuckets)
	for i := numBuckets - 1; i >= 0; i-- {
		d := now.AddDate(0, 0, -i).Format("Jan 02")
		dayOrder = append(dayOrder, d)
		dayMap[d] = &domain.DailySpendPoint{Day: d}
	}

	modelMap := make(map[string]*domain.ModelAttribution)

	var (
		totalReqs, errReqs      int
		totalIn, totalCacheRead int64
		totalOut, totalCostMic  int64
		peakRPM                 int
	)

	// Fast O(hours * models) query against pre-aggregated usage_hourly_rollups
	bucketSince := since.Truncate(time.Hour).Format(time.RFC3339)
	var (
		rRows *sql.Rows
		err   error
	)
	if includeAll {
		rRows, err = s.db.QueryContext(ctx, s.q(`
			SELECT bucket_ts, model, requests, error_requests, input_tokens, cache_read_tokens, output_tokens, cost_micros
			FROM usage_hourly_rollups WHERE bucket_ts >= ? ORDER BY bucket_ts ASC`), bucketSince)
	} else {
		rRows, err = s.db.QueryContext(ctx, s.q(`
			SELECT bucket_ts, model, requests, error_requests, input_tokens, cache_read_tokens, output_tokens, cost_micros
			FROM usage_hourly_rollups WHERE user_id = ? AND bucket_ts >= ? ORDER BY bucket_ts ASC`), userID, bucketSince)
	}
	if err == nil {
		hourHits := make(map[string]int)
		for rRows.Next() {
			var (
				bTS, model             string
				reqs, errs             int
				inTok, crTok, outTk, c int64
			)
			if scanErr := rRows.Scan(&bTS, &model, &reqs, &errs, &inTok, &crTok, &outTk, &c); scanErr != nil {
				rRows.Close()
				return domain.AnalyticsReport{}, scanErr
			}
			ts, _ := time.Parse(time.RFC3339, bTS)
			totalReqs += reqs
			errReqs += errs
			totalIn += inTok
			totalCacheRead += crTok
			totalOut += outTk
			totalCostMic += c
			hourHits[bTS] += reqs

			dKey := ts.Format("Jan 02")
			if pt, ok := dayMap[dKey]; ok {
				usd := domain.MicrosToUSD(c)
				pt.TotalUSD += usd
				lm := strings.ToLower(model)
				switch {
				case strings.Contains(lm, "claude"):
					pt.Claude += usd
				case strings.Contains(lm, "gpt"):
					pt.GPT += usd
				case strings.Contains(lm, "gemini"):
					pt.Gemini += usd
				case strings.Contains(lm, "deepseek"):
					pt.DeepSeek += usd
				default:
					pt.Other += usd
				}
			}

			attr, ok := modelMap[model]
			if !ok {
				attr = &domain.ModelAttribution{Model: model}
				modelMap[model] = attr
			}
			attr.Requests += reqs
			attr.InputTokens += inTok
			attr.CacheReadTokens += crTok
			attr.OutputTokens += outTk
			attr.CostUSD += domain.MicrosToUSD(c)
		}
		_ = rRows.Close()
		for _, hc := range hourHits {
			rpm := (hc + 59) / 60
			if rpm > peakRPM {
				peakRPM = rpm
			}
		}
	}

	// Fallback to raw usage_logs only if rollups are empty (legacy pre-rollup DBs)
	if totalReqs == 0 {
		var rows *sql.Rows
		if includeAll {
			rows, err = s.db.QueryContext(ctx, s.q(`
				SELECT created_at, model, status_code, input_tokens, cache_read_tokens, output_tokens, cost_micros
				FROM usage_logs WHERE created_at >= ? ORDER BY created_at ASC`), since.Format(time.RFC3339Nano))
		} else {
			rows, err = s.db.QueryContext(ctx, s.q(`
				SELECT created_at, model, status_code, input_tokens, cache_read_tokens, output_tokens, cost_micros
				FROM usage_logs WHERE user_id = ? AND created_at >= ? ORDER BY created_at ASC`), userID, since.Format(time.RFC3339Nano))
		}
		if err != nil {
			return domain.AnalyticsReport{}, err
		}
		defer rows.Close()

		minuteHits := make(map[string]int)
		for rows.Next() {
			var (
				cAt, model                  string
				status, inTok, crTok, outTk int
				costMic                     int64
			)
			if err := rows.Scan(&cAt, &model, &status, &inTok, &crTok, &outTk, &costMic); err != nil {
				return domain.AnalyticsReport{}, err
			}
			ts, _ := time.Parse(time.RFC3339Nano, cAt)
			totalReqs++
			if status >= 400 {
				errReqs++
			}
			totalIn += int64(inTok)
			totalCacheRead += int64(crTok)
			totalOut += int64(outTk)
			totalCostMic += costMic
			minuteHits[ts.Format("2006-01-02T15:04")]++

			dKey := ts.Format("Jan 02")
			if pt, ok := dayMap[dKey]; ok {
				usd := domain.MicrosToUSD(costMic)
				pt.TotalUSD += usd
				lm := strings.ToLower(model)
				switch {
				case strings.Contains(lm, "claude"):
					pt.Claude += usd
				case strings.Contains(lm, "gpt"):
					pt.GPT += usd
				case strings.Contains(lm, "gemini"):
					pt.Gemini += usd
				case strings.Contains(lm, "deepseek"):
					pt.DeepSeek += usd
				default:
					pt.Other += usd
				}
			}

			attr, ok := modelMap[model]
			if !ok {
				attr = &domain.ModelAttribution{Model: model}
				modelMap[model] = attr
			}
			attr.Requests++
			attr.InputTokens += int64(inTok)
			attr.CacheReadTokens += int64(crTok)
			attr.OutputTokens += int64(outTk)
			attr.CostUSD += domain.MicrosToUSD(costMic)
		}
		if err := rows.Err(); err != nil {
			return domain.AnalyticsReport{}, err
		}
		for _, c := range minuteHits {
			if c > peakRPM {
				peakRPM = c
			}
		}
	}
	cacheRatio := 0.0
	if totalIn > 0 {
		cacheRatio = math.Round((float64(totalCacheRead)/float64(totalIn)*100)*10) / 10
	}
	errRate := 0.0
	if totalReqs > 0 {
		errRate = math.Round((float64(errReqs)/float64(totalReqs)*100)*100) / 100
	}

	series := make([]domain.DailySpendPoint, 0, len(dayOrder))
	for _, k := range dayOrder {
		pt := dayMap[k]
		pt.Claude = round6(pt.Claude)
		pt.GPT = round6(pt.GPT)
		pt.Gemini = round6(pt.Gemini)
		pt.DeepSeek = round6(pt.DeepSeek)
		pt.Other = round6(pt.Other)
		pt.TotalUSD = round6(pt.TotalUSD)
		series = append(series, *pt)
	}

	breakdown := make([]domain.ModelAttribution, 0, len(modelMap))
	for _, m := range modelMap {
		m.CostUSD = round6(m.CostUSD)
		breakdown = append(breakdown, *m)
	}
	sort.Slice(breakdown, func(i, j int) bool { return breakdown[i].CostUSD > breakdown[j].CostUSD })

	return domain.AnalyticsReport{
		Range:          window,
		TotalRequests:  totalReqs,
		TotalTokens:    totalIn + totalOut,
		CacheHitRatio:  cacheRatio,
		TotalSpendUSD:  domain.MicrosToUSD(totalCostMic),
		PeakRPM:        peakRPM,
		ErrorRatePct:   errRate,
		DailySeries:    series,
		ModelBreakdown: breakdown,
	}, nil
}

func round6(v float64) float64 {
	return math.Round(v*1_000_000) / 1_000_000
}
