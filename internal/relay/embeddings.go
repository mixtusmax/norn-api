package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mixtusmax/norn-api/internal/billing"
	"github.com/mixtusmax/norn-api/internal/domain"
)

// EmbeddingRequest is the protocol-neutral embedding request decoded from POST /v1/embeddings.
type EmbeddingRequest struct {
	OriginalModel  string
	Model          string
	Inputs         []string
	Dimensions     int
	EncodingFormat string
	RawBody        []byte
}

// EmbeddingItem represents one normalized vector in an EmbeddingResponse.
type EmbeddingItem struct {
	Object    string    `json:"object"`
	Index     int       `json:"index"`
	Embedding []float64 `json:"embedding"`
}

// EmbeddingResponse matches the standard OpenAI /v1/embeddings response envelope.
type EmbeddingResponse struct {
	Object string          `json:"object"`
	Model  string          `json:"model"`
	Data   []EmbeddingItem `json:"data"`
	Usage  struct {
		PromptTokens int `json:"prompt_tokens"`
		TotalTokens  int `json:"total_tokens"`
	} `json:"usage"`
}

// DecodeEmbeddingRequest parses POST /v1/embeddings accepting a single string or non-empty string array.
func DecodeEmbeddingRequest(body []byte) (EmbeddingRequest, error) {
	var raw struct {
		Model          string          `json:"model"`
		Input          json.RawMessage `json:"input"`
		Dimensions     int             `json:"dimensions"`
		EncodingFormat string          `json:"encoding_format"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return EmbeddingRequest{}, fmt.Errorf("invalid embeddings json: %w", err)
	}
	req := EmbeddingRequest{
		OriginalModel:  strings.TrimSpace(raw.Model),
		Model:          strings.TrimSpace(raw.Model),
		Dimensions:     raw.Dimensions,
		EncodingFormat: strings.TrimSpace(raw.EncodingFormat),
		RawBody:        body,
	}
	if len(raw.Input) == 0 || string(raw.Input) == "null" {
		return req, errors.New("embedding input is required")
	}
	var single string
	if err := json.Unmarshal(raw.Input, &single); err == nil {
		if strings.TrimSpace(single) == "" {
			return req, errors.New("embedding input string must not be empty")
		}
		req.Inputs = []string{single}
		return req, nil
	}
	var many []string
	if err := json.Unmarshal(raw.Input, &many); err == nil {
		if len(many) == 0 {
			return req, errors.New("embedding input array must not be empty")
		}
		req.Inputs = many
		return req, nil
	}
	return req, errors.New("embedding input must be a string or array of strings")
}

// ForwardEmbeddings executes /v1/embeddings against ranked OpenAI-compatible or Gemini upstreams with pre-first-byte failover.
func ForwardEmbeddings(
	ctx context.Context,
	client *http.Client,
	w http.ResponseWriter,
	reqID string,
	req EmbeddingRequest,
	candidates []domain.Channel,
	retryBudget int,
	decrypt ChannelSecretResolver,
	recordHealth HealthRecorder,
) ForwardResult {
	start := time.Now()
	maxAttempts := 1 + retryBudget
	if maxAttempts > len(candidates) {
		maxAttempts = len(candidates)
	}

	var lastErrSummary string
	var lastStatus int
	var lastChannel domain.Channel

	for attempt := 0; attempt < maxAttempts; attempt++ {
		ch := candidates[attempt]
		lastChannel = ch

		upstreamKey, err := decrypt(ch.EncryptedKey)
		if err != nil {
			lastStatus = http.StatusBadGateway
			lastErrSummary = "channel credential decryption error"
			continue
		}

		targetURL, bodyBytes, err := buildEmbeddingUpstream(ch, req)
		if err != nil {
			lastStatus = http.StatusBadRequest
			lastErrSummary = err.Error()
			break
		}

		upReq, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
		if err != nil {
			lastStatus = http.StatusBadGateway
			lastErrSummary = "invalid upstream embedding URL"
			continue
		}
		upReq.Header.Set("Content-Type", "application/json")
		upReq.Header.Set("User-Agent", "norn-api/1.0")
		applyUpstreamAuth(upReq, ch, upstreamKey)

		attemptStart := time.Now()
		resp, err := client.Do(upReq)
		if err != nil {
			if ctx.Err() != nil {
				return ForwardResult{
					Channel: ch, StatusCode: 499, Retried: attempt > 0,
					DurationMs: int(time.Since(start).Milliseconds()), ErrorSummary: "client disconnected", Aborted: true,
				}
			}
			markFailed(ctx, ch, "Upstream unreachable", recordHealth)
			lastStatus = http.StatusBadGateway
			lastErrSummary = "upstream connection failed"
			continue
		}
		if isRetryableStatus(resp.StatusCode) {
			_ = resp.Body.Close()
			markFailed(ctx, ch, fmt.Sprintf("HTTP %d", resp.StatusCode), recordHealth)
			lastStatus = resp.StatusCode
			lastErrSummary = fmt.Sprintf("upstream returned HTTP %d", resp.StatusCode)
			continue
		}
		rawResp, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		_ = resp.Body.Close()
		ttftMs := int(time.Since(attemptStart).Milliseconds())
		if ttftMs < 1 {
			ttftMs = 1
		}
		if resp.StatusCode >= 400 {
			w.Header().Set("X-Norn-Request-Id", reqID)
			w.Header().Set("X-Norn-Channel", ch.Name)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(resp.StatusCode)
			_, _ = fmt.Fprintf(w, `{"error":{"message":"upstream provider rejected embedding request (HTTP %d)","type":"upstream_error","request_id":"%s"}}`, resp.StatusCode, reqID)
			return ForwardResult{
				Channel: ch, StatusCode: resp.StatusCode, Retried: attempt > 0,
				TTFTMs: ttftMs, DurationMs: int(time.Since(start).Milliseconds()),
				ErrorSummary: fmt.Sprintf("upstream HTTP %d", resp.StatusCode),
			}
		}
		if readErr != nil {
			markFailed(ctx, ch, "Upstream read error", recordHealth)
			lastStatus = http.StatusBadGateway
			lastErrSummary = "upstream read error"
			continue
		}

		outBytes, usage, err := normalizeEmbeddingResponse(ch.Protocol, req, rawResp)
		if err != nil {
			lastStatus = http.StatusBadGateway
			lastErrSummary = "failed to parse upstream embedding response"
			continue
		}

		w.Header().Set("X-Norn-Request-Id", reqID)
		w.Header().Set("X-Norn-Channel", ch.Name)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(outBytes)

		if recordHealth != nil {
			recordHealth(ctx, ch, true, "Healthy", ttftMs, nil)
		}
		return ForwardResult{
			Channel: ch, StatusCode: http.StatusOK, Retried: attempt > 0,
			TTFTMs: ttftMs, DurationMs: int(time.Since(start).Milliseconds()),
			Usage: usage,
		}
	}

	if lastStatus == 0 {
		lastStatus = http.StatusServiceUnavailable
	}
	w.Header().Set("X-Norn-Request-Id", reqID)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(lastStatus)
	_, _ = fmt.Fprintf(w, `{"error":{"message":"%s","type":"gateway_failover_exhausted","request_id":"%s"}}`, sanitizeError(lastErrSummary), reqID)
	return ForwardResult{
		Channel: lastChannel, StatusCode: lastStatus, Retried: maxAttempts > 1,
		DurationMs: int(time.Since(start).Milliseconds()), ErrorSummary: lastErrSummary,
	}
}

func buildEmbeddingUpstream(ch domain.Channel, req EmbeddingRequest) (string, []byte, error) {
	base := strings.TrimRight(ch.BaseURL, "/")
	if ch.Protocol == domain.ProtocolGemini {
		if len(req.Inputs) == 1 {
			payload := map[string]any{
				"model":   "models/" + req.Model,
				"content": map[string]any{"parts": []map[string]any{{"text": req.Inputs[0]}}},
			}
			if req.Dimensions > 0 {
				payload["outputDimensionality"] = req.Dimensions
			}
			b, err := json.Marshal(payload)
			return fmt.Sprintf("%s/v1beta/models/%s:embedContent", base, req.Model), b, err
		}
		reqs := make([]map[string]any, 0, len(req.Inputs))
		for _, in := range req.Inputs {
			item := map[string]any{
				"model":   "models/" + req.Model,
				"content": map[string]any{"parts": []map[string]any{{"text": in}}},
			}
			if req.Dimensions > 0 {
				item["outputDimensionality"] = req.Dimensions
			}
			reqs = append(reqs, item)
		}
		b, err := json.Marshal(map[string]any{"requests": reqs})
		return fmt.Sprintf("%s/v1beta/models/%s:batchEmbedContents", base, req.Model), b, err
	}

	// OpenAI-compatible embeddings (respects /v1, /v2, /v3, /v4, or full /embeddings paths)
	targetURL := base + "/v1/embeddings"
	if strings.HasSuffix(strings.ToLower(base), "/embeddings") {
		targetURL = base
	} else if hasVersionSuffix(base) {
		targetURL = base + "/embeddings"
	}
	if len(req.RawBody) > 0 {
		if req.OriginalModel != "" && req.Model != req.OriginalModel {
			if patched, err := PatchModelJSON(req.RawBody, req.Model); err == nil {
				return targetURL, patched, nil
			}
		}
		return targetURL, req.RawBody, nil
	}
	payload := map[string]any{"model": req.Model, "input": req.Inputs}
	if req.Dimensions > 0 {
		payload["dimensions"] = req.Dimensions
	}
	b, err := json.Marshal(payload)
	return targetURL, b, err
}

func normalizeEmbeddingResponse(proto domain.Protocol, req EmbeddingRequest, rawResp []byte) ([]byte, billing.Usage, error) {
	if proto == domain.ProtocolGemini {
		var gem struct {
			Embedding *struct {
				Values []float64 `json:"values"`
			} `json:"embedding"`
			Embeddings []struct {
				Values []float64 `json:"values"`
			} `json:"embeddings"`
		}
		if err := json.Unmarshal(rawResp, &gem); err != nil {
			return nil, billing.Usage{}, err
		}
		out := EmbeddingResponse{Object: "list", Model: req.Model}
		if gem.Embedding != nil {
			out.Data = append(out.Data, EmbeddingItem{Object: "embedding", Index: 0, Embedding: gem.Embedding.Values})
		} else {
			for i, e := range gem.Embeddings {
				out.Data = append(out.Data, EmbeddingItem{Object: "embedding", Index: i, Embedding: e.Values})
			}
		}
		// Estimate prompt tokens cleanly (~1 token per 4 chars, min 1 per input) since Gemini embedContent omits token count
		estTokens := 0
		for _, in := range req.Inputs {
			t := len(in) / 4
			if t < 1 {
				t = 1
			}
			estTokens += t
		}
		out.Usage.PromptTokens = estTokens
		out.Usage.TotalTokens = estTokens
		b, err := json.Marshal(out)
		return b, billing.Usage{InputTokens: estTokens}, err
	}

	var oa struct {
		Usage struct {
			PromptTokens int `json:"prompt_tokens"`
			TotalTokens  int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(rawResp, &oa); err != nil {
		return nil, billing.Usage{}, err
	}
	tokens := oa.Usage.PromptTokens
	if tokens == 0 {
		tokens = oa.Usage.TotalTokens
	}
	return rawResp, billing.Usage{InputTokens: tokens}, nil
}
