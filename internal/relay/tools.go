package relay

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var allowedImageMIMEs = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/webp": true,
	"image/gif":  true,
}

// ValidateToolSchemas enforces deterministic strict tool schema hygiene (no regex/ReDoS):
// - Name: 1..64 ASCII chars in [A-Za-z0-9_-], unique across request
// - Parameters: valid JSON object declaring "type": "object"
func ValidateToolSchemas(tools []CanonicalTool) error {
	seen := make(map[string]struct{}, len(tools))
	for i, t := range tools {
		if err := validateToolName(t.Name); err != nil {
			return fmt.Errorf("tool[%d]: %w", i, err)
		}
		if _, dup := seen[t.Name]; dup {
			return fmt.Errorf("tool[%d]: duplicate tool name %q", i, t.Name)
		}
		seen[t.Name] = struct{}{}

		if len(t.Parameters) == 0 {
			return fmt.Errorf("tool %q: parameters schema is required under strict validation", t.Name)
		}
		var schema map[string]any
		if err := json.Unmarshal(t.Parameters, &schema); err != nil || schema == nil {
			return fmt.Errorf("tool %q: parameters must be a valid JSON object", t.Name)
		}
		typ, _ := schema["type"].(string)
		if typ != "object" {
			return fmt.Errorf("tool %q: parameters.type must be \"object\" (got %q)", t.Name, typ)
		}
	}
	return nil
}

func validateToolName(name string) error {
	if len(name) == 0 || len(name) > 64 {
		return fmt.Errorf("invalid tool name length (%d); expected 1-64 characters", len(name))
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-'
		if !ok {
			return fmt.Errorf("invalid character %q in tool name %q", c, name)
		}
	}
	return nil
}

// ValidateImageURL ensures remote image URLs use only http:// or https:// (no file:, javascript:, etc.).
func ValidateImageURL(u string) error {
	low := strings.ToLower(strings.TrimSpace(u))
	if !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "http://") {
		return errors.New("image_url must use https://, http://, or a valid data:image/*;base64 URI")
	}
	return nil
}

// ParseDataURIImage parses and validates "data:image/{png,jpeg,webp,gif};base64,<data>".
// Returns (mime, base64Payload, isDataURI, err).
func ParseDataURIImage(raw string) (string, string, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(strings.ToLower(trimmed), "data:") {
		return "", "", false, nil
	}
	comma := strings.IndexByte(trimmed, ',')
	if comma < 0 {
		return "", "", true, errors.New("malformed data URI: missing comma separator")
	}
	meta := strings.ToLower(trimmed[5:comma])
	payload := strings.TrimSpace(trimmed[comma+1:])
	if !strings.HasSuffix(meta, ";base64") {
		return "", "", true, errors.New("image data URI must be base64 encoded")
	}
	mime := strings.TrimSuffix(meta, ";base64")
	if !allowedImageMIMEs[mime] {
		return "", "", true, fmt.Errorf("unsupported image MIME type %q", mime)
	}
	if payload == "" {
		return "", "", true, errors.New("image base64 payload is empty")
	}
	if _, err := base64.StdEncoding.DecodeString(payload); err != nil {
		return "", "", true, errors.New("invalid base64 image payload")
	}
	return mime, payload, true, nil
}

// ValidateBase64Image validates explicit mimeType + base64Data pairs (e.g., Anthropic / Gemini inline images).
func ValidateBase64Image(mimeType, data string) error {
	mime := strings.ToLower(strings.TrimSpace(mimeType))
	if !allowedImageMIMEs[mime] {
		return fmt.Errorf("unsupported image MIME type %q", mime)
	}
	clean := strings.TrimSpace(data)
	if clean == "" {
		return errors.New("image base64 payload is empty")
	}
	if _, err := base64.StdEncoding.DecodeString(clean); err != nil {
		return errors.New("invalid base64 image payload")
	}
	return nil
}

// PatchModelJSON surgically replaces only the top-level "model" key in a raw JSON object,
// preserving all native vendor extensions (cache_control, thinking, response_format, etc.).
func PatchModelJSON(raw []byte, newModel string) ([]byte, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	encodedModel, err := json.Marshal(newModel)
	if err != nil {
		return nil, err
	}
	obj["model"] = encodedModel
	return json.Marshal(obj)
}

// StripReasoningFromOpenAIChatJSON removes reasoning_content / reasoning fields from an OpenAI Chat response body.
func StripReasoningFromOpenAIChatJSON(raw []byte) []byte {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return raw
	}
	choices, ok := obj["choices"].([]any)
	if !ok {
		return raw
	}
	changed := false
	for _, c := range choices {
		cm, ok := c.(map[string]any)
		if !ok {
			continue
		}
		for _, field := range []string{"message", "delta"} {
			if m, ok := cm[field].(map[string]any); ok {
				if _, exists := m["reasoning_content"]; exists {
					delete(m, "reasoning_content")
					changed = true
				}
				if _, exists := m["reasoning"]; exists {
					delete(m, "reasoning")
					changed = true
				}
			}
		}
	}
	if !changed {
		return raw
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return out
}

func defaultEmptyObjectSchema(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return raw
}
