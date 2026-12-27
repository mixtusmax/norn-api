package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	stats, _ := s.store.GetOverviewStats(r.Context(), time.Now().UTC().Add(-24*time.Hour))
	channels, _ := s.store.ListChannels(r.Context())
	keys, _ := s.store.ListAPIKeys(r.Context(), u.ID, u.Role.IsAdmin())
	models, _ := s.store.ListModels(r.Context())
	ws, _ := s.store.GetSettings(r.Context())

	healthy := 0
	for _, ch := range channels {
		if ch.Status == domain.ChannelHealthy {
			healthy++
		}
	}
	successRate := 100.0
	if stats.Requests24h > 0 {
		successRate = float64(stats.Success24h) / float64(stats.Requests24h) * 100.0
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"spend_24h_usd":  domain.MicrosToUSD(stats.Spend24hMic),
		"requests_24h":   stats.Requests24h,
		"success_rate":   successRate,
		"median_ttft_ms": stats.MedianTTFTMs,
		"balance_usd":    u.BalanceUSD,
		"spent_usd":      u.SpentUSD,
		"channel_count":  len(channels),
		"healthy_count":  healthy,
		"key_count":      len(keys),
		"model_count":    len(models),
		"public_origin":  ws.PublicOrigin,
		"channels":       channels,
	})
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	items, err := s.store.ListModels(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list models")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ── Channels ─────────────────────────────────────────────────────────────────

type channelPayload struct {
	Name     string          `json:"name"`
	Provider string          `json:"provider"`
	Protocol domain.Protocol `json:"protocol"`
	BaseURL  string          `json:"base_url"`
	APIKey   string          `json:"api_key"`
	Groups   []string        `json:"groups"`
	Models   []string        `json:"models"`
	Status   domain.ChannelStatus `json:"status"`
	Priority int             `json:"priority"`
	Weight   int             `json:"weight"`
}

func (s *Server) handleChannels(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		items, err := s.store.ListChannels(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to list channels")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})

	case http.MethodPost:
		var body channelPayload
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid channel JSON")
			return
		}
		if strings.TrimSpace(body.Name) == "" || strings.TrimSpace(body.APIKey) == "" {
			writeError(w, http.StatusBadRequest, "channel name and api_key are required")
			return
		}
		if _, err := security.ValidateUpstreamURL(body.BaseURL, s.cfg.AllowPrivateUpstreams); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		encKey, err := s.box.Encrypt(strings.TrimSpace(body.APIKey))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to encrypt channel credential")
			return
		}
		ch := normalizeChannel(domain.Channel{
			ID:           security.GenerateID("chn"),
			Name:         strings.TrimSpace(body.Name),
			Provider:     body.Provider,
			Protocol:     body.Protocol,
			BaseURL:      strings.TrimRight(strings.TrimSpace(body.BaseURL), "/"),
			EncryptedKey: encKey,
			KeyHint:      security.MaskSecret(body.APIKey),
			Groups:       body.Groups,
			Models:       body.Models,
			Status:       body.Status,
			StatusDetail: "Healthy",
			Priority:     body.Priority,
			Weight:       body.Weight,
		})
		created, err := s.store.CreateChannel(r.Context(), ch)
		if err != nil {
			if errors.Is(err, storage.ErrAlreadyExists) {
				writeError(w, http.StatusConflict, "channel name already exists")
				return
			}
			writeError(w, http.StatusInternalServerError, "failed to create channel")
			return
		}
		writeJSON(w, http.StatusCreated, created)

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleChannelByID(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/channels/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusBadRequest, "missing channel id")
		return
	}
	id := parts[0]

	// POST /api/v1/channels/{id}/probe
	if len(parts) == 2 && parts[1] == "probe" && r.Method == http.MethodPost {
		s.handleChannelProbe(w, r, id)
		return
	}

	switch r.Method {
	case http.MethodPut:
		var body channelPayload
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid channel JSON")
			return
		}
		if _, err := security.ValidateUpstreamURL(body.BaseURL, s.cfg.AllowPrivateUpstreams); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		preserveKey := strings.TrimSpace(body.APIKey) == ""
		var encKey, hint string
		if !preserveKey {
			var err error
			encKey, err = s.box.Encrypt(strings.TrimSpace(body.APIKey))
			if err != nil {
				writeError(w, http.StatusInternalServerError, "failed to encrypt channel credential")
				return
			}
			hint = security.MaskSecret(body.APIKey)
		}
		ch := normalizeChannel(domain.Channel{
			ID:           id,
			Name:         strings.TrimSpace(body.Name),
			Provider:     body.Provider,
			Protocol:     body.Protocol,
			BaseURL:      strings.TrimRight(strings.TrimSpace(body.BaseURL), "/"),
			EncryptedKey: encKey,
			KeyHint:      hint,
			Groups:       body.Groups,
			Models:       body.Models,
			Status:       body.Status,
			StatusDetail: channelStatusDetail(body.Status),
			Priority:     body.Priority,
			Weight:       body.Weight,
		})
		updated, err := s.store.UpdateChannel(r.Context(), ch, preserveKey)
		if err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				writeError(w, http.StatusNotFound, "channel not found")
				return
			}
			writeError(w, http.StatusInternalServerError, "failed to update channel")
			return
		}
		writeJSON(w, http.StatusOK, updated)

	case http.MethodDelete:
		if err := s.store.DeleteChannel(r.Context(), id); err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				writeError(w, http.StatusNotFound, "channel not found")
				return
			}
			writeError(w, http.StatusInternalServerError, "failed to delete channel")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleChannelProbe(w http.ResponseWriter, r *http.Request, id string) {
	ch, err := s.store.GetChannel(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "channel not found")
		return
	}
	rawKey, err := s.box.Decrypt(ch.EncryptedKey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to decrypt channel key")
		return
	}

	probeURL := strings.TrimRight(ch.BaseURL, "/") + "/v1/models"
	if strings.HasSuffix(strings.TrimRight(ch.BaseURL, "/"), "/v1") {
		probeURL = strings.TrimRight(ch.BaseURL, "/") + "/models"
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, probeURL, nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid probe URL")
		return
	}
	switch ch.Protocol {
	case domain.ProtocolAnthropic:
		req.Header.Set("x-api-key", rawKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	case domain.ProtocolGemini:
		req.Header.Set("x-goog-api-key", rawKey)
	default:
		req.Header.Set("Authorization", "Bearer "+rawKey)
	}

	start := time.Now()
	resp, err := s.probeHTTP.Do(req)
	latencyMs := int(time.Since(start).Milliseconds())
	if latencyMs < 1 {
		latencyMs = 1
	}

	if err != nil {
		cd := time.Now().UTC().Add(router.CooldownDuration(ch.FailStreak + 1))
		_ = s.store.UpdateChannelHealth(r.Context(), ch.ID, domain.ChannelDegraded, "Unreachable", latencyMs, ch.FailStreak+1, &cd)
	} else {
		_ = resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			_ = s.store.UpdateChannelHealth(r.Context(), ch.ID, domain.ChannelHealthy, "Healthy", latencyMs, 0, nil)
		} else {
			cd := time.Now().UTC().Add(router.CooldownDuration(ch.FailStreak + 1))
			_ = s.store.UpdateChannelHealth(r.Context(), ch.ID, domain.ChannelDegraded, fmt.Sprintf("HTTP %d", resp.StatusCode), latencyMs, ch.FailStreak+1, &cd)
		}
	}

	updated, _ := s.store.GetChannel(r.Context(), ch.ID)
	writeJSON(w, http.StatusOK, updated)
}

func normalizeChannel(ch domain.Channel) domain.Channel {
	if ch.Provider == "" {
		ch.Provider = "openai_compat"
	}
	if ch.Protocol == "" {
		ch.Protocol = domain.ProtocolOpenAIChat
	}
	if len(ch.Groups) == 0 {
		ch.Groups = []string{"default"}
	}
	if len(ch.Models) == 0 {
		ch.Models = []string{"*"}
	}
	if ch.Status == "" {
		ch.Status = domain.ChannelHealthy
	}
	if ch.Weight <= 0 {
		ch.Weight = 100
	}
	return ch
}

func channelStatusDetail(st domain.ChannelStatus) string {
	switch st {
	case domain.ChannelDisabled:
		return "Disabled"
	case domain.ChannelDegraded:
		return "Degraded"
	default:
		return "Healthy"
	}
}

// ── API Keys ─────────────────────────────────────────────────────────────────

func (s *Server) handleAPIKeys(w http.ResponseWriter, r *http.Request) {
	u, _ := userFromContext(r.Context())
	switch r.Method {
	case http.MethodGet:
		items, err := s.store.ListAPIKeys(r.Context(), u.ID, u.Role.IsAdmin())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to list keys")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})

	case http.MethodPost:
		var body struct {
			Name          string   `json:"name"`
			TenantGroup   string   `json:"tenant_group"`
			AllowedModels []string `json:"allowed_models"`
			CapUSD        float64  `json:"cap_usd"`
			RPMLimit      int      `json:"rpm_limit"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Name) == "" {
			writeError(w, http.StatusBadRequest, "api key name is required")
			return
		}
		if body.CapUSD < 0 {
			writeError(w, http.StatusBadRequest, "cap_usd must be >= 0")
			return
		}
		raw, masked, digest, err := security.GenerateAPIKey()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to generate key")
			return
		}
		group := strings.TrimSpace(body.TenantGroup)
		if group == "" {
			group = u.TenantGroup
		}
		allowed := body.AllowedModels
		if len(allowed) == 0 {
			allowed = []string{"*"}
		}
		rpm := body.RPMLimit
		if rpm <= 0 {
			rpm = 120
		}
		created, err := s.store.CreateAPIKey(r.Context(), domain.APIKey{
			ID:            security.GenerateID("key"),
			UserID:        u.ID,
			Name:          strings.TrimSpace(body.Name),
			Prefix:        masked,
			KeyHash:       digest,
			TenantGroup:   group,
			AllowedModels: allowed,
			CapMicros:     domain.USDToMicros(body.CapUSD),
			RPMLimit:      rpm,
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to store api key")
			return
		}
		s.recordAudit(r.Context(), u, "keys", "key_created",
			fmt.Sprintf("Created API key %s (%s, group=%s)", created.Name, created.Prefix, created.TenantGroup),
			clientIP(r))
		writeJSON(w, http.StatusCreated, map[string]any{
			"key":        created,
			"raw_secret": raw,
		})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleAPIKeyByID(w http.ResponseWriter, r *http.Request) {
	u, _ := userFromContext(r.Context())
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/keys/"), "/")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing key id")
		return
	}
	if r.Method == http.MethodDelete {
		if err := s.store.RevokeAPIKey(r.Context(), id, u.ID, u.Role.IsAdmin()); err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				writeError(w, http.StatusNotFound, "api key not found")
				return
			}
			writeError(w, http.StatusInternalServerError, "failed to revoke key")
			return
		}
		s.recordAudit(r.Context(), u, "keys", "key_revoked", fmt.Sprintf("Revoked API key %s", id), clientIP(r))
		writeJSON(w, http.StatusOK, map[string]any{"revoked": true, "id": id})
		return
	}
	writeError(w, http.StatusMethodNotAllowed, "method not allowed")
}

// ── Logs, Playground & Settings ──────────────────────────────────────────────

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	modelFilter := r.URL.Query().Get("model")
	items, err := s.store.ListUsageLogs(r.Context(), u.ID, u.Role.IsAdmin(), modelFilter, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list logs")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handlePlaygroundInvoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	u, _ := userFromContext(r.Context())
	var body struct {
		Model        string                `json:"model"`
		SystemPrompt string                `json:"system_prompt"`
		Prompt       string                `json:"prompt"`
		ImageURL     string                `json:"image_url"`
		Tools        []relay.CanonicalTool `json:"tools"`
		Temperature  *float64              `json:"temperature"`
		MaxTokens    int                   `json:"max_tokens"`
		Stream       bool                  `json:"stream"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Prompt) == "" {
		writeError(w, http.StatusBadRequest, "prompt is required")
		return
	}
	if err := security.ValidateModelID(body.Model); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	parts := []relay.ContentPart{{Type: "text", Text: body.Prompt}}
	if img := strings.TrimSpace(body.ImageURL); img != "" {
		mime, b64, isData, err := relay.ParseDataURIImage(img)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if isData {
			parts = append(parts, relay.ContentPart{Type: "image_base64", MimeType: mime, Base64Data: b64})
		} else {
			if err := relay.ValidateImageURL(img); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			parts = append(parts, relay.ContentPart{Type: "image_url", ImageURL: img})
		}
	}

	ws, _ := s.store.GetSettings(r.Context())
	pipe := relay.PipelineOptions{
		StrictToolSchema:         ws.StrictToolSchema,
		StripReasoningLegacy:     ws.StripReasoningLegacy,
		PreserveCacheBreakpoints: ws.PreserveCacheBreakpoints,
	}
	if pipe.StrictToolSchema && len(body.Tools) > 0 {
		if err := relay.ValidateToolSchemas(body.Tools); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	req := relay.CanonicalRequest{
		InboundProtocol: domain.ProtocolOpenAIChat,
		OriginalModel:   strings.TrimSpace(body.Model),
		Model:           resolveModelAlias(strings.TrimSpace(body.Model), ws),
		SystemPrompt:    body.SystemPrompt,
		Messages:        []relay.CanonicalMessage{{Role: "user", Content: body.Prompt, Parts: parts}},
		Tools:           body.Tools,
		MaxTokens:       body.MaxTokens,
		Temperature:     body.Temperature,
		Stream:          body.Stream,
		Pipeline:        pipe,
	}

	channels, _ := s.store.ListChannels(r.Context())
	retryBudget := ws.RetryBudget
	if !ws.EnableFailover {
		retryBudget = 0
	}
	candidates, err := router.RankCandidates(channels, router.SelectRequest{
		Model:         req.Model,
		Group:         u.TenantGroup,
		StickyKey:     u.ID + ":" + req.Model,
		MaxCandidates: retryBudget + 1,
	})
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "no healthy upstream channel configured for model "+req.Model)
		return
	}

	reqID := security.GenerateID("norn")
	res := relay.Forward(r.Context(), s.upstreamHTTP, w, reqID, req, candidates, retryBudget, s.box.Decrypt, s.recordChannelHealth)

	pricing, _ := s.store.GetModel(r.Context(), req.Model)
	costMicros := billing.CalculateCostMicros(pricing, res.Usage, u.TenantGroup)
	_ = s.store.SettleKeyQuota(context.Background(), "playground", u.ID, 0, costMicros)
	errSummary := res.ErrorSummary
	if ws.ZeroLogPIIRedaction && errSummary != "" {
		errSummary = security.RedactPII(errSummary)
	}
	_ = s.store.AppendUsageLog(context.Background(), domain.UsageLog{
		ID:               reqID,
		CreatedAt:        time.Now().UTC(),
		UserID:           u.ID,
		APIKeyID:         "playground",
		APIKeyName:       "console-playground",
		Model:            req.Model,
		ChannelID:        res.Channel.ID,
		ChannelName:      res.Channel.Name,
		InboundProtocol:  domain.ProtocolOpenAIChat,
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

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	actor, _ := userFromContext(r.Context())
	switch r.Method {
	case http.MethodGet:
		ws, err := s.store.GetSettings(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load settings")
			return
		}
		writeJSON(w, http.StatusOK, ws)
	case http.MethodPut:
		var ws domain.WorkspaceSettings
		if err := json.NewDecoder(r.Body).Decode(&ws); err != nil {
			writeError(w, http.StatusBadRequest, "invalid settings JSON")
			return
		}
		updated, err := s.store.UpdateSettings(r.Context(), ws)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to save settings")
			return
		}
		s.recordAudit(r.Context(), actor, "system", "settings_updated",
			fmt.Sprintf("Updated workspace/pipeline settings (alias_rewrite=%t, pii_redaction=%t)", updated.ModelAliasRewrite, updated.ZeroLogPIIRedaction),
			clientIP(r))
		writeJSON(w, http.StatusOK, updated)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
