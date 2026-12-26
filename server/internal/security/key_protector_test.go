package security

import (
	"strings"
	"testing"
)

func TestKeyProtectorRoundTripAndCompat(t *testing.T) {
	kp := NewKeyProtector("super-secret-master-key-2026")
	plain := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	enc, err := kp.Protect(plain)
	if err != nil {
		t.Fatalf("Protect failed: %v", err)
	}
	if !IsProtected(enc) || !strings.HasPrefix(enc, "enc:v1:") {
		t.Fatalf("expected enc:v1: prefix, got %q", enc)
	}
	if enc == plain {
		t.Fatal("ciphertext must differ from plaintext")
	}

	// Idempotent protection on already-protected value
	enc2, err := kp.Protect(enc)
	if err != nil || enc2 != enc {
		t.Fatalf("expected idempotent Protect, got %q, err=%v", enc2, err)
	}

	dec, err := kp.Unprotect(enc)
	if err != nil || dec != plain {
		t.Fatalf("Unprotect mismatch: got %q, err=%v", dec, err)
	}

	// Legacy plaintext passthrough
	legacy, err := kp.Unprotect("legacy-plain-key")
	if err != nil || legacy != "legacy-plain-key" {
		t.Fatalf("legacy passthrough failed: got %q, err=%v", legacy, err)
	}

	// Wrong key fails authentication tag check
	wrong := NewKeyProtector("different-key")
	if _, err := wrong.Unprotect(enc); err == nil {
		t.Fatal("expected decryption failure with wrong key")
	}

	// Mask output
	masked := kp.Mask(enc)
	if masked != "0123…cdef" {
		t.Fatalf("unexpected mask %q", masked)
	}
}
