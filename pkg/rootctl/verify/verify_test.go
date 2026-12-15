package verify

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"testing"
)

func TestVerifyBinarySignatureWithKey(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey failed: %v", err)
	}
	pubHex := hex.EncodeToString(pub)

	payload := []byte("ELF-fake-deckhero-helper-binary-v1")
	sigHex := hex.EncodeToString(ed25519.Sign(priv, payload))

	if err := VerifyBinarySignatureWithKey(payload, sigHex, pubHex); err != nil {
		t.Fatalf("expected valid signature to pass, got: %v", err)
	}

	if err := VerifyBinarySignatureWithKey(payload, "  "+sigHex+"\n", " "+pubHex+"\n"); err != nil {
		t.Fatalf("expected trimmed signature to pass, got: %v", err)
	}

	tampered := append([]byte(nil), payload...)
	tampered[0] ^= 0xff
	if err := VerifyBinarySignatureWithKey(tampered, sigHex, pubHex); err == nil {
		t.Fatal("expected tampered payload to fail verification")
	}

	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	if err := VerifyBinarySignatureWithKey(payload, sigHex, hex.EncodeToString(otherPub)); err == nil {
		t.Fatal("expected wrong public key to fail verification")
	}

	if err := VerifyBinarySignatureWithKey(nil, sigHex, pubHex); err == nil {
		t.Fatal("expected empty payload to fail verification")
	}

	if err := VerifyBinarySignatureWithKey(payload, "not-hex", pubHex); err == nil {
		t.Fatal("expected malformed signature to fail verification")
	}
}

func TestPublicKeyHexValid(t *testing.T) {
	raw, err := hex.DecodeString(PublicKeyHex)
	if err != nil {
		t.Fatalf("PublicKeyHex is not valid hex: %v", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		t.Fatalf("expected %d-byte public key, got %d", ed25519.PublicKeySize, len(raw))
	}
}
