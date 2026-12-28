package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

const webhookToleranceSeconds int64 = 300

// GeneratePKCE produces an RFC 7636 S256 verifier and code_challenge pair using CSPRNG.
func GeneratePKCE() (verifier, challenge string, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

// VerifyStripeSignature verifies a Stripe-Signature header ("t=<unix>,v1=<hex>") using
// constant-time HMAC-SHA256 comparison and a strict +-300s timestamp replay window.
func VerifyStripeSignature(sigHeader string, body []byte, secret string, now time.Time) bool {
	if secret == "" || strings.TrimSpace(sigHeader) == "" {
		return false
	}
	var tsStr string
	var v1Sigs []string
	for _, part := range strings.Split(sigHeader, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch kv[0] {
		case "t":
			tsStr = kv[1]
		case "v1":
			v1Sigs = append(v1Sigs, kv[1])
		}
	}
	if tsStr == "" || len(v1Sigs) == 0 {
		return false
	}
	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return false
	}
	diff := now.UTC().Unix() - ts
	if diff < 0 {
		diff = -diff
	}
	if diff > webhookToleranceSeconds {
		return false
	}
	expected := computeHMACSHA256Hex(secret, tsStr, body)
	for _, cand := range v1Sigs {
		if subtle.ConstantTimeCompare([]byte(strings.ToLower(cand)), []byte(expected)) == 1 {
			return true
		}
	}
	return false
}

// SignPaymentWebhook computes the "sha256=<hex>" signature for custom payment webhooks.
func SignPaymentWebhook(ts string, body []byte, secret string) string {
	return "sha256=" + computeHMACSHA256Hex(secret, ts, body)
}

// VerifyCustomPaymentSignature verifies X-Norn-Payment-Timestamp + X-Norn-Payment-Signature ("sha256=<hex>")
// within a +-300s anti-replay window in constant time.
func VerifyCustomPaymentSignature(tsHeader, sigHeader string, body []byte, secret string, now time.Time) bool {
	if secret == "" || strings.TrimSpace(tsHeader) == "" || strings.TrimSpace(sigHeader) == "" {
		return false
	}
	ts, err := strconv.ParseInt(strings.TrimSpace(tsHeader), 10, 64)
	if err != nil {
		return false
	}
	diff := now.UTC().Unix() - ts
	if diff < 0 {
		diff = -diff
	}
	if diff > webhookToleranceSeconds {
		return false
	}
	expected := SignPaymentWebhook(strings.TrimSpace(tsHeader), body, secret)
	return subtle.ConstantTimeCompare([]byte(strings.ToLower(strings.TrimSpace(sigHeader))), []byte(expected)) == 1
}

func computeHMACSHA256Hex(secret, ts string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts))
	mac.Write([]byte("."))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}
