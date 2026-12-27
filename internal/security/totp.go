package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const totpPeriodSeconds int64 = 30

// GenerateTOTPSecret creates a 160-bit CSPRNG secret encoded as unpadded uppercase Base32 (RFC 6238 / RFC 4226).
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("totp secret entropy: %w", err)
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf), nil
}

// FormatTOTPURI builds an otpauth:// provisioning URI compatible with Apple Passwords, 1Password, and Google Authenticator.
func FormatTOTPURI(issuer, account, secret string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return fmt.Sprintf("otpauth://totp/%s?%s", label, q.Encode())
}

// GenerateTOTPCode computes the 6-digit RFC 6238 TOTP code for secret at time t.
func GenerateTOTPCode(secret string, t time.Time) (string, int64, error) {
	step := t.UTC().Unix() / totpPeriodSeconds
	code, err := hotpCode(secret, step)
	return code, step, err
}

// VerifyTOTP validates a 6-digit code within +-1 time step (30s) while rejecting any step <= lastAcceptedStep (replay guard).
// Returns (valid, matchedStep).
func VerifyTOTP(secret, code string, now time.Time, lastAcceptedStep int64) (bool, int64) {
	clean := strings.TrimSpace(code)
	if len(clean) != 6 {
		return false, 0
	}
	for i := 0; i < 6; i++ {
		if clean[i] < '0' || clean[i] > '9' {
			return false, 0
		}
	}
	currentStep := now.UTC().Unix() / totpPeriodSeconds
	for _, delta := range []int64{-1, 0, 1} {
		step := currentStep + delta
		if step <= lastAcceptedStep {
			continue
		}
		expected, err := hotpCode(secret, step)
		if err != nil {
			return false, 0
		}
		if subtle.ConstantTimeCompare([]byte(clean), []byte(expected)) == 1 {
			return true, step
		}
	}
	return false, 0
}

func hotpCode(secret string, counter int64) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return "", fmt.Errorf("decode totp secret: %w", err)
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(counter))
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	binCode := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])
	return fmt.Sprintf("%06d", binCode%1_000_000), nil
}
