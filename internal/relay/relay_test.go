package relay

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/security"
)

func TestForwardPreFirstByteFailoverAndHeaderScrub(t *testing.T) {
	var primaryHits, backupHits int32

	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&primaryHits, 1)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer primary.Close()

	backup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&backupHits, 1)
		if r.Header.Get("Authorization") != "Bearer upstream-secret-backup" {
			t.Errorf("expected scrubbed upstream auth header, got %q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("Cookie") != "" {
			t.Errorf("client Cookie leaked upstream")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl_1","object":"chat.completion","model":"gpt-5.2-codex","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"failover succeeded"}}],"usage":{"prompt_tokens":1000,"completion_tokens":50,"prompt_tokens_details":{"cached_tokens":800}}}`))
	}))
	defer backup.Close()

	client := security.NewSSRFProtectedClient([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}, 10*time.Second)
	req, err := DecodeRequest(domain.ProtocolOpenAIChat, "", []byte(`{"model":"gpt-5.2-codex","messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatalf("DecodeRequest failed: %v", err)
	}

	candidates := []domain.Channel{
		{ID: "ch1", Name: "primary", Protocol: domain.ProtocolOpenAIChat, BaseURL: primary.URL, EncryptedKey: "upstream-secret-primary"},
		{ID: "ch2", Name: "backup", Protocol: domain.ProtocolOpenAIChat, BaseURL: backup.URL, EncryptedKey: "upstream-secret-backup"},
	}

	rec := httptest.NewRecorder()
	res := Forward(context.Background(), client, rec, "norn_test1", req, candidates, 2,
		func(s string) (string, error) { return s, nil }, nil)

	if res.StatusCode != http.StatusOK || !res.Retried || res.Channel.Name != "backup" {
		t.Fatalf("expected failover 200 via backup, got %+v", res)
	}
	if primaryHits != 1 || backupHits != 1 {
		t.Fatalf("expected 1 primary hit and 1 backup hit, got %d/%d", primaryHits, backupHits)
	}
	if res.Usage.InputTokens != 1000 || res.Usage.CacheReadTokens != 800 || res.Usage.OutputTokens != 50 {
		t.Fatalf("unexpected usage extraction: %+v", res.Usage)
	}
}

func TestForwardStreamingSSEAndCrossProtocolTranslation(t *testing.T) {
	// Upstream speaks Anthropic Messages; client speaks OpenAI Chat
	anth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" || r.Header.Get("x-api-key") != "ant-key" {
			t.Errorf("unexpected anthropic request: path=%s key=%s", r.URL.Path, r.Header.Get("x-api-key"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-4-6","stop_reason":"end_turn","content":[{"type":"text","text":"translated ok"}],"usage":{"input_tokens":200,"cache_read_input_tokens":800,"cache_creation_input_tokens":0,"output_tokens":40}}`))
	}))
	defer anth.Close()

	client := security.NewSSRFProtectedClient([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}, 10*time.Second)
	req, _ := DecodeRequest(domain.ProtocolOpenAIChat, "", []byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"hello"}]}`))
	rec := httptest.NewRecorder()
	res := Forward(context.Background(), client, rec, "norn_xproto", req, []domain.Channel{
		{ID: "ch_a", Name: "anthropic-us", Protocol: domain.ProtocolAnthropic, BaseURL: anth.URL, EncryptedKey: "ant-key"},
	}, 1, func(s string) (string, error) { return s, nil }, nil)

	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", res.StatusCode)
	}
	if res.Usage.InputTokens != 1000 || res.Usage.CacheReadTokens != 800 || res.Usage.OutputTokens != 40 {
		t.Fatalf("unexpected anthropic cache usage: %+v", res.Usage)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["object"] != "chat.completion" {
		t.Fatalf("expected OpenAI chat.completion envelope, got %s", rec.Body.String())
	}

	// SSE streaming passthrough + usage extraction
	sseUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hi \"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[],\"usage\":{\"prompt_tokens\":500,\"completion_tokens\":25,\"prompt_tokens_details\":{\"cached_tokens\":300}}}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer sseUp.Close()

	sReq, _ := DecodeRequest(domain.ProtocolOpenAIChat, "", []byte(`{"model":"gpt-5.2-codex","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	sRec := httptest.NewRecorder()
	sRes := Forward(context.Background(), client, sRec, "norn_sse", sReq, []domain.Channel{
		{ID: "ch_s", Name: "openai-sse", Protocol: domain.ProtocolOpenAIChat, BaseURL: sseUp.URL, EncryptedKey: "oa-key"},
	}, 1, func(s string) (string, error) { return s, nil }, nil)

	if sRes.StatusCode != http.StatusOK || !strings.Contains(sRec.Body.String(), "data: [DONE]") {
		t.Fatalf("unexpected SSE stream result: status=%d body=%q", sRes.StatusCode, sRec.Body.String())
	}
	if sRes.Usage.InputTokens != 500 || sRes.Usage.CacheReadTokens != 300 || sRes.Usage.OutputTokens != 25 {
		t.Fatalf("expected SSE usage extracted, got %+v", sRes.Usage)
	}
}
