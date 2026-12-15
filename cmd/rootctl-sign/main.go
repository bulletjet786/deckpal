package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "keygen":
		if len(os.Args) != 3 {
			usage()
			os.Exit(2)
		}
		privPath := os.Args[2]
		if _, err := os.Stat(privPath); err == nil {
			// Already exists: print existing public key without overwriting.
			pubHex, err := readPubKeyHex(privPath)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error reading existing key: %v\n", err)
				os.Exit(1)
			}
			fmt.Println(pubHex)
			return
		}
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			fmt.Fprintf(os.Stderr, "keygen failed: %v\n", err)
			os.Exit(1)
		}
		if err := os.MkdirAll(filepath.Dir(privPath), 0700); err != nil {
			fmt.Fprintf(os.Stderr, "mkdir failed: %v\n", err)
			os.Exit(1)
		}
		if err := os.WriteFile(privPath, []byte(hex.EncodeToString(priv)+"\n"), 0600); err != nil {
			fmt.Fprintf(os.Stderr, "write private key failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(hex.EncodeToString(pub))

	case "sign":
		if len(os.Args) != 5 {
			usage()
			os.Exit(2)
		}
		privPath, binPath, sigPath := os.Args[2], os.Args[3], os.Args[4]
		priv, err := readPrivKey(privPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read private key failed: %v\n", err)
			os.Exit(1)
		}
		data, err := os.ReadFile(binPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read binary failed: %v\n", err)
			os.Exit(1)
		}
		sig := ed25519.Sign(priv, data)
		if err := os.MkdirAll(filepath.Dir(sigPath), 0755); err != nil {
			fmt.Fprintf(os.Stderr, "mkdir sig dir failed: %v\n", err)
			os.Exit(1)
		}
		if err := os.WriteFile(sigPath, []byte(hex.EncodeToString(sig)+"\n"), 0644); err != nil {
			fmt.Fprintf(os.Stderr, "write sig failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("signed %s (%d bytes) -> %s\n", binPath, len(data), sigPath)

	default:
		usage()
		os.Exit(2)
	}
}

func readPrivKey(path string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	b, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, err
	}
	if len(b) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("invalid private key length: %d", len(b))
	}
	return ed25519.PrivateKey(b), nil
}

func readPubKeyHex(privPath string) (string, error) {
	priv, err := readPrivKey(privPath)
	if err != nil {
		return "", err
	}
	pub := priv.Public().(ed25519.PublicKey)
	return hex.EncodeToString(pub), nil
}

func usage() {
	fmt.Fprintln(os.Stderr, "Usage:")
	fmt.Fprintln(os.Stderr, "  rootctl-sign keygen <private-key-path>")
	fmt.Fprintln(os.Stderr, "  rootctl-sign sign <private-key-path> <binary-path> <out-sig-path>")
}
