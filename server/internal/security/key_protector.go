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
	"strings"
)

const encPrefix = "enc:v1:"

// KeyProtector encrypts sensitive database columns (such as WxDbKey.KeyHex and MCMS SecretKey)
// using AES-256-GCM with a SHA-256 derived 32-byte key.
//
// Wire format: "enc:v1:" + base64(nonce[12] | tag[16] | ciphertext)
// This matches PCAssistant's enc:v1: format for seamless compatibility.
// Legacy plaintext values without the "enc:v1:" prefix are returned untouched by Unprotect.
type KeyProtector struct {
	key []byte
}

// NewKeyProtector derives a 32-byte AES-256 key from secret using SHA-256.
func NewKeyProtector(secret string) *KeyProtector {
	if strings.TrimSpace(secret) == "" {
		secret = "PCManager-default-encryption-key-please-change"
	}
	sum := sha256.Sum256([]byte(secret))
	return &KeyProtector{key: sum[:]}
}

// IsProtected reports whether stored already carries the enc:v1: prefix.
func IsProtected(stored string) bool {
	return strings.HasPrefix(stored, encPrefix)
}

// Protect encrypts plaintext into "enc:v1:..." format.
// Empty strings or already-encrypted strings are returned unchanged.
func (p *KeyProtector) Protect(plain string) (string, error) {
	if plain == "" || IsProtected(plain) {
		return plain, nil
	}
	if p == nil || len(p.key) != 32 {
		return "", errors.New("key protector not initialized")
	}

	block, err := aes.NewCipher(p.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nonce := make([]byte, gcm.NonceSize()) // 12 bytes
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}

	sealed := gcm.Seal(nil, nonce, []byte(plain), nil)
	tagSize := gcm.Overhead() // 16 bytes
	ctLen := len(sealed) - tagSize
	ct := sealed[:ctLen]
	tag := sealed[ctLen:]

	// Layout: nonce[12] | tag[16] | ciphertext
	blob := make([]byte, len(nonce)+len(tag)+len(ct))
	copy(blob[0:len(nonce)], nonce)
	copy(blob[len(nonce):len(nonce)+len(tag)], tag)
	copy(blob[len(nonce)+len(tag):], ct)

	return encPrefix + base64.StdEncoding.EncodeToString(blob), nil
}

// Unprotect decrypts an "enc:v1:..." string.
// Values without the prefix are treated as legacy plaintext and returned as-is.
func (p *KeyProtector) Unprotect(stored string) (string, error) {
	if stored == "" || !IsProtected(stored) {
		return stored, nil
	}
	if p == nil || len(p.key) != 32 {
		return "", errors.New("key protector not initialized")
	}

	blob, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, encPrefix))
	if err != nil {
		return "", err
	}

	block, err := aes.NewCipher(p.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nlen := gcm.NonceSize()
	tlen := gcm.Overhead()
	if len(blob) < nlen+tlen {
		return "", errors.New("encrypted payload too short")
	}

	nonce := blob[:nlen]
	tag := blob[nlen : nlen+tlen]
	ct := blob[nlen+tlen:]

	// Go's cipher.AEAD.Open expects ciphertext || tag
	combined := make([]byte, len(ct)+len(tag))
	copy(combined[:len(ct)], ct)
	copy(combined[len(ct):], tag)

	pt, err := gcm.Open(nil, nonce, combined, nil)
	if err != nil {
		return "", err
	}
	return string(pt), nil
}

// Mask returns a redacted preview (first 4 and last 4 runes) for admin display.
func (p *KeyProtector) Mask(stored string) string {
	plain, err := p.Unprotect(stored)
	if err != nil || plain == "" {
		return ""
	}
	runes := []rune(plain)
	if len(runes) < 8 {
		return "****"
	}
	return string(runes[:4]) + "…" + string(runes[len(runes)-4:])
}

// HashSHA256Hex returns the lowercase SHA-256 hex digest of input.
func HashSHA256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// ConstantTimeEqual performs a timing-safe comparison of two strings.
func ConstantTimeEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
