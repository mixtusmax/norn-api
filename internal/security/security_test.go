package security

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestArgon2idHashAndVerify(t *testing.T) {
	hash, err := HashPassword("Sup3rS3cret!")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("expected PHC argon2id prefix, got %q", hash)
	}
	if !VerifyPassword("Sup3rS3cret!", hash) {
		t.Fatal("expected valid password to verify")
	}
	if VerifyPassword("wrong-password", hash) {
		t.Fatal("expected wrong password to fail verification")
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("expected short password error")
	}
}

func TestSecretBoxAES256GCMRoundTripAndTamper(t *testing.T) {
	box, err := NewSecretBox("test-master-secret-key-32-bytes-minimum")
	if err != nil {
		t.Fatalf("NewSecretBox failed: %v", err)
	}
	c1, err := box.Encrypt("sk-ant-api03-secret-value")
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	c2, err := box.Encrypt("sk-ant-api03-secret-value")
	if err != nil {
		t.Fatalf("Encrypt #2 failed: %v", err)
	}
	if c1 == c2 {
		t.Fatal("expected fresh nonce per encryption")
	}
	plain, err := box.Decrypt(c1)
	if err != nil || plain != "sk-ant-api03-secret-value" {
		t.Fatalf("Decrypt mismatch: err=%v plain=%q", err, plain)
	}
	// Flip last character to verify GCM tag rejection
	tampered := c1[:len(c1)-1] + "0"
	if tampered == c1 {
		tampered = c1[:len(c1)-1] + "1"
	}
	if _, err := box.Decrypt(tampered); err == nil {
		t.Fatal("expected GCM authentication error on tampered ciphertext")
	}
}

func TestSSRFProtectionAndAllowlist(t *testing.T) {
	blocked := []string{
		"http://127.0.0.1:8080",
		"http://169.254.169.254/latest/meta-data",
		"http://10.0.0.12:11434",
		"http://[::1]:6379",
		"ftp://example.com",
		"https://user:pass@api.openai.com",
	}
	for _, raw := range blocked {
		if _, err := ValidateUpstreamURL(raw, nil); err == nil {
			t.Fatalf("expected SSRF/URL rejection for %s", raw)
		}
	}

	// Dial-time enforcement against local httptest server
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	strictClient := NewSSRFProtectedClient(nil, 5*time.Second)
	if _, err := strictClient.Get(ts.URL); err == nil {
		t.Fatal("expected dial-time SSRF block against loopback httptest server")
	}

	// Explicit CIDR allowlist permits local Ollama/vLLM server
	allowLoopback := []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	allowedClient := NewSSRFProtectedClient(allowLoopback, 5*time.Second)
	resp, err := allowedClient.Get(ts.URL)
	if err != nil {
		t.Fatalf("expected allowlisted loopback request to succeed: %v", err)
	}
	_ = resp.Body.Close()

	// Redirect bounce must be blocked (ErrUseLastResponse -> returns 302 directly without following)
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data", http.StatusFound)
	}))
	defer redir.Close()
	rResp, err := allowedClient.Get(redir.URL)
	if err != nil {
		t.Fatalf("redirect request error: %v", err)
	}
	_ = rResp.Body.Close()
	if rResp.StatusCode != http.StatusFound {
		t.Fatalf("expected 302 without following redirect, got %d", rResp.StatusCode)
	}
}

func TestValidateModelID(t *testing.T) {
	if err := ValidateModelID("claude-sonnet-4-6"); err != nil {
		t.Fatalf("valid model rejected: %v", err)
	}
	for _, bad := range []string{"", "../admin", "gpt-4?key=evil", "bad\r\nheader", "foo bar"} {
		if err := ValidateModelID(bad); err == nil {
			t.Fatalf("expected invalid model %q to be rejected", bad)
		}
	}
}

func TestGCRARateLimiter(t *testing.T) {
	lim := NewGCRALimiter()
	t0 := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

	// 60 RPM with burst 2 -> first two at t0 allowed, third denied
	if ok, _ := lim.Allow("k1", 60, 2, t0); !ok {
		t.Fatal("first request should pass")
	}
	if ok, _ := lim.Allow("k1", 60, 2, t0); !ok {
		t.Fatal("second burst request should pass")
	}
	if ok, retry := lim.Allow("k1", 60, 2, t0); ok || retry <= 0 {
		t.Fatalf("third request at t0 should be rate-limited, ok=%v retry=%v", ok, retry)
	}
	// After 1 second (1 emission interval), next request passes
	if ok, _ := lim.Allow("k1", 60, 2, t0.Add(time.Second)); !ok {
		t.Fatal("request after 1s emission interval should pass")
	}
}
