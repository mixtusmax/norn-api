package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/hkdf"
)

const (
	argonTime    uint32 = 3
	argonMemory  uint32 = 64 * 1024 // 64 MiB
	argonThreads uint8  = 4
	argonKeyLen  uint32 = 32
	argonSaltLen        = 16
	apiKeyPrefix        = "sk-norn-"
)

// HashPassword hashes a plaintext password using Argon2id and encodes it in standard PHC format.
func HashPassword(password string) (string, error) {
	if len(password) < 8 {
		return "", errors.New("password must be at least 8 characters")
	}
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("password salt entropy: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argonMemory,
		argonTime,
		argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}

// VerifyPassword compares a candidate password against a PHC-encoded Argon2id hash in constant time.
func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var mem, iter uint32
	var par uint8
	for _, kv := range strings.Split(parts[3], ",") {
		pair := strings.SplitN(kv, "=", 2)
		if len(pair) != 2 {
			return false
		}
		v, err := strconv.ParseUint(pair[1], 10, 32)
		if err != nil {
			return false
		}
		switch pair[0] {
		case "m":
			mem = uint32(v)
		case "t":
			iter = uint32(v)
		case "p":
			par = uint8(v)
		}
	}
	if mem == 0 || iter == 0 || par == 0 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) == 0 {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, iter, mem, par, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

// GenerateAPIKey creates a 256-bit CSPRNG gateway key, returning raw secret, masked prefix, and SHA-256 hex digest.
func GenerateAPIKey() (raw, masked, digest string, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", "", fmt.Errorf("api key entropy: %w", err)
	}
	body := hex.EncodeToString(buf)
	raw = apiKeyPrefix + body
	masked = fmt.Sprintf("%s%s••••%s", apiKeyPrefix, body[:4], body[len(body)-4:])
	digest = SHA256Hex(raw)
	return raw, masked, digest, nil
}

// GenerateSessionToken generates a 256-bit random session cookie token and its SHA-256 storage digest.
func GenerateSessionToken() (raw, digest string, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("session entropy: %w", err)
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	digest = SHA256Hex(raw)
	return raw, digest, nil
}

// GenerateID creates a collision-resistant prefixed identifier.
func GenerateID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s_%s", prefix, hex.EncodeToString(b))
}

// SHA256Hex computes the lowercase hex SHA-256 digest of a trimmed string.
func SHA256Hex(s string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(s)))
	return hex.EncodeToString(sum[:])
}

// MaskSecret returns a safe display suffix hint for upstream provider keys without leaking prefix/body.
func MaskSecret(secret string) string {
	s := strings.TrimSpace(secret)
	if len(s) <= 4 {
		return "••••"
	}
	return "••••" + s[len(s)-4:]
}

// SecretBox encrypts and decrypts upstream credentials at rest using HKDF-SHA256 + AES-256-GCM.
type SecretBox struct {
	aead cipher.AEAD
}

// NewSecretBox derives a dedicated 256-bit encryption key from masterKey via HKDF-SHA256.
func NewSecretBox(masterKey string) (*SecretBox, error) {
	if len(strings.TrimSpace(masterKey)) < 16 {
		return nil, errors.New("master key must be at least 16 characters")
	}
	r := hkdf.New(sha256.New, []byte(masterKey), []byte("norn-api-v1-salt"), []byte("norn-channel-secrets-aes256gcm"))
	key := make([]byte, 32)
	if _, err := io.ReadFull(r, key); err != nil {
		return nil, fmt.Errorf("derive encryption key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &SecretBox{aead: aead}, nil
}

// Encrypt seals plaintext with a fresh 96-bit random nonce and returns "v1:<nonce_hex>:<ct_hex>".
func (b *SecretBox) Encrypt(plaintext string) (string, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("nonce entropy: %w", err)
	}
	ct := b.aead.Seal(nil, nonce, []byte(plaintext), nil)
	return fmt.Sprintf("v1:%s:%s", hex.EncodeToString(nonce), hex.EncodeToString(ct)), nil
}

// Decrypt authenticates and opens a "v1:<nonce_hex>:<ct_hex>" ciphertext.
func (b *SecretBox) Decrypt(encoded string) (string, error) {
	parts := strings.Split(encoded, ":")
	if len(parts) != 3 || parts[0] != "v1" {
		return "", errors.New("unsupported ciphertext envelope")
	}
	nonce, err := hex.DecodeString(parts[1])
	if err != nil || len(nonce) != b.aead.NonceSize() {
		return "", errors.New("invalid ciphertext nonce")
	}
	ct, err := hex.DecodeString(parts[2])
	if err != nil {
		return "", errors.New("invalid ciphertext body")
	}
	pt, err := b.aead.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", errors.New("ciphertext authentication failed")
	}
	return string(pt), nil
}
