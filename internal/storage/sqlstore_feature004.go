package storage

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/security"
)

// ── Dynamic Model Catalog & Pricing CRUD (Feature 004 US1) ───────────────────

func (s *SQLStore) CreateModel(ctx context.Context, m domain.ModelPricing) (domain.ModelPricing, error) {
	now := time.Now().UTC()
	m.ID = strings.TrimSpace(m.ID)
	m.Provider = strings.TrimSpace(m.Provider)
	m.ContextWindow = strings.TrimSpace(m.ContextWindow)
	if m.ContextWindow == "" {
		m.ContextWindow = "128K"
	}
	if len(m.Capabilities) == 0 {
		m.Capabilities = []string{"Tools"}
	}
	if len(m.Protocols) == 0 {
		m.Protocols = []string{"OpenAI Chat"}
	}
	capsJSON, _ := json.Marshal(m.Capabilities)
	protosJSON, _ := json.Marshal(m.Protocols)
	_, err := s.db.ExecContext(ctx, s.q(`
		INSERT INTO model_pricing (id, provider, context_window, input_per_1m_micros, output_per_1m_micros,
		                           cache_read_per_1m_micros, cache_write_per_1m_micros, capabilities_json, protocols_json, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		m.ID, m.Provider, m.ContextWindow,
		m.InputPer1MMicros, m.OutputPer1MMicros, m.CacheReadPer1MMicros, m.CacheWritePer1MMicros,
		string(capsJSON), string(protosJSON), now.Format(time.RFC3339Nano),
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "primary key") {
			return domain.ModelPricing{}, ErrAlreadyExists
		}
		return domain.ModelPricing{}, err
	}
	s.cache.invalidateModels()
	return s.GetModel(ctx, m.ID)
}

func (s *SQLStore) UpdateModel(ctx context.Context, m domain.ModelPricing) (domain.ModelPricing, error) {
	now := time.Now().UTC()
	m.ID = strings.TrimSpace(m.ID)
	m.Provider = strings.TrimSpace(m.Provider)
	m.ContextWindow = strings.TrimSpace(m.ContextWindow)
	if m.ContextWindow == "" {
		m.ContextWindow = "128K"
	}
	if len(m.Capabilities) == 0 {
		m.Capabilities = []string{"Tools"}
	}
	if len(m.Protocols) == 0 {
		m.Protocols = []string{"OpenAI Chat"}
	}
	capsJSON, _ := json.Marshal(m.Capabilities)
	protosJSON, _ := json.Marshal(m.Protocols)
	res, err := s.db.ExecContext(ctx, s.q(`
		UPDATE model_pricing
		SET provider = ?, context_window = ?, input_per_1m_micros = ?, output_per_1m_micros = ?,
		    cache_read_per_1m_micros = ?, cache_write_per_1m_micros = ?,
		    capabilities_json = ?, protocols_json = ?, updated_at = ?
		WHERE id = ?`),
		m.Provider, m.ContextWindow,
		m.InputPer1MMicros, m.OutputPer1MMicros, m.CacheReadPer1MMicros, m.CacheWritePer1MMicros,
		string(capsJSON), string(protosJSON), now.Format(time.RFC3339Nano), m.ID,
	)
	if err != nil {
		return domain.ModelPricing{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ModelPricing{}, ErrNotFound
	}
	s.cache.invalidateModels()
	return s.GetModel(ctx, m.ID)
}

func (s *SQLStore) DeleteModel(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, s.q(`DELETE FROM model_pricing WHERE id = ?`), strings.TrimSpace(id))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.cache.invalidateModels()
	return nil
}

// ── Alert Delivery History (Feature 004 US3) ─────────────────────────────────

func (s *SQLStore) AppendAlertDelivery(ctx context.Context, d domain.AlertDelivery) error {
	if d.ID == "" {
		d.ID = security.GenerateID("alt")
	}
	if d.CreatedAt.IsZero() {
		d.CreatedAt = time.Now().UTC()
	}
	okInt := 0
	if d.Success {
		okInt = 1
	}
	_, err := s.db.ExecContext(ctx, s.q(`
		INSERT INTO alert_deliveries (id, created_at, event, target_url, status_code, success, summary)
		VALUES (?, ?, ?, ?, ?, ?, ?)`),
		d.ID, d.CreatedAt.UTC().Format(time.RFC3339Nano), d.Event, d.TargetURL, d.StatusCode, okInt, d.Summary,
	)
	return err
}

func (s *SQLStore) ListAlertDeliveries(ctx context.Context, limit int) ([]domain.AlertDelivery, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.db.QueryContext(ctx, s.q(`
		SELECT id, created_at, event, target_url, status_code, success, summary
		FROM alert_deliveries ORDER BY created_at DESC LIMIT ?`), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.AlertDelivery, 0)
	for rows.Next() {
		var (
			d     domain.AlertDelivery
			cAt   string
			okInt int
		)
		if err := rows.Scan(&d.ID, &cAt, &d.Event, &d.TargetURL, &d.StatusCode, &okInt, &d.Summary); err != nil {
			return nil, err
		}
		d.CreatedAt, _ = time.Parse(time.RFC3339Nano, cAt)
		d.Success = okInt != 0
		out = append(out, d)
	}
	return out, rows.Err()
}
