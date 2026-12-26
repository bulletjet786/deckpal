package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

type updateManifest struct {
	Version   string `json:"version"`
	Notes     string `json:"notes,omitempty"`
	Date      string `json:"date,omitempty"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
}

func main() {
	rootCmd := &cobra.Command{
		Use:          "rootctl-sign",
		Short:        "Ed25519 keygen, rootctl signing, and mygo.Updater release packager",
		SilenceUsage: true,
	}

	rootCmd.AddCommand(newKeygenCmd(), newPubkeyCmd(), newSignCmd(), newReleaseCmd())

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func newKeygenCmd() *cobra.Command {
	var outPath string
	cmd := &cobra.Command{
		Use:   "keygen",
		Short: "Generate an Ed25519 private key (or print hex public key if it already exists)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := os.Stat(outPath); err == nil {
				pub, err := readPubKey(outPath)
				if err != nil {
					return fmt.Errorf("read existing key: %w", err)
				}
				fmt.Println(hex.EncodeToString(pub))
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

func newPubkeyCmd() *cobra.Command {
	var keyPath string
	var format string
	cmd := &cobra.Command{
		Use:   "pubkey",
		Short: "Print public key derived from Ed25519 private key (hex or base64)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			pub, err := readPubKey(keyPath)
			if err != nil {
				return fmt.Errorf("read private key: %w", err)
			}
			switch format {
			case "base64":
				fmt.Println(base64.StdEncoding.EncodeToString(pub))
			case "hex":
				fmt.Println(hex.EncodeToString(pub))
			default:
				return fmt.Errorf("unsupported format %q (use hex or base64)", format)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&keyPath, "key", "k", "", "Path to Ed25519 private key")
	cmd.Flags().StringVar(&format, "format", "base64", "Output encoding: base64 (for mygo.Updater) or hex")
	_ = cmd.MarkFlagRequired("key")
	return cmd
}

func newSignCmd() *cobra.Command {
	var keyPath, binPath, sigPath string
	cmd := &cobra.Command{
		Use:   "sign",
		Short: "Sign a deckpal-rootctl binary with an Ed25519 private key",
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

func newReleaseCmd() *cobra.Command {
	var keyPath, binPath, version, urlPrefix, outDir, notes string
	cmd := &cobra.Command{
		Use:   "release",
		Short: "Package deckpal binary into a mygo.Updater tar.gz archive and signed update-linux-amd64.json",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			priv, err := readPrivKey(keyPath)
			if err != nil {
				return fmt.Errorf("read private key: %w", err)
			}
			ver := strings.TrimPrefix(strings.TrimSpace(version), "v")
			if ver == "" {
				return fmt.Errorf("version must not be empty")
			}
			urlPrefix = strings.TrimRight(strings.TrimSpace(urlPrefix), "/")

			verDir := filepath.Join(outDir, "v"+ver)
			if err := os.MkdirAll(verDir, 0755); err != nil {
				return fmt.Errorf("mkdir %s: %w", verDir, err)
			}

			archiveName := "deckpal-linux-amd64.tar.gz"
			archivePath := filepath.Join(verDir, archiveName)

			size, digest, err := writeSingleBinaryTarGz(binPath, "deckpal", archivePath)
			if err != nil {
				return fmt.Errorf("create tar.gz: %w", err)
			}

			// mygo.Updater verifies ed25519.Verify(pub, sha256(archive), base64(signature)).
			sigB64 := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, digest))

			manifest := updateManifest{
				Version:   ver,
				Notes:     notes,
				Date:      time.Now().UTC().Format(time.RFC3339),
				URL:       fmt.Sprintf("%s/v%s/%s", urlPrefix, ver, archiveName),
				Size:      size,
				Signature: sigB64,
			}

			manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
			if err != nil {
				return err
			}
			manifestPath := filepath.Join(outDir, "update-linux-amd64.json")
			if err := os.WriteFile(manifestPath, append(manifestBytes, '\n'), 0644); err != nil {
				return fmt.Errorf("write manifest: %w", err)
			}

			fmt.Printf("packaged v%s -> %s (%d bytes)\nmanifest -> %s\n", ver, archivePath, size, manifestPath)
			return nil
		},
	}
	cmd.Flags().StringVarP(&keyPath, "key", "k", "", "Path to Ed25519 private key")
	cmd.Flags().StringVar(&binPath, "bin", "", "Path to compiled deckpal-linux binary")
	cmd.Flags().StringVar(&version, "version", "", "Release version (e.g. 0.1.0)")
	cmd.Flags().StringVar(&urlPrefix, "url-prefix", "https://deckpal.gamedev.tools/releases", "Public base URL for releases")
	cmd.Flags().StringVar(&outDir, "out-dir", "dist/releases", "Output directory for archive and manifest")
	cmd.Flags().StringVar(&notes, "notes", "", "Optional release notes")
	_ = cmd.MarkFlagRequired("key")
	_ = cmd.MarkFlagRequired("bin")
	_ = cmd.MarkFlagRequired("version")
	return cmd
}

func writeSingleBinaryTarGz(srcBin, entryName, dstArchive string) (int64, []byte, error) {
	in, err := os.Open(srcBin)
	if err != nil {
		return 0, nil, err
	}
	defer in.Close()

	st, err := in.Stat()
	if err != nil {
		return 0, nil, err
	}

	out, err := os.Create(dstArchive)
	if err != nil {
		return 0, nil, err
	}
	defer out.Close()

	h := sha256.New()
	cw := &countingWriter{w: io.MultiWriter(out, h)}

	gz, err := gzip.NewWriterLevel(cw, gzip.BestCompression)
	if err != nil {
		return 0, nil, err
	}
	tw := tar.NewWriter(gz)

	hdr := &tar.Header{
		Name:    entryName,
		Mode:    0755,
		Size:    st.Size(),
		ModTime: time.Now().UTC(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return 0, nil, err
	}
	if _, err := io.Copy(tw, in); err != nil {
		return 0, nil, err
	}
	if err := tw.Close(); err != nil {
		return 0, nil, err
	}
	if err := gz.Close(); err != nil {
		return 0, nil, err
	}
	if err := out.Sync(); err != nil {
		return 0, nil, err
	}

	return cw.n, h.Sum(nil), nil
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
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

func readPubKey(privPath string) (ed25519.PublicKey, error) {
	priv, err := readPrivKey(privPath)
	if err != nil {
		return nil, err
	}
	return priv.Public().(ed25519.PublicKey), nil
}
