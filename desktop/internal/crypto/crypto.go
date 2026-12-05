package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

const (
	kdfSalt       = "clipdav-kdf-v1"
	kdfIterations = 100000
	keyLength     = 32
	NonceSize     = 12
)

// Cipher performs AES-256-GCM encryption/decryption using a PBKDF2-derived key.
type Cipher struct {
	aead cipher.AEAD
}

// NewCipher derives a 256-bit key from secretKey via PBKDF2-HMAC-SHA256.
// If secretKey is empty, it returns (nil, nil) indicating plaintext mode.
func NewCipher(secretKey string) (*Cipher, error) {
	if secretKey == "" {
		return nil, nil
	}
	key, err := pbkdf2.Key(sha256.New, secretKey, []byte(kdfSalt), kdfIterations, keyLength)
	if err != nil {
		return nil, fmt.Errorf("derive key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("new aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("new gcm: %w", err)
	}
	return &Cipher{aead: aead}, nil
}

// Encrypt encrypts plaintext with a random 12-byte nonce and returns standard base64 strings.
func (c *Cipher) Encrypt(plaintext string) (nonceB64, contentB64 string, err error) {
	if c == nil || c.aead == nil {
		return "", "", errors.New("cipher is nil")
	}
	nonce := make([]byte, NonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", "", fmt.Errorf("generate nonce: %w", err)
	}
	return c.EncryptWithNonce(plaintext, nonce)
}

// EncryptWithNonce encrypts plaintext using a caller-supplied 12-byte nonce (useful for tests).
func (c *Cipher) EncryptWithNonce(plaintext string, nonce []byte) (nonceB64, contentB64 string, err error) {
	if c == nil || c.aead == nil {
		return "", "", errors.New("cipher is nil")
	}
	if len(nonce) != NonceSize {
		return "", "", fmt.Errorf("invalid nonce length %d, want %d", len(nonce), NonceSize)
	}
	sealed := c.aead.Seal(nil, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(nonce), base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt decodes base64 nonce & ciphertext+tag and decrypts back to UTF-8 plaintext.
func (c *Cipher) Decrypt(nonceB64, contentB64 string) (string, error) {
	if c == nil || c.aead == nil {
		return "", errors.New("secret_key is required to decrypt encrypted payload")
	}
	nonce, err := base64.StdEncoding.DecodeString(nonceB64)
	if err != nil {
		return "", fmt.Errorf("decode nonce: %w", err)
	}
	if len(nonce) != NonceSize {
		return "", fmt.Errorf("invalid nonce length %d, want %d", len(nonce), NonceSize)
	}
	sealed, err := base64.StdEncoding.DecodeString(contentB64)
	if err != nil {
		return "", fmt.Errorf("decode ciphertext: %w", err)
	}
	plain, err := c.aead.Open(nil, nonce, sealed, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt failed (wrong secret_key or corrupted data): %w", err)
	}
	return string(plain), nil
}

// SHA256Hex returns the lowercase hexadecimal SHA-256 digest of s.
func SHA256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
