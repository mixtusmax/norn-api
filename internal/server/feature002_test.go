package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mixtusmax/norn-api/internal/security"
)

func setupRootAdmin(t *testing.T, srv *Server) (*http.Cookie, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", bytes.NewBufferString(`{"username":"mixtusmax","email":"mixtusmax@norn.dev","password":"StrongPassword123!","site_name":"Norn API"}`))
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup root admin expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Result().Cookies()[0], out.User.ID
}

// SC-001: 20-way concurrent voucher redemption yields exactly 1 success and 19 conflicts.
func TestSC001ConcurrentVoucherRedemptionSingleUse(t *testing.T) {
	srv := newE2EServer(t, true)
	adminCookie, _ := setupRootAdmin(t, srv)

	// Generate 2 vouchers ($50 each), void one, redeem the other 20-way concurrently
	genReq := httptest.NewRequest(http.MethodPost, "/api/v1/vouchers", bytes.NewBufferString(`{"prefix":"NORN-PRO","value_usd":50,"quantity":2}`))
	genReq.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, genReq)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create vouchers expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var genOut struct {
		Items []struct {
			Code string `json:"code"`
		} `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &genOut)
	if len(genOut.Items) != 2 {
		t.Fatalf("expected 2 vouchers, got %d", len(genOut.Items))
	}
	codeRedeem := genOut.Items[0].Code
	codeVoid := genOut.Items[1].Code

	// Void the second voucher and verify redeeming it returns 409
	voidReq := httptest.NewRequest(http.MethodDelete, "/api/v1/vouchers/"+codeVoid, nil)
	voidReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, voidReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("void voucher expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	redeemVoidReq := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/redeem", bytes.NewBufferString(`{"code":"`+codeVoid+`"}`))
	redeemVoidReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, redeemVoidReq)
	if rec.Code != http.StatusConflict {
		t.Fatalf("redeeming voided voucher expected 409, got %d", rec.Code)
	}

	// 20-way concurrent redemption of codeRedeem (with lowercase + spaces normalization test)
	var succeeded, conflicted int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/redeem", bytes.NewBufferString(`{"code":"  `+strings.ToLower(codeRedeem)+`  "}`))
			r.AddCookie(adminCookie)
			w := httptest.NewRecorder()
			srv.ServeHTTP(w, r)
			switch w.Code {
			case http.StatusOK:
				atomic.AddInt32(&succeeded, 1)
			case http.StatusConflict:
				atomic.AddInt32(&conflicted, 1)
			default:
				t.Errorf("unexpected status code in concurrent redeem: %d (%s)", w.Code, w.Body.String())
			}
		}()
	}
	wg.Wait()

	if succeeded != 1 || conflicted != 19 {
		t.Fatalf("SC-001 violation: expected 1 success & 19 conflicts, got succeeded=%d conflicted=%d", succeeded, conflicted)
	}

	// Verify wallet balance is exactly $100 (initial root) + $50 = $150 and transaction ledger recorded
	walReq := httptest.NewRequest(http.MethodGet, "/api/v1/wallet", nil)
	walReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, walReq)
	var walOut struct {
		BalanceUSD   float64 `json:"balance_usd"`
		Transactions []struct {
			TxType    string  `json:"tx_type"`
			DeltaUSD  float64 `json:"delta_usd"`
			Reference string  `json:"reference"`
		} `json:"transactions"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &walOut)
	if walOut.BalanceUSD != 150 {
		t.Fatalf("expected balance $150.00, got $%.2f", walOut.BalanceUSD)
	}
	if len(walOut.Transactions) < 1 || walOut.Transactions[0].TxType != "voucher_redeem" {
		t.Fatalf("expected voucher_redeem ledger entry, got %+v", walOut.Transactions)
	}
}

// SC-002: Instant suspension revokes sessions and blocks API keys; sole root admin cannot be suspended.
func TestSC002UserGovernanceAndInstantSuspension(t *testing.T) {
	srv := newE2EServer(t, true)
	adminCookie, rootID := setupRootAdmin(t, srv)

	// Attempting to suspend sole active root_admin must return 409 Conflict
	lockReq := httptest.NewRequest(http.MethodPut, "/api/v1/users/"+rootID, bytes.NewBufferString(`{"role":"root_admin","tenant_group":"enterprise","quota_usd":0,"active":false}`))
	lockReq.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, lockReq)
	if rec.Code != http.StatusConflict {
		t.Fatalf("suspending sole root_admin expected 409, got %d: %s", rec.Code, rec.Body.String())
	}

	// Create developer user
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewBufferString(`{"username":"alice","email":"alice@norn.dev","password":"AlicePassword123!","role":"developer","tenant_group":"pro","quota_usd":200,"initial_balance_usd":25}`))
	createReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, createReq)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create user expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var alice struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &alice)

	// Admin grants +$75 credit to Alice
	grantReq := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+alice.ID+"/credit", bytes.NewBufferString(`{"amount_usd":75,"reference":"q4-grant"}`))
	grantReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, grantReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"balance_usd":100`) {
		t.Fatalf("credit grant failed: %d %s", rec.Code, rec.Body.String())
	}

	// Alice logs in and creates an API key
	loginRec := httptest.NewRecorder()
	srv.ServeHTTP(loginRec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"login":"alice","password":"AlicePassword123!"}`)))
	if loginRec.Code != http.StatusOK {
		t.Fatalf("alice login expected 200, got %d", loginRec.Code)
	}
	aliceCookie := loginRec.Result().Cookies()[0]

	keyReq := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewBufferString(`{"name":"alice-cli","tenant_group":"pro","allowed_models":["*"],"cap_usd":50,"rpm_limit":60}`))
	keyReq.AddCookie(aliceCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, keyReq)
	if rec.Code != http.StatusCreated {
		t.Fatalf("alice key create expected 201, got %d", rec.Code)
	}
	var keyOut struct {
		RawSecret string `json:"raw_secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &keyOut)

	// Confirm Alice's session works before suspension
	meReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meReq.AddCookie(aliceCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, meReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("alice /me before suspend expected 200, got %d", rec.Code)
	}

	// Admin suspends Alice
	suspReq := httptest.NewRequest(http.MethodPut, "/api/v1/users/"+alice.ID, bytes.NewBufferString(`{"role":"developer","tenant_group":"pro","quota_usd":200,"active":false}`))
	suspReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, suspReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("suspend alice expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Immediately: Alice's session is revoked (401)
	meReq2 := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meReq2.AddCookie(aliceCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, meReq2)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("SC-002 violation: suspended user session expected 401, got %d", rec.Code)
	}

	// Immediately: Alice's API key is rejected (401) at gateway
	gwReq := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"gpt-5.4","messages":[{"role":"user","content":"hi"}]}`))
	gwReq.Header.Set("Authorization", "Bearer "+keyOut.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, gwReq)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("SC-002 violation: suspended user API key expected 401, got %d", rec.Code)
	}
}

// SC-003: TOTP enrollment, challenge on login, replay rejection, and session revocation.
func TestSC003TOTPLoginReplayGuardAndSessions(t *testing.T) {
	srv := newE2EServer(t, true)
	adminCookie, _ := setupRootAdmin(t, srv)

	// Enroll TOTP
	enrollReq := httptest.NewRequest(http.MethodPost, "/api/v1/security/totp/enroll", nil)
	enrollReq.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, enrollReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("totp enroll expected 200, got %d", rec.Code)
	}
	var enrollOut struct {
		Secret     string `json:"secret"`
		OTPAuthURI string `json:"otpauth_uri"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &enrollOut)
	if enrollOut.Secret == "" || !strings.HasPrefix(enrollOut.OTPAuthURI, "otpauth://totp/") {
		t.Fatalf("invalid TOTP enrollment payload: %+v", enrollOut)
	}

	// Verify with bad code -> 401
	badVer := httptest.NewRequest(http.MethodPost, "/api/v1/security/totp/verify", bytes.NewBufferString(`{"code":"000000"}`))
	badVer.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, badVer)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid TOTP verify expected 401, got %d", rec.Code)
	}

	// Verify with live TOTP from previous 30s slot (so current slot is still fresh for login test!)
	prevTime := time.Now().UTC().Add(-30 * time.Second)
	enrollCode, _, err := security.GenerateTOTPCode(enrollOut.Secret, prevTime)
	if err != nil {
		t.Fatalf("GenerateTOTPCode failed: %v", err)
	}
	goodVer := httptest.NewRequest(http.MethodPost, "/api/v1/security/totp/verify", bytes.NewBufferString(`{"code":"`+enrollCode+`"}`))
	goodVer.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, goodVer)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid TOTP verify expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Password-only login must now require TOTP
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"login":"mixtusmax","password":"StrongPassword123!"}`)))
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"totp_required":true`) {
		t.Fatalf("expected totp_required challenge, got %d: %s", rec.Code, rec.Body.String())
	}

	// Login with current slot TOTP succeeds
	liveCode, _, err := security.GenerateTOTPCode(enrollOut.Secret, time.Now().UTC())
	if err != nil {
		t.Fatalf("GenerateTOTPCode failed: %v", err)
	}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"login":"mixtusmax","password":"StrongPassword123!","totp_code":"`+liveCode+`"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("login with valid TOTP expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	secondCookie := rec.Result().Cookies()[0]

	// Immediate replay of the same TOTP code must be rejected (401)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"login":"mixtusmax","password":"StrongPassword123!","totp_code":"`+liveCode+`"}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("SC-003 violation: replayed TOTP expected 401, got %d", rec.Code)
	}

	// Security overview lists 2 active sessions; revoke the non-current one
	secReq := httptest.NewRequest(http.MethodGet, "/api/v1/security", nil)
	secReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, secReq)
	var secOut struct {
		TOTPEnabled bool `json:"totp_enabled"`
		Sessions    []struct {
			ID      string `json:"id"`
			Current bool   `json:"current"`
		} `json:"sessions"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &secOut)
	if !secOut.TOTPEnabled || len(secOut.Sessions) != 2 {
		t.Fatalf("expected totp_enabled=true and 2 sessions, got %+v", secOut)
	}

	var curID, otherID string
	for _, s := range secOut.Sessions {
		if s.Current {
			curID = s.ID
		} else {
			otherID = s.ID
		}
	}

	// Self-revocation blocked (400)
	revSelf := httptest.NewRequest(http.MethodDelete, "/api/v1/security/sessions/"+curID, nil)
	revSelf.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, revSelf)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("revoking current session expected 400, got %d", rec.Code)
	}

	// Revoke other session -> secondCookie immediately fails 401
	revOther := httptest.NewRequest(http.MethodDelete, "/api/v1/security/sessions/"+otherID, nil)
	revOther.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, revOther)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoking other session expected 200, got %d", rec.Code)
	}
	checkSecond := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	checkSecond.AddCookie(secondCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, checkSecond)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked session expected 401, got %d", rec.Code)
	}

	// Disable TOTP with password
	disReq := httptest.NewRequest(http.MethodPost, "/api/v1/security/totp/disable", bytes.NewBufferString(`{"password":"StrongPassword123!"}`))
	disReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, disReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"totp_enabled":false`) {
		t.Fatalf("disable TOTP expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

// SC-004 & SC-005: Model Alias Rewrite, PII Log Redaction, Analytics reconciliation & System telemetry.
func TestSC004AndSC005AnalyticsAliasRewriteAndPIIRedaction(t *testing.T) {
	var seenModel string
	mockUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if m, ok := body["model"].(string); ok {
			seenModel = m
		}
		if seenModel == "trigger-pii-error" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"upstream failed for ops@norn.dev using Bearer sk-live-secret123456"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-4-6","stop_reason":"end_turn","content":[{"type":"text","text":"alias ok"}],"usage":{"input_tokens":500,"cache_read_input_tokens":250,"output_tokens":100}}`))
	}))
	defer mockUp.Close()

	srv := newE2EServer(t, true)
	adminCookie, _ := setupRootAdmin(t, srv)

	// Empty-DB Analytics must return zero metrics cleanly
	anReq0 := httptest.NewRequest(http.MethodGet, "/api/v1/analytics?range=7D", nil)
	anReq0.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, anReq0)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total_requests":0`) {
		t.Fatalf("empty analytics expected 200 with 0 requests, got %d: %s", rec.Code, rec.Body.String())
	}

	// Add channel supporting claude-sonnet-4-6 and trigger-pii-error
	chReq := httptest.NewRequest(http.MethodPost, "/api/v1/channels", bytes.NewBufferString(`{"name":"Alias-Mock","provider":"anthropic","protocol":"anthropic_messages","base_url":"`+mockUp.URL+`","api_key":"sk-ant-mock","groups":["enterprise"],"models":["claude-sonnet-4-6","trigger-pii-error"],"status":"healthy","priority":10,"weight":100}`))
	chReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, chReq)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create channel expected 201, got %d", rec.Code)
	}

	// Create API key
	kReq := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewBufferString(`{"name":"alias-key","tenant_group":"enterprise","allowed_models":["*"],"cap_usd":100,"rpm_limit":120}`))
	kReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, kReq)
	var kOut struct {
		RawSecret string `json:"raw_secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &kOut)

	// Invoke gateway using legacy alias "claude-3-5-sonnet" -> should rewrite to "claude-sonnet-4-6"
	gwReq := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"claude-3-5-sonnet","messages":[{"role":"user","content":"ping"}]}`))
	gwReq.Header.Set("Authorization", "Bearer "+kOut.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, gwReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("alias routed request expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if seenModel != "claude-sonnet-4-6" {
		t.Fatalf("SC-005 violation: expected alias rewrite to claude-sonnet-4-6, upstream saw %q", seenModel)
	}

	// Verify PII redaction on audit logs & error logs
	grantPII := httptest.NewRequest(http.MethodPost, "/api/v1/users/invalid-id/credit", nil)
	_ = grantPII
	// Trigger audit log containing PII via credit grant to root user
	uListReq := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
	uListReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, uListReq)
	var uList struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &uList)
	credReq := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+uList.Items[0].ID+"/credit", bytes.NewBufferString(`{"amount_usd":1,"reference":"contact ops@norn.dev key sk-secret123456"}`))
	credReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, credReq)

	secReq := httptest.NewRequest(http.MethodGet, "/api/v1/security", nil)
	secReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, secReq)
	if strings.Contains(rec.Body.String(), "ops@norn.dev") || strings.Contains(rec.Body.String(), "sk-secret123456") {
		t.Fatalf("SC-005 violation: PII leaked into audit log: %s", rec.Body.String())
	}

	// Invoke gateway triggering upstream error containing PII -> verify usage_logs redacts PII
	errReq := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"trigger-pii-error","messages":[{"role":"user","content":"fail"}]}`))
	errReq.Header.Set("Authorization", "Bearer "+kOut.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, errReq)

	logsReq := httptest.NewRequest(http.MethodGet, "/api/v1/logs", nil)
	logsReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, logsReq)
	if strings.Contains(rec.Body.String(), "ops@norn.dev") || strings.Contains(rec.Body.String(), "sk-live-secret123456") {
		t.Fatalf("SC-005 violation: PII leaked into usage_logs: %s", rec.Body.String())
	}

	// Analytics now reflects both requests (1 ok + 1 error -> 50% error rate; Anthropic 500 uncached + 250 cache_read = 750 input + 100 output = 850 tokens, 33.3% cache hit)
	anReq := httptest.NewRequest(http.MethodGet, "/api/v1/analytics?range=7D", nil)
	anReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, anReq)
	var anOut struct {
		TotalRequests  int     `json:"total_requests"`
		TotalTokens    int64   `json:"total_tokens"`
		CacheHitRatio  float64 `json:"cache_hit_ratio"`
		ErrorRatePct   float64 `json:"error_rate_pct"`
		ModelBreakdown []struct {
			Model string `json:"model"`
		} `json:"model_breakdown"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &anOut)
	if anOut.TotalRequests != 2 || anOut.TotalTokens != 850 || anOut.CacheHitRatio != 33.3 || anOut.ErrorRatePct != 50.0 {
		t.Fatalf("SC-004 mismatch: %+v", anOut)
	}
	foundCanon := false
	for _, b := range anOut.ModelBreakdown {
		if b.Model == "claude-sonnet-4-6" {
			foundCanon = true
		}
	}
	if !foundCanon {
		t.Fatalf("expected canonical model in breakdown, got %+v", anOut.ModelBreakdown)
	}

	// System telemetry endpoint returns live Go runtime & protocol matrix
	sysReq := httptest.NewRequest(http.MethodGet, "/api/v1/system", nil)
	sysReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, sysReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"protocol_matrix"`) || !strings.Contains(rec.Body.String(), `"goroutines"`) {
		t.Fatalf("system telemetry expected 200 with matrix & goroutines, got %d: %s", rec.Code, rec.Body.String())
	}
}
