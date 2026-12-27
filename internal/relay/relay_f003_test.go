package relay

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/security"
)

func TestStrictToolSchemaAndImageValidation(t *testing.T) {
	valid := []CanonicalTool{{
		Name:       "get_weather",
		Parameters: json.RawMessage(`{"type":"object","properties":{"city":{"type":"string"}}}`),
	}}
	if err := ValidateToolSchemas(valid); err != nil {
		t.Fatalf("expected valid tool schema, got %v", err)
	}

	if err := ValidateToolSchemas([]CanonicalTool{{Name: "bad name!", Parameters: json.RawMessage(`{"type":"object"}`)}}); err == nil {
		t.Fatalf("expected invalid tool name error")
	}
	if err := ValidateToolSchemas([]CanonicalTool{{Name: "get_weather", Parameters: json.RawMessage(`{"type":"string"}`)}}); err == nil {
		t.Fatalf("expected non-object schema error")
	}
	if err := ValidateToolSchemas([]CanonicalTool{
		{Name: "dup_tool", Parameters: json.RawMessage(`{"type":"object"}`)},
		{Name: "dup_tool", Parameters: json.RawMessage(`{"type":"object"}`)},
	}); err == nil {
		t.Fatalf("expected duplicate tool name error")
	}

	// Base64 image data URI validation
	mime, b64, isData, err := ParseDataURIImage("data:image/png;base64,iVBORw0KGgo=")
	if err != nil || !isData || mime != "image/png" || b64 != "iVBORw0KGgo=" {
		t.Fatalf("expected valid png data URI, got mime=%q isData=%v err=%v", mime, isData, err)
	}
	if _, _, _, err := ParseDataURIImage("data:text/html;base64,PHNjcmlwdD4="); err == nil {
		t.Fatalf("expected text/html data URI to be rejected")
	}
	if err := ValidateImageURL("javascript:alert(1)"); err == nil {
		t.Fatalf("expected javascript: URL to be rejected")
	}
}

func TestSameProtocolFastPathPatchesAliasedModelAndPreservesCacheControl(t *testing.T) {
	raw := []byte(`{"model":"claude-3-5-sonnet","max_tokens":1024,"system":[{"type":"text","text":"sys","cache_control":{"type":"ephemeral"}}],"messages":[{"role":"user","content":"hi"}],"custom_vendor_flag":true}`)
	req, err := DecodeRequest(domain.ProtocolAnthropic, "", raw)
	if err != nil {
		t.Fatalf("DecodeRequest failed: %v", err)
	}
	req.Model = "claude-sonnet-4-6" // simulate alias rewrite

	out, err := EncodeUpstreamRequest(domain.ProtocolAnthropic, req)
	if err != nil {
		t.Fatalf("EncodeUpstreamRequest failed: %v", err)
	}
	if !strings.Contains(string(out), `"model":"claude-sonnet-4-6"`) {
		t.Fatalf("expected aliased model patched in raw body, got %s", string(out))
	}
	if !strings.Contains(string(out), `"cache_control":{"type":"ephemeral"}`) || !strings.Contains(string(out), `"custom_vendor_flag":true`) {
		t.Fatalf("expected native cache_control and vendor extensions preserved, got %s", string(out))
	}
}

func TestCrossProtocolToolCallingOpenAIToAnthropicAndGemini(t *testing.T) {
	client := security.NewSSRFProtectedClient([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}, 10*time.Second)

	// Upstream Anthropic receives translated tools, multimodal image, tool_result, and replies with thinking + tool_use
	var seenBody map[string]any
	anthUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&seenBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id":"msg_tool_1","type":"message","role":"assistant","model":"claude-sonnet-4-6","stop_reason":"tool_use",
			"content":[
				{"type":"thinking","thinking":"Checking weather city parameter..."},
				{"type":"tool_use","id":"toolu_01","name":"get_weather","input":{"city":"Tokyo"}}
			],
			"usage":{"input_tokens":100,"cache_read_input_tokens":50,"output_tokens":35}
		}`))
	}))
	defer anthUp.Close()

	inJSON := `{
		"model":"claude-sonnet-4-6",
		"messages":[
			{"role":"user","content":[{"type":"text","text":"Check this image"},{"type":"image_url","image_url":{"url":"data:image/png;base64,iVBORw0KGgo="}}]},
			{"role":"assistant","content":null,"tool_calls":[{"id":"call_prev","type":"function","function":{"name":"get_weather","arguments":"{\"city\":\"Osaka\"}"}}]},
			{"role":"tool","tool_call_id":"call_prev","name":"get_weather","content":"{\"temp\":22}"}
		],
		"tools":[{"type":"function","function":{"name":"get_weather","description":"Get weather","parameters":{"type":"object","properties":{"city":{"type":"string"}}}}}],
		"tool_choice":"required"
	}`
	req, err := DecodeRequest(domain.ProtocolOpenAIChat, "", []byte(inJSON))
	if err != nil {
		t.Fatalf("DecodeRequest failed: %v", err)
	}
	req.Pipeline.StripReasoningLegacy = false

	rec := httptest.NewRecorder()
	res := Forward(context.Background(), client, rec, "norn_tool", req, []domain.Channel{
		{ID: "ch_a", Name: "anth", Protocol: domain.ProtocolAnthropic, BaseURL: anthUp.URL, EncryptedKey: "k"},
	}, 0, func(s string) (string, error) { return s, nil }, nil)

	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", res.StatusCode)
	}
	// Verify upstream got tools, tool_choice=any, base64 image, and tool_result
	seenBytes, _ := json.Marshal(seenBody)
	seenStr := string(seenBytes)
	if !strings.Contains(seenStr, `"input_schema"`) || !strings.Contains(seenStr, `"type":"any"`) || !strings.Contains(seenStr, `"media_type":"image/png"`) || !strings.Contains(seenStr, `"type":"tool_result"`) {
		t.Fatalf("upstream Anthropic payload missing translated fields: %s", seenStr)
	}

	// Verify OpenAI client got reasoning_content + tool_calls + finish_reason="tool_calls"
	bodyStr := rec.Body.String()
	if !strings.Contains(bodyStr, `"reasoning_content":"Checking weather city parameter..."`) ||
		!strings.Contains(bodyStr, `"finish_reason":"tool_calls"`) ||
		!strings.Contains(bodyStr, `"name":"get_weather"`) ||
		!strings.Contains(bodyStr, `Tokyo`) {
		t.Fatalf("unexpected OpenAI translated tool response: %s", bodyStr)
	}

	// Now enable StripReasoningLegacy -> reasoning_content must vanish while tool_calls stay intact
	req.Pipeline.StripReasoningLegacy = true
	rec2 := httptest.NewRecorder()
	Forward(context.Background(), client, rec2, "norn_tool_strip", req, []domain.Channel{
		{ID: "ch_a", Name: "anth", Protocol: domain.ProtocolAnthropic, BaseURL: anthUp.URL, EncryptedKey: "k"},
	}, 0, func(s string) (string, error) { return s, nil }, nil)
	if strings.Contains(rec2.Body.String(), "reasoning_content") || !strings.Contains(rec2.Body.String(), `"name":"get_weather"`) {
		t.Fatalf("StripReasoningLegacy failed: %s", rec2.Body.String())
	}
}

func TestCrossProtocolSSEStreamingAnthropicToOpenAIWithToolsAndThinking(t *testing.T) {
	client := security.NewSSRFProtectedClient([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}, 10*time.Second)

	anthSSE := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		events := []string{
			`event: message_start` + "\n" + `data: {"type":"message_start","message":{"usage":{"input_tokens":120,"cache_read_input_tokens":80}}}` + "\n\n",
			`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"plan step"}}` + "\n\n",
			`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Calling tool..."}}` + "\n\n",
			`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_9","name":"lookup"}}` + "\n\n",
			`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"q\":\"norn\"}"}}` + "\n\n",
			`event: message_delta` + "\n" + `data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":42}}` + "\n\n",
			`event: message_stop` + "\n" + `data: {"type":"message_stop"}` + "\n\n",
		}
		for _, ev := range events {
			_, _ = w.Write([]byte(ev))
		}
	}))
	defer anthSSE.Close()

	req, _ := DecodeRequest(domain.ProtocolOpenAIChat, "", []byte(`{"model":"claude-sonnet-4-6","stream":true,"messages":[{"role":"user","content":"search"}]}`))
	req.Pipeline.StripReasoningLegacy = false
	rec := httptest.NewRecorder()
	res := Forward(context.Background(), client, rec, "norn_xsse", req, []domain.Channel{
		{ID: "ch_a", Name: "anth-sse", Protocol: domain.ProtocolAnthropic, BaseURL: anthSSE.URL, EncryptedKey: "k"},
	}, 0, func(s string) (string, error) { return s, nil }, nil)

	out := rec.Body.String()
	if res.StatusCode != http.StatusOK || res.Usage.InputTokens != 200 || res.Usage.CacheReadTokens != 80 || res.Usage.OutputTokens != 42 {
		t.Fatalf("unexpected SSE usage: %+v", res.Usage)
	}
	if !strings.Contains(out, `"chat.completion.chunk"`) ||
		!strings.Contains(out, `"reasoning_content":"plan step"`) ||
		!strings.Contains(out, `"content":"Calling tool..."`) ||
		!strings.Contains(out, `"name":"lookup"`) ||
		!strings.Contains(out, `\"q\":\"norn\"`) ||
		!strings.Contains(out, `"finish_reason":"tool_calls"`) ||
		!strings.Contains(out, `data: [DONE]`) {
		t.Fatalf("cross-protocol SSE translation missing expected OpenAI chunks:\n%s", out)
	}

	// Verify StripReasoningLegacy suppresses reasoning_content in cross-protocol SSE
	req.Pipeline.StripReasoningLegacy = true
	recStrip := httptest.NewRecorder()
	Forward(context.Background(), client, recStrip, "norn_xsse_strip", req, []domain.Channel{
		{ID: "ch_a", Name: "anth-sse", Protocol: domain.ProtocolAnthropic, BaseURL: anthSSE.URL, EncryptedKey: "k"},
	}, 0, func(s string) (string, error) { return s, nil }, nil)
	if strings.Contains(recStrip.Body.String(), "reasoning_content") || !strings.Contains(recStrip.Body.String(), "Calling tool...") {
		t.Fatalf("StripReasoningLegacy failed in cross-protocol SSE:\n%s", recStrip.Body.String())
	}
}

func TestForwardEmbeddingsOpenAIAndGemini(t *testing.T) {
	client := security.NewSSRFProtectedClient([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}, 10*time.Second)

	gemUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, ":batchEmbedContents") {
			t.Errorf("expected Gemini batchEmbedContents path, got %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"embeddings":[{"values":[0.1,0.2]},{"values":[0.3,0.4]}]}`))
	}))
	defer gemUp.Close()

	req, err := DecodeEmbeddingRequest([]byte(`{"model":"gemini-embedding-001","input":["hello world","norn gateway"]}`))
	if err != nil {
		t.Fatalf("DecodeEmbeddingRequest failed: %v", err)
	}
	rec := httptest.NewRecorder()
	res := ForwardEmbeddings(context.Background(), client, rec, "norn_emb", req, []domain.Channel{
		{ID: "ch_g", Name: "gem", Protocol: domain.ProtocolGemini, BaseURL: gemUp.URL, EncryptedKey: "gk"},
	}, 0, func(s string) (string, error) { return s, nil }, nil)

	if res.StatusCode != http.StatusOK || res.Usage.InputTokens <= 0 {
		t.Fatalf("unexpected Gemini embedding result: %+v", res)
	}
	var out EmbeddingResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Data) != 2 || len(out.Data[1].Embedding) != 2 {
		t.Fatalf("unexpected normalized embedding payload: %s", rec.Body.String())
	}
}

func TestBidirectionalGeminiToolsAndOpenAIToAnthropicSSE(t *testing.T) {
	client := security.NewSSRFProtectedClient([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}, 10*time.Second)

	// OpenAI Chat -> Gemini functionDeclarations + thought + functionCall
	var seenGem string
	gemUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var buf strings.Builder
		b := make([]byte, 4096)
		n, _ := r.Body.Read(b)
		buf.Write(b[:n])
		seenGem = buf.String()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"modelVersion":"gemini-2.5-pro","candidates":[{"finishReason":"STOP","content":{"role":"model","parts":[{"thought":true,"text":"thinking in gemini"},{"functionCall":{"name":"calc","args":{"x":7}}}]}}],"usageMetadata":{"promptTokenCount":50,"cachedContentTokenCount":10,"candidatesTokenCount":15}}`))
	}))
	defer gemUp.Close()

	req, _ := DecodeRequest(domain.ProtocolOpenAIChat, "", []byte(`{
		"model":"gemini-2.5-pro",
		"messages":[{"role":"user","content":"compute 7"}],
		"tools":[{"type":"function","function":{"name":"calc","parameters":{"type":"object","properties":{"x":{"type":"number"}}}}}]
	}`))
	rec := httptest.NewRecorder()
	Forward(context.Background(), client, rec, "norn_gem_t", req, []domain.Channel{
		{ID: "ch_g", Name: "gem", Protocol: domain.ProtocolGemini, BaseURL: gemUp.URL, EncryptedKey: "gk"},
	}, 0, func(s string) (string, error) { return s, nil }, nil)
	if !strings.Contains(seenGem, `"functionDeclarations"`) || !strings.Contains(rec.Body.String(), `"name":"calc"`) || !strings.Contains(rec.Body.String(), `"reasoning_content":"thinking in gemini"`) {
		t.Fatalf("OpenAI -> Gemini tool/thinking translation failed: gem=%s resp=%s", seenGem, rec.Body.String())
	}

	// Anthropic client streaming from OpenAI Chat SSE upstream
	oaSSE := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"think\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"done\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[],\"usage\":{\"prompt_tokens\":40,\"completion_tokens\":10}}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer oaSSE.Close()

	aReq, _ := DecodeRequest(domain.ProtocolAnthropic, "", []byte(`{"model":"gpt-5.2-codex","max_tokens":128,"stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	aRec := httptest.NewRecorder()
	Forward(context.Background(), client, aRec, "norn_oa_anth_sse", aReq, []domain.Channel{
		{ID: "ch_o", Name: "oa", Protocol: domain.ProtocolOpenAIChat, BaseURL: oaSSE.URL, EncryptedKey: "ok"},
	}, 0, func(s string) (string, error) { return s, nil }, nil)
	aOut := aRec.Body.String()
	if !strings.Contains(aOut, "event: message_start") || !strings.Contains(aOut, `"thinking_delta"`) || !strings.Contains(aOut, `"text_delta"`) || !strings.Contains(aOut, "event: message_stop") {
		t.Fatalf("OpenAI -> Anthropic SSE translation failed:\n%s", aOut)
	}
}
