package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mixtusmax/norn-api/internal/billing"
	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/relay"
	"github.com/mixtusmax/norn-api/internal/router"
	"github.com/mixtusmax/norn-api/internal/security"
	"github.com/mixtusmax/norn-api/internal/storage"
)

// defaultQuotaReserveMicros reserves $0.005 (5,000 micros) per in-flight capped call before exact post-stream settlement.
const defaultQuotaReserveMicros int64 = 5_000

func (s *Server) handleGatewayModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	models, err := s.store.ListModels(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list models")
		return
	}
	data := make([]map[string]any, 0, len(models))
	for _, m := range models {
		data = append(data, map[string]any{
			"id":       m.ID,
			"object":   "model",
			"owned_by": strings.ToLower(m.Provider),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data})
}

func (s *Server) handleGatewayChat(w http.ResponseWriter, r *http.Request) {
	s.handleGatewayInvoke(w, r, domain.ProtocolOpenAIChat, "", false)
}

func (s *Server) handleGatewayResponses(w http.ResponseWriter, r *http.Request) {
	s.handleGatewayInvoke(w, r, domain.ProtocolOpenAIResponses, "", false)
}

func (s *Server) handleGatewayMessages(w http.ResponseWriter, r *http.Request) {
	s.handleGatewayInvoke(w, r, domain.ProtocolAnthropic, "", false)
}

func (s *Server) handleGatewayGemini(w http.ResponseWriter, r *http.Request) {
	// Expected: /v1beta/models/{model}:generateContent or :streamGenerateContent
	rest := strings.TrimPrefix(r.URL.Path, "/v1beta/models/")
	parts := strings.SplitN(rest, ":", 2)
	if len(parts) != 2 || parts[0] == "" {
		writeError(w, http.StatusBadRequest, "invalid gemini model action path")
		return
	}
	model := parts[0]
	action := parts[1]
	stream := action == "streamGenerateContent"
	if action != "generateContent" && !stream {
		writeError(w, http.StatusBadRequest, "unsupported gemini action")
		return
	}
	s.handleGatewayInvoke(w, r, domain.ProtocolGemini, model, stream)
}

func (s *Server) handleGatewayInvoke(w http.ResponseWriter, r *http.Request, proto domain.Protocol, pathModel string, forceStream bool) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	releaseSlot, admitted := s.tryAdmitGateway(w, r)
	if !admitted {
		return
	}
	defer releaseSlot()

	rawKey := extractGatewayKey(r)
	if rawKey == "" {
		writeError(w, http.StatusUnauthorized, "missing API key")
		return
	}
	keyRec, err := s.store.LookupActiveAPIKeyByHash(r.Context(), security.SHA256Hex(rawKey))
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid or revoked API key")
		return
	}
	if !s.checkTierOverload(w, r, keyRec.TenantGroup) {
		return
	}

	if ok, retryAfter := s.allowGatewayRPM(r.Context(), keyRec.ID, keyRec.RPMLimit); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(maxInt(1, int(retryAfter.Seconds())+1)))
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}

	body, err := readRequestBody(r)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large or unreadable")
		return
	}

	req, err := relay.DecodeRequest(proto, pathModel, body)
	body = nil // release raw HTTP slice immediately before downstream pipeline & streaming
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if forceStream {
		req.Stream = true
	}
	if err := security.ValidateModelID(req.Model); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ws, _ := s.store.GetSettings(r.Context())
	req.Pipeline = relay.PipelineOptions{
		StrictToolSchema:         ws.StrictToolSchema,
		StripReasoningLegacy:     ws.StripReasoningLegacy,
		PreserveCacheBreakpoints: ws.PreserveCacheBreakpoints,
		SSEPingIntervalMs:        s.cfg.SSEPingIntervalSec * 1000,
		LoadTracker:              s.loadTracker,
	}
	if req.Pipeline.StrictToolSchema && len(req.Tools) > 0 {
		if err := relay.ValidateToolSchemas(req.Tools); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	requestedModel := req.Model
	resolvedModel := resolveModelAlias(req.Model, ws)
	req.Model = resolvedModel

	if !security.MatchPattern(keyRec.AllowedModels, resolvedModel) && !security.MatchPattern(keyRec.AllowedModels, requestedModel) {
		writeError(w, http.StatusForbidden, "model not permitted for this API key")
		return
	}

	// Atomic in-flight pre-reservation for both prepaid wallet balance and key spend cap (prevents concurrent overdraft)
	qRes, err := s.store.ReserveRequestQuota(r.Context(), keyRec.ID, keyRec.UserID, keyRec.CapMicros, defaultQuotaReserveMicros)
	if err != nil {
		if errors.Is(err, storage.ErrInsufficientBalance) {
			writeError(w, http.StatusPaymentRequired, "insufficient account balance")
			return
		}
		if errors.Is(err, storage.ErrSpendCapExceeded) {
			writeError(w, http.StatusPaymentRequired, "API key spend cap exceeded")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to reserve quota")
		return
	}

	routeIdx, err := s.store.ChannelIndex(r.Context())
	if err != nil {
		_ = s.store.SettleRequestQuota(context.Background(), qRes, 0)
		writeError(w, http.StatusInternalServerError, "failed to load channels")
		return
	}

	retryBudget := ws.RetryBudget
	if !ws.EnableFailover {
		retryBudget = 0
	}

	candidates, err := routeIdx.RankCandidates(router.SelectRequest{
		Model:         resolvedModel,
		Group:         keyRec.TenantGroup,
		StickyKey:     keyRec.ID + ":" + resolvedModel,
		MaxCandidates: retryBudget + 1,
		Load:          s.loadTracker,
	})
	if err != nil {
		_ = s.store.SettleRequestQuota(context.Background(), qRes, 0)
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	reqID := security.GenerateID("norn")
	res := relay.ForwardPtr(r.Context(), s.upstreamHTTP, w, reqID, &req, candidates, retryBudget, s.decryptChannelKey, s.recordChannelHealth)

	pricing, _ := s.store.GetModel(context.Background(), resolvedModel)
	costMicros := billing.CalculateCostMicros(pricing, res.Usage, keyRec.TenantGroup)

	// Settle using detached background context so abrupt client disconnect still releases quota reservation & logs usage
	_ = s.store.SettleRequestQuota(context.Background(), qRes, costMicros)
	s.metrics.RecordGatewayRequest(string(proto), res.StatusCode, res.Usage.InputTokens, res.Usage.CacheReadTokens, res.Usage.CacheWriteTokens, res.Usage.OutputTokens, costMicros)
	if costMicros > 0 {
		s.maybeTriggerLowBalanceAlert(keyRec.UserID, ws)
	}
	errSummary := res.ErrorSummary
	if ws.ZeroLogPIIRedaction && errSummary != "" {
		errSummary = security.RedactPII(errSummary)
	}
	_ = s.store.AppendUsageLog(context.Background(), domain.UsageLog{
		ID:               reqID,
		CreatedAt:        time.Now().UTC(),
		UserID:           keyRec.UserID,
		APIKeyID:         keyRec.ID,
		APIKeyName:       keyRec.Name,
		Model:            resolvedModel,
		ChannelID:        res.Channel.ID,
		ChannelName:      res.Channel.Name,
		InboundProtocol:  proto,
		StatusCode:       res.StatusCode,
		StatusLabel:      statusLabel(res.StatusCode, res.Retried),
		Retried:          res.Retried,
		TTFTMs:           res.TTFTMs,
		DurationMs:       res.DurationMs,
		InputTokens:      res.Usage.InputTokens,
		CacheReadTokens:  res.Usage.CacheReadTokens,
		CacheWriteTokens: res.Usage.CacheWriteTokens,
		OutputTokens:     res.Usage.OutputTokens,
		CostMicros:       costMicros,
		ErrorSummary:     errSummary,
	})
}

func (s *Server) handleGatewayEmbeddings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	releaseSlot, admitted := s.tryAdmitGateway(w, r)
	if !admitted {
		return
	}
	defer releaseSlot()

	rawKey := extractGatewayKey(r)
	if rawKey == "" {
		writeError(w, http.StatusUnauthorized, "missing API key")
		return
	}
	keyRec, err := s.store.LookupActiveAPIKeyByHash(r.Context(), security.SHA256Hex(rawKey))
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid or revoked API key")
		return
	}
	if !s.checkTierOverload(w, r, keyRec.TenantGroup) {
		return
	}

	if ok, retryAfter := s.allowGatewayRPM(r.Context(), keyRec.ID, keyRec.RPMLimit); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(maxInt(1, int(retryAfter.Seconds())+1)))
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}

	body, err := readRequestBody(r)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large or unreadable")
		return
	}
	req, err := relay.DecodeEmbeddingRequest(body)
	body = nil
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := security.ValidateModelID(req.Model); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ws, _ := s.store.GetSettings(r.Context())
	requestedModel := req.Model
	req.Model = resolveModelAlias(req.Model, ws)

	if !security.MatchPattern(keyRec.AllowedModels, req.Model) && !security.MatchPattern(keyRec.AllowedModels, requestedModel) {
		writeError(w, http.StatusForbidden, "model not permitted for this API key")
		return
	}

	qRes, err := s.store.ReserveRequestQuota(r.Context(), keyRec.ID, keyRec.UserID, keyRec.CapMicros, defaultQuotaReserveMicros)
	if err != nil {
		if errors.Is(err, storage.ErrInsufficientBalance) {
			writeError(w, http.StatusPaymentRequired, "insufficient account balance")
			return
		}
		if errors.Is(err, storage.ErrSpendCapExceeded) {
			writeError(w, http.StatusPaymentRequired, "API key spend cap exceeded")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to reserve quota")
		return
	}

	routeIdx, err := s.store.ChannelIndex(r.Context())
	if err != nil {
		_ = s.store.SettleRequestQuota(context.Background(), qRes, 0)
		writeError(w, http.StatusInternalServerError, "failed to load channels")
		return
	}

	retryBudget := ws.RetryBudget
	if !ws.EnableFailover {
		retryBudget = 0
	}
	candidates, err := routeIdx.RankCandidates(router.SelectRequest{
		Model:         req.Model,
		Group:         keyRec.TenantGroup,
		StickyKey:     keyRec.ID + ":" + req.Model,
		MaxCandidates: retryBudget + 1,
		Load:          s.loadTracker,
	})
	if err != nil {
		_ = s.store.SettleRequestQuota(context.Background(), qRes, 0)
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	reqID := security.GenerateID("norn")
	res := relay.ForwardEmbeddings(r.Context(), s.upstreamHTTP, w, reqID, req, candidates, retryBudget, s.decryptChannelKey, s.recordChannelHealth)

	pricing, _ := s.store.GetModel(context.Background(), req.Model)
	costMicros := billing.CalculateCostMicros(pricing, res.Usage, keyRec.TenantGroup)
	_ = s.store.SettleRequestQuota(context.Background(), qRes, costMicros)
	s.metrics.RecordGatewayRequest("openai_embeddings", res.StatusCode, res.Usage.InputTokens, 0, 0, 0, costMicros)
	if costMicros > 0 {
		s.maybeTriggerLowBalanceAlert(keyRec.UserID, ws)
	}
	errSummary := res.ErrorSummary
	if ws.ZeroLogPIIRedaction && errSummary != "" {
		errSummary = security.RedactPII(errSummary)
	}
	_ = s.store.AppendUsageLog(context.Background(), domain.UsageLog{
		ID:              reqID,
		CreatedAt:       time.Now().UTC(),
		UserID:          keyRec.UserID,
		APIKeyID:        keyRec.ID,
		APIKeyName:      keyRec.Name,
		Model:           req.Model,
		ChannelID:       res.Channel.ID,
		ChannelName:     res.Channel.Name,
		InboundProtocol: domain.ProtocolOpenAIChat,
		StatusCode:      res.StatusCode,
		StatusLabel:     statusLabel(res.StatusCode, res.Retried),
		Retried:         res.Retried,
		TTFTMs:          res.TTFTMs,
		DurationMs:      res.DurationMs,
		InputTokens:     res.Usage.InputTokens,
		CostMicros:      costMicros,
		ErrorSummary:    errSummary,
	})
}

func (s *Server) allowGatewayRPM(ctx context.Context, keyID string, rpmLimit int) (bool, time.Duration) {
	burst := maxInt(1, rpmLimit/10)
	now := time.Now().UTC()
	if s.coord != nil {
		if allowed, retryAfter, err := s.coord.AllowGCRA(ctx, "apikey:"+keyID, rpmLimit, burst, now); err == nil {
			return allowed, retryAfter
		}
	}
	return s.limiter.Allow("apikey:"+keyID, rpmLimit, burst, now)
}

func (s *Server) recordChannelHealth(ctx context.Context, ch domain.Channel, healthy bool, detail string, ttftMs int, cooldown *time.Time) {
	bg := context.Background()
	if !healthy {
		_ = s.store.UpdateChannelHealth(bg, ch.ID, domain.ChannelDegraded, detail, 0, ch.FailStreak+1, cooldown)
		return
	}
	// Debounce steady-state healthy TTFT writes to once every 10s per channel to eliminate hot-path DB write contention.
	if ch.Status == domain.ChannelHealthy && ch.FailStreak == 0 {
		now := time.Now().UTC()
		s.healthWriteMu.Lock()
		last := s.healthLastSync[ch.ID]
		if now.Sub(last) < 10*time.Second {
			s.healthWriteMu.Unlock()
			return
		}
		s.healthLastSync[ch.ID] = now
		s.healthWriteMu.Unlock()
	}
	_ = s.store.UpdateChannelHealth(bg, ch.ID, domain.ChannelHealthy, "Healthy", ttftMs, 0, nil)
}

func extractGatewayKey(r *http.Request) string {
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if k := strings.TrimSpace(r.Header.Get("x-api-key")); k != "" {
		return k
	}
	if k := strings.TrimSpace(r.Header.Get("x-goog-api-key")); k != "" {
		return k
	}
	return strings.TrimSpace(r.URL.Query().Get("key"))
}

func statusLabel(code int, retried bool) string {
	if code == http.StatusOK && retried {
		return "Retry → 200"
	}
	if code == http.StatusOK {
		return "200 OK"
	}
	if code == 499 {
		return "499 Aborted"
	}
	return fmt.Sprintf("%d Error", code)
}

func readRequestBody(r *http.Request) ([]byte, error) {
	if r.ContentLength > 0 && r.ContentLength <= 16<<20 {
		buf := make([]byte, r.ContentLength)
		n, err := io.ReadFull(r.Body, buf)
		if err == nil || errors.Is(err, io.ErrUnexpectedEOF) {
			return buf[:n], nil
		}
		if !errors.Is(err, io.EOF) {
			return nil, err
		}
		return buf[:n], nil
	}
	return io.ReadAll(r.Body)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
