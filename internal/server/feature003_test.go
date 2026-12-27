package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Feature 003 E2E: StrictToolSchema 400 gate, Cross-Protocol Tools & Thinking,
// Same-Protocol Model Alias + cache_control preservation, and /v1/embeddings billing parity.
func TestFeature003RelayKitToolsMultimodalThinkingAndEmbeddings(t *testing.T) {
	var seenAnthropicBody string
	anthUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(r.Body)
		seenAnthropicBody = buf.String()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id":"msg_f003","type":"message","role":"assistant","model":"claude-sonnet-4-6","stop_reason":"tool_use",
			"content":[
				{"type":"thinking","thinking":"Inspecting schema"},
				{"type":"tool_use","id":"toolu_1","name":"search_docs","input":{"query":"norn"}}
			],
			"usage":{"input_tokens":300,"cache_read_input_tokens":100,"output_tokens":50}
		}`))
	}))
	defer anthUp.Close()

	embUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" {
			t.Errorf("expected /v1/embeddings, got %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","model":"text-embedding-3-small","data":[{"object":"embedding","index":0,"embedding":[0.12,-0.34,0.56]}],"usage":{"prompt_tokens":1000,"total_tokens":1000}}`))
	}))
	defer embUp.Close()

	srv := newE2EServer(t, true)
	adminCookie, _ := setupRootAdmin(t, srv)

	// Add Anthropic channel and OpenAI Embeddings channel
	addCh := func(payload string) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/channels", bytes.NewBufferString(payload))
		req.AddCookie(adminCookie)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("add channel failed: %d %s", rec.Code, rec.Body.String())
		}
	}
	addCh(`{"name":"Anth-003","provider":"anthropic","protocol":"anthropic_messages","base_url":"` + anthUp.URL + `","api_key":"sk-ant","groups":["enterprise"],"models":["claude-sonnet-4-6"],"status":"healthy","priority":10,"weight":100}`)
	addCh(`{"name":"OpenAI-Emb","provider":"openai","protocol":"openai_chat","base_url":"` + embUp.URL + `","api_key":"sk-oa","groups":["enterprise"],"models":["text-embedding-3-small"],"status":"healthy","priority":10,"weight":100}`)

	// Create API key
	kReq := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewBufferString(`{"name":"f003-key","tenant_group":"enterprise","allowed_models":["*"],"cap_usd":10,"rpm_limit":120}`))
	kReq.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, kReq)
	var kOut struct {
		RawSecret string `json:"raw_secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &kOut)

	// 1. StrictToolSchema enabled by default -> malformed tool rejected with 400 before dialing upstream
	badToolReq := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{
		"model":"claude-sonnet-4-6",
		"messages":[{"role":"user","content":"hi"}],
		"tools":[{"type":"function","function":{"name":"bad tool!","parameters":{"type":"string"}}}]
	}`))
	badToolReq.Header.Set("Authorization", "Bearer "+kOut.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, badToolReq)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("SC-002 violation: expected 400 for malformed tool under strict validation, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Same-protocol Anthropic with alias "claude-3-5-sonnet" + cache_control -> patches model & preserves cache_control
	anthReq := httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewBufferString(`{
		"model":"claude-3-5-sonnet",
		"max_tokens":512,
		"system":[{"type":"text","text":"cached system","cache_control":{"type":"ephemeral"}}],
		"messages":[{"role":"user","content":"run search"}],
		"tools":[{"name":"search_docs","description":"search","input_schema":{"type":"object","properties":{"query":{"type":"string"}}}}]
	}`))
	anthReq.Header.Set("x-api-key", kOut.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, anthReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("same-protocol aliased Anthropic expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(seenAnthropicBody, `"model":"claude-sonnet-4-6"`) || !strings.Contains(seenAnthropicBody, `"cache_control":{"type":"ephemeral"}`) {
		t.Fatalf("expected aliased model + preserved cache_control upstream, got %s", seenAnthropicBody)
	}

	// 3. Cross-protocol OpenAI Chat -> Anthropic with StripReasoningLegacy toggled on
	setReq := httptest.NewRequest(http.MethodPut, "/api/v1/settings", bytes.NewBufferString(`{
		"site_name":"Norn API","public_origin":"http://localhost:3080","retry_budget":2,"sticky_window_sec":900,
		"enable_failover":true,"preserve_cache_breakpoints":true,"model_alias_rewrite":true,
		"strict_tool_schema":true,"strip_reasoning_legacy":true,"zero_log_pii_redaction":true,
		"model_aliases":{"claude-3-5-sonnet":"claude-sonnet-4-6"}
	}`))
	setReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, setReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings update failed: %d", rec.Code)
	}

	oaReq := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{
		"model":"claude-sonnet-4-6",
		"messages":[{"role":"user","content":"call tool"}],
		"tools":[{"type":"function","function":{"name":"search_docs","description":"search","parameters":{"type":"object","properties":{"query":{"type":"string"}}}}}]
	}`))
	oaReq.Header.Set("Authorization", "Bearer "+kOut.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, oaReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("cross-protocol tool request expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "reasoning_content") || !strings.Contains(rec.Body.String(), `"name":"search_docs"`) {
		t.Fatalf("SC-003 violation: expected reasoning stripped & tool_calls preserved, got %s", rec.Body.String())
	}

	// 4. Embeddings endpoint: empty input -> 400; valid input -> 200 + usage logged & billed
	badEmb := httptest.NewRequest(http.MethodPost, "/v1/embeddings", bytes.NewBufferString(`{"model":"text-embedding-3-small","input":[]}`))
	badEmb.Header.Set("Authorization", "Bearer "+kOut.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, badEmb)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty embeddings expected 400, got %d", rec.Code)
	}

	goodEmb := httptest.NewRequest(http.MethodPost, "/v1/embeddings", bytes.NewBufferString(`{"model":"text-embedding-3-small","input":"hello embeddings"}`))
	goodEmb.Header.Set("Authorization", "Bearer "+kOut.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, goodEmb)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `0.12`) {
		t.Fatalf("SC-004 violation: embeddings expected 200 with vector, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify seeded embedding models exist in /api/v1/models and usage log recorded text-embedding-3-small
	mReq := httptest.NewRequest(http.MethodGet, "/api/v1/models", nil)
	mReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, mReq)
	if !strings.Contains(rec.Body.String(), "text-embedding-3-small") || !strings.Contains(rec.Body.String(), "gemini-embedding-001") {
		t.Fatalf("expected seeded embedding models in catalog, got %s", rec.Body.String())
	}

	lReq := httptest.NewRequest(http.MethodGet, "/api/v1/logs?model=text-embedding-3-small", nil)
	lReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, lReq)
	if !strings.Contains(rec.Body.String(), "text-embedding-3-small") || !strings.Contains(rec.Body.String(), `"input_tokens":1000`) {
		t.Fatalf("expected embedding usage log persisted, got %s", rec.Body.String())
	}
}
