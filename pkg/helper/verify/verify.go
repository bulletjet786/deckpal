package verify

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// HelperVersion is bumped whenever deckhero-helper gains new subcommands or fixes.
const HelperVersion = "1"

// PublicKeyHex is the Ed25519 public key used by deckhero-helper to verify
// signed self-upgrades. Only binaries signed by the matching private key can
// inherit SUID root privileges.
const PublicKeyHex = "5c3285c4f80e85c3f19b0f832b3fdd3c839d4ad0c6a9ace3a0b62d8b52de44c6"

// VerifyBinarySignature verifies that data was signed by the trusted Ed25519
// private key corresponding to PublicKeyHex.
func VerifyBinarySignature(data []byte, sigHex string) error {
	return VerifyBinarySignatureWithKey(data, sigHex, PublicKeyHex)
}

// VerifyBinarySignatureWithKey verifies data against sigHex using an explicit
// hex-encoded Ed25519 public key (exported for unit tests).
func VerifyBinarySignatureWithKey(data []byte, sigHex, pubKeyHex string) error {
	if len(data) == 0 {
		return fmt.Errorf("empty binary payload")
	}
	pubBytes, err := hex.DecodeString(strings.TrimSpace(pubKeyHex))
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return fmt.Errorf("invalid Ed25519 public key")
	}
	sigBytes, err := hex.DecodeString(strings.TrimSpace(sigHex))
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return fmt.Errorf("invalid Ed25519 signature format")
	}
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), data, sigBytes) {
		return fmt.Errorf("Ed25519 signature verification failed")
	}
	return nil
}

// SHA256Hex returns the lowercase hex-encoded SHA-256 digest of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
