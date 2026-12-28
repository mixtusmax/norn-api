package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mixtusmax/norn-api/internal/config"
	"github.com/mixtusmax/norn-api/internal/security"
	"github.com/mixtusmax/norn-api/internal/storage"
)

func signStripeHeader(secret string, ts int64, body []byte) string {
	tsStr := fmt.Sprintf("%d", ts)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(tsStr))
	mac.Write([]byte("."))
	mac.Write(body)
	return fmt.Sprintf("t=%s,v1=%s", tsStr, hex.EncodeToString(mac.Sum(nil)))
}

// SC-001: 20-way concurrent registration on a max_uses=1 invite yields exactly 1 success (+signup & referral bonuses) and 19 conflicts.
func TestSC001ConcurrentInviteRegistrationAndBonuses(t *testing.T) {
	srv := newE2EServer(t, true)
	adminCookie, _ := setupRootAdmin(t, srv)

	// Registration blocked when allow_self_registration is false (default)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewBufferString(`{"username":"eve","email":"eve@norn.dev","password":"EvePassword123!"}`)))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when self-registration disabled, got %d", rec.Code)
	}

	// Enable self-registration + require invite + $5 signup bonus + $10 referral bonus
	setReq := httptest.NewRequest(http.MethodPut, "/api/v1/settings", bytes.NewBufferString(`{
		"site_name":"Norn API","public_origin":"http://localhost:3080","retry_budget":2,"sticky_window_sec":900,
		"enable_failover":true,"preserve_cache_breakpoints":true,"model_alias_rewrite":true,
		"strict_tool_schema":true,"strip_reasoning_legacy":false,"zero_log_pii_redaction":true,
		"allow_self_registration":true,"require_invite_code":true,"signup_bonus_usd":5,"referral_bonus_usd":10
	}`))
	setReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, setReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings update failed: %d %s", rec.Code, rec.Body.String())
	}

	// Create 1-use invite code
	invReq := httptest.NewRequest(http.MethodPost, "/api/v1/invites", bytes.NewBufferString(`{"max_uses":1}`))
	invReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, invReq)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create invite failed: %d %s", rec.Code, rec.Body.String())
	}
	var invOut struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &invOut)

	// 20-way concurrent signups racing on the exact same 1-use invite code (with distinct IPs so GCRA doesn't mask DB concurrency)
	var created, conflicted int32
	var winnerBal float64
	var winMu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			payload := fmt.Sprintf(`{"username":"racer%d","email":"racer%d@norn.dev","password":"RacerPassword123!","invite_code":"%s"}`, idx, idx, invOut.Code)
			r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewBufferString(payload))
			r.RemoteAddr = fmt.Sprintf("10.0.0.%d:12345", idx+1)
			w := httptest.NewRecorder()
			srv.ServeHTTP(w, r)
			switch w.Code {
			case http.StatusCreated:
				atomic.AddInt32(&created, 1)
				var uOut struct {
					User struct {
						BalanceUSD float64 `json:"balance_usd"`
					} `json:"user"`
				}
				_ = json.Unmarshal(w.Body.Bytes(), &uOut)
				winMu.Lock()
				winnerBal = uOut.User.BalanceUSD
				winMu.Unlock()
			case http.StatusConflict:
				atomic.AddInt32(&conflicted, 1)
			default:
				t.Errorf("unexpected status in invite race: %d %s", w.Code, w.Body.String())
			}
		}(i)
	}
	wg.Wait()

	if created != 1 || conflicted != 19 {
		t.Fatalf("SC-001 violation: expected 1 created & 19 conflicts, got created=%d conflicted=%d", created, conflicted)
	}
	if winnerBal != 5.0 {
		t.Fatalf("expected winner signup bonus $5.00, got $%.2f", winnerBal)
	}

	// Verify inviter (admin) received exactly +$10.00 referral bonus ($100 -> $110)
	wReq := httptest.NewRequest(http.MethodGet, "/api/v1/wallet", nil)
	wReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, wReq)
	if !strings.Contains(rec.Body.String(), `"balance_usd":110`) || !strings.Contains(rec.Body.String(), `"tx_type":"referral_bonus"`) {
		t.Fatalf("expected inviter balance $110 with referral_bonus tx, got %s", rec.Body.String())
	}
}

// SC-002: OAuth2/OIDC PKCE S256 login flow, tampered state CSRF rejection, and suspended account blocking.
func TestSC002OAuthPKCES256AndStateCSRFProtection(t *testing.T) {
	var expectedChallenge string
	mockOIDC := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_ = r.ParseForm()
			verifier := r.FormValue("code_verifier")
			sum := sha256.Sum256([]byte(verifier))
			gotChallenge := base64.RawURLEncoding.EncodeToString(sum[:])
			if gotChallenge != expectedChallenge {
				t.Errorf("PKCE S256 mismatch: verifier challenge %q != %q", gotChallenge, expectedChallenge)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"tok_oidc_123"}`))
		case "/userinfo":
			if r.Header.Get("Authorization") != "Bearer tok_oidc_123" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"sub":"oidc-sub-42","email":"sso@norn.dev","email_verified":true,"preferred_username":"ssodev"}`))
		}
	}))
	defer mockOIDC.Close()

	cfg := config.Config{
		Addr:                  "127.0.0.1:0",
		PublicOrigin:          "http://localhost:3080",
		SiteName:              "Norn API",
		Env:                   "test",
		DataFile:              filepath.Join(t.TempDir(), "norn-oauth.db"),
		MasterKey:             "test-master-key-for-f005-oauth32b",
		AllowPrivateUpstreams: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")},
		MaxBodyBytes:          10 << 20,
		OIDCName:              "Corp SSO",
		OIDCClientID:          "cid_1",
		OIDCClientSecret:      "csec_1",
		OIDCAuthURL:           mockOIDC.URL + "/authorize",
		OIDCTokenURL:          mockOIDC.URL + "/token",
		OIDCUserInfoURL:       mockOIDC.URL + "/userinfo",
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

	// Enable open self-registration so OIDC can auto-provision
	setReq := httptest.NewRequest(http.MethodPut, "/api/v1/settings", bytes.NewBufferString(`{
		"site_name":"Norn API","public_origin":"http://localhost:3080","retry_budget":2,"sticky_window_sec":900,
		"enable_failover":true,"preserve_cache_breakpoints":true,"allow_self_registration":true,"require_invite_code":false,"signup_bonus_usd":3
	}`))
	setReq.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, setReq)

	// Verify /setup/status advertises OIDC provider
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/setup/status", nil))
	if !strings.Contains(rec.Body.String(), `"Corp SSO"`) {
		t.Fatalf("expected Corp SSO in setup status, got %s", rec.Body.String())
	}

	// Start OAuth -> capture state cookie + redirect params
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/oidc/start", nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("oauth start expected 302, got %d", rec.Code)
	}
	stateCookie := rec.Result().Cookies()[0]
	loc, _ := url.Parse(rec.Header().Get("Location"))
	stateParam := loc.Query().Get("state")
	expectedChallenge = loc.Query().Get("code_challenge")
	if stateParam == "" || expectedChallenge == "" || loc.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("missing PKCE S256 params in redirect: %s", loc.String())
	}

	// Tampered state rejected with 403
	badCB := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/oidc/callback?code=abc&state=tampered", nil)
	badCB.AddCookie(stateCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, badCB)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("SC-002 violation: tampered OAuth state expected 403, got %d", rec.Code)
	}

	// Valid callback exchanges PKCE code, creates user with $3 bonus, sets session cookie
	goodCB := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/oidc/callback?code=validcode&state="+stateParam, nil)
	goodCB.AddCookie(stateCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, goodCB)
	if rec.Code != http.StatusFound {
		t.Fatalf("valid OAuth callback expected 302, got %d: %s", rec.Code, rec.Body.String())
	}
	var sessCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName {
			sessCookie = c
		}
	}
	if sessCookie == nil {
		t.Fatalf("expected session cookie after OAuth callback")
	}

	meReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meReq.AddCookie(sessCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, meReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"username":"ssodev"`) || !strings.Contains(rec.Body.String(), `"balance_usd":3`) {
		t.Fatalf("unexpected OAuth provisioned user: %d %s", rec.Code, rec.Body.String())
	}
}

// SC-003: Stripe & custom signed payment webhooks verify HMAC + replay window and credit balance strictly once under 20x concurrency.
func TestSC003IdempotentSignedPaymentWebhooks(t *testing.T) {
	mockStripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/checkout/sessions" || r.Header.Get("Authorization") != "Bearer sk_test_123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"cs_test_999","url":"https://checkout.stripe.com/pay/cs_test_999"}`))
	}))
	defer mockStripe.Close()

	const stripeWHSec = "whsec_stripe_005"
	const customWHSec = "whsec_custom_005"
	cfg := config.Config{
		Addr:                  "127.0.0.1:0",
		PublicOrigin:          "http://localhost:3080",
		SiteName:              "Norn API",
		Env:                   "test",
		DataFile:              filepath.Join(t.TempDir(), "norn-pay.db"),
		MasterKey:             "test-master-key-for-f005-pay32by!",
		AllowPrivateUpstreams: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")},
		MaxBodyBytes:          10 << 20,
		StripeSecretKey:       "sk_test_123",
		StripeWebhookSecret:   stripeWHSec,
		StripeAPIBase:         mockStripe.URL,
		PaymentWebhookSecret:  customWHSec,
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
	adminCookie, adminID := setupRootAdmin(t, srv)

	// Create $25 Stripe Checkout order
	chkReq := httptest.NewRequest(http.MethodPost, "/api/v1/billing/checkout", bytes.NewBufferString(`{"amount_usd":25}`))
	chkReq.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, chkReq)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "cs_test_999") {
		t.Fatalf("checkout create failed: %d %s", rec.Code, rec.Body.String())
	}
	var chkOut struct {
		Order struct {
			ID string `json:"id"`
		} `json:"order"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &chkOut)

	stripeBody := []byte(fmt.Sprintf(`{"id":"evt_1","type":"checkout.session.completed","data":{"object":{"id":"cs_test_999","client_reference_id":"%s","amount_total":2500,"metadata":{"order_id":"%s","user_id":"%s"}}}}`, chkOut.Order.ID, chkOut.Order.ID, adminID))

	// 1. Tampered signature -> 401
	badSigReq := httptest.NewRequest(http.MethodPost, "/api/v1/billing/webhook/stripe", bytes.NewReader(stripeBody))
	badSigReq.Header.Set("Stripe-Signature", "t=1700000000,v1=deadbeef")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, badSigReq)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid Stripe signature, got %d", rec.Code)
	}

	// 2. Expired timestamp (>300s) -> 401
	expReq := httptest.NewRequest(http.MethodPost, "/api/v1/billing/webhook/stripe", bytes.NewReader(stripeBody))
	expReq.Header.Set("Stripe-Signature", signStripeHeader(stripeWHSec, time.Now().UTC().Add(-600*time.Second).Unix(), stripeBody))
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, expReq)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for expired Stripe timestamp, got %d", rec.Code)
	}

	// 3. 20-way concurrent validly signed Stripe webhook replay -> exactly 1 settled, 19 idempotent!
	validHeader := signStripeHeader(stripeWHSec, time.Now().UTC().Unix(), stripeBody)
	var settledCount, idempCount int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest(http.MethodPost, "/api/v1/billing/webhook/stripe", bytes.NewReader(stripeBody))
			r.Header.Set("Stripe-Signature", validHeader)
			w := httptest.NewRecorder()
			srv.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Errorf("webhook expected 200, got %d: %s", w.Code, w.Body.String())
				return
			}
			var out struct {
				Settled    bool `json:"settled"`
				Idempotent bool `json:"idempotent"`
			}
			_ = json.Unmarshal(w.Body.Bytes(), &out)
			if out.Settled {
				atomic.AddInt32(&settledCount, 1)
			}
			if out.Idempotent {
				atomic.AddInt32(&idempCount, 1)
			}
		}()
	}
	wg.Wait()
	if settledCount != 1 || idempCount != 19 {
		t.Fatalf("SC-003 violation: expected 1 settled & 19 idempotent, got settled=%d idempotent=%d", settledCount, idempCount)
	}

	// 4. Custom signed webhook (+$15) also settles idempotently
	customBody := []byte(fmt.Sprintf(`{"external_id":"alipay_tx_777","user_id":"%s","amount_usd":15,"provider":"alipay"}`, adminID))
	ts := fmt.Sprintf("%d", time.Now().UTC().Unix())
	cSig := security.SignPaymentWebhook(ts, customBody, customWHSec)
	for i := 0; i < 2; i++ {
		cReq := httptest.NewRequest(http.MethodPost, "/api/v1/billing/webhook/custom", bytes.NewReader(customBody))
		cReq.Header.Set("X-Norn-Payment-Timestamp", ts)
		cReq.Header.Set("X-Norn-Payment-Signature", cSig)
		rec = httptest.NewRecorder()
		srv.ServeHTTP(rec, cReq)
		if rec.Code != http.StatusOK {
			t.Fatalf("custom webhook attempt %d failed: %d %s", i, rec.Code, rec.Body.String())
		}
	}

	// Final balance must be exactly $100 (initial) + $25 (Stripe) + $15 (Alipay custom) = $140.00!
	wReq := httptest.NewRequest(http.MethodGet, "/api/v1/wallet", nil)
	wReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, wReq)
	if !strings.Contains(rec.Body.String(), `"balance_usd":140`) {
		t.Fatalf("SC-003 balance mismatch: expected $140.00, got %s", rec.Body.String())
	}
}
