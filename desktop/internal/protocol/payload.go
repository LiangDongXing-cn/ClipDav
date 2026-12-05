package protocol

import (
	"encoding/json"
	"fmt"
	"time"

	"clipdav/internal/crypto"
)

const (
	Version  = 1
	TypeText = "text"
)

// Payload is the JSON envelope stored at the WebDAV endpoint.
type Payload struct {
	Version   int    `json:"version"`
	Encrypted bool   `json:"encrypted"`
	Type      string `json:"type"`
	DeviceID  string `json:"device_id"`
	Timestamp int64  `json:"timestamp"`
	Hash      string `json:"hash"`
	Nonce     string `json:"nonce"`
	Content   string `json:"content"`
}

// EncodeText encodes plaintext into a JSON Payload. If cipher is non-nil, content is AES-256-GCM encrypted.
func EncodeText(deviceID, text string, cipher *crypto.Cipher) ([]byte, *Payload, error) {
	p := &Payload{
		Version:   Version,
		Encrypted: cipher != nil,
		Type:      TypeText,
		DeviceID:  deviceID,
		Timestamp: time.Now().UnixMilli(),
		Hash:      crypto.SHA256Hex(text),
	}
	if cipher != nil {
		nonce, ct, err := cipher.Encrypt(text)
		if err != nil {
			return nil, nil, err
		}
		p.Nonce = nonce
		p.Content = ct
	} else {
		p.Content = text
	}

	raw, err := json.Marshal(p)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal payload: %w", err)
	}
	return raw, p, nil
}

// DecodeText parses and optionally decrypts a JSON Payload, verifying plaintext SHA-256 integrity.
func DecodeText(raw []byte, cipher *crypto.Cipher) (string, *Payload, error) {
	var p Payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", nil, fmt.Errorf("unmarshal payload: %w", err)
	}
	if p.Version != Version {
		return "", nil, fmt.Errorf("unsupported payload version: %d", p.Version)
	}
	if p.Type != TypeText {
		return "", nil, fmt.Errorf("unsupported payload type: %q", p.Type)
	}

	var text string
	if p.Encrypted {
		if cipher == nil {
			return "", nil, fmt.Errorf("remote payload is encrypted, please configure secret_key")
		}
		var err error
		text, err = cipher.Decrypt(p.Nonce, p.Content)
		if err != nil {
			return "", nil, err
		}
	} else {
		text = p.Content
	}

	actualHash := crypto.SHA256Hex(text)
	if p.Hash != "" && p.Hash != actualHash {
		return "", nil, fmt.Errorf("payload hash mismatch: got %s, want %s", actualHash, p.Hash)
	}
	if p.Hash == "" {
		p.Hash = actualHash
	}
	return text, &p, nil
}
