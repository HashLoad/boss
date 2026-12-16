package crypto_test

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/hashload/boss/utils/crypto"
)

// TestEncrypt_QuickWins_InvalidKey covers the cipher-creation error branch
// of Encrypt: a key whose length is not 16, 24 or 32 bytes is rejected.
func TestEncrypt_QuickWins_InvalidKey(t *testing.T) {
	for _, key := range [][]byte{[]byte("abc"), []byte(""), []byte("1234567890123456789")} {
		if _, err := crypto.Encrypt(key, "hello"); err == nil {
			t.Errorf("Encrypt(%q) expected error, got nil", key)
		} else if !strings.Contains(err.Error(), "create cipher") {
			t.Errorf("Encrypt(%q) error = %v, want it to mention cipher creation", key, err)
		}
	}
}

// TestDecrypt_QuickWins_InvalidBase64 covers the base64-decode error branch
// of Decrypt.
func TestDecrypt_QuickWins_InvalidBase64(t *testing.T) {
	if _, err := crypto.Decrypt([]byte("1234567890123456"), "!!!not-base64!!!"); err == nil {
		t.Error("Decrypt() with invalid base64 expected error, got nil")
	} else if !strings.Contains(err.Error(), "decode base64") {
		t.Errorf("Decrypt() error = %v, want it to mention base64 decoding", err)
	}
}

// TestDecrypt_QuickWins_InvalidKey covers the cipher-creation error branch
// of Decrypt: the payload decodes fine but the key is invalid.
func TestDecrypt_QuickWins_InvalidKey(t *testing.T) {
	payload := base64.URLEncoding.EncodeToString(make([]byte, 32))
	if _, err := crypto.Decrypt([]byte("abc"), payload); err == nil {
		t.Error("Decrypt() with invalid key expected error, got nil")
	} else if !strings.Contains(err.Error(), "create cipher") {
		t.Errorf("Decrypt() error = %v, want it to mention cipher creation", err)
	}
}

// TestDecrypt_QuickWins_ShortCiphertext covers the block-size check of
// Decrypt: a payload shorter than one AES block is rejected.
func TestDecrypt_QuickWins_ShortCiphertext(t *testing.T) {
	for _, raw := range []string{"", "short", "123456789012345"} {
		payload := base64.URLEncoding.EncodeToString([]byte(raw))
		if _, err := crypto.Decrypt([]byte("1234567890123456"), payload); err == nil {
			t.Errorf("Decrypt(%q) expected error, got nil", raw)
		} else if !strings.Contains(err.Error(), "too short") {
			t.Errorf("Decrypt(%q) error = %v, want it to mention the short block", raw, err)
		}
	}
}

// TestEncryptDecrypt_QuickWins_EmptyMessage covers the empty-plaintext
// round trip.
func TestEncryptDecrypt_QuickWins_EmptyMessage(t *testing.T) {
	key := []byte("1234567890123456")
	enc, err := crypto.Encrypt(key, "")
	if err != nil {
		t.Fatalf("Encrypt() error = %v", err)
	}
	dec, err := crypto.Decrypt(key, enc)
	if err != nil {
		t.Fatalf("Decrypt() error = %v", err)
	}
	if dec != "" {
		t.Errorf("Decrypt() = %q, want empty string", dec)
	}
}
