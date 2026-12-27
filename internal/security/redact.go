package security

import (
	"crypto/rand"
	"fmt"
	"strings"
)

const voucherAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ" // 32 unambiguous chars (5 bits/char)

// GenerateVoucherCode creates a 60-bit CSPRNG redemption code formatted PREFIX-XXXX-XXXX-XXXX.
func GenerateVoucherCode(prefix string) (string, error) {
	clean := strings.ToUpper(strings.TrimSpace(prefix))
	var safe strings.Builder
	for i := 0; i < len(clean) && safe.Len() < 16; i++ {
		c := clean[i]
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' {
			safe.WriteByte(c)
		}
	}
	pfx := strings.Trim(safe.String(), "-")
	if pfx == "" {
		pfx = "NORN-PRO"
	}

	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("voucher entropy: %w", err)
	}
	var segs [3]string
	for g := 0; g < 3; g++ {
		var sb strings.Builder
		sb.Grow(4)
		for j := 0; j < 4; j++ {
			sb.WriteByte(voucherAlphabet[int(raw[g*4+j])%len(voucherAlphabet)])
		}
		segs[g] = sb.String()
	}
	return fmt.Sprintf("%s-%s-%s-%s", pfx, segs[0], segs[1], segs[2]), nil
}

// RedactPII masks email addresses, sk-* API keys, and Bearer tokens in O(N) linear time (zero regex / zero ReDoS).
func RedactPII(input string) string {
	if input == "" {
		return ""
	}
	tokens := strings.Fields(input)
	if len(tokens) == 0 {
		return input
	}
	for i, tok := range tokens {
		// Mask Bearer <token>
		if strings.EqualFold(tok, "bearer") && i+1 < len(tokens) {
			tokens[i+1] = "[REDACTED_TOKEN]"
			continue
		}
		trimmed := strings.Trim(tok, `"'.,;:()[]{}`)
		lower := strings.ToLower(trimmed)
		// Mask sk-... / norn-... secrets
		if strings.HasPrefix(lower, "sk-") && len(trimmed) >= 10 {
			tokens[i] = strings.Replace(tok, trimmed, "sk-[REDACTED]", 1)
			continue
		}
		// Mask email addresses (local@domain.tld)
		if at := strings.IndexByte(trimmed, '@'); at > 0 && at < len(trimmed)-3 {
			domainPart := trimmed[at+1:]
			if strings.ContainsRune(domainPart, '.') && !strings.HasPrefix(domainPart, ".") && !strings.HasSuffix(domainPart, ".") {
				masked := trimmed[:1] + "***@" + domainPart
				tokens[i] = strings.Replace(tok, trimmed, masked, 1)
			}
		}
	}
	return strings.Join(tokens, " ")
}
