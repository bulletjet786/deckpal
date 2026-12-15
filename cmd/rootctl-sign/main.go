package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

func main() {
	rootCmd := &cobra.Command{
		Use:          "rootctl-sign",
		Short:        "Ed25519 keygen and signing utility for deckhero-rootctl",
		SilenceUsage: true,
	}

	rootCmd.AddCommand(newKeygenCmd(), newSignCmd())

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func newKeygenCmd() *cobra.Command {
	var outPath string
	cmd := &cobra.Command{
		Use:   "keygen",
		Short: "Generate an Ed25519 private key (or print public key if it already exists)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := os.Stat(outPath); err == nil {
				pubHex, err := readPubKeyHex(outPath)
				if err != nil {
					return fmt.Errorf("read existing key: %w", err)
				}
				fmt.Println(pubHex)
				return nil
			}
			pub, priv, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				return fmt.Errorf("keygen failed: %w", err)
			}
			if err := os.MkdirAll(filepath.Dir(outPath), 0700); err != nil {
				return fmt.Errorf("mkdir failed: %w", err)
			}
			if err := os.WriteFile(outPath, []byte(hex.EncodeToString(priv)+"\n"), 0600); err != nil {
				return fmt.Errorf("write private key failed: %w", err)
			}
			fmt.Println(hex.EncodeToString(pub))
			return nil
		},
	}
	cmd.Flags().StringVarP(&outPath, "out", "o", "", "Output path for Ed25519 private key")
	_ = cmd.MarkFlagRequired("out")
	return cmd
}

func newSignCmd() *cobra.Command {
	var keyPath, binPath, sigPath string
	cmd := &cobra.Command{
		Use:   "sign",
		Short: "Sign a deckhero-rootctl binary with an Ed25519 private key",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			priv, err := readPrivKey(keyPath)
			if err != nil {
				return fmt.Errorf("read private key failed: %w", err)
			}
			data, err := os.ReadFile(binPath)
			if err != nil {
				return fmt.Errorf("read binary failed: %w", err)
			}
			sig := ed25519.Sign(priv, data)
			if err := os.MkdirAll(filepath.Dir(sigPath), 0755); err != nil {
				return fmt.Errorf("mkdir sig dir failed: %w", err)
			}
			if err := os.WriteFile(sigPath, []byte(hex.EncodeToString(sig)+"\n"), 0644); err != nil {
				return fmt.Errorf("write sig failed: %w", err)
			}
			fmt.Printf("signed %s (%d bytes) -> %s\n", binPath, len(data), sigPath)
			return nil
		},
	}
	cmd.Flags().StringVarP(&keyPath, "key", "k", "", "Path to Ed25519 private key")
	cmd.Flags().StringVarP(&binPath, "in", "i", "", "Path to binary to sign")
	cmd.Flags().StringVarP(&sigPath, "out", "o", "", "Output path for hex signature")
	_ = cmd.MarkFlagRequired("key")
	_ = cmd.MarkFlagRequired("in")
	_ = cmd.MarkFlagRequired("out")
	return cmd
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
