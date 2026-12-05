package crypto

import (
	"encoding/hex"
	"testing"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	c, err := NewCipher("my-secret-passphrase")
	if err != nil {
		t.Fatalf("NewCipher failed: %v", err)
	}
	msg := "Hello ClipDav 世界 🚀\nLine 2"
	nonce, ct, err := c.Encrypt(msg)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	got, err := c.Decrypt(nonce, ct)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}
	if got != msg {
		t.Fatalf("round-trip mismatch: got %q, want %q", got, msg)
	}

	wrong, _ := NewCipher("wrong-key")
	if _, err := wrong.Decrypt(nonce, ct); err == nil {
		t.Fatalf("expected decryption failure with wrong key")
	}
}

func TestCrossPlatformVector(t *testing.T) {
	c, err := NewCipher("clipdav-test-secret")
	if err != nil {
		t.Fatalf("NewCipher failed: %v", err)
	}
	nonce, err := hex.DecodeString("000102030405060708090a0b")
	if err != nil {
		t.Fatal(err)
	}
	plaintext := "Hello 剪贴板 🚀"
	nonceB64, ctB64, err := c.EncryptWithNonce(plaintext, nonce)
	if err != nil {
		t.Fatalf("EncryptWithNonce failed: %v", err)
	}
	hash := SHA256Hex(plaintext)
	t.Logf("VECTOR nonceB64=%s ctB64=%s sha256=%s", nonceB64, ctB64, hash)

	if nonceB64 != "AAECAwQFBgcICQoL" {
		t.Fatalf("unexpected nonceB64: %s", nonceB64)
	}
	got, err := c.Decrypt(nonceB64, ctB64)
	if err != nil || got != plaintext {
		t.Fatalf("Decrypt failed: got=%q err=%v", got, err)
	}
}
