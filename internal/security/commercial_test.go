package security

import (
	"fmt"
	"testing"
	"time"
)

func TestPKCEAndPaymentWebhookSignatures(t *testing.T) {
	v, c, err := GeneratePKCE()
	if err != nil || len(v) < 40 || len(c) < 40 || v == c {
		t.Fatalf("unexpected PKCE pair: v=%q c=%q err=%v", v, c, err)
	}

	now := time.Unix(1_735_000_000, 0).UTC()
	body := []byte(`{"id":"evt_1","type":"checkout.session.completed"}`)
	secret := "whsec_test_stripe_005"

	ts := fmt.Sprintf("%d", now.Unix())
	validSig := computeHMACSHA256Hex(secret, ts, body)
	header := fmt.Sprintf("t=%s,v1=%s", ts, validSig)

	if !VerifyStripeSignature(header, body, secret, now.Add(30*time.Second)) {
		t.Fatalf("expected valid Stripe signature to pass")
	}
	if VerifyStripeSignature(header, body, secret, now.Add(400*time.Second)) {
		t.Fatalf("expected expired Stripe timestamp (>300s) to fail")
	}
	if VerifyStripeSignature(header, []byte(`{"tampered":true}`), secret, now) {
		t.Fatalf("expected tampered Stripe body to fail")
	}

	customSig := SignPaymentWebhook(ts, body, secret)
	if !VerifyCustomPaymentSignature(ts, customSig, body, secret, now) {
		t.Fatalf("expected valid custom payment signature to pass")
	}
	if VerifyCustomPaymentSignature(ts, "sha256=deadbeef", body, secret, now) {
		t.Fatalf("expected wrong custom payment signature to fail")
	}
}
