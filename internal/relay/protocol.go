package relay

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mixtusmax/norn-api/internal/billing"
	"github.com/mixtusmax/norn-api/internal/domain"
)

// CanonicalMessage is the RelayKit protocol-neutral message representation.
type CanonicalMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// CanonicalRequest normalizes all 4 supported client conventions into a single IR.
type CanonicalRequest struct {
	InboundProtocol domain.Protocol
	Model           string
	SystemPrompt    string
	Messages        []CanonicalMessage
	MaxTokens       int
	Temperature     *float64
	ReasoningEffort string
	Stream          bool
	RawBody         []byte
}

// CanonicalResponse represents a complete non-streaming response in RelayKit IR.
type CanonicalResponse struct {
	ID           string
	Model        string
	Content      string
	FinishReason string
	Usage        billing.Usage
}

// DecodeRequest parses an inbound payload according to proto into CanonicalRequest.
func DecodeRequest(proto domain.Protocol, modelFromPath string, body []byte) (CanonicalRequest, error) {
	req := CanonicalRequest{InboundProtocol: proto, RawBody: body}
	switch proto {
	case domain.ProtocolOpenAIChat:
		var raw struct {
			Model       string             `json:"model"`
			Messages    []CanonicalMessage `json:"messages"`
			MaxTokens   int                `json:"max_tokens"`
			Temperature *float64           `json:"temperature"`
			Stream      bool               `json:"stream"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return req, fmt.Errorf("invalid openai chat json: %w", err)
		}
		req.Model = strings.TrimSpace(raw.Model)
		req.MaxTokens = raw.MaxTokens
		req.Temperature = raw.Temperature
		req.Stream = raw.Stream
		for _, m := range raw.Messages {
			if m.Role == "system" {
				req.SystemPrompt = m.Content
			} else {
				req.Messages = append(req.Messages, m)
			}
		}

	case domain.ProtocolOpenAIResponses:
		var raw struct {
			Model        string          `json:"model"`
			Instructions string          `json:"instructions"`
			Input        json.RawMessage `json:"input"`
			MaxOutput    int             `json:"max_output_tokens"`
			Temperature  *float64        `json:"temperature"`
			Stream       bool            `json:"stream"`
			Reasoning    *struct {
				Effort string `json:"effort"`
			} `json:"reasoning"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return req, fmt.Errorf("invalid openai responses json: %w", err)
		}
		req.Model = strings.TrimSpace(raw.Model)
		req.SystemPrompt = raw.Instructions
		req.MaxTokens = raw.MaxOutput
		req.Temperature = raw.Temperature
		req.Stream = raw.Stream
		if raw.Reasoning != nil {
			req.ReasoningEffort = raw.Reasoning.Effort
		}
		var str string
		if err := json.Unmarshal(raw.Input, &str); err == nil && str != "" {
			req.Messages = []CanonicalMessage{{Role: "user", Content: str}}
		} else {
			var msgs []CanonicalMessage
			if err := json.Unmarshal(raw.Input, &msgs); err == nil {
				req.Messages = msgs
			}
		}

	case domain.ProtocolAnthropic:
		var raw struct {
			Model       string             `json:"model"`
			System      string             `json:"system"`
			Messages    []CanonicalMessage `json:"messages"`
			MaxTokens   int                `json:"max_tokens"`
			Temperature *float64           `json:"temperature"`
			Stream      bool               `json:"stream"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return req, fmt.Errorf("invalid anthropic messages json: %w", err)
		}
		req.Model = strings.TrimSpace(raw.Model)
		req.SystemPrompt = raw.System
		req.Messages = raw.Messages
		req.MaxTokens = raw.MaxTokens
		req.Temperature = raw.Temperature
		req.Stream = raw.Stream

	case domain.ProtocolGemini:
		var raw struct {
			SystemInstruction *struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"systemInstruction"`
			Contents []struct {
				Role  string `json:"role"`
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"contents"`
			GenerationConfig *struct {
				MaxOutputTokens int      `json:"maxOutputTokens"`
				Temperature     *float64 `json:"temperature"`
			} `json:"generationConfig"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return req, fmt.Errorf("invalid gemini json: %w", err)
		}
		req.Model = strings.TrimSpace(modelFromPath)
		if raw.SystemInstruction != nil && len(raw.SystemInstruction.Parts) > 0 {
			req.SystemPrompt = raw.SystemInstruction.Parts[0].Text
		}
		for _, c := range raw.Contents {
			role := c.Role
			if role == "" || role == "model" {
				if role == "model" {
					role = "assistant"
				} else {
					role = "user"
				}
			}
			var sb strings.Builder
			for _, p := range c.Parts {
				sb.WriteString(p.Text)
			}
			req.Messages = append(req.Messages, CanonicalMessage{Role: role, Content: sb.String()})
		}
		if raw.GenerationConfig != nil {
			req.MaxTokens = raw.GenerationConfig.MaxOutputTokens
			req.Temperature = raw.GenerationConfig.Temperature
		}
	default:
		return req, fmt.Errorf("unsupported inbound protocol %q", proto)
	}
	return req, nil
}

// EncodeUpstreamRequest serializes CanonicalRequest into the upstream channel's expected JSON body.
func EncodeUpstreamRequest(target domain.Protocol, req CanonicalRequest) ([]byte, error) {
	// Same-protocol fast path preserves exact upstream extensions (tools, reasoning, cache_control, etc.)
	if target == req.InboundProtocol && len(req.RawBody) > 0 {
		return req.RawBody, nil
	}
	switch target {
	case domain.ProtocolAnthropic:
		maxTok := req.MaxTokens
		if maxTok <= 0 {
			maxTok = 1024
		}
		payload := map[string]any{
			"model":      req.Model,
			"max_tokens": maxTok,
			"messages":   req.Messages,
			"stream":     req.Stream,
		}
		if req.SystemPrompt != "" {
			payload["system"] = req.SystemPrompt
		}
		if req.Temperature != nil {
			payload["temperature"] = *req.Temperature
		}
		return json.Marshal(payload)

	case domain.ProtocolOpenAIResponses:
		payload := map[string]any{
			"model":  req.Model,
			"input":  req.Messages,
			"stream": req.Stream,
		}
		if req.SystemPrompt != "" {
			payload["instructions"] = req.SystemPrompt
		}
		if req.MaxTokens > 0 {
			payload["max_output_tokens"] = req.MaxTokens
		}
		if req.Temperature != nil {
			payload["temperature"] = *req.Temperature
		}
		return json.Marshal(payload)

	case domain.ProtocolGemini:
		contents := make([]map[string]any, 0, len(req.Messages))
		for _, m := range req.Messages {
			role := "user"
			if m.Role == "assistant" {
				role = "model"
			}
			contents = append(contents, map[string]any{
				"role":  role,
				"parts": []map[string]any{{"text": m.Content}},
			})
		}
		payload := map[string]any{"contents": contents}
		if req.SystemPrompt != "" {
			payload["systemInstruction"] = map[string]any{"parts": []map[string]any{{"text": req.SystemPrompt}}}
		}
		return json.Marshal(payload)

	default: // OpenAI Chat
		msgs := make([]CanonicalMessage, 0, len(req.Messages)+1)
		if req.SystemPrompt != "" {
			msgs = append(msgs, CanonicalMessage{Role: "system", Content: req.SystemPrompt})
		}
		msgs = append(msgs, req.Messages...)
		payload := map[string]any{
			"model":    req.Model,
			"messages": msgs,
			"stream":   req.Stream,
		}
		if req.MaxTokens > 0 {
			payload["max_tokens"] = req.MaxTokens
		}
		if req.Temperature != nil {
			payload["temperature"] = *req.Temperature
		}
		return json.Marshal(payload)
	}
}

// DecodeUpstreamResponse parses a non-streaming upstream response into CanonicalResponse + granular usage.
func DecodeUpstreamResponse(proto domain.Protocol, body []byte) (CanonicalResponse, error) {
	var out CanonicalResponse
	switch proto {
	case domain.ProtocolAnthropic:
		var raw struct {
			ID         string `json:"id"`
			Model      string `json:"model"`
			StopReason string `json:"stop_reason"`
			Content    []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
			Usage struct {
				InputTokens              int `json:"input_tokens"`
				CacheReadInputTokens     int `json:"cache_read_input_tokens"`
				CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
				OutputTokens             int `json:"output_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return out, err
		}
		out.ID = raw.ID
		out.Model = raw.Model
		out.FinishReason = "stop"
		for _, c := range raw.Content {
			if c.Type == "text" {
				out.Content += c.Text
			}
		}
		// Anthropic input_tokens is uncached; total prompt = uncached + cache_read + cache_write
		out.Usage = billing.Usage{
			InputTokens:      raw.Usage.InputTokens + raw.Usage.CacheReadInputTokens + raw.Usage.CacheCreationInputTokens,
			CacheReadTokens:  raw.Usage.CacheReadInputTokens,
			CacheWriteTokens: raw.Usage.CacheCreationInputTokens,
			OutputTokens:     raw.Usage.OutputTokens,
		}

	case domain.ProtocolOpenAIResponses:
		var raw struct {
			ID     string `json:"id"`
			Model  string `json:"model"`
			Output []struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"output"`
			Usage struct {
				InputTokens         int `json:"input_tokens"`
				OutputTokens        int `json:"output_tokens"`
				InputTokensDetails  struct {
					CachedTokens int `json:"cached_tokens"`
				} `json:"input_tokens_details"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return out, err
		}
		out.ID = raw.ID
		out.Model = raw.Model
		out.FinishReason = "stop"
		for _, o := range raw.Output {
			for _, c := range o.Content {
				out.Content += c.Text
			}
		}
		out.Usage = billing.Usage{
			InputTokens:     raw.Usage.InputTokens,
			CacheReadTokens: raw.Usage.InputTokensDetails.CachedTokens,
			OutputTokens:    raw.Usage.OutputTokens,
		}

	case domain.ProtocolGemini:
		var raw struct {
			ModelVersion string `json:"modelVersion"`
			Candidates   []struct {
				Content struct {
					Parts []struct {
						Text string `json:"text"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
			UsageMetadata struct {
				PromptTokenCount        int `json:"promptTokenCount"`
				CachedContentTokenCount int `json:"cachedContentTokenCount"`
				CandidatesTokenCount    int `json:"candidatesTokenCount"`
			} `json:"usageMetadata"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return out, err
		}
		out.Model = raw.ModelVersion
		out.FinishReason = "stop"
		if len(raw.Candidates) > 0 {
			for _, p := range raw.Candidates[0].Content.Parts {
				out.Content += p.Text
			}
		}
		out.Usage = billing.Usage{
			InputTokens:     raw.UsageMetadata.PromptTokenCount,
			CacheReadTokens: raw.UsageMetadata.CachedContentTokenCount,
			OutputTokens:    raw.UsageMetadata.CandidatesTokenCount,
		}

	default: // OpenAI Chat
		var raw struct {
			ID      string `json:"id"`
			Model   string `json:"model"`
			Choices []struct {
				FinishReason string `json:"finish_reason"`
				Message      struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
			Usage struct {
				PromptTokens        int `json:"prompt_tokens"`
				CompletionTokens    int `json:"completion_tokens"`
				PromptTokensDetails struct {
					CachedTokens int `json:"cached_tokens"`
				} `json:"prompt_tokens_details"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return out, err
		}
		out.ID = raw.ID
		out.Model = raw.Model
		out.FinishReason = "stop"
		if len(raw.Choices) > 0 {
			out.Content = raw.Choices[0].Message.Content
			if raw.Choices[0].FinishReason != "" {
				out.FinishReason = raw.Choices[0].FinishReason
			}
		}
		out.Usage = billing.Usage{
			InputTokens:     raw.Usage.PromptTokens,
			CacheReadTokens: raw.Usage.PromptTokensDetails.CachedTokens,
			OutputTokens:    raw.Usage.CompletionTokens,
		}
	}
	return out, nil
}

// EncodeClientResponse serializes CanonicalResponse into the client's requested wire protocol.
func EncodeClientResponse(proto domain.Protocol, res CanonicalResponse) ([]byte, error) {
	switch proto {
	case domain.ProtocolAnthropic:
		uncached := res.Usage.InputTokens - res.Usage.CacheReadTokens - res.Usage.CacheWriteTokens
		if uncached < 0 {
			uncached = 0
		}
		return json.Marshal(map[string]any{
			"id":          res.ID,
			"type":        "message",
			"role":        "assistant",
			"model":       res.Model,
			"stop_reason": "end_turn",
			"content":     []map[string]any{{"type": "text", "text": res.Content}},
			"usage": map[string]any{
				"input_tokens":                uncached,
				"cache_read_input_tokens":     res.Usage.CacheReadTokens,
				"cache_creation_input_tokens": res.Usage.CacheWriteTokens,
				"output_tokens":               res.Usage.OutputTokens,
			},
		})
	case domain.ProtocolOpenAIResponses:
		return json.Marshal(map[string]any{
			"id":     res.ID,
			"object": "response",
			"status": "completed",
			"model":  res.Model,
			"output": []map[string]any{{
				"type": "message",
				"role": "assistant",
				"content": []map[string]any{{
					"type": "output_text",
					"text": res.Content,
				}},
			}},
			"usage": map[string]any{
				"input_tokens":  res.Usage.InputTokens,
				"output_tokens": res.Usage.OutputTokens,
				"input_tokens_details": map[string]any{
					"cached_tokens": res.Usage.CacheReadTokens,
				},
			},
		})
	case domain.ProtocolGemini:
		return json.Marshal(map[string]any{
			"modelVersion": res.Model,
			"candidates": []map[string]any{{
				"finishReason": "STOP",
				"content": map[string]any{
					"role":  "model",
					"parts": []map[string]any{{"text": res.Content}},
				},
			}},
			"usageMetadata": map[string]any{
				"promptTokenCount":        res.Usage.InputTokens,
				"cachedContentTokenCount": res.Usage.CacheReadTokens,
				"candidatesTokenCount":    res.Usage.OutputTokens,
				"totalTokenCount":         res.Usage.InputTokens + res.Usage.OutputTokens,
			},
		})
	default:
		return json.Marshal(map[string]any{
			"id":     res.ID,
			"object": "chat.completion",
			"model":  res.Model,
			"choices": []map[string]any{{
				"index":         0,
				"finish_reason": res.FinishReason,
				"message":       map[string]any{"role": "assistant", "content": res.Content},
			}},
			"usage": map[string]any{
				"prompt_tokens":     res.Usage.InputTokens,
				"completion_tokens": res.Usage.OutputTokens,
				"total_tokens":      res.Usage.InputTokens + res.Usage.OutputTokens,
				"prompt_tokens_details": map[string]any{
					"cached_tokens": res.Usage.CacheReadTokens,
				},
			},
		})
	}
}

// ExtractSSEUsage opportunistically extracts token usage from a single SSE JSON data payload.
func ExtractSSEUsage(data []byte, acc *billing.Usage) {
	var raw map[string]any
	if json.Unmarshal(data, &raw) != nil {
		return
	}
	if u, ok := raw["usage"].(map[string]any); ok {
		if v := intField(u, "prompt_tokens"); v > 0 {
			acc.InputTokens = v
		}
		if v := intField(u, "completion_tokens"); v > 0 {
			acc.OutputTokens = v
		}
		if v := intField(u, "input_tokens"); v > 0 {
			acc.InputTokens = v + intField(u, "cache_read_input_tokens") + intField(u, "cache_creation_input_tokens")
		}
		if v := intField(u, "output_tokens"); v > 0 {
			acc.OutputTokens = v
		}
		if v := intField(u, "cache_read_input_tokens"); v > 0 {
			acc.CacheReadTokens = v
		}
		if v := intField(u, "cache_creation_input_tokens"); v > 0 {
			acc.CacheWriteTokens = v
		}
		if d, ok := u["prompt_tokens_details"].(map[string]any); ok {
			if v := intField(d, "cached_tokens"); v > 0 {
				acc.CacheReadTokens = v
			}
		}
	}
	if msg, ok := raw["message"].(map[string]any); ok {
		if u, ok := msg["usage"].(map[string]any); ok {
			if v := intField(u, "input_tokens"); v > 0 {
				acc.InputTokens = v + intField(u, "cache_read_input_tokens") + intField(u, "cache_creation_input_tokens")
			}
			if v := intField(u, "cache_read_input_tokens"); v > 0 {
				acc.CacheReadTokens = v
			}
			if v := intField(u, "cache_creation_input_tokens"); v > 0 {
				acc.CacheWriteTokens = v
			}
		}
	}
	if um, ok := raw["usageMetadata"].(map[string]any); ok {
		if v := intField(um, "promptTokenCount"); v > 0 {
			acc.InputTokens = v
		}
		if v := intField(um, "cachedContentTokenCount"); v > 0 {
			acc.CacheReadTokens = v
		}
		if v := intField(um, "candidatesTokenCount"); v > 0 {
			acc.OutputTokens = v
		}
	}
}

func intField(m map[string]any, key string) int {
	if v, ok := m[key].(float64); ok {
		return int(v)
	}
	return 0
}
