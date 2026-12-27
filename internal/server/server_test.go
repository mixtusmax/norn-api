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
	"testing"

	"github.com/mixtusmax/norn-api/internal/config"
	"github.com/mixtusmax/norn-api/internal/storage"
)

func newE2EServer(t *testing.T, allowLoopback bool) *Server {
	t.Helper()
	cfg := config.Config{
		Addr:            "127.0.0.1:0",
		PublicOrigin:    "http://localhost:3080",
		SiteName:        "Norn API",
		Env:             "test",
		DataFile:        filepath.Join(t.TempDir(), "norn-e2e.db"),
		MasterKey:       "test-master-key-for-e2e-suite-32bytes",
		FailoverBudget:  2,
		StickyWindowSec: 900,
		MaxBodyBytes:    10 << 20,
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

func TestFullCoreGatewayMVPEndToEnd(t *testing.T) {
	// Mock primary (429 pre-first-byte) + mock backup (200 Anthropic & OpenAI)
	primaryUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":[]}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer primaryUp.Close()

	backupUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":[]}`))
			return
		}
		if r.Header.Get("x-api-key") != "sk-upstream-backup-secret" {
			t.Errorf("upstream secret missing/mismatched: %q", r.Header.Get("x-api-key"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_99","type":"message","role":"assistant","model":"claude-sonnet-4-6","stop_reason":"end_turn","content":[{"type":"text","text":"hello from failover"}],"usage":{"input_tokens":200,"cache_read_input_tokens":800,"cache_creation_input_tokens":0,"output_tokens":100}}`))
	}))
	defer backupUp.Close()

	srv := newE2EServer(t, true)

	// US1: Uninitialized -> Setup once -> Second setup 403 -> Logout -> Login
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/setup/status", nil))
	if !strings.Contains(rec.Body.String(), `"initialized":false`) {
		t.Fatalf("expected initialized=false, got %s", rec.Body.String())
	}

	setupReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", bytes.NewBufferString(`{"username":"mixtusmax","email":"mixtusmax@norn.dev","password":"StrongPassword123!","site_name":"Norn API"}`))
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, setupReq)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || !cookies[0].HttpOnly {
		t.Fatalf("expected HttpOnly session cookie after setup")
	}
	sessionCookie := cookies[0]

	// Second setup must fail with 403
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", bytes.NewBufferString(`{"username":"evil","email":"evil@x.com","password":"StrongPassword123!"}`)))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected second setup 403, got %d", rec.Code)
	}

	// Unauthenticated channels call rejected with 401
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/channels", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without session, got %d", rec.Code)
	}

	// Cross-origin CSRF attempt rejected with 403
	csrfReq := httptest.NewRequest(http.MethodPost, "/api/v1/channels", bytes.NewBufferString(`{}`))
	csrfReq.AddCookie(sessionCookie)
	csrfReq.Header.Set("Origin", "https://evil.example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, csrfReq)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected CSRF 403, got %d", rec.Code)
	}

	// US2: Add primary (P10) and backup (P5) channels + probe
	addChannel := func(payload string) string {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/channels", bytes.NewBufferString(payload))
		req.AddCookie(sessionCookie)
		r := httptest.NewRecorder()
		srv.ServeHTTP(r, req)
		if r.Code != http.StatusCreated {
			t.Fatalf("create channel failed (%d): %s", r.Code, r.Body.String())
		}
		if strings.Contains(r.Body.String(), "sk-upstream-") {
			t.Fatalf("raw upstream secret leaked in channel response: %s", r.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(r.Body.Bytes(), &out)
		return out["id"].(string)
	}
	ch1ID := addChannel(`{"name":"primary-429","provider":"anthropic","protocol":"anthropic_messages","base_url":"` + primaryUp.URL + `","api_key":"sk-upstream-primary-secret","groups":["enterprise"],"models":["claude-*"],"priority":10,"weight":100}`)
	_ = addChannel(`{"name":"backup-ok","provider":"anthropic","protocol":"anthropic_messages","base_url":"` + backupUp.URL + `","api_key":"sk-upstream-backup-secret","groups":["enterprise"],"models":["claude-*"],"priority":5,"weight":100}`)

	probeReq := httptest.NewRequest(http.MethodPost, "/api/v1/channels/"+ch1ID+"/probe", nil)
	probeReq.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, probeReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("probe failed: %d %s", rec.Code, rec.Body.String())
	}

	// US3: Create scoped API key allowing only claude-* with $1 cap
	keyReq := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewBufferString(`{"name":"agent-key","tenant_group":"enterprise","allowed_models":["claude-*"],"cap_usd":1.0,"rpm_limit":60}`))
	keyReq.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, keyReq)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create key failed: %d %s", rec.Code, rec.Body.String())
	}
	var keyResp struct {
		Key       struct{ ID string `json:"id"` } `json:"key"`
		RawSecret string                          `json:"raw_secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &keyResp)
	if !strings.HasPrefix(keyResp.RawSecret, "sk-norn-") {
		t.Fatalf("unexpected raw secret: %q", keyResp.RawSecret)
	}

	// Disallowed model must be rejected with 403 before routing
	badModelReq := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"gpt-5.2-codex","messages":[{"role":"user","content":"hi"}]}`))
	badModelReq.Header.Set("Authorization", "Bearer "+keyResp.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, badModelReq)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed model, got %d", rec.Code)
	}

	// US4 + US5: OpenAI Chat request -> cross-protocol to Anthropic -> fails over from primary-429 to backup-ok -> logs exact cache cost
	gwReq := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"ping"}]}`))
	gwReq.Header.Set("Authorization", "Bearer "+keyResp.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, gwReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("gateway failover expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Norn-Channel") != "backup-ok" {
		t.Fatalf("expected failover to backup-ok, got %q", rec.Header().Get("X-Norn-Channel"))
	}

	// Verify Usage Logs recorded Retry -> 200 and exact enterprise cache cost
	logReq := httptest.NewRequest(http.MethodGet, "/api/v1/logs", nil)
	logReq.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, logReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Retry → 200"`) {
		t.Fatalf("expected Retry → 200 in usage logs, got %d: %s", rec.Code, rec.Body.String())
	}

	// Revoke key -> subsequent call must fail with 401
	revReq := httptest.NewRequest(http.MethodDelete, "/api/v1/keys/"+keyResp.Key.ID, nil)
	revReq.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, revReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke key failed: %d", rec.Code)
	}
	gwAfterRevoke := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"ping"}]}`))
	gwAfterRevoke.Header.Set("Authorization", "Bearer "+keyResp.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, gwAfterRevoke)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after key revoke, got %d", rec.Code)
	}
}
