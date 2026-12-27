package security

import (
	"strings"
	"testing"
	"time"
)

func TestTOTPRFC6238SkewAndReplayGuard(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret failed: %v", err)
	}
	if len(secret) != 32 {
		t.Fatalf("expected 32-char Base32 secret, got %d", len(secret))
	}
	uri := FormatTOTPURI("Norn API", "admin@norn.dev", secret)
	if !strings.HasPrefix(uri, "otpauth://totp/") || !strings.Contains(uri, "secret="+secret) {
		t.Fatalf("unexpected otpauth URI: %s", uri)
	}

	now := time.Date(2026, 12, 27, 12, 0, 10, 0, time.UTC)
	code, step, err := GenerateTOTPCode(secret, now)
	if err != nil || len(code) != 6 {
		t.Fatalf("GenerateTOTPCode failed: code=%q err=%v", code, err)
	}

	// Valid current code passes
	ok, matchedStep := VerifyTOTP(secret, code, now, 0)
	if !ok || matchedStep != step {
		t.Fatalf("expected valid TOTP match on step %d, got ok=%v step=%d", step, ok, matchedStep)
	}

	// Immediate replay of the exact same code/step must be rejected
	if okReplay, _ := VerifyTOTP(secret, code, now.Add(5*time.Second), matchedStep); okReplay {
		t.Fatal("expected replayed TOTP code in same step to be rejected")
	}

	// Skew tolerance (+30s window) works when not replayed
	nextCode, nextStep, _ := GenerateTOTPCode(secret, now.Add(30*time.Second))
	if okNext, mNext := VerifyTOTP(secret, nextCode, now, matchedStep); !okNext || mNext != nextStep {
		t.Fatalf("expected +1 skew step to pass, got ok=%v step=%d", okNext, mNext)
	}

	// Malformed or wrong code rejected
	if okBad, _ := VerifyTOTP(secret, "00000", now, 0); okBad {
		t.Fatal("expected 5-digit code to fail")
	}
}

func TestGenerateVoucherCodeAndRedactPII(t *testing.T) {
	c1, err := GenerateVoucherCode("norn-pro")
	if err != nil {
		t.Fatalf("GenerateVoucherCode failed: %v", err)
	}
	c2, _ := GenerateVoucherCode("norn-pro")
	if !strings.HasPrefix(c1, "NORN-PRO-") || c1 == c2 {
		t.Fatalf("unexpected voucher codes: %q vs %q", c1, c2)
	}

	raw := `upstream auth failed for user alice@acme.io using Bearer eyJhbGciOiJIUzI1NiJ9 and key sk-ant-api03-secret999`
	redacted := RedactPII(raw)
	if strings.Contains(redacted, "alice@acme.io") || strings.Contains(redacted, "eyJhbGciOiJIUzI1NiJ9") || strings.Contains(redacted, "secret999") {
		t.Fatalf("PII leaked after redaction: %q", redacted)
	}
	if !strings.Contains(redacted, "a***@acme.io") || !strings.Contains(redacted, "[REDACTED_TOKEN]") || !strings.Contains(redacted, "sk-[REDACTED]") {
		t.Fatalf("unexpected redacted output: %q", redacted)
	}
}
