package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mixtusmax/norn-api/internal/config"
	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/relay"
	"github.com/mixtusmax/norn-api/internal/storage"
)

// TestConcurrentPrepaidWalletAntiOverdraft402 verifies that 30 simultaneous slow requests
// against a $0.01 balance user cannot concurrently bypass the balance check (exactly 2 hold
// $0.005 each, 28 are rejected immediately with 402), and that a live credit top-up immediately
// restores access without restarting or dropping in-flight state.
func TestConcurrentPrepaidWalletAntiOverdraft402(t *testing.T) {
	release := make(chan struct{})
	var entered atomic.Int32
	mockUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered.Add(1)
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"c_od","object":"chat.completion","model":"gpt-5.2-codex","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	}))
	defer mockUp.Close()

	srv := newE2EServer(t, true)
	adminCookie, _ := setupRootAdmin(t, srv)

	chReq := httptest.NewRequest(http.MethodPost, "/api/v1/channels", bytes.NewBufferString(`{"name":"Slow-Up","provider":"openai","protocol":"openai_chat","base_url":"`+mockUp.URL+`","api_key":"sk-slow","groups":["default","enterprise"],"models":["*"],"status":"healthy","priority":10,"weight":100}`))
	chReq.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, chReq)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create channel failed: %d", rec.Code)
	}

	// Create a developer user with exactly $0.01 (10,000 micros = 2 x $0.005 pre-hold)
	uReq := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewBufferString(`{"username":"tinybal","email":"tiny@norn.dev","password":"TinyPassword123!","role":"developer","tenant_group":"default","quota_usd":10,"initial_balance_usd":0.01}`))
	uReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, uReq)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create user failed: %d %s", rec.Code, rec.Body.String())
	}
	var createdUser struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &createdUser)

	// Login as tinybal & create uncapped API key
	loginRec := httptest.NewRecorder()
	srv.ServeHTTP(loginRec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"login":"tinybal","password":"TinyPassword123!"}`)))
	userCookie := loginRec.Result().Cookies()[0]

	kReq := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewBufferString(`{"name":"tiny-key","tenant_group":"default","allowed_models":["*"],"cap_usd":0,"rpm_limit":1000}`))
	kReq.AddCookie(userCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, kReq)
	var kOut struct {
		RawSecret string `json:"raw_secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &kOut)

	// Fire 30 simultaneous requests against the $0.01 balance while upstream is blocked
	var ok200, pay402 atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"gpt-5.2-codex","messages":[{"role":"user","content":"hi"}]}`))
			req.Header.Set("Authorization", "Bearer "+kOut.RawSecret)
			w := httptest.NewRecorder()
			srv.ServeHTTP(w, req)
			switch w.Code {
			case http.StatusOK:
				ok200.Add(1)
			case http.StatusPaymentRequired:
				pay402.Add(1)
			default:
				t.Errorf("unexpected status %d: %s", w.Code, w.Body.String())
			}
		}()
	}

	// Wait briefly until the 2 admitted requests reach upstream, then release
	deadline := time.Now().Add(2 * time.Second)
	for entered.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	// Let remaining 28 hit the pre-reservation gate while the 2 are still in-flight
	time.Sleep(40 * time.Millisecond)
	close(release)
	wg.Wait()

	if ok200.Load() != 2 || pay402.Load() != 28 {
		t.Fatalf("anti-overdraft violation: expected 2 admitted & 28 rejected (402), got ok=%d 402=%d", ok200.Load(), pay402.Load())
	}

	// Now drain balance to zero via a zero-balance user and verify 402 -> live credit -> immediate 200
	zReq := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewBufferString(`{"username":"zerobal","email":"zero@norn.dev","password":"ZeroPassword123!","role":"developer","tenant_group":"default","quota_usd":10,"initial_balance_usd":0}`))
	zReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, zReq)
	var zeroUser struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &zeroUser)

	zLogin := httptest.NewRecorder()
	srv.ServeHTTP(zLogin, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"login":"zerobal","password":"ZeroPassword123!"}`)))
	zCookie := zLogin.Result().Cookies()[0]

	zkReq := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewBufferString(`{"name":"zero-key","tenant_group":"default","allowed_models":["*"],"cap_usd":0,"rpm_limit":1000}`))
	zkReq.AddCookie(zCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, zkReq)
	var zkOut struct {
		RawSecret string `json:"raw_secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &zkOut)

	// $0 balance -> immediate 402
	gw0 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"gpt-5.2-codex","messages":[{"role":"user","content":"hi"}]}`))
	gw0.Header.Set("Authorization", "Bearer "+zkOut.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, gw0)
	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 for $0 balance user, got %d: %s", rec.Code, rec.Body.String())
	}

	// Admin credits $5 -> live quotaLedger updated immediately -> next call succeeds 200
	credReq := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+zeroUser.ID+"/credit", bytes.NewBufferString(`{"amount_usd":5,"reference":"topup-live"}`))
	credReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, credReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("credit grant failed: %d", rec.Code)
	}

	gw1 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"gpt-5.2-codex","messages":[{"role":"user","content":"hi"}]}`))
	gw1.Header.Set("Authorization", "Bearer "+zkOut.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, gw1)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 immediately after live credit grant, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestConcurrentCappedKeyAntiOverdraft402 verifies capped keys running on the sharded in-memory ledger
// strictly prevent concurrent overspend across 25 simultaneous in-flight requests.
func TestConcurrentCappedKeyAntiOverdraft402(t *testing.T) {
	release := make(chan struct{})
	var entered atomic.Int32
	mockUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered.Add(1)
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"c_cap","object":"chat.completion","model":"gpt-5.2-codex","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	}))
	defer mockUp.Close()

	srv := newE2EServer(t, true)
	adminCookie, _ := setupRootAdmin(t, srv)

	chReq := httptest.NewRequest(http.MethodPost, "/api/v1/channels", bytes.NewBufferString(`{"name":"Cap-Up","provider":"openai","protocol":"openai_chat","base_url":"`+mockUp.URL+`","api_key":"sk-cap","groups":["enterprise"],"models":["*"],"status":"healthy","priority":10,"weight":100}`))
	chReq.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, chReq)

	// Rich user ($100), but key cap is strictly $0.01 (2 x $0.005 holds)
	kReq := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewBufferString(`{"name":"strict-cap","tenant_group":"enterprise","allowed_models":["*"],"cap_usd":0.01,"rpm_limit":1000}`))
	kReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, kReq)
	var kOut struct {
		RawSecret string `json:"raw_secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &kOut)

	var ok200, pay402 atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 25; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"gpt-5.2-codex","messages":[{"role":"user","content":"hi"}]}`))
			req.Header.Set("Authorization", "Bearer "+kOut.RawSecret)
			w := httptest.NewRecorder()
			srv.ServeHTTP(w, req)
			switch w.Code {
			case http.StatusOK:
				ok200.Add(1)
			case http.StatusPaymentRequired:
				pay402.Add(1)
			default:
				t.Errorf("unexpected status %d: %s", w.Code, w.Body.String())
			}
		}()
	}

	deadline := time.Now().Add(2 * time.Second)
	for entered.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(40 * time.Millisecond)
	close(release)
	wg.Wait()

	if ok200.Load() != 2 || pay402.Load() != 23 {
		t.Fatalf("capped key anti-overdraft violation: expected 2 ok & 23 rejected (402), got ok=%d 402=%d", ok200.Load(), pay402.Load())
	}
}

// TestOverloadSheddingMaxInFlight503 verifies lock-free admission shedding returns 503 + Retry-After
// in the correct OpenAI or Anthropic error shape when in-flight concurrency exceeds MaxInFlight.
func TestOverloadSheddingMaxInFlight503(t *testing.T) {
	release := make(chan struct{})
	var entered atomic.Int32
	mockUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered.Add(1)
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_ok","type":"message","role":"assistant","model":"claude-sonnet-4-6","stop_reason":"end_turn","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":10,"output_tokens":5}}`))
	}))
	defer mockUp.Close()

	cfg := config.Config{
		Addr:                  "127.0.0.1:0",
		PublicOrigin:          "http://localhost:3080",
		SiteName:              "Norn Shed",
		Env:                   "test",
		DataFile:              filepath.Join(t.TempDir(), "shed.db"),
		MasterKey:             "test-master-key-overload-shed-32b",
		AllowPrivateUpstreams: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")},
		MaxBodyBytes:          10 << 20,
		MaxInFlight:           2,
	}
	st, err := storage.Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("storage.Open failed: %v", err)
	}
	defer st.Close()
	srv, err := New(cfg, st)
	if err != nil {
		t.Fatalf("server.New failed: %v", err)
	}

	adminCookie, _ := setupRootAdmin(t, srv)
	chReq := httptest.NewRequest(http.MethodPost, "/api/v1/channels", bytes.NewBufferString(`{"name":"Ant-Up","provider":"anthropic","protocol":"anthropic_messages","base_url":"`+mockUp.URL+`","api_key":"sk-ant","groups":["enterprise"],"models":["*"],"status":"healthy","priority":10,"weight":100}`))
	chReq.AddCookie(adminCookie)
	srv.ServeHTTP(httptest.NewRecorder(), chReq)

	kReq := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewBufferString(`{"name":"shed-key","tenant_group":"enterprise","allowed_models":["*"],"cap_usd":0,"rpm_limit":1000}`))
	kReq.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, kReq)
	var kOut struct {
		RawSecret string `json:"raw_secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &kOut)

	var ok200, shed503, claudeOverload atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewBufferString(`{"model":"claude-sonnet-4-6","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`))
			req.Header.Set("x-api-key", kOut.RawSecret)
			w := httptest.NewRecorder()
			srv.ServeHTTP(w, req)
			switch w.Code {
			case http.StatusOK:
				ok200.Add(1)
			case http.StatusServiceUnavailable:
				shed503.Add(1)
				if w.Header().Get("Retry-After") == "1" && strings.Contains(w.Body.String(), `"overloaded_error"`) {
					claudeOverload.Add(1)
				}
			default:
				t.Errorf("unexpected status %d: %s", w.Code, w.Body.String())
			}
		}()
	}

	deadline := time.Now().Add(2 * time.Second)
	for entered.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(40 * time.Millisecond)
	close(release)
	wg.Wait()

	if ok200.Load() != 2 || shed503.Load() != 4 || claudeOverload.Load() != 4 {
		t.Fatalf("overload shedding mismatch: expected 2 ok & 4 Anthropic 503s, got ok=%d 503=%d claude_err=%d",
			ok200.Load(), shed503.Load(), claudeOverload.Load())
	}
}

// TestSSEKeepAlivePingOnSilentUpstream verifies that long silent thinking pauses emit
// SSE ": keep-alive\n\n" comments cleanly without data races and stop immediately on completion.
func TestSSEKeepAlivePingOnSilentUpstream(t *testing.T) {
	mockUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fl, _ := w.(http.Flusher)
		if fl != nil {
			fl.Flush()
		}
		// Simulate silent thinking pause longer than 30ms ping interval
		time.Sleep(110 * time.Millisecond)
		_, _ = w.Write([]byte("data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"done\"}}]}\n\ndata: [DONE]\n\n"))
		if fl != nil {
			fl.Flush()
		}
	}))
	defer mockUp.Close()

	rec := httptest.NewRecorder()
	req := relay.CanonicalRequest{
		InboundProtocol: domain.ProtocolOpenAIChat,
		Model:           "gpt-5.2-codex",
		Stream:          true,
		Messages:        []relay.CanonicalMessage{{Role: "user", Content: "think"}},
		Pipeline:        relay.PipelineOptions{SSEPingIntervalMs: 30},
	}
	ch := domain.Channel{
		ID:           "ch_sse",
		Name:         "SSE-Silent",
		Protocol:     domain.ProtocolOpenAIChat,
		BaseURL:      mockUp.URL,
		EncryptedKey: "plain",
		Status:       domain.ChannelHealthy,
	}
	res := relay.Forward(context.Background(), mockUp.Client(), rec, "req_ka", req, []domain.Channel{ch}, 0, func(s string) (string, error) {
		return "sk-test", nil
	}, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 SSE result, got %d (%s)", res.StatusCode, res.ErrorSummary)
	}
	body := rec.Body.String()
	if !strings.Contains(body, ": keep-alive\n\n") || !strings.Contains(body, `"content":"done"`) {
		t.Fatalf("expected keep-alive ping and final content in SSE body, got %q", body)
	}
}

// TestTieredPriorityOverloadShedding verifies that above 80% of MaxInFlight, default/free traffic
// is shed with 503 while enterprise traffic continues to be served cleanly.
func TestTieredPriorityOverloadShedding(t *testing.T) {
	release := make(chan struct{})
	var entered atomic.Int32
	mockUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Block") == "1" {
			entered.Add(1)
			<-release
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"c_tier","object":"chat.completion","model":"gpt-5.2-codex","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	}))
	defer mockUp.Close()

	cfg := config.Config{
		Addr:                  "127.0.0.1:0",
		PublicOrigin:          "http://localhost:3080",
		SiteName:              "Norn Tier",
		Env:                   "test",
		DataFile:              filepath.Join(t.TempDir(), "tier.db"),
		MasterKey:             "test-master-key-tiered-shed-32byt",
		AllowPrivateUpstreams: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")},
		MaxBodyBytes:          10 << 20,
		MaxInFlight:           10, // 85% = 9 in-flight -> sheds default (>80%) while admitting enterprise (<=100%)
	}
	st, err := storage.Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("storage.Open failed: %v", err)
	}
	defer st.Close()
	srv, err := New(cfg, st)
	if err != nil {
		t.Fatalf("server.New failed: %v", err)
	}

	adminCookie, _ := setupRootAdmin(t, srv)
	chReq := httptest.NewRequest(http.MethodPost, "/api/v1/channels", bytes.NewBufferString(`{"name":"Tier-Up","provider":"openai","protocol":"openai_chat","base_url":"`+mockUp.URL+`","api_key":"sk-tier","groups":["enterprise","default"],"models":["*"],"status":"healthy","priority":10,"weight":100}`))
	chReq.AddCookie(adminCookie)
	srv.ServeHTTP(httptest.NewRecorder(), chReq)

	// Create 1 enterprise key & 1 default-tier key
	entKeyReq := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewBufferString(`{"name":"ent-key","tenant_group":"enterprise","allowed_models":["*"],"cap_usd":0,"rpm_limit":1000}`))
	entKeyReq.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, entKeyReq)
	var entKey struct{ RawSecret string `json:"raw_secret"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &entKey)

	defKeyReq := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewBufferString(`{"name":"def-key","tenant_group":"default","allowed_models":["*"],"cap_usd":0,"rpm_limit":1000}`))
	defKeyReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, defKeyReq)
	var defKey struct{ RawSecret string `json:"raw_secret"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &defKey)

	// Hold 8 slots (80% saturated); 9th request brings utilization to 90% (>80%!)
	srv.inFlight.Store(8)
	defer srv.inFlight.Store(0)

	// Default-tier request at 90% utilization MUST be shed with 503
	defReq := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"gpt-5.2-codex","messages":[{"role":"user","content":"hi"}]}`))
	defReq.Header.Set("Authorization", "Bearer "+defKey.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, defReq)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected default-tier request shed with 503 at 90%% load, got %d: %s", rec.Code, rec.Body.String())
	}

	// Enterprise-tier request at 90% utilization MUST still succeed 200 OK
	entReq := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"gpt-5.2-codex","messages":[{"role":"user","content":"hi"}]}`))
	entReq.Header.Set("Authorization", "Bearer "+entKey.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, entReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected enterprise-tier request admitted (200) at 90%% load, got %d: %s", rec.Code, rec.Body.String())
	}
	close(release)
	_ = entered.Load()
}
