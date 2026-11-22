package clash

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ExtractAssets unpacks the embedded Mihomo binary and WebUI assets to ~/.local/share/deckhero.
// On macOS or platforms without embedded assets, this function is a no-op.
func ExtractAssets() error {
	if !HasEmbeddedAssets {
		return nil
	}

	if err := EnsureDirectories(); err != nil {
		return fmt.Errorf("failed to prepare deckhero directories: %w", err)
	}

	// 1. Extract Mihomo binary
	if err := extractMihomo(); err != nil {
		return fmt.Errorf("failed to extract mihomo binary: %w", err)
	}

	// 2. Extract WebUI static files
	if err := extractWebUI(); err != nil {
		return fmt.Errorf("failed to extract webui: %w", err)
	}

	return nil
}

func extractMihomo() error {
	binPath := GetMihomoBinPath()

	// If binary already exists and is non-empty, skip extraction
	if fi, err := os.Stat(binPath); err == nil && fi.Size() > 0 {
		return nil
	}

	if len(MihomoGz) == 0 {
		return fmt.Errorf("embedded mihomo payload is empty")
	}

	gzReader, err := gzip.NewReader(bytes.NewReader(MihomoGz))
	if err != nil {
		return fmt.Errorf("failed to open gzip reader for mihomo: %w", err)
	}
	defer gzReader.Close()

	// Write to temporary file first, then atomically rename
	tmpPath := binPath + ".tmp"
	outFile, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return fmt.Errorf("failed to create temp mihomo binary: %w", err)
	}

	if _, err := io.Copy(outFile, gzReader); err != nil {
		outFile.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to decompress mihomo binary: %w", err)
	}
	outFile.Close()

	if err := os.Chmod(tmpPath, 0755); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to chmod mihomo: %w", err)
	}

	if err := os.Rename(tmpPath, binPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to move mihomo to %s: %w", binPath, err)
	}

	return nil
}

func extractWebUI() error {
	uiDir := GetWebUIDir()
	indexHtml := filepath.Join(uiDir, "index.html")

	// If index.html already exists, skip extraction
	if fi, err := os.Stat(indexHtml); err == nil && fi.Size() > 0 {
		return nil
	}

	if len(WebUIGz) == 0 {
		return fmt.Errorf("embedded webui payload is empty")
	}

	gzReader, err := gzip.NewReader(bytes.NewReader(WebUIGz))
	if err != nil {
		return fmt.Errorf("failed to open gzip reader for webui: %w", err)
	}
	defer gzReader.Close()

	tarReader := tar.NewReader(gzReader)

	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("tar read error: %w", err)
		}

		// Prevent zip-slip directory traversal
		cleanName := filepath.Clean(header.Name)
		if strings.HasPrefix(cleanName, "..") || strings.HasPrefix(cleanName, "/") {
			continue
		}

		targetPath := filepath.Join(uiDir, cleanName)

		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(targetPath, 0755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
				return err
			}
			outFile, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
			if err != nil {
				return err
			}
			if _, err := io.Copy(outFile, tarReader); err != nil {
				outFile.Close()
				return err
			}
			outFile.Close()
		}
	}

	return nil
}
