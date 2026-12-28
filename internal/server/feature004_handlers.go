package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/observability"
	"github.com/mixtusmax/norn-api/internal/router"
	"github.com/mixtusmax/norn-api/internal/security"
	"github.com/mixtusmax/norn-api/internal/storage"
)

// ── Dynamic Model Catalog & Pricing CRUD (US1) ───────────────────────────────

type modelPayload struct {
	ID                 string   `json:"id"`
	Provider           string   `json:"provider"`
	ContextWindow      string   `json:"context_window"`
	InputPer1MUSD      float64  `json:"input_per_1m_usd"`
	OutputPer1MUSD     float64  `json:"output_per_1m_usd"`
	CacheReadPer1MUSD  float64  `json:"cache_read_per_1m_usd"`
	CacheWritePer1MUSD float64  `json:"cache_write_per_1m_usd"`
	Capabilities       []string `json:"capabilities"`
	Protocols          []string `json:"protocols"`
}

func validateModelPayload(p modelPayload, requireID bool) (domain.ModelPricing, error) {
	id := strings.TrimSpace(p.ID)
	if requireID {
		if err := security.ValidateModelID(id); err != nil {
			return domain.ModelPricing{}, err
		}
	}
	prov := strings.TrimSpace(p.Provider)
	if len(prov) == 0 || len(prov) > 64 {
		return domain.ModelPricing{}, errors.New("provider is required (1-64 chars)")
	}
	if p.InputPer1MUSD < 0 || p.OutputPer1MUSD < 0 || p.CacheReadPer1MUSD < 0 || p.CacheWritePer1MUSD < 0 {
		return domain.ModelPricing{}, errors.New("pricing rates must be >= 0")
	}
	return domain.ModelPricing{
		ID:                    id,
		Provider:              prov,
		ContextWindow:         strings.TrimSpace(p.ContextWindow),
		InputPer1MMicros:      domain.USDToMicros(p.InputPer1MUSD),
		OutputPer1MMicros:     domain.USDToMicros(p.OutputPer1MUSD),
		CacheReadPer1MMicros:  domain.USDToMicros(p.CacheReadPer1MUSD),
		CacheWritePer1MMicros: domain.USDToMicros(p.CacheWritePer1MUSD),
		Capabilities:          p.Capabilities,
		Protocols:             p.Protocols,
	}, nil
}

func (s *Server) handleModelsF004(w http.ResponseWriter, r *http.Request) {
	u, _ := userFromContext(r.Context())
	switch r.Method {
	case http.MethodGet:
		items, err := s.store.ListModels(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to list models")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})

	case http.MethodPost:
		if !u.Role.IsAdmin() {
			writeError(w, http.StatusForbidden, "administrator role required")
			return
		}
		var body modelPayload
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid model JSON")
			return
		}
		mp, err := validateModelPayload(body, true)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		created, err := s.store.CreateModel(r.Context(), mp)
		if err != nil {
			if errors.Is(err, storage.ErrAlreadyExists) {
				writeError(w, http.StatusConflict, "model id already exists")
				return
			}
			writeError(w, http.StatusInternalServerError, "failed to create model")
			return
		}
		s.recordAudit(r.Context(), u, "pricing", "model_created",
			fmt.Sprintf("Added model %s (%s, in=$%.2f/1M, out=$%.2f/1M)", created.ID, created.Provider, created.InputPer1MUSD, created.OutputPer1MUSD),
			clientIP(r))
		writeJSON(w, http.StatusCreated, created)

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleModelByID(w http.ResponseWriter, r *http.Request) {
	actor, _ := userFromContext(r.Context())
	id, err := url.PathUnescape(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/models/"), "/"))
	if err != nil || strings.TrimSpace(id) == "" {
		writeError(w, http.StatusBadRequest, "missing model id")
		return
	}

	switch r.Method {
	case http.MethodPut:
		var body modelPayload
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid model JSON")
			return
		}
		body.ID = id
		mp, err := validateModelPayload(body, true)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		updated, err := s.store.UpdateModel(r.Context(), mp)
		if err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				writeError(w, http.StatusNotFound, "model not found")
				return
			}
			writeError(w, http.StatusInternalServerError, "failed to update model")
			return
		}
		s.recordAudit(r.Context(), actor, "pricing", "model_updated",
			fmt.Sprintf("Updated model %s (in=$%.2f/1M, out=$%.2f/1M)", updated.ID, updated.InputPer1MUSD, updated.OutputPer1MUSD),
			clientIP(r))
		writeJSON(w, http.StatusOK, updated)

	case http.MethodDelete:
		if err := s.store.DeleteModel(r.Context(), id); err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				writeError(w, http.StatusNotFound, "model not found")
				return
			}
			writeError(w, http.StatusInternalServerError, "failed to delete model")
			return
		}
		s.recordAudit(r.Context(), actor, "pricing", "model_deleted", fmt.Sprintf("Deleted model %s", id), clientIP(r))
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// ── Prometheus /metrics Exporter (US2) ───────────────────────────────────────

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	authorized := false
	if s.cfg.MetricsToken != "" {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			provided := strings.TrimSpace(auth[7:])
			if subtle.ConstantTimeCompare([]byte(provided), []byte(s.cfg.MetricsToken)) == 1 {
				authorized = true
			}
		}
	}
	if !authorized {
		if u, ok := s.authenticateSession(r); ok && u.Role.IsAdmin() {
			authorized = true
		}
	}
	if !authorized {
		writeError(w, http.StatusUnauthorized, "metrics authentication required (admin session or NORN_METRICS_TOKEN)")
		return
	}

	channels, _ := s.store.ListChannels(r.Context())
	var snap observability.ChannelSnapshot
	for _, ch := range channels {
		switch ch.Status {
		case domain.ChannelHealthy:
			snap.Healthy++
		case domain.ChannelDegraded:
			snap.Degraded++
		default:
			snap.Disabled++
		}
	}

	body := s.metrics.RenderPrometheus(s.store.Dialect(), snap)
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, body)
}

// ── Active Channel Prober & SSRF-Safe Signed Alert Webhooks (US3) ────────────

// StartBackgroundProber launches the graceful-shutdown background channel probe loop.
func (s *Server) StartBackgroundProber(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		var lastRun time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				ws, err := s.store.GetSettings(ctx)
				if err != nil || ws.HealthProbeIntervalSec < 15 {
					continue
				}
				if !lastRun.IsZero() && now.Sub(lastRun) < time.Duration(ws.HealthProbeIntervalSec)*time.Second {
					continue
				}
				lastRun = now
				_, _ = s.probeAllActiveChannels(ctx)
			}
		}
	}()
}

func (s *Server) probeSingleChannel(ctx context.Context, ch domain.Channel) (domain.Channel, bool, error) {
	rawKey, err := s.box.Decrypt(ch.EncryptedKey)
	if err != nil {
		return ch, false, err
	}

	base := strings.TrimRight(strings.TrimSpace(ch.BaseURL), "/")
	lb := strings.ToLower(base)
	var probeURL string
	switch ch.Protocol {
	case domain.ProtocolGemini:
		if strings.HasSuffix(lb, "/v1beta") {
			probeURL = base + "/models"
		} else {
			probeURL = base + "/v1beta/models"
		}
	default:
		if strings.HasSuffix(lb, "/v1") || strings.HasSuffix(lb, "/v2") || strings.HasSuffix(lb, "/v3") || strings.HasSuffix(lb, "/v4") || strings.HasSuffix(lb, "/openai") || strings.HasSuffix(lb, "/openapi") {
			probeURL = base + "/models"
		} else {
			probeURL = base + "/v1/models"
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
	if err != nil {
		return ch, false, err
	}
	switch ch.Protocol {
	case domain.ProtocolAnthropic:
		req.Header.Set("x-api-key", rawKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	case domain.ProtocolGemini:
		req.Header.Set("x-goog-api-key", rawKey)
	default:
		req.Header.Set("Authorization", "Bearer "+rawKey)
		if strings.EqualFold(ch.Provider, "azure") || strings.Contains(lb, ".openai.azure.com") {
			req.Header.Set("api-key", rawKey)
		}
	}

	prevStatus := ch.Status
	start := time.Now()
	resp, err := s.probeHTTP.Do(req)
	latencyMs := int(time.Since(start).Milliseconds())
	if latencyMs < 1 {
		latencyMs = 1
	}

	var nextStatus domain.ChannelStatus
	var detail string
	if err != nil {
		nextStatus = domain.ChannelDegraded
		detail = "Unreachable"
		cd := time.Now().UTC().Add(router.CooldownDuration(ch.FailStreak + 1))
		_ = s.store.UpdateChannelHealth(ctx, ch.ID, nextStatus, detail, latencyMs, ch.FailStreak+1, &cd)
	} else {
		_ = resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			nextStatus = domain.ChannelHealthy
			detail = "Healthy"
			_ = s.store.UpdateChannelHealth(ctx, ch.ID, nextStatus, detail, latencyMs, 0, nil)
		} else {
			nextStatus = domain.ChannelDegraded
			detail = fmt.Sprintf("HTTP %d", resp.StatusCode)
			cd := time.Now().UTC().Add(router.CooldownDuration(ch.FailStreak + 1))
			_ = s.store.UpdateChannelHealth(ctx, ch.ID, nextStatus, detail, latencyMs, ch.FailStreak+1, &cd)
		}
	}

	updated, _ := s.store.GetChannel(ctx, ch.ID)
	transitioned := prevStatus != nextStatus
	if prevStatus != domain.ChannelDegraded && nextStatus == domain.ChannelDegraded {
		s.dispatchAlert(ctx, "channel.degraded", fmt.Sprintf("Channel %s degraded (%s)", ch.Name, detail), map[string]any{
			"channel_id": ch.ID, "channel_name": ch.Name, "status": nextStatus, "detail": detail, "latency_ms": latencyMs,
		})
	} else if prevStatus == domain.ChannelDegraded && nextStatus == domain.ChannelHealthy {
		s.dispatchAlert(ctx, "channel.recovered", fmt.Sprintf("Channel %s recovered (%dms)", ch.Name, latencyMs), map[string]any{
			"channel_id": ch.ID, "channel_name": ch.Name, "status": nextStatus, "latency_ms": latencyMs,
		})
	}
	return updated, transitioned, nil
}

func (s *Server) probeAllActiveChannels(ctx context.Context) ([]domain.Channel, int) {
	channels, err := s.store.ListChannels(ctx)
	if err != nil {
		return nil, 0
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	probed := 0
	var mu sync.Mutex

	for _, ch := range channels {
		if ch.Status == domain.ChannelDisabled {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(c domain.Channel) {
			defer wg.Done()
			defer func() { <-sem }()
			_, _, _ = s.probeSingleChannel(ctx, c)
			mu.Lock()
			probed++
			mu.Unlock()
		}(ch)
	}
	wg.Wait()
	updated, _ := s.store.ListChannels(ctx)
	return updated, probed
}

func (s *Server) handleProbeAllChannels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	actor, _ := userFromContext(r.Context())
	items, count := s.probeAllActiveChannels(r.Context())
	s.recordAudit(r.Context(), actor, "ops", "channels_probed_all", fmt.Sprintf("Probed %d active channel(s)", count), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"probed": count, "items": items})
}

func (s *Server) dispatchAlert(ctx context.Context, event, summary string, data map[string]any) (domain.AlertDelivery, error) {
	ws, err := s.store.GetSettings(ctx)
	if err != nil || strings.TrimSpace(ws.AlertWebhookURL) == "" {
		return domain.AlertDelivery{}, errors.New("alert_webhook_url is not configured")
	}
	if _, err := security.ValidateUpstreamURL(ws.AlertWebhookURL, s.cfg.AllowPrivateUpstreams); err != nil {
		return domain.AlertDelivery{}, err
	}

	ts := strconv.FormatInt(time.Now().UTC().Unix(), 10)
	envelope := map[string]any{
		"event":     event,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"site_name": ws.SiteName,
		"summary":   summary,
		"data":      data,
	}
	bodyBytes, _ := json.Marshal(envelope)

	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, ws.AlertWebhookURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return domain.AlertDelivery{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "norn-api-alerts/1.0")
	req.Header.Set("X-Norn-Event", event)
	req.Header.Set("X-Norn-Timestamp", ts)

	if ws.AlertWebhookSecretEnc != "" {
		if rawSecret, decErr := s.box.Decrypt(ws.AlertWebhookSecretEnc); decErr == nil && rawSecret != "" {
			mac := hmac.New(sha256.New, []byte(rawSecret))
			mac.Write([]byte(ts))
			mac.Write([]byte("."))
			mac.Write(bodyBytes)
			req.Header.Set("X-Norn-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		}
	}

	delivery := domain.AlertDelivery{
		ID:        security.GenerateID("alt"),
		CreatedAt: time.Now().UTC(),
		Event:     event,
		TargetURL: maskWebhookURL(ws.AlertWebhookURL),
		Summary:   summary,
	}

	resp, doErr := s.probeHTTP.Do(req)
	if doErr != nil {
		delivery.StatusCode = 0
		delivery.Success = false
		delivery.Summary = summary + " (delivery failed)"
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		delivery.StatusCode = resp.StatusCode
		delivery.Success = resp.StatusCode >= 200 && resp.StatusCode < 300
	}

	s.metrics.RecordAlert(delivery.Success)
	_ = s.store.AppendAlertDelivery(context.Background(), delivery)
	return delivery, nil
}

func (s *Server) maybeTriggerLowBalanceAlert(userID string, ws domain.WorkspaceSettings) {
	if ws.AlertWebhookURL == "" || ws.AlertLowBalanceUSD <= 0 {
		return
	}
	u, err := s.store.GetUserByID(context.Background(), userID)
	if err != nil || u.BalanceUSD > ws.AlertLowBalanceUSD {
		return
	}
	now := time.Now().UTC()
	s.lowBalMu.Lock()
	if prev, ok := s.lowBalSent[userID]; ok && now.Sub(prev) < 15*time.Minute {
		s.lowBalMu.Unlock()
		return
	}
	s.lowBalSent[userID] = now
	s.lowBalMu.Unlock()

	go func() {
		_, _ = s.dispatchAlert(context.Background(), "wallet.low_balance",
			fmt.Sprintf("User %s balance ($%.2f) fell below threshold ($%.2f)", u.Username, u.BalanceUSD, ws.AlertLowBalanceUSD),
			map[string]any{"user_id": u.ID, "username": u.Username, "balance_usd": u.BalanceUSD, "threshold_usd": ws.AlertLowBalanceUSD})
	}()
}

func (s *Server) handleAlertsTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	actor, _ := userFromContext(r.Context())
	delivery, err := s.dispatchAlert(r.Context(), "alert.test", "Test alert dispatched by "+actor.Username, map[string]any{
		"actor": actor.Username,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.recordAudit(r.Context(), actor, "ops", "alert_test_sent",
		fmt.Sprintf("Test webhook sent to %s (HTTP %d)", delivery.TargetURL, delivery.StatusCode), clientIP(r))
	writeJSON(w, http.StatusOK, delivery)
}

func (s *Server) handleAlertsHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	items, err := s.store.ListAlertDeliveries(r.Context(), 30)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load alert deliveries")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func maskWebhookURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.RawQuery = ""
	u.User = nil
	if len(u.Path) > 28 {
		u.Path = u.Path[:24] + "..."
	}
	return u.String()
}

// ── Formula-Safe CSV & JSON Exports (US4) ────────────────────────────────────

func (s *Server) handleLogsExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "csv"
	}
	modelFilter := r.URL.Query().Get("model")
	items, err := s.store.ListUsageLogs(r.Context(), u.ID, u.Role.IsAdmin(), modelFilter, 200)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to export usage logs")
		return
	}

	if format == "json" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="norn-usage-logs.json"`)
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"exported_at": time.Now().UTC().Format(time.RFC3339),
			"count":       len(items),
			"items":       items,
		})
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="norn-usage-logs.csv"`)
	w.WriteHeader(http.StatusOK)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{
		"id", "created_at", "api_key_name", "model", "channel_name", "protocol",
		"status_code", "ttft_ms", "duration_ms", "input_tokens", "cache_read_tokens",
		"cache_write_tokens", "output_tokens", "cost_usd", "error_summary",
	})
	for _, it := range items {
		_ = cw.Write([]string{
			observability.SanitizeCSVCell(it.ID),
			it.CreatedAt.UTC().Format(time.RFC3339),
			observability.SanitizeCSVCell(it.APIKeyName),
			observability.SanitizeCSVCell(it.Model),
			observability.SanitizeCSVCell(it.ChannelName),
			observability.SanitizeCSVCell(string(it.InboundProtocol)),
			strconv.Itoa(it.StatusCode),
			strconv.Itoa(it.TTFTMs),
			strconv.Itoa(it.DurationMs),
			strconv.Itoa(it.InputTokens),
			strconv.Itoa(it.CacheReadTokens),
			strconv.Itoa(it.CacheWriteTokens),
			strconv.Itoa(it.OutputTokens),
			fmt.Sprintf("%.6f", it.CostUSD),
			observability.SanitizeCSVCell(it.ErrorSummary),
		})
	}
	cw.Flush()
}

func (s *Server) handleWalletExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "csv"
	}
	items, err := s.store.ListWalletTransactions(r.Context(), u.ID, 200)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to export wallet ledger")
		return
	}

	if format == "json" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="norn-wallet-ledger.json"`)
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"exported_at":  time.Now().UTC().Format(time.RFC3339),
			"username":     u.Username,
			"balance_usd":  u.BalanceUSD,
			"transactions": items,
		})
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="norn-wallet-ledger.csv"`)
	w.WriteHeader(http.StatusOK)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"id", "created_at", "tx_type", "reference", "delta_usd", "balance_usd"})
	for _, tx := range items {
		_ = cw.Write([]string{
			observability.SanitizeCSVCell(tx.ID),
			tx.CreatedAt.UTC().Format(time.RFC3339),
			observability.SanitizeCSVCell(tx.TxType),
			observability.SanitizeCSVCell(tx.Reference),
			fmt.Sprintf("%.6f", tx.DeltaUSD),
			fmt.Sprintf("%.6f", tx.BalanceUSD),
		})
	}
	cw.Flush()
}
