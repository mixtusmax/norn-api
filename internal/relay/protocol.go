package relay

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mixtusmax/norn-api/internal/billing"
	"github.com/mixtusmax/norn-api/internal/domain"
)

// DecodeRequest parses an inbound payload according to proto into CanonicalRequest,
// supporting multimodal content arrays, structured tool calling, reasoning/thinking, and cache breakpoints.
func DecodeRequest(proto domain.Protocol, modelFromPath string, body []byte) (CanonicalRequest, error) {
	req := CanonicalRequest{
		InboundProtocol: proto,
		RawBody:         body,
		Pipeline:        PipelineOptions{PreserveCacheBreakpoints: true},
	}
	switch proto {
	case domain.ProtocolOpenAIChat:
		if err := decodeOpenAIChatRequest(&req, body); err != nil {
			return req, err
		}
	case domain.ProtocolOpenAIResponses:
		if err := decodeOpenAIResponsesRequest(&req, body); err != nil {
			return req, err
		}
	case domain.ProtocolAnthropic:
		if err := decodeAnthropicRequest(&req, body); err != nil {
			return req, err
		}
	case domain.ProtocolGemini:
		if err := decodeGeminiRequest(&req, modelFromPath, body); err != nil {
			return req, err
		}
	default:
		return req, fmt.Errorf("unsupported inbound protocol %q", proto)
	}
	req.OriginalModel = req.Model
	return req, nil
}

func decodeOpenAIChatRequest(req *CanonicalRequest, body []byte) error {
	var raw struct {
		Model           string `json:"model"`
		MaxTokens       int    `json:"max_tokens"`
		MaxCompTokens   int    `json:"max_completion_tokens"`
		Temperature     *float64 `json:"temperature"`
		Stream          bool   `json:"stream"`
		ReasoningEffort string `json:"reasoning_effort"`
		Reasoning       *struct {
			Effort string `json:"effort"`
		} `json:"reasoning"`
		Messages []struct {
			Role       string          `json:"role"`
			Content    json.RawMessage `json:"content"`
			ToolCallID string          `json:"tool_call_id"`
			Name       string          `json:"name"`
			ToolCalls  []struct {
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"messages"`
		Tools []struct {
			Type     string `json:"type"`
			Function struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				Parameters  json.RawMessage `json:"parameters"`
				Strict      bool            `json:"strict"`
			} `json:"function"`
		} `json:"tools"`
		ToolChoice json.RawMessage `json:"tool_choice"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return fmt.Errorf("invalid openai chat json: %w", err)
	}
	req.Model = strings.TrimSpace(raw.Model)
	req.MaxTokens = raw.MaxTokens
	if req.MaxTokens == 0 && raw.MaxCompTokens > 0 {
		req.MaxTokens = raw.MaxCompTokens
	}
	req.Temperature = raw.Temperature
	req.Stream = raw.Stream
	req.ReasoningEffort = strings.TrimSpace(raw.ReasoningEffort)
	if req.ReasoningEffort == "" && raw.Reasoning != nil {
		req.ReasoningEffort = strings.TrimSpace(raw.Reasoning.Effort)
	}

	for _, t := range raw.Tools {
		req.Tools = append(req.Tools, CanonicalTool{
			Name:        strings.TrimSpace(t.Function.Name),
			Description: t.Function.Description,
			Parameters:  t.Function.Parameters,
			Strict:      t.Function.Strict,
		})
	}
	req.ToolChoice = decodeOpenAIToolChoice(raw.ToolChoice)

	for _, m := range raw.Messages {
		parts, plain, err := decodeOpenAIContent(m.Content)
		if err != nil {
			return err
		}
		if m.Role == "system" || m.Role == "developer" {
			if req.SystemPrompt != "" && plain != "" {
				req.SystemPrompt += "\n" + plain
			} else if plain != "" {
				req.SystemPrompt = plain
			}
			req.SystemBlocks = append(req.SystemBlocks, parts...)
			continue
		}
		if m.Role == "tool" {
			req.Messages = append(req.Messages, CanonicalMessage{
				Role:       "tool",
				Content:    plain,
				ToolCallID: m.ToolCallID,
				ToolName:   m.Name,
				Parts: []ContentPart{{
					Type:       "tool_result",
					ToolCallID: m.ToolCallID,
					ToolName:   m.Name,
					Text:       plain,
				}},
			})
			continue
		}
		for _, tc := range m.ToolCalls {
			parts = append(parts, ContentPart{
				Type:          "tool_use",
				ToolCallID:    tc.ID,
				ToolName:      tc.Function.Name,
				ToolArguments: tc.Function.Arguments,
			})
		}
		req.Messages = append(req.Messages, CanonicalMessage{
			Role:    m.Role,
			Content: plain,
			Parts:   parts,
		})
	}
	return nil
}

func decodeOpenAIContent(raw json.RawMessage) ([]ContentPart, string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, "", nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if s == "" {
			return nil, "", nil
		}
		return []ContentPart{{Type: "text", Text: s}}, s, nil
	}
	var arr []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		ImageURL *struct {
			URL string `json:"url"`
		} `json:"image_url"`
		CacheControl *CacheControl `json:"cache_control"`
	}
	if err := json.Unmarshal(raw, &arr); err != nil {
		return nil, "", fmt.Errorf("invalid message content format: %w", err)
	}
	var parts []ContentPart
	var sb strings.Builder
	for _, item := range arr {
		switch item.Type {
		case "text", "input_text", "output_text":
			parts = append(parts, ContentPart{Type: "text", Text: item.Text, CacheControl: item.CacheControl})
			sb.WriteString(item.Text)
		case "image_url", "input_image":
			u := ""
			if item.ImageURL != nil {
				u = item.ImageURL.URL
			}
			part, err := buildImagePart(u, item.CacheControl)
			if err != nil {
				return nil, "", err
			}
			parts = append(parts, part)
		}
	}
	return parts, sb.String(), nil
}

func buildImagePart(rawURL string, cc *CacheControl) (ContentPart, error) {
	mime, b64, isData, err := ParseDataURIImage(rawURL)
	if err != nil {
		return ContentPart{}, err
	}
	if isData {
		return ContentPart{Type: "image_base64", MimeType: mime, Base64Data: b64, CacheControl: cc}, nil
	}
	if err := ValidateImageURL(rawURL); err != nil {
		return ContentPart{}, err
	}
	return ContentPart{Type: "image_url", ImageURL: strings.TrimSpace(rawURL), CacheControl: cc}, nil
}

func decodeOpenAIToolChoice(raw json.RawMessage) CanonicalToolChoice {
	if len(raw) == 0 || string(raw) == "null" {
		return CanonicalToolChoice{}
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return CanonicalToolChoice{Mode: strings.ToLower(strings.TrimSpace(s))}
	}
	var obj struct {
		Type     string `json:"type"`
		Name     string `json:"name"`
		Function *struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		name := obj.Name
		if name == "" && obj.Function != nil {
			name = obj.Function.Name
		}
		if name != "" {
			return CanonicalToolChoice{Mode: "tool", ToolName: name}
		}
	}
	return CanonicalToolChoice{}
}

func decodeOpenAIResponsesRequest(req *CanonicalRequest, body []byte) error {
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
		Tools []struct {
			Type        string          `json:"type"`
			Name        string          `json:"name"`
			Description string          `json:"description"`
			Parameters  json.RawMessage `json:"parameters"`
			Strict      bool            `json:"strict"`
			Function    *struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				Parameters  json.RawMessage `json:"parameters"`
				Strict      bool            `json:"strict"`
			} `json:"function"`
		} `json:"tools"`
		ToolChoice json.RawMessage `json:"tool_choice"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return fmt.Errorf("invalid openai responses json: %w", err)
	}
	req.Model = strings.TrimSpace(raw.Model)
	req.SystemPrompt = raw.Instructions
	if raw.Instructions != "" {
		req.SystemBlocks = []ContentPart{{Type: "text", Text: raw.Instructions}}
	}
	req.MaxTokens = raw.MaxOutput
	req.Temperature = raw.Temperature
	req.Stream = raw.Stream
	if raw.Reasoning != nil {
		req.ReasoningEffort = strings.TrimSpace(raw.Reasoning.Effort)
	}
	for _, t := range raw.Tools {
		if t.Function != nil {
			req.Tools = append(req.Tools, CanonicalTool{
				Name: strings.TrimSpace(t.Function.Name), Description: t.Function.Description,
				Parameters: t.Function.Parameters, Strict: t.Function.Strict,
			})
		} else {
			req.Tools = append(req.Tools, CanonicalTool{
				Name: strings.TrimSpace(t.Name), Description: t.Description,
				Parameters: t.Parameters, Strict: t.Strict,
			})
		}
	}
	req.ToolChoice = decodeOpenAIToolChoice(raw.ToolChoice)

	var str string
	if err := json.Unmarshal(raw.Input, &str); err == nil && str != "" {
		req.Messages = []CanonicalMessage{{Role: "user", Content: str, Parts: []ContentPart{{Type: "text", Text: str}}}}
		return nil
	}
	var items []struct {
		Type      string          `json:"type"`
		Role      string          `json:"role"`
		Content   json.RawMessage `json:"content"`
		CallID    string          `json:"call_id"`
		Name      string          `json:"name"`
		Arguments string          `json:"arguments"`
		Output    string          `json:"output"`
	}
	if err := json.Unmarshal(raw.Input, &items); err == nil {
		for _, it := range items {
			switch it.Type {
			case "function_call":
				req.Messages = append(req.Messages, CanonicalMessage{
					Role: "assistant",
					Parts: []ContentPart{{
						Type: "tool_use", ToolCallID: it.CallID, ToolName: it.Name, ToolArguments: it.Arguments,
					}},
				})
			case "function_call_output":
				req.Messages = append(req.Messages, CanonicalMessage{
					Role: "tool", Content: it.Output, ToolCallID: it.CallID, ToolName: it.Name,
					Parts: []ContentPart{{
						Type: "tool_result", ToolCallID: it.CallID, ToolName: it.Name, Text: it.Output,
					}},
				})
			default:
				parts, plain, err := decodeOpenAIContent(it.Content)
				if err != nil {
					return err
				}
				role := it.Role
				if role == "" {
					role = "user"
				}
				req.Messages = append(req.Messages, CanonicalMessage{Role: role, Content: plain, Parts: parts})
			}
		}
	}
	return nil
}

func decodeAnthropicRequest(req *CanonicalRequest, body []byte) error {
	var raw struct {
		Model       string          `json:"model"`
		System      json.RawMessage `json:"system"`
		MaxTokens   int             `json:"max_tokens"`
		Temperature *float64        `json:"temperature"`
		Stream      bool            `json:"stream"`
		Thinking    *struct {
			Type         string `json:"type"`
			BudgetTokens int    `json:"budget_tokens"`
		} `json:"thinking"`
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Tools []struct {
			Name         string          `json:"name"`
			Description  string          `json:"description"`
			InputSchema  json.RawMessage `json:"input_schema"`
			CacheControl *CacheControl   `json:"cache_control"`
		} `json:"tools"`
		ToolChoice *struct {
			Type string `json:"type"`
			Name string `json:"name"`
		} `json:"tool_choice"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return fmt.Errorf("invalid anthropic messages json: %w", err)
	}
	req.Model = strings.TrimSpace(raw.Model)
	req.MaxTokens = raw.MaxTokens
	req.Temperature = raw.Temperature
	req.Stream = raw.Stream
	if raw.Thinking != nil && raw.Thinking.Type == "enabled" {
		req.ThinkingBudget = raw.Thinking.BudgetTokens
		if req.ThinkingBudget <= 0 {
			req.ThinkingBudget = 2048
		}
		req.ReasoningEffort = "medium"
	}

	// System may be string or array of text blocks with cache_control
	if len(raw.System) > 0 && string(raw.System) != "null" {
		var sysStr string
		if err := json.Unmarshal(raw.System, &sysStr); err == nil {
			req.SystemPrompt = sysStr
			if sysStr != "" {
				req.SystemBlocks = []ContentPart{{Type: "text", Text: sysStr}}
			}
		} else {
			var blocks []struct {
				Type         string        `json:"type"`
				Text         string        `json:"text"`
				CacheControl *CacheControl `json:"cache_control"`
			}
			if err := json.Unmarshal(raw.System, &blocks); err == nil {
				var sb strings.Builder
				for _, b := range blocks {
					req.SystemBlocks = append(req.SystemBlocks, ContentPart{
						Type: "text", Text: b.Text, CacheControl: b.CacheControl,
					})
					if sb.Len() > 0 {
						sb.WriteByte('\n')
					}
					sb.WriteString(b.Text)
				}
				req.SystemPrompt = sb.String()
			}
		}
	}

	for _, t := range raw.Tools {
		req.Tools = append(req.Tools, CanonicalTool{
			Name:         strings.TrimSpace(t.Name),
			Description:  t.Description,
			Parameters:   t.InputSchema,
			CacheControl: t.CacheControl,
		})
	}
	if raw.ToolChoice != nil {
		switch raw.ToolChoice.Type {
		case "auto":
			req.ToolChoice = CanonicalToolChoice{Mode: "auto"}
		case "any":
			req.ToolChoice = CanonicalToolChoice{Mode: "required"}
		case "none":
			req.ToolChoice = CanonicalToolChoice{Mode: "none"}
		case "tool":
			req.ToolChoice = CanonicalToolChoice{Mode: "tool", ToolName: raw.ToolChoice.Name}
		}
	}

	for _, m := range raw.Messages {
		parts, plain, err := decodeAnthropicContent(m.Content)
		if err != nil {
			return err
		}
		req.Messages = append(req.Messages, CanonicalMessage{
			Role:    m.Role,
			Content: plain,
			Parts:   parts,
		})
	}
	return nil
}

func decodeAnthropicContent(raw json.RawMessage) ([]ContentPart, string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, "", nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if s == "" {
			return nil, "", nil
		}
		return []ContentPart{{Type: "text", Text: s}}, s, nil
	}
	var blocks []struct {
		Type         string          `json:"type"`
		Text         string          `json:"text"`
		Thinking     string          `json:"thinking"`
		Signature    string          `json:"signature"`
		ID           string          `json:"id"`
		Name         string          `json:"name"`
		Input        json.RawMessage `json:"input"`
		ToolUseID    string          `json:"tool_use_id"`
		Content      json.RawMessage `json:"content"`
		IsError      bool            `json:"is_error"`
		CacheControl *CacheControl   `json:"cache_control"`
		Source       *struct {
			Type      string `json:"type"`
			MediaType string `json:"media_type"`
			Data      string `json:"data"`
			URL       string `json:"url"`
		} `json:"source"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return nil, "", fmt.Errorf("invalid anthropic content blocks: %w", err)
	}
	var parts []ContentPart
	var sb strings.Builder
	for _, b := range blocks {
		switch b.Type {
		case "text":
			parts = append(parts, ContentPart{Type: "text", Text: b.Text, CacheControl: b.CacheControl})
			sb.WriteString(b.Text)
		case "thinking":
			parts = append(parts, ContentPart{Type: "thinking", Thinking: b.Thinking, Signature: b.Signature})
		case "image":
			if b.Source == nil {
				return nil, "", fmt.Errorf("anthropic image block missing source")
			}
			if b.Source.Type == "base64" {
				if err := ValidateBase64Image(b.Source.MediaType, b.Source.Data); err != nil {
					return nil, "", err
				}
				parts = append(parts, ContentPart{
					Type: "image_base64", MimeType: strings.ToLower(b.Source.MediaType),
					Base64Data: b.Source.Data, CacheControl: b.CacheControl,
				})
			} else if b.Source.Type == "url" {
				if err := ValidateImageURL(b.Source.URL); err != nil {
					return nil, "", err
				}
				parts = append(parts, ContentPart{
					Type: "image_url", ImageURL: b.Source.URL, CacheControl: b.CacheControl,
				})
			}
		case "tool_use":
			args := "{}"
			if len(b.Input) > 0 {
				args = string(b.Input)
			}
			parts = append(parts, ContentPart{
				Type: "tool_use", ToolCallID: b.ID, ToolName: b.Name, ToolArguments: args, CacheControl: b.CacheControl,
			})
		case "tool_result":
			var txt string
			if err := json.Unmarshal(b.Content, &txt); err != nil {
				var nested []struct {
					Text string `json:"text"`
				}
				if json.Unmarshal(b.Content, &nested) == nil {
					for _, n := range nested {
						txt += n.Text
					}
				} else if len(b.Content) > 0 {
					txt = string(b.Content)
				}
			}
			parts = append(parts, ContentPart{
				Type: "tool_result", ToolCallID: b.ToolUseID, Text: txt, ToolError: b.IsError, CacheControl: b.CacheControl,
			})
			sb.WriteString(txt)
		}
	}
	return parts, sb.String(), nil
}

func decodeGeminiRequest(req *CanonicalRequest, modelFromPath string, body []byte) error {
	var raw struct {
		SystemInstruction *struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"systemInstruction"`
		Contents []struct {
			Role  string `json:"role"`
			Parts []struct {
				Text       string `json:"text"`
				Thought    bool   `json:"thought"`
				InlineData *struct {
					MimeType string `json:"mimeType"`
					Data     string `json:"data"`
				} `json:"inlineData"`
				FileData *struct {
					MimeType string `json:"mimeType"`
					FileURI  string `json:"fileUri"`
				} `json:"fileData"`
				FunctionCall *struct {
					ID   string          `json:"id"`
					Name string          `json:"name"`
					Args json.RawMessage `json:"args"`
				} `json:"functionCall"`
				FunctionResponse *struct {
					ID       string          `json:"id"`
					Name     string          `json:"name"`
					Response json.RawMessage `json:"response"`
				} `json:"functionResponse"`
			} `json:"parts"`
		} `json:"contents"`
		Tools []struct {
			FunctionDeclarations []struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				Parameters  json.RawMessage `json:"parameters"`
			} `json:"functionDeclarations"`
		} `json:"tools"`
		GenerationConfig *struct {
			MaxOutputTokens int      `json:"maxOutputTokens"`
			Temperature     *float64 `json:"temperature"`
			ThinkingConfig  *struct {
				ThinkingBudget int `json:"thinkingBudget"`
			} `json:"thinkingConfig"`
		} `json:"generationConfig"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return fmt.Errorf("invalid gemini json: %w", err)
	}
	req.Model = strings.TrimSpace(modelFromPath)
	if raw.SystemInstruction != nil {
		var sb strings.Builder
		for _, p := range raw.SystemInstruction.Parts {
			req.SystemBlocks = append(req.SystemBlocks, ContentPart{Type: "text", Text: p.Text})
			sb.WriteString(p.Text)
		}
		req.SystemPrompt = sb.String()
	}
	for _, tg := range raw.Tools {
		for _, fd := range tg.FunctionDeclarations {
			req.Tools = append(req.Tools, CanonicalTool{
				Name: strings.TrimSpace(fd.Name), Description: fd.Description, Parameters: fd.Parameters,
			})
		}
	}
	for ci, c := range raw.Contents {
		role := c.Role
		if role == "model" {
			role = "assistant"
		} else if role == "" {
			role = "user"
		}
		var parts []ContentPart
		var sb strings.Builder
		for pi, p := range c.Parts {
			switch {
			case p.FunctionCall != nil:
				cid := p.FunctionCall.ID
				if cid == "" {
					cid = fmt.Sprintf("call_gem_%d_%d", ci, pi)
				}
				args := "{}"
				if len(p.FunctionCall.Args) > 0 {
					args = string(p.FunctionCall.Args)
				}
				parts = append(parts, ContentPart{
					Type: "tool_use", ToolCallID: cid, ToolName: p.FunctionCall.Name, ToolArguments: args,
				})
			case p.FunctionResponse != nil:
				cid := p.FunctionResponse.ID
				if cid == "" {
					cid = p.FunctionResponse.Name
				}
				parts = append(parts, ContentPart{
					Type: "tool_result", ToolCallID: cid, ToolName: p.FunctionResponse.Name, Text: string(p.FunctionResponse.Response),
				})
			case p.InlineData != nil:
				if err := ValidateBase64Image(p.InlineData.MimeType, p.InlineData.Data); err != nil {
					return err
				}
				parts = append(parts, ContentPart{
					Type: "image_base64", MimeType: strings.ToLower(p.InlineData.MimeType), Base64Data: p.InlineData.Data,
				})
			case p.FileData != nil:
				if err := ValidateImageURL(p.FileData.FileURI); err != nil {
					return err
				}
				parts = append(parts, ContentPart{Type: "image_url", ImageURL: p.FileData.FileURI, MimeType: p.FileData.MimeType})
			case p.Thought:
				parts = append(parts, ContentPart{Type: "thinking", Thinking: p.Text})
			case p.Text != "":
				parts = append(parts, ContentPart{Type: "text", Text: p.Text})
				sb.WriteString(p.Text)
			}
		}
		req.Messages = append(req.Messages, CanonicalMessage{Role: role, Content: sb.String(), Parts: parts})
	}
	if raw.GenerationConfig != nil {
		req.MaxTokens = raw.GenerationConfig.MaxOutputTokens
		req.Temperature = raw.GenerationConfig.Temperature
		if raw.GenerationConfig.ThinkingConfig != nil && raw.GenerationConfig.ThinkingConfig.ThinkingBudget > 0 {
			req.ThinkingBudget = raw.GenerationConfig.ThinkingConfig.ThinkingBudget
			req.ReasoningEffort = "medium"
		}
	}
	return nil
}

// EncodeUpstreamRequest serializes CanonicalRequest into the upstream channel's wire format.
// When target matches InboundProtocol and RawBody exists, uses zero-loss same-protocol fast path
// with surgical top-level "model" patching whenever Model Alias Rewrite changed the model ID.
func EncodeUpstreamRequest(target domain.Protocol, req CanonicalRequest) ([]byte, error) {
	if target == req.InboundProtocol && len(req.RawBody) > 0 {
		if target != domain.ProtocolGemini && req.OriginalModel != "" && req.Model != req.OriginalModel {
			if patched, err := PatchModelJSON(req.RawBody, req.Model); err == nil {
				return patched, nil
			}
		}
		return req.RawBody, nil
	}

	switch target {
	case domain.ProtocolAnthropic:
		return encodeAnthropicUpstream(req)
	case domain.ProtocolOpenAIResponses:
		return encodeOpenAIResponsesUpstream(req)
	case domain.ProtocolGemini:
		return encodeGeminiUpstream(req)
	default:
		return encodeOpenAIChatUpstream(req)
	}
}

func encodeAnthropicUpstream(req CanonicalRequest) ([]byte, error) {
	maxTok := req.MaxTokens
	if maxTok <= 0 {
		maxTok = 1024
	}
	msgs := make([]map[string]any, 0, len(req.Messages))
	for _, m := range req.Messages {
		role := m.Role
		if role == "tool" {
			role = "user"
		}
		blocks := make([]map[string]any, 0)
		for _, p := range m.EffectiveParts() {
			switch p.Type {
			case "text":
				blk := map[string]any{"type": "text", "text": p.Text}
				if req.Pipeline.PreserveCacheBreakpoints && p.CacheControl != nil {
					blk["cache_control"] = p.CacheControl
				}
				blocks = append(blocks, blk)
			case "image_base64":
				blk := map[string]any{
					"type": "image",
					"source": map[string]any{
						"type": "base64", "media_type": p.MimeType, "data": p.Base64Data,
					},
				}
				if req.Pipeline.PreserveCacheBreakpoints && p.CacheControl != nil {
					blk["cache_control"] = p.CacheControl
				}
				blocks = append(blocks, blk)
			case "image_url":
				blk := map[string]any{
					"type":   "image",
					"source": map[string]any{"type": "url", "url": p.ImageURL},
				}
				if req.Pipeline.PreserveCacheBreakpoints && p.CacheControl != nil {
					blk["cache_control"] = p.CacheControl
				}
				blocks = append(blocks, blk)
			case "thinking":
				blk := map[string]any{"type": "thinking", "thinking": p.Thinking}
				if p.Signature != "" {
					blk["signature"] = p.Signature
				}
				blocks = append(blocks, blk)
			case "tool_use":
				var inputObj any = map[string]any{}
				if p.ToolArguments != "" {
					_ = json.Unmarshal([]byte(p.ToolArguments), &inputObj)
				}
				blocks = append(blocks, map[string]any{
					"type": "tool_use", "id": p.ToolCallID, "name": p.ToolName, "input": inputObj,
				})
			case "tool_result":
				blk := map[string]any{
					"type": "tool_result", "tool_use_id": p.ToolCallID, "content": p.Text,
				}
				if p.ToolError {
					blk["is_error"] = true
				}
				blocks = append(blocks, blk)
			}
		}
		if len(blocks) == 0 {
			continue
		}
		msgs = append(msgs, map[string]any{"role": role, "content": blocks})
	}

	payload := map[string]any{
		"model":      req.Model,
		"max_tokens": maxTok,
		"messages":   msgs,
		"stream":     req.Stream,
	}
	if sysBlocks := req.EffectiveSystemBlocks(); len(sysBlocks) > 0 {
		outSys := make([]map[string]any, 0, len(sysBlocks))
		for _, sb := range sysBlocks {
			blk := map[string]any{"type": "text", "text": sb.Text}
			if req.Pipeline.PreserveCacheBreakpoints && sb.CacheControl != nil {
				blk["cache_control"] = sb.CacheControl
			}
			outSys = append(outSys, blk)
		}
		payload["system"] = outSys
	}
	if req.Temperature != nil {
		payload["temperature"] = *req.Temperature
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			item := map[string]any{
				"name":         t.Name,
				"description":  t.Description,
				"input_schema": json.RawMessage(defaultEmptyObjectSchema(t.Parameters)),
			}
			if req.Pipeline.PreserveCacheBreakpoints && t.CacheControl != nil {
				item["cache_control"] = t.CacheControl
			}
			tools = append(tools, item)
		}
		payload["tools"] = tools
		if req.ToolChoice.Mode != "" {
			switch req.ToolChoice.Mode {
			case "auto":
				payload["tool_choice"] = map[string]any{"type": "auto"}
			case "required":
				payload["tool_choice"] = map[string]any{"type": "any"}
			case "none":
				payload["tool_choice"] = map[string]any{"type": "none"}
			case "tool":
				payload["tool_choice"] = map[string]any{"type": "tool", "name": req.ToolChoice.ToolName}
			}
		}
	}
	if req.ThinkingBudget > 0 || req.ReasoningEffort != "" {
		budget := req.ThinkingBudget
		if budget <= 0 {
			budget = 2048
		}
		payload["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
		if maxTok <= budget {
			payload["max_tokens"] = budget + 1024
		}
	}
	return json.Marshal(payload)
}

func encodeOpenAIChatUpstream(req CanonicalRequest) ([]byte, error) {
	msgs := make([]map[string]any, 0, len(req.Messages)+1)
	if sysBlocks := req.EffectiveSystemBlocks(); len(sysBlocks) > 0 {
		var sb strings.Builder
		for i, b := range sysBlocks {
			if i > 0 {
				sb.WriteByte('\n')
			}
			sb.WriteString(b.Text)
		}
		msgs = append(msgs, map[string]any{"role": "system", "content": sb.String()})
	}

	for _, m := range req.Messages {
		parts := m.EffectiveParts()
		// Emit Anthropic-style embedded tool_result blocks as OpenAI role:"tool" messages
		hasOnlyToolResults := len(parts) > 0
		for _, p := range parts {
			if p.Type != "tool_result" {
				hasOnlyToolResults = false
				break
			}
		}
		if hasOnlyToolResults {
			for _, p := range parts {
				tm := map[string]any{
					"role":         "tool",
					"tool_call_id": p.ToolCallID,
					"content":      p.Text,
				}
				if p.ToolName != "" {
					tm["name"] = p.ToolName
				}
				msgs = append(msgs, tm)
			}
			continue
		}

		contentParts := make([]map[string]any, 0)
		toolCalls := make([]map[string]any, 0)
		var textBuf strings.Builder
		hasNonText := false
		for _, p := range parts {
			switch p.Type {
			case "text":
				textBuf.WriteString(p.Text)
				contentParts = append(contentParts, map[string]any{"type": "text", "text": p.Text})
			case "image_url":
				hasNonText = true
				contentParts = append(contentParts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": p.ImageURL}})
			case "image_base64":
				hasNonText = true
				dataURI := fmt.Sprintf("data:%s;base64,%s", p.MimeType, p.Base64Data)
				contentParts = append(contentParts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": dataURI}})
			case "tool_use":
				toolCalls = append(toolCalls, map[string]any{
					"id":   p.ToolCallID,
					"type": "function",
					"function": map[string]any{
						"name":      p.ToolName,
						"arguments": p.ToolArguments,
					},
				})
			}
		}
		msg := map[string]any{"role": m.Role}
		if hasNonText {
			msg["content"] = contentParts
		} else if textBuf.Len() > 0 || len(toolCalls) == 0 {
			msg["content"] = textBuf.String()
		} else {
			msg["content"] = nil
		}
		if len(toolCalls) > 0 {
			msg["tool_calls"] = toolCalls
		}
		msgs = append(msgs, msg)
	}

	payload := map[string]any{
		"model":    req.Model,
		"messages": msgs,
		"stream":   req.Stream,
	}
	if req.Stream {
		payload["stream_options"] = map[string]any{"include_usage": true}
	}
	if req.MaxTokens > 0 {
		payload["max_tokens"] = req.MaxTokens
	}
	if req.Temperature != nil {
		payload["temperature"] = *req.Temperature
	}
	if req.ReasoningEffort != "" {
		payload["reasoning_effort"] = req.ReasoningEffort
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			fn := map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"parameters":  json.RawMessage(defaultEmptyObjectSchema(t.Parameters)),
			}
			if t.Strict {
				fn["strict"] = true
			}
			tools = append(tools, map[string]any{"type": "function", "function": fn})
		}
		payload["tools"] = tools
		if req.ToolChoice.Mode != "" {
			if req.ToolChoice.Mode == "tool" {
				payload["tool_choice"] = map[string]any{"type": "function", "function": map[string]any{"name": req.ToolChoice.ToolName}}
			} else {
				payload["tool_choice"] = req.ToolChoice.Mode
			}
		}
	}
	return json.Marshal(payload)
}

func encodeOpenAIResponsesUpstream(req CanonicalRequest) ([]byte, error) {
	input := make([]any, 0, len(req.Messages))
	for _, m := range req.Messages {
		for _, p := range m.EffectiveParts() {
			switch p.Type {
			case "tool_use":
				input = append(input, map[string]any{
					"type": "function_call", "call_id": p.ToolCallID, "name": p.ToolName, "arguments": p.ToolArguments,
				})
			case "tool_result":
				input = append(input, map[string]any{
					"type": "function_call_output", "call_id": p.ToolCallID, "output": p.Text,
				})
			case "image_url":
				input = append(input, map[string]any{
					"role":    m.Role,
					"content": []map[string]any{{"type": "input_image", "image_url": p.ImageURL}},
				})
			case "image_base64":
				dataURI := fmt.Sprintf("data:%s;base64,%s", p.MimeType, p.Base64Data)
				input = append(input, map[string]any{
					"role":    m.Role,
					"content": []map[string]any{{"type": "input_image", "image_url": dataURI}},
				})
			case "text":
				input = append(input, map[string]any{"role": m.Role, "content": p.Text})
			}
		}
	}
	payload := map[string]any{
		"model":  req.Model,
		"input":  input,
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
	if req.ReasoningEffort != "" {
		payload["reasoning"] = map[string]any{"effort": req.ReasoningEffort}
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			tools = append(tools, map[string]any{
				"type": "function", "name": t.Name, "description": t.Description,
				"parameters": json.RawMessage(defaultEmptyObjectSchema(t.Parameters)),
			})
		}
		payload["tools"] = tools
	}
	return json.Marshal(payload)
}

func encodeGeminiUpstream(req CanonicalRequest) ([]byte, error) {
	// Track tool_call_id -> tool_name for Gemini functionResponse attribution
	callNameByID := make(map[string]string)
	for _, m := range req.Messages {
		for _, p := range m.EffectiveParts() {
			if p.Type == "tool_use" && p.ToolCallID != "" {
				callNameByID[p.ToolCallID] = p.ToolName
			}
		}
	}

	contents := make([]map[string]any, 0, len(req.Messages))
	for _, m := range req.Messages {
		role := "user"
		if m.Role == "assistant" {
			role = "model"
		}
		parts := make([]map[string]any, 0)
		for _, p := range m.EffectiveParts() {
			switch p.Type {
			case "text":
				parts = append(parts, map[string]any{"text": p.Text})
			case "image_base64":
				parts = append(parts, map[string]any{
					"inlineData": map[string]any{"mimeType": p.MimeType, "data": p.Base64Data},
				})
			case "image_url":
				parts = append(parts, map[string]any{
					"fileData": map[string]any{"fileUri": p.ImageURL, "mimeType": "image/jpeg"},
				})
			case "tool_use":
				var argsObj any = map[string]any{}
				if p.ToolArguments != "" {
					_ = json.Unmarshal([]byte(p.ToolArguments), &argsObj)
				}
				parts = append(parts, map[string]any{
					"functionCall": map[string]any{"name": p.ToolName, "args": argsObj},
				})
			case "tool_result":
				name := p.ToolName
				if name == "" {
					name = callNameByID[p.ToolCallID]
				}
				if name == "" {
					name = "tool"
				}
				var respObj map[string]any
				if json.Unmarshal([]byte(p.Text), &respObj) != nil || respObj == nil {
					respObj = map[string]any{"result": p.Text}
				}
				parts = append(parts, map[string]any{
					"functionResponse": map[string]any{"name": name, "response": respObj},
				})
			}
		}
		if len(parts) > 0 {
			contents = append(contents, map[string]any{"role": role, "parts": parts})
		}
	}
	payload := map[string]any{"contents": contents}
	if req.SystemPrompt != "" {
		payload["systemInstruction"] = map[string]any{"parts": []map[string]any{{"text": req.SystemPrompt}}}
	}
	genCfg := map[string]any{}
	if req.MaxTokens > 0 {
		genCfg["maxOutputTokens"] = req.MaxTokens
	}
	if req.Temperature != nil {
		genCfg["temperature"] = *req.Temperature
	}
	if req.ThinkingBudget > 0 {
		genCfg["thinkingConfig"] = map[string]any{"thinkingBudget": req.ThinkingBudget}
	}
	if len(genCfg) > 0 {
		payload["generationConfig"] = genCfg
	}
	if len(req.Tools) > 0 {
		decls := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			decls = append(decls, map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"parameters":  json.RawMessage(defaultEmptyObjectSchema(t.Parameters)),
			})
		}
		payload["tools"] = []map[string]any{{"functionDeclarations": decls}}
	}
	return json.Marshal(payload)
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
				Type      string          `json:"type"`
				Text      string          `json:"text"`
				Thinking  string          `json:"thinking"`
				Signature string          `json:"signature"`
				ID        string          `json:"id"`
				Name      string          `json:"name"`
				Input     json.RawMessage `json:"input"`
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
		out.FinishReason = mapAnthropicStopReason(raw.StopReason)
		for _, c := range raw.Content {
			switch c.Type {
			case "text":
				out.Content += c.Text
			case "thinking":
				out.Reasoning += c.Thinking
				if c.Signature != "" {
					out.Signature = c.Signature
				}
			case "tool_use":
				args := "{}"
				if len(c.Input) > 0 {
					args = string(c.Input)
				}
				out.ToolCalls = append(out.ToolCalls, ContentPart{
					Type: "tool_use", ToolCallID: c.ID, ToolName: c.Name, ToolArguments: args,
				})
			}
		}
		if len(out.ToolCalls) > 0 {
			out.FinishReason = "tool_calls"
		}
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
				Type      string `json:"type"`
				CallID    string `json:"call_id"`
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
				Summary   []struct {
					Text string `json:"text"`
				} `json:"summary"`
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"output"`
			Usage struct {
				InputTokens        int `json:"input_tokens"`
				OutputTokens       int `json:"output_tokens"`
				InputTokensDetails struct {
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
			switch o.Type {
			case "reasoning":
				for _, s := range o.Summary {
					out.Reasoning += s.Text
				}
			case "function_call":
				out.ToolCalls = append(out.ToolCalls, ContentPart{
					Type: "tool_use", ToolCallID: o.CallID, ToolName: o.Name, ToolArguments: o.Arguments,
				})
			default:
				for _, c := range o.Content {
					out.Content += c.Text
				}
			}
		}
		if len(out.ToolCalls) > 0 {
			out.FinishReason = "tool_calls"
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
				FinishReason string `json:"finishReason"`
				Content      struct {
					Parts []struct {
						Text         string `json:"text"`
						Thought      bool   `json:"thought"`
						FunctionCall *struct {
							ID   string          `json:"id"`
							Name string          `json:"name"`
							Args json.RawMessage `json:"args"`
						} `json:"functionCall"`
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
			for idx, p := range raw.Candidates[0].Content.Parts {
				if p.FunctionCall != nil {
					cid := p.FunctionCall.ID
					if cid == "" {
						cid = fmt.Sprintf("call_gem_%d", idx)
					}
					args := "{}"
					if len(p.FunctionCall.Args) > 0 {
						args = string(p.FunctionCall.Args)
					}
					out.ToolCalls = append(out.ToolCalls, ContentPart{
						Type: "tool_use", ToolCallID: cid, ToolName: p.FunctionCall.Name, ToolArguments: args,
					})
				} else if p.Thought {
					out.Reasoning += p.Text
				} else {
					out.Content += p.Text
				}
			}
		}
		if len(out.ToolCalls) > 0 {
			out.FinishReason = "tool_calls"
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
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
					ToolCalls        []struct {
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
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
			msg := raw.Choices[0].Message
			out.Content = msg.Content
			out.Reasoning = msg.ReasoningContent
			if out.Reasoning == "" {
				out.Reasoning = msg.Reasoning
			}
			for _, tc := range msg.ToolCalls {
				out.ToolCalls = append(out.ToolCalls, ContentPart{
					Type: "tool_use", ToolCallID: tc.ID, ToolName: tc.Function.Name, ToolArguments: tc.Function.Arguments,
				})
			}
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

// EncodeClientResponse serializes CanonicalResponse into the client's requested wire protocol,
// honoring PipelineOptions (such as StripReasoningLegacy for legacy OpenAI Chat clients).
func EncodeClientResponse(proto domain.Protocol, res CanonicalResponse, opts ...PipelineOptions) ([]byte, error) {
	var pipe PipelineOptions
	if len(opts) > 0 {
		pipe = opts[0]
	}
	switch proto {
	case domain.ProtocolAnthropic:
		uncached := res.Usage.InputTokens - res.Usage.CacheReadTokens - res.Usage.CacheWriteTokens
		if uncached < 0 {
			uncached = 0
		}
		blocks := make([]map[string]any, 0, 2+len(res.ToolCalls))
		if res.Reasoning != "" {
			tb := map[string]any{"type": "thinking", "thinking": res.Reasoning}
			if res.Signature != "" {
				tb["signature"] = res.Signature
			}
			blocks = append(blocks, tb)
		}
		if res.Content != "" || len(res.ToolCalls) == 0 {
			blocks = append(blocks, map[string]any{"type": "text", "text": res.Content})
		}
		for _, tc := range res.ToolCalls {
			var inp any = map[string]any{}
			if tc.ToolArguments != "" {
				_ = json.Unmarshal([]byte(tc.ToolArguments), &inp)
			}
			blocks = append(blocks, map[string]any{
				"type": "tool_use", "id": tc.ToolCallID, "name": tc.ToolName, "input": inp,
			})
		}
		stopReason := "end_turn"
		if len(res.ToolCalls) > 0 || res.FinishReason == "tool_calls" {
			stopReason = "tool_use"
		}
		return json.Marshal(map[string]any{
			"id":          res.ID,
			"type":        "message",
			"role":        "assistant",
			"model":       res.Model,
			"stop_reason": stopReason,
			"content":     blocks,
			"usage": map[string]any{
				"input_tokens":                uncached,
				"cache_read_input_tokens":     res.Usage.CacheReadTokens,
				"cache_creation_input_tokens": res.Usage.CacheWriteTokens,
				"output_tokens":               res.Usage.OutputTokens,
			},
		})

	case domain.ProtocolOpenAIResponses:
		output := make([]map[string]any, 0, 2+len(res.ToolCalls))
		if res.Reasoning != "" {
			output = append(output, map[string]any{
				"type":    "reasoning",
				"summary": []map[string]any{{"type": "summary_text", "text": res.Reasoning}},
			})
		}
		if res.Content != "" || len(res.ToolCalls) == 0 {
			output = append(output, map[string]any{
				"type": "message",
				"role": "assistant",
				"content": []map[string]any{{
					"type": "output_text",
					"text": res.Content,
				}},
			})
		}
		for _, tc := range res.ToolCalls {
			output = append(output, map[string]any{
				"type": "function_call", "call_id": tc.ToolCallID, "name": tc.ToolName, "arguments": tc.ToolArguments,
			})
		}
		return json.Marshal(map[string]any{
			"id":     res.ID,
			"object": "response",
			"status": "completed",
			"model":  res.Model,
			"output": output,
			"usage": map[string]any{
				"input_tokens":  res.Usage.InputTokens,
				"output_tokens": res.Usage.OutputTokens,
				"input_tokens_details": map[string]any{
					"cached_tokens": res.Usage.CacheReadTokens,
				},
			},
		})

	case domain.ProtocolGemini:
		parts := make([]map[string]any, 0, 2+len(res.ToolCalls))
		if res.Reasoning != "" {
			parts = append(parts, map[string]any{"thought": true, "text": res.Reasoning})
		}
		if res.Content != "" || len(res.ToolCalls) == 0 {
			parts = append(parts, map[string]any{"text": res.Content})
		}
		for _, tc := range res.ToolCalls {
			var argsObj any = map[string]any{}
			if tc.ToolArguments != "" {
				_ = json.Unmarshal([]byte(tc.ToolArguments), &argsObj)
			}
			parts = append(parts, map[string]any{
				"functionCall": map[string]any{"id": tc.ToolCallID, "name": tc.ToolName, "args": argsObj},
			})
		}
		return json.Marshal(map[string]any{
			"modelVersion": res.Model,
			"candidates": []map[string]any{{
				"finishReason": "STOP",
				"content": map[string]any{
					"role":  "model",
					"parts": parts,
				},
			}},
			"usageMetadata": map[string]any{
				"promptTokenCount":        res.Usage.InputTokens,
				"cachedContentTokenCount": res.Usage.CacheReadTokens,
				"candidatesTokenCount":    res.Usage.OutputTokens,
				"totalTokenCount":         res.Usage.InputTokens + res.Usage.OutputTokens,
			},
		})

	default: // OpenAI Chat
		msg := map[string]any{"role": "assistant", "content": res.Content}
		if res.Reasoning != "" && !pipe.StripReasoningLegacy {
			msg["reasoning_content"] = res.Reasoning
		}
		finishReason := res.FinishReason
		if finishReason == "" {
			finishReason = "stop"
		}
		if len(res.ToolCalls) > 0 {
			tcs := make([]map[string]any, 0, len(res.ToolCalls))
			for _, tc := range res.ToolCalls {
				tcs = append(tcs, map[string]any{
					"id":   tc.ToolCallID,
					"type": "function",
					"function": map[string]any{
						"name":      tc.ToolName,
						"arguments": tc.ToolArguments,
					},
				})
			}
			msg["tool_calls"] = tcs
			finishReason = "tool_calls"
		}
		return json.Marshal(map[string]any{
			"id":     res.ID,
			"object": "chat.completion",
			"model":  res.Model,
			"choices": []map[string]any{{
				"index":         0,
				"finish_reason": finishReason,
				"message":       msg,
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

func mapAnthropicStopReason(sr string) string {
	switch sr {
	case "tool_use":
		return "tool_calls"
	case "max_tokens":
		return "length"
	default:
		return "stop"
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
	if resp, ok := raw["response"].(map[string]any); ok {
		if u, ok := resp["usage"].(map[string]any); ok {
			if v := intField(u, "input_tokens"); v > 0 {
				acc.InputTokens = v
			}
			if v := intField(u, "output_tokens"); v > 0 {
				acc.OutputTokens = v
			}
			if d, ok := u["input_tokens_details"].(map[string]any); ok {
				if v := intField(d, "cached_tokens"); v > 0 {
					acc.CacheReadTokens = v
				}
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
