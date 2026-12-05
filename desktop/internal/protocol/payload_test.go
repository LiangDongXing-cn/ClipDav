package protocol

import (
	"testing"

	"clipdav/internal/crypto"
)

func TestEncodeDecodePlaintext(t *testing.T) {
	raw, p, err := EncodeText("win-1234", "plain text", nil)
	if err != nil {
		t.Fatalf("EncodeText failed: %v", err)
	}
	if p.Encrypted {
		t.Fatalf("expected Encrypted=false")
	}
	got, decoded, err := DecodeText(raw, nil)
	if err != nil {
		t.Fatalf("DecodeText failed: %v", err)
	}
	if got != "plain text" || decoded.DeviceID != "win-1234" {
		t.Fatalf("unexpected decoded payload: %q %+v", got, decoded)
	}
}

func TestEncodeDecodeEncrypted(t *testing.T) {
	c, err := crypto.NewCipher("top-secret")
	if err != nil {
		t.Fatal(err)
	}
	raw, _, err := EncodeText("linux-abcd", "secret clipboard 🚀", c)
	if err != nil {
		t.Fatalf("EncodeText failed: %v", err)
	}
	if _, _, err := DecodeText(raw, nil); err == nil {
		t.Fatalf("expected error decoding encrypted payload without cipher")
	}
	got, decoded, err := DecodeText(raw, c)
	if err != nil {
		t.Fatalf("DecodeText failed: %v", err)
	}
	if got != "secret clipboard 🚀" || !decoded.Encrypted {
		t.Fatalf("unexpected decoded output: %q %+v", got, decoded)
	}
}
