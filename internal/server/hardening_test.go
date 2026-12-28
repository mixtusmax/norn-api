package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mixtusmax/norn-api/internal/config"
	"github.com/mixtusmax/norn-api/internal/storage"
)

func TestHardeningPrepaidBalanceDeductionTrustedProxyAndCacheHeaders(t *testing.T) {
	mockUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// 100K input @ $3/1M ($0.30) + 100K output @ $15/1M ($1.50) * 0.85 enterprise = $1.53
		_, _ = w.Write([]byte(`{"id":"c_bal","object":"chat.completion","model":"claude-sonnet-4-6","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":100000,"completion_tokens":100000}}`))
	}))
	defer mockUp.Close()

	webDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(webDir, "assets"), 0o755)
	_ = os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<!doctype html><html></html>"), 0o644)
	_ = os.WriteFile(filepath.Join(webDir, "assets", "app-abc123.js"), []byte("console.log(1);"), 0o644)

	cfg := config.Config{
		Addr:                  "127.0.0.1:0",
		PublicOrigin:          "http://localhost:3080",
		SiteName:              "Norn API",
		Env:                   "test",
		DataFile:              filepath.Join(t.TempDir(), "norn-hardening.db"),
		MasterKey:             "test-master-key-for-hardening-32b",
		AllowPrivateUpstreams: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")},
		TrustedProxies:        []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
		MaxBodyBytes:          10 << 20,
		WebDir:                webDir,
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

	// 1. Setup root admin ($100.00 balance) from trusted proxy 10.1.2.3 forwarding real client 203.0.113.9
	setupReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", bytes.NewBufferString(`{"username":"rootops","email":"ops@norn.dev","password":"StrongPassword123!","site_name":"Norn API"}`))
	setupReq.RemoteAddr = "10.1.2.3:54321"
	setupReq.Header.Set("X-Forwarded-For", "203.0.113.9, 10.1.2.3")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, setupReq)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d %s", rec.Code, rec.Body.String())
	}
	adminCookie := rec.Result().Cookies()[0]

	// Verify audit log captured real forwarded client IP (203.0.113.9), NOT proxy IP 10.1.2.3
	secReq := httptest.NewRequest(http.MethodGet, "/api/v1/security", nil)
	secReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, secReq)
	if !strings.Contains(rec.Body.String(), `"ip_addr":"203.0.113.9"`) {
		t.Fatalf("expected trusted proxy real IP 203.0.113.9 in security session/audit, got %s", rec.Body.String())
	}

	// Verify untrusted direct peer cannot spoof X-Forwarded-For
	spoofLogin := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"login":"rootops","password":"StrongPassword123!"}`))
	spoofLogin.RemoteAddr = "198.51.100.7:4444"
	spoofLogin.Header.Set("X-Forwarded-For", "1.2.3.4")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, spoofLogin)
	if rec.Code != http.StatusOK {
		t.Fatalf("login failed: %d", rec.Code)
	}
	secReq2 := httptest.NewRequest(http.MethodGet, "/api/v1/security", nil)
	secReq2.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, secReq2)
	if !strings.Contains(rec.Body.String(), `"ip_addr":"198.51.100.7"`) || strings.Contains(rec.Body.String(), `"ip_addr":"1.2.3.4"`) {
		t.Fatalf("untrusted peer spoofed X-Forwarded-For: %s", rec.Body.String())
	}

	// 2. Verify real prepaid balance deduction on uncapped key + immediate read-after-write consistency
	chReq := httptest.NewRequest(http.MethodPost, "/api/v1/channels", bytes.NewBufferString(`{"name":"Up","provider":"openai","protocol":"openai_chat","base_url":"`+mockUp.URL+`","api_key":"sk-up","groups":["enterprise"],"models":["*"],"status":"healthy","priority":10,"weight":100}`))
	chReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, chReq)

	kReq := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewBufferString(`{"name":"uncapped","tenant_group":"enterprise","allowed_models":["*"],"cap_usd":0,"rpm_limit":120}`))
	kReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, kReq)
	var kOut struct {
		RawSecret string `json:"raw_secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &kOut)

	gwReq := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"hi"}]}`))
	gwReq.Header.Set("Authorization", "Bearer "+kOut.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, gwReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("gateway call failed: %d %s", rec.Code, rec.Body.String())
	}

	// Immediately query /api/v1/wallet -> batch flusher must flush synchronously and balance must be $100 - $1.53 = $98.47!
	walReq := httptest.NewRequest(http.MethodGet, "/api/v1/wallet", nil)
	walReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, walReq)
	var wal struct {
		BalanceUSD float64 `json:"balance_usd"`
		SpentUSD   float64 `json:"spent_usd"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &wal)
	if wal.SpentUSD != 1.53 || wal.BalanceUSD != 98.47 {
		t.Fatalf("expected balance $98.47 and spent $1.53 after call, got balance=$%.4f spent=$%.4f", wal.BalanceUSD, wal.SpentUSD)
	}

	// 3. Static asset immutable Cache-Control vs index.html no-cache
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/app-abc123.js", nil))
	if !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("expected immutable Cache-Control on /assets/*, got %q", rec.Header().Get("Cache-Control"))
	}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/overview", nil))
	if rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("expected no-cache on SPA index.html, got %q", rec.Header().Get("Cache-Control"))
	}
}
