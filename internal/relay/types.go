package relay

import (
	"encoding/json"
	"strings"

	"github.com/mixtusmax/norn-api/internal/billing"
	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/router"
)

// CacheControl represents provider prompt-cache breakpoint annotations (e.g., Anthropic ephemeral cache).
type CacheControl struct {
	Type string `json:"type"`
}

// ContentPart is a protocol-neutral multimodal, thinking, or tool block within a message or system instruction.
type ContentPart struct {
	Type          string        `json:"type"` // "text" | "image_url" | "image_base64" | "thinking" | "tool_use" | "tool_result"
	Text          string        `json:"text,omitempty"`
	ImageURL      string        `json:"image_url,omitempty"`
	MimeType      string        `json:"mime_type,omitempty"`
	Base64Data    string        `json:"base64_data,omitempty"`
	Thinking      string        `json:"thinking,omitempty"`
	Signature     string        `json:"signature,omitempty"`
	ToolCallID    string        `json:"tool_call_id,omitempty"`
	ToolName      string        `json:"tool_name,omitempty"`
	ToolArguments string        `json:"tool_arguments,omitempty"`
	ToolError     bool          `json:"tool_error,omitempty"`
	CacheControl  *CacheControl `json:"cache_control,omitempty"`
}

// CanonicalTool is a protocol-neutral function/tool schema definition.
type CanonicalTool struct {
	Name         string          `json:"name"`
	Description  string          `json:"description,omitempty"`
	Parameters   json.RawMessage `json:"parameters,omitempty"`
	Strict       bool            `json:"strict,omitempty"`
	CacheControl *CacheControl   `json:"cache_control,omitempty"`
}

// CanonicalToolChoice expresses tool selection mode across OpenAI, Anthropic, and Gemini.
type CanonicalToolChoice struct {
	Mode     string `json:"mode,omitempty"` // "" | "auto" | "none" | "required" | "tool"
	ToolName string `json:"tool_name,omitempty"`
}

// PipelineOptions controls runtime request/response transformations configured in WorkspaceSettings.
type PipelineOptions struct {
	StrictToolSchema         bool
	StripReasoningLegacy     bool
	PreserveCacheBreakpoints bool
	SSEPingIntervalMs        int
	LoadTracker              *router.LoadTracker
}

// CanonicalMessage is the RelayKit protocol-neutral message representation supporting both plain text and rich parts.
type CanonicalMessage struct {
	Role       string        `json:"role"`
	Content    string        `json:"content,omitempty"`
	Parts      []ContentPart `json:"parts,omitempty"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
	ToolName   string        `json:"tool_name,omitempty"`
}

// EffectiveParts returns structured parts, falling back to a single text part from Content if Parts is empty.
func (m CanonicalMessage) EffectiveParts() []ContentPart {
	if len(m.Parts) > 0 {
		return m.Parts
	}
	if m.Role == "tool" {
		return []ContentPart{{
			Type:       "tool_result",
			ToolCallID: m.ToolCallID,
			ToolName:   m.ToolName,
			Text:       m.Content,
		}}
	}
	if m.Content != "" {
		return []ContentPart{{Type: "text", Text: m.Content}}
	}
	return nil
}

// PlainText concatenates all text parts into a single string.
func (m CanonicalMessage) PlainText() string {
	if len(m.Parts) == 0 {
		return m.Content
	}
	var sb strings.Builder
	for _, p := range m.Parts {
		if p.Type == "text" || p.Type == "tool_result" {
			sb.WriteString(p.Text)
		}
	}
	return sb.String()
}

// CanonicalRequest normalizes all 4 supported client conventions into a single multimodal/tool/thinking IR.
type CanonicalRequest struct {
	InboundProtocol domain.Protocol
	OriginalModel   string
	Model           string
	SystemPrompt    string
	SystemBlocks    []ContentPart
	Messages        []CanonicalMessage
	Tools           []CanonicalTool
	ToolChoice      CanonicalToolChoice
	MaxTokens       int
	Temperature     *float64
	ReasoningEffort string
	ThinkingBudget  int
	Stream          bool
	Pipeline        PipelineOptions
	RawBody         []byte
}

// ReleasePayload clears large prompt, tool, and raw request body buffers once the upstream
// response has committed (point of no return), preventing 250K+ concurrent SSE streams from
// retaining gigabytes of dead request payloads in live heap memory.
func (r *CanonicalRequest) ReleasePayload() {
	if r == nil {
		return
	}
	r.RawBody = nil
	r.Messages = nil
	r.Tools = nil
	r.SystemBlocks = nil
	r.SystemPrompt = ""
}

// EffectiveSystemBlocks returns structured system blocks, falling back to SystemPrompt.
func (r CanonicalRequest) EffectiveSystemBlocks() []ContentPart {
	if len(r.SystemBlocks) > 0 {
		return r.SystemBlocks
	}
	if r.SystemPrompt != "" {
		return []ContentPart{{Type: "text", Text: r.SystemPrompt}}
	}
	return nil
}

// CanonicalResponse represents a complete non-streaming response in RelayKit IR.
type CanonicalResponse struct {
	ID           string
	Model        string
	Content      string
	Reasoning    string
	Signature    string
	ToolCalls    []ContentPart
	FinishReason string
	Usage        billing.Usage
}
