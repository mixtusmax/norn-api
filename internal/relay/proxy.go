package relay

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/mixtusmax/norn-api/internal/billing"
	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/router"
)

// 8 KiB initial SSE reader buffer keeps 250K concurrent SSE streams lean (~2 GB vs ~8 GB at 32 KiB)
// while bufio.Reader.ReadBytes still handles arbitrarily long lines cleanly.
var sseReaderPool = sync.Pool{
	New: func() any { return bufio.NewReaderSize(nil, 8*1024) },
}

var bodyBufPool = sync.Pool{
	New: func() any { return bytes.NewBuffer(make([]byte, 0, 4096)) },
}

func readBodyPooled(r io.Reader, limit int64) ([]byte, error) {
	buf := bodyBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		if buf.Cap() <= 256*1024 {
			bodyBufPool.Put(buf)
		}
	}()
	if _, err := io.Copy(buf, io.LimitReader(r, limit)); err != nil {
		return nil, err
	}
	out := make([]byte, buf.Len())
	copy(out, buf.Bytes())
	return out, nil
}

// ChannelSecretResolver decrypts an upstream channel's API key on demand right before dialing.
type ChannelSecretResolver func(encryptedKey string) (string, error)

// HealthRecorder persists failure cooldowns or recovery health updates after an attempt.
type HealthRecorder func(ctx context.Context, ch domain.Channel, healthy bool, detail string, ttftMs int, cooldown *time.Time)

// ForwardResult summarizes the outcome of a routed request for billing & usage logging.
type ForwardResult struct {
	Channel      domain.Channel
	StatusCode   int
	Retried      bool
	TTFTMs       int
	DurationMs   int
	Usage        billing.Usage
	ErrorSummary string
	Aborted      bool
}

// Forward executes a real HTTP/SSE upstream request across ranked candidate channels with strict
// pre-first-byte failover. Once any byte is written to w, retries stop immediately.
func Forward(
	ctx context.Context,
	client *http.Client,
	w http.ResponseWriter,
	reqID string,
	req CanonicalRequest,
	candidates []domain.Channel,
	retryBudget int,
	decrypt ChannelSecretResolver,
	recordHealth HealthRecorder,
) ForwardResult {
	return ForwardPtr(ctx, client, w, reqID, &req, candidates, retryBudget, decrypt, recordHealth)
}

// ForwardPtr executes Forward while releasing large request payload slices directly on *req as soon
// as upstream response headers commit (zero-retention SSE streaming).
func ForwardPtr(
	ctx context.Context,
	client *http.Client,
	w http.ResponseWriter,
	reqID string,
	req *CanonicalRequest,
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
	loadTracker := req.Pipeline.LoadTracker

	for attempt := 0; attempt < maxAttempts; attempt++ {
		ch := candidates[attempt]
		lastChannel = ch

		upstreamKey, err := decrypt(ch.EncryptedKey)
		if err != nil {
			lastStatus = http.StatusBadGateway
			lastErrSummary = "channel credential decryption error"
			continue
		}

		bodyBytes, err := EncodeUpstreamRequest(ch.Protocol, *req)
		if err != nil {
			lastStatus = http.StatusBadRequest
			lastErrSummary = "protocol encode error"
			break
		}

		targetURL := buildUpstreamURL(ch, req.Model, req.Stream)
		upReq, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
		if err != nil {
			lastStatus = http.StatusBadGateway
			lastErrSummary = "invalid upstream endpoint"
			continue
		}

		// Strictly construct fresh headers (never leak client Authorization/Cookie/Host headers upstream)
		upReq.Header.Set("Content-Type", "application/json")
		upReq.Header.Set("User-Agent", "norn-api/1.0")
		if req.Stream {
			upReq.Header.Set("Accept", "text/event-stream")
		}
		applyUpstreamAuth(upReq, ch, upstreamKey)

		releaseLoad := loadTracker.Acquire(ch.ID)
		attemptStart := time.Now()
		resp, err := client.Do(upReq)
		bodyBytes = nil
		upReq = nil
		if err != nil {
			releaseLoad()
			if ctx.Err() != nil {
				return ForwardResult{
					Channel: ch, StatusCode: 499, Retried: attempt > 0,
					DurationMs: int(time.Since(start).Milliseconds()),
					ErrorSummary: "client disconnected", Aborted: true,
				}
			}
			markFailed(ctx, ch, "Upstream unreachable", recordHealth)
			lastStatus = http.StatusBadGateway
			lastErrSummary = "upstream connection failed"
			continue
		}
		loadTracker.RecordRateLimitHeaders(ch.ID, resp.Header, time.Now())

		// Pre-first-byte retryable upstream failure (429 / 5xx)
		if isRetryableStatus(resp.StatusCode) {
			_ = resp.Body.Close()
			releaseLoad()
			markFailed(ctx, ch, fmt.Sprintf("HTTP %d", resp.StatusCode), recordHealth)
			lastStatus = resp.StatusCode
			lastErrSummary = fmt.Sprintf("upstream returned HTTP %d", resp.StatusCode)
			continue
		}

		// Non-retryable upstream 4xx error (do not retry; return sanitized error to client)
		if resp.StatusCode >= 400 {
			_ = resp.Body.Close()
			releaseLoad()
			req.ReleasePayload()
			w.Header().Set("X-Norn-Request-Id", reqID)
			w.Header().Set("X-Norn-Channel", ch.Name)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(resp.StatusCode)
			_, _ = fmt.Fprintf(w, `{"error":{"message":"upstream provider rejected request (HTTP %d)","type":"upstream_error","request_id":"%s"}}`, resp.StatusCode, reqID)
			return ForwardResult{
				Channel: ch, StatusCode: resp.StatusCode, Retried: attempt > 0,
				TTFTMs: int(time.Since(attemptStart).Milliseconds()),
				DurationMs: int(time.Since(start).Milliseconds()),
				ErrorSummary: fmt.Sprintf("upstream HTTP %d", resp.StatusCode),
			}
		}

		// Success: commit response headers to client (point of no return — zero retries after this line!)
		// Immediately release large prompt/tool/raw payload buffers so long SSE streams never pin dead RAM.
		req.ReleasePayload()
		ttftMs := int(time.Since(attemptStart).Milliseconds())
		if ttftMs < 1 {
			ttftMs = 1
		}
		w.Header().Set("X-Norn-Request-Id", reqID)
		w.Header().Set("X-Norn-Channel", ch.Name)

		if req.Stream && strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
			var res ForwardResult
			if ch.Protocol == req.InboundProtocol {
				stripSSE := ch.Protocol == domain.ProtocolOpenAIChat && req.Pipeline.StripReasoningLegacy
				pingInterval := time.Duration(req.Pipeline.SSEPingIntervalMs) * time.Millisecond
				res = streamPassthrough(ctx, w, resp, ch, ttftMs, start, attempt > 0, stripSSE, pingInterval)
			} else {
				res = streamTranslate(ctx, w, resp, reqID, *req, ch, ttftMs, start, attempt > 0)
			}
			_ = resp.Body.Close()
			releaseLoad()
			if !res.Aborted && recordHealth != nil {
				recordHealth(ctx, ch, true, "Healthy", ttftMs, nil)
			}
			return res
		}

		rawResp, readErr := readBodyPooled(resp.Body, 16<<20)
		_ = resp.Body.Close()
		releaseLoad()
		if readErr != nil {
			if ctx.Err() != nil {
				return ForwardResult{
					Channel: ch, StatusCode: 499, Retried: attempt > 0, TTFTMs: ttftMs,
					DurationMs: int(time.Since(start).Milliseconds()),
					ErrorSummary: "client disconnected", Aborted: true,
				}
			}
			markFailed(ctx, ch, "Upstream read error", recordHealth)
			lastStatus = http.StatusBadGateway
			lastErrSummary = "upstream body read error"
			continue
		}

		canonical, _ := DecodeUpstreamResponse(ch.Protocol, rawResp)
		if canonical.ID == "" {
			canonical.ID = reqID
		}
		if canonical.Model == "" {
			canonical.Model = req.Model
		}

		var outBytes []byte
		if ch.Protocol == req.InboundProtocol {
			if ch.Protocol == domain.ProtocolOpenAIChat && req.Pipeline.StripReasoningLegacy {
				outBytes = StripReasoningFromOpenAIChatJSON(rawResp)
			} else {
				outBytes = rawResp
			}
		} else {
			outBytes, _ = EncodeClientResponse(req.InboundProtocol, canonical, req.Pipeline)
		}

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(outBytes)

		if recordHealth != nil {
			recordHealth(ctx, ch, true, "Healthy", ttftMs, nil)
		}
		return ForwardResult{
			Channel: ch, StatusCode: http.StatusOK, Retried: attempt > 0,
			TTFTMs: ttftMs, DurationMs: int(time.Since(start).Milliseconds()),
			Usage: canonical.Usage,
		}
	}

	// All retry attempts exhausted before first byte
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

func streamPassthrough(ctx context.Context, w http.ResponseWriter, resp *http.Response, ch domain.Channel, ttftMs int, start time.Time, retried bool, stripReasoning bool, pingInterval time.Duration) ForwardResult {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}

	guard := newStreamGuard(w, pingInterval)
	defer guard.Close()

	var usage billing.Usage
	reader := sseReaderPool.Get().(*bufio.Reader)
	reader.Reset(resp.Body)
	defer func() {
		reader.Reset(nil)
		sseReaderPool.Put(reader)
	}()
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			outLine := line
			if stripReasoning {
				outLine = sanitizeSameProtoSSELine(line)
			}
			if wErr := guard.writeAndFlush(outLine); wErr != nil {
				return ForwardResult{
					Channel: ch, StatusCode: 499, Retried: retried, TTFTMs: ttftMs,
					DurationMs: int(time.Since(start).Milliseconds()), Usage: usage,
					ErrorSummary: "client stream write closed", Aborted: true,
				}
			}
			trimmed := bytes.TrimSpace(line)
			if bytes.HasPrefix(trimmed, []byte("data:")) {
				payload := bytes.TrimSpace(bytes.TrimPrefix(trimmed, []byte("data:")))
				if len(payload) > 0 && !bytes.Equal(payload, []byte("[DONE]")) {
					ExtractSSEUsage(payload, &usage)
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			// Mid-stream upstream error: terminate cleanly without retrying or switching channels
			if ctx.Err() != nil {
				return ForwardResult{
					Channel: ch, StatusCode: 499, Retried: retried, TTFTMs: ttftMs,
					DurationMs: int(time.Since(start).Milliseconds()), Usage: usage,
					ErrorSummary: "client disconnected mid-stream", Aborted: true,
				}
			}
			_ = guard.writeAndFlush([]byte("event: error\ndata: {\"error\":{\"message\":\"upstream stream interrupted\"}}\n\n"))
			return ForwardResult{
				Channel: ch, StatusCode: http.StatusBadGateway, Retried: retried, TTFTMs: ttftMs,
				DurationMs: int(time.Since(start).Milliseconds()), Usage: usage,
				ErrorSummary: "upstream stream interrupted mid-flight", Aborted: true,
			}
		}
	}

	return ForwardResult{
		Channel: ch, StatusCode: http.StatusOK, Retried: retried, TTFTMs: ttftMs,
		DurationMs: int(time.Since(start).Milliseconds()), Usage: usage,
	}
}

func hasVersionSuffix(base string) bool {
	lb := strings.ToLower(base)
	for _, sfx := range []string{"/v1", "/v2", "/v3", "/v4", "/v1beta", "/v1beta1", "/openai", "/openapi"} {
		if strings.HasSuffix(lb, sfx) {
			return true
		}
	}
	return false
}

func buildUpstreamURL(ch domain.Channel, model string, stream bool) string {
	base := strings.TrimRight(strings.TrimSpace(ch.BaseURL), "/")
	if strings.HasSuffix(base, "#") {
		return strings.TrimSuffix(base, "#")
	}
	lb := strings.ToLower(base)
	switch ch.Protocol {
	case domain.ProtocolAnthropic:
		if strings.HasSuffix(lb, "/messages") {
			return base
		}
		if hasVersionSuffix(base) {
			return base + "/messages"
		}
		return base + "/v1/messages"
	case domain.ProtocolOpenAIResponses:
		if strings.HasSuffix(lb, "/responses") {
			return base
		}
		if hasVersionSuffix(base) {
			return base + "/responses"
		}
		return base + "/v1/responses"
	case domain.ProtocolGemini:
		action := "generateContent"
		if stream {
			action = "streamGenerateContent?alt=sse"
		}
		if strings.HasSuffix(lb, "/v1beta") {
			return fmt.Sprintf("%s/models/%s:%s", base, model, action)
		}
		return fmt.Sprintf("%s/v1beta/models/%s:%s", base, model, action)
	default:
		if strings.HasSuffix(lb, "/chat/completions") {
			return base
		}
		prov := strings.ToLower(strings.TrimSpace(ch.Provider))
		if hasVersionSuffix(base) || prov == "perplexity" || prov == "github_models" || strings.Contains(lb, "models.inference.ai.azure.com") {
			return base + "/chat/completions"
		}
		return base + "/v1/chat/completions"
	}
}

func applyUpstreamAuth(req *http.Request, ch domain.Channel, apiKey string) {
	switch ch.Protocol {
	case domain.ProtocolAnthropic:
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	case domain.ProtocolGemini:
		req.Header.Set("x-goog-api-key", apiKey)
	default:
		req.Header.Set("Authorization", "Bearer "+apiKey)
		if strings.EqualFold(ch.Provider, "azure") || strings.Contains(strings.ToLower(ch.BaseURL), ".openai.azure.com") {
			req.Header.Set("api-key", apiKey)
		}
	}
}

func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests ||
		code == http.StatusInternalServerError ||
		code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable ||
		code == http.StatusGatewayTimeout
}

func markFailed(ctx context.Context, ch domain.Channel, detail string, record HealthRecorder) {
	if record == nil {
		return
	}
	cd := time.Now().UTC().Add(router.CooldownDuration(ch.FailStreak + 1))
	record(ctx, ch, false, detail, 0, &cd)
}

func sanitizeError(msg string) string {
	s := strings.ReplaceAll(msg, `"`, "'")
	if s == "" {
		return "upstream unavailable"
	}
	return s
}
