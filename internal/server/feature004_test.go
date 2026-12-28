package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/mixtusmax/norn-api/internal/config"
	"github.com/mixtusmax/norn-api/internal/storage"
)

func newE2EServerWithMetricsToken(t *testing.T, allowLoopback bool, metricsToken string) *Server {
	t.Helper()
	cfg := config.Config{
		Addr:            "127.0.0.1:0",
		PublicOrigin:    "http://localhost:3080",
		SiteName:        "Norn API",
		Env:             "test",
		DataFile:        filepath.Join(t.TempDir(), "norn-f004.db"),
		MasterKey:       "test-master-key-for-f004-suite-32b!",
		FailoverBudget:  2,
		StickyWindowSec: 900,
		MaxBodyBytes:    10 << 20,
		MetricsToken:    metricsToken,
	}
	if allowLoopback {
		cfg.AllowPrivateUpstreams = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	}
	st, err := storage.Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("storage.Open failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srv, err := New(cfg, st)
	if err != nil {
		t.Fatalf("server.New failed: %v", err)
	}
	return srv
}

// SC-001, SC-002, SC-003, SC-004: Model Pricing CRUD, Prometheus /metrics auth & counters,
// SSRF-safe HMAC-SHA256 Alert Webhooks + probe-all state transitions, and formula-safe CSV/JSON exports.
func TestFeature004OpsPricingMetricsAlertsAndExports(t *testing.T) {
	// Mock upstream that can flip between healthy (200) and failing (503)
	var upFail atomic.Bool
	mockUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			if upFail.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":[]}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"c_1","object":"chat.completion","model":"norn-custom-1","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":100000,"completion_tokens":50000}}`))
	}))
	defer mockUp.Close()

	// Mock alert webhook receiver verifying cryptographic HMAC-SHA256 signature
	var (
		hookMu       sync.Mutex
		hookEvents   []string
		hookVerified int
	)
	const webhookSecret = "whsec_norn_super_secret_004"
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ts := r.Header.Get("X-Norn-Timestamp")
		sig := r.Header.Get("X-Norn-Signature")
		ev := r.Header.Get("X-Norn-Event")

		mac := hmac.New(sha256.New, []byte(webhookSecret))
		mac.Write([]byte(ts))
		mac.Write([]byte("."))
		mac.Write(body)
		wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if sig != wantSig {
			t.Errorf("invalid webhook HMAC signature: got %q want %q", sig, wantSig)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		hookMu.Lock()
		hookEvents = append(hookEvents, ev)
		hookVerified++
		hookMu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer hookSrv.Close()

	// 0. Verify SSRF protection rejects private webhook URL when AllowPrivateUpstreams is empty
	strictSrv := newE2EServerWithMetricsToken(t, false, "prom-secret")
	strictCookie, _ := setupRootAdmin(t, strictSrv)
	ssrfReq := httptest.NewRequest(http.MethodPut, "/api/v1/settings", bytes.NewBufferString(`{"site_name":"Norn","public_origin":"http://localhost:3080","alert_webhook_url":"`+hookSrv.URL+`"}`))
	ssrfReq.AddCookie(strictCookie)
	rec := httptest.NewRecorder()
	strictSrv.ServeHTTP(rec, ssrfReq)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("SC-003 SSRF violation: expected 400 rejecting private webhook URL, got %d: %s", rec.Code, rec.Body.String())
	}

	// Main test server (with loopback allowlisted for mock upstream & mock webhook)
	srv := newE2EServerWithMetricsToken(t, true, "prom-secret-token")
	adminCookie, _ := setupRootAdmin(t, srv)

	// Create non-admin developer account for RBAC & export scoping checks
	devCreate := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewBufferString(`{"username":"devbob","email":"bob@norn.dev","password":"BobPassword123!","role":"developer","tenant_group":"default","quota_usd":0,"initial_balance_usd":5}`))
	devCreate.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, devCreate)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create dev user failed: %d", rec.Code)
	}
	devLogin := httptest.NewRecorder()
	srv.ServeHTTP(devLogin, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"login":"devbob","password":"BobPassword123!"}`)))
	devCookie := devLogin.Result().Cookies()[0]

	// SC-001: Non-admin model creation rejected (403); Admin creates custom model ($10/1M in, $20/1M out)
	forbidModel := httptest.NewRequest(http.MethodPost, "/api/v1/models", bytes.NewBufferString(`{"id":"norn-custom-1","provider":"Custom","context_window":"64K","input_per_1m_usd":10,"output_per_1m_usd":20}`))
	forbidModel.AddCookie(devCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, forbidModel)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin model creation, got %d", rec.Code)
	}

	addModel := httptest.NewRequest(http.MethodPost, "/api/v1/models", bytes.NewBufferString(`{"id":"norn-custom-1","provider":"Custom","context_window":"64K","input_per_1m_usd":10,"output_per_1m_usd":20,"cache_read_per_1m_usd":1,"cache_write_per_1m_usd":12,"capabilities":["Tools"],"protocols":["OpenAI Chat"]}`))
	addModel.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, addModel)
	if rec.Code != http.StatusCreated {
		t.Fatalf("admin create model expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// Register channel + API key with formula-leading name "=SUM(A1)" to verify CSV formula neutralization!
	chReq := httptest.NewRequest(http.MethodPost, "/api/v1/channels", bytes.NewBufferString(`{"name":"Custom-Up","provider":"openai","protocol":"openai_chat","base_url":"`+mockUp.URL+`","api_key":"sk-up","groups":["enterprise","default"],"models":["norn-custom-1"],"status":"healthy","priority":10,"weight":100}`))
	chReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, chReq)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create channel failed: %d", rec.Code)
	}

	kReq := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewBufferString(`{"name":"=CMD|evil","tenant_group":"default","allowed_models":["*"],"cap_usd":50,"rpm_limit":120}`))
	kReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, kReq)
	var kOut struct {
		RawSecret string `json:"raw_secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &kOut)

	// Invoke custom model: 100K input @ $10/1M ($1.00) + 50K output @ $20/1M ($1.00) = $2.00 exact!
	gwReq := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"norn-custom-1","messages":[{"role":"user","content":"hi"}]}`))
	gwReq.Header.Set("Authorization", "Bearer "+kOut.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, gwReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("custom model gateway invoke expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Update custom model price and then delete it cleanly
	updModel := httptest.NewRequest(http.MethodPut, "/api/v1/models/norn-custom-1", bytes.NewBufferString(`{"provider":"Custom","context_window":"128K","input_per_1m_usd":5,"output_per_1m_usd":15}`))
	updModel.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, updModel)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"input_per_1m_usd":5`) {
		t.Fatalf("update model failed: %d %s", rec.Code, rec.Body.String())
	}

	delModel := httptest.NewRequest(http.MethodDelete, "/api/v1/models/norn-custom-1", nil)
	delModel.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, delModel)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete model expected 200, got %d", rec.Code)
	}

	// SC-002: Prometheus /metrics auth (401 unauth, 200 Bearer token, 200 Admin cookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("SC-002 violation: unauthenticated /metrics expected 401, got %d", rec.Code)
	}

	mReq := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	mReq.Header.Set("Authorization", "Bearer prom-secret-token")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, mReq)
	if rec.Code != http.StatusOK ||
		!strings.Contains(rec.Header().Get("Content-Type"), "text/plain; version=0.0.4") ||
		!strings.Contains(rec.Body.String(), "norn_gateway_requests_total 1") ||
		!strings.Contains(rec.Body.String(), "norn_gateway_spend_micros_total 2000000") {
		t.Fatalf("SC-002 violation: unexpected /metrics response %d:\n%s", rec.Code, rec.Body.String())
	}

	// SC-003: Configure signed alert webhook, verify blank secret preserves encryption, test alert + probe-all transitions
	setReq := httptest.NewRequest(http.MethodPut, "/api/v1/settings", bytes.NewBufferString(`{
		"site_name":"Norn API","public_origin":"http://localhost:3080","retry_budget":2,"sticky_window_sec":900,
		"enable_failover":true,"preserve_cache_breakpoints":true,"model_alias_rewrite":true,
		"strict_tool_schema":true,"strip_reasoning_legacy":false,"zero_log_pii_redaction":true,
		"health_probe_interval_sec":60,"alert_webhook_url":"`+hookSrv.URL+`","alert_webhook_secret":"`+webhookSecret+`","alert_low_balance_usd":10
	}`))
	setReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, setReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"alert_webhook_secret_set":true`) || strings.Contains(rec.Body.String(), webhookSecret) {
		t.Fatalf("settings webhook save failed or leaked secret: %d %s", rec.Code, rec.Body.String())
	}

	// Blank follow-up save must preserve encrypted secret!
	setReq2 := httptest.NewRequest(http.MethodPut, "/api/v1/settings", bytes.NewBufferString(`{
		"site_name":"Norn API","public_origin":"http://localhost:3080","retry_budget":2,"sticky_window_sec":900,
		"enable_failover":true,"preserve_cache_breakpoints":true,"model_alias_rewrite":true,
		"strict_tool_schema":true,"strip_reasoning_legacy":false,"zero_log_pii_redaction":true,
		"health_probe_interval_sec":60,"alert_webhook_url":"`+hookSrv.URL+`","alert_low_balance_usd":10
	}`))
	setReq2.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, setReq2)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"alert_webhook_secret_set":true`) {
		t.Fatalf("blank secret update should preserve existing encrypted secret: %s", rec.Body.String())
	}

	// Send Test Alert
	testAlert := httptest.NewRequest(http.MethodPost, "/api/v1/alerts/test", nil)
	testAlert.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, testAlert)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"success":true`) {
		t.Fatalf("test alert expected 200 success, got %d: %s", rec.Code, rec.Body.String())
	}

	// Flip upstream to failing -> probe-all triggers channel.degraded alert; flip back -> channel.recovered!
	upFail.Store(true)
	p1 := httptest.NewRequest(http.MethodPost, "/api/v1/channels/probe-all", nil)
	p1.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, p1)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"probed":1`) {
		t.Fatalf("probe-all degraded failed: %d %s", rec.Code, rec.Body.String())
	}

	upFail.Store(false)
	p2 := httptest.NewRequest(http.MethodPost, "/api/v1/channels/probe-all", nil)
	p2.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, p2)
	if rec.Code != http.StatusOK {
		t.Fatalf("probe-all recovery failed: %d", rec.Code)
	}

	hookMu.Lock()
	gotEvents := append([]string(nil), hookEvents...)
	gotVerified := hookVerified
	hookMu.Unlock()
	if gotVerified != 3 || strings.Join(gotEvents, ",") != "alert.test,channel.degraded,channel.recovered" {
		t.Fatalf("SC-003 violation: expected 3 HMAC-verified events [alert.test,channel.degraded,channel.recovered], got verified=%d events=%v", gotVerified, gotEvents)
	}

	histReq := httptest.NewRequest(http.MethodGet, "/api/v1/alerts/history", nil)
	histReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, histReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "channel.recovered") {
		t.Fatalf("alerts history missing recorded events: %d %s", rec.Code, rec.Body.String())
	}

	// SC-004: Formula-safe CSV export + tenant scoping
	csvAdmin := httptest.NewRequest(http.MethodGet, "/api/v1/logs/export?format=csv", nil)
	csvAdmin.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, csvAdmin)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "'=CMD|evil") {
		t.Fatalf("SC-004 violation: expected CSV formula neutralization for '=CMD|evil', got %d:\n%s", rec.Code, rec.Body.String())
	}

	// Developer cannot see admin's logs in CSV export
	csvDev := httptest.NewRequest(http.MethodGet, "/api/v1/logs/export?format=csv", nil)
	csvDev.AddCookie(devCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, csvDev)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "norn-custom-1") {
		t.Fatalf("SC-004 tenant isolation violation: dev saw admin logs in export:\n%s", rec.Body.String())
	}

	// Wallet JSON export works for developer
	walExp := httptest.NewRequest(http.MethodGet, "/api/v1/wallet/export?format=json", nil)
	walExp.AddCookie(devCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, walExp)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"username":"devbob"`) {
		t.Fatalf("wallet export failed: %d %s", rec.Code, rec.Body.String())
	}
}
