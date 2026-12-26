package files

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func TestListCopyMoveDelete(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	dstDir := filepath.Join(root, "dst")
	_ = os.MkdirAll(filepath.Join(srcDir, "sub"), 0755)
	_ = os.MkdirAll(dstDir, 0755)
	_ = os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("hello"), 0644)
	_ = os.WriteFile(filepath.Join(srcDir, "sub", "nested.txt"), []byte("world"), 0644)

	entries, err := ListDir(srcDir)
	if err != nil {
		t.Fatalf("ListDir failed: %v", err)
	}
	if len(entries) != 2 || !entries[0].IsDir || entries[0].Name != "sub" {
		t.Fatalf("expected dir 'sub' first, got %+v", entries)
	}

	// Copy file
	copied, err := CopyPath(filepath.Join(srcDir, "a.txt"), dstDir)
	if err != nil {
		t.Fatalf("CopyPath file failed: %v", err)
	}
	data, _ := os.ReadFile(copied)
	if string(data) != "hello" {
		t.Errorf("unexpected copied content: %q", string(data))
	}

	// Copy directory recursively
	copiedDir, err := CopyPath(filepath.Join(srcDir, "sub"), dstDir)
	if err != nil {
		t.Fatalf("CopyPath dir failed: %v", err)
	}
	nested, _ := os.ReadFile(filepath.Join(copiedDir, "nested.txt"))
	if string(nested) != "world" {
		t.Errorf("unexpected nested content: %q", string(nested))
	}

	// Move file
	moved, err := MovePath(filepath.Join(srcDir, "a.txt"), dstDir)
	if err != nil {
		t.Fatalf("MovePath failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(srcDir, "a.txt")); !os.IsNotExist(err) {
		t.Error("expected original file to be removed after MovePath")
	}
	if _, err := os.Stat(moved); err != nil {
		t.Errorf("expected moved file to exist: %v", err)
	}

	// Delete file & safety guard
	if err := DeletePath(moved); err != nil {
		t.Fatalf("DeletePath failed: %v", err)
	}
	if err := DeletePath("/"); err == nil {
		t.Error("expected DeletePath('/') to be blocked by safety guard")
	}
}

func TestExtractZipAndTarGz(t *testing.T) {
	root := t.TempDir()

	// Create test zip
	zipPath := filepath.Join(root, "mod.zip")
	zf, _ := os.Create(zipPath)
	zw := zip.NewWriter(zf)
	fw, _ := zw.Create("readme.txt")
	_, _ = fw.Write([]byte("zip-ok"))
	_ = zw.Close()
	_ = zf.Close()

	outZip, err := ExtractArchive(zipPath, root)
	if err != nil {
		t.Fatalf("ExtractArchive zip failed: %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(outZip, "readme.txt"))
	if string(got) != "zip-ok" {
		t.Errorf("unexpected zip extracted content: %q", string(got))
	}

	// Create test tar.gz
	tgzPath := filepath.Join(root, "pack.tar.gz")
	tf, _ := os.Create(tgzPath)
	gzw := gzip.NewWriter(tf)
	tw := tar.NewWriter(gzw)
	content := []byte("tgz-ok")
	_ = tw.WriteHeader(&tar.Header{Name: "patch.txt", Mode: 0644, Size: int64(len(content))})
	_, _ = tw.Write(content)
	_ = tw.Close()
	_ = gzw.Close()
	_ = tf.Close()

	outTgz, err := ExtractArchive(tgzPath, root)
	if err != nil {
		t.Fatalf("ExtractArchive tar.gz failed: %v", err)
	}
	got2, _ := os.ReadFile(filepath.Join(outTgz, "patch.txt"))
	if string(got2) != "tgz-ok" {
		t.Errorf("unexpected tar.gz extracted content: %q", string(got2))
	}
}
