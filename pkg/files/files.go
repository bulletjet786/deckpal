package files

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Entry represents a single file or directory in the file manager.
type Entry struct {
	Name      string
	Path      string
	IsDir     bool
	Size      int64
	ModTime   time.Time
	IsArchive bool
	IsExe     bool
}

// Shortcut represents a quick-access sidebar location.
type Shortcut struct {
	Label  string `json:"label"`
	Path   string `json:"path"`
	Pinned bool   `json:"pinned,omitempty"`
}

// IsExe reports whether the filename is a Windows executable (.exe).
func IsExe(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), ".exe")
}

// IsArchive reports whether the filename has a supported archive extension.
func IsArchive(name string) bool {
	lower := strings.ToLower(name)
	exts := []string{
		".zip", ".tar.gz", ".tgz", ".tar", ".gz",
		".7z", ".rar", ".tar.xz", ".txz", ".tar.zst",
	}
	for _, ext := range exts {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// FormatSize formats byte sizes into human-readable strings.
func FormatSize(b int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case b >= gb:
		return fmt.Sprintf("%.2f GB", float64(b)/float64(gb))
	case b >= mb:
		return fmt.Sprintf("%.1f MB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

// GetQuickShortcuts returns Steam Deck / desktop quick-access directories that exist on disk.
func GetQuickShortcuts(steamRoot string) []Shortcut {
	home, _ := os.UserHomeDir()
	var list []Shortcut
	addIfExists := func(label, p string) {
		if p == "" {
			return
		}
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			list = append(list, Shortcut{Label: label, Path: p})
		}
	}

	addIfExists("主目录", home)
	addIfExists("下载目录", filepath.Join(home, "Downloads"))
	addIfExists("桌面", filepath.Join(home, "Desktop"))

	if steamRoot != "" {
		addIfExists("Steam 游戏", filepath.Join(steamRoot, "steamapps", "common"))
	}

	// Auto-detect SD cards / external drives on SteamOS (/run/media/* and /run/media/deck/*)
	if runtime.GOOS == "linux" {
		seen := map[string]bool{}
		for _, pattern := range []string{"/run/media/*", "/run/media/deck/*"} {
			matches, _ := filepath.Glob(pattern)
			for _, m := range matches {
				base := filepath.Base(m)
				if base == "deck" || seen[m] {
					continue
				}
				if fi, err := os.Stat(m); err == nil && fi.IsDir() {
					seen[m] = true
					label := "SD 卡"
					if base != "mmcblk0p1" {
						label = "存储 · " + base
					}
					list = append(list, Shortcut{Label: label, Path: m})
				}
			}
		}
	}

	return list
}

// ListDir returns sorted entries for dir (directories first, non-hidden before hidden).
func ListDir(dir string) ([]Entry, error) {
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	entries := make([]Entry, 0, len(dirEntries))
	for _, de := range dirEntries {
		info, err := de.Info()
		if err != nil {
			continue
		}
		name := de.Name()
		isDir := de.IsDir()
		entries = append(entries, Entry{
			Name:      name,
			Path:      filepath.Join(dir, name),
			IsDir:     isDir,
			Size:      info.Size(),
			ModTime:   info.ModTime(),
			IsArchive: !isDir && IsArchive(name),
			IsExe:     !isDir && IsExe(name),
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		aDot := strings.HasPrefix(a.Name, ".")
		bDot := strings.HasPrefix(b.Name, ".")
		if aDot != bDot {
			return !aDot
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})

	return entries, nil
}

// uniqueDestPath avoids overwriting existing files by appending " (copy)" if needed.
func uniqueDestPath(dstDir, baseName string) string {
	target := filepath.Join(dstDir, baseName)
	if _, err := os.Stat(target); os.IsNotExist(err) {
		return target
	}
	ext := filepath.Ext(baseName)
	stem := strings.TrimSuffix(baseName, ext)
	for i := 1; i < 1000; i++ {
		suffix := " (copy)"
		if i > 1 {
			suffix = fmt.Sprintf(" (copy %d)", i)
		}
		candidate := filepath.Join(dstDir, stem+suffix+ext)
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return target
}

func isSubpath(parent, child string) bool {
	pAbs, err1 := filepath.Abs(parent)
	cAbs, err2 := filepath.Abs(child)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(pAbs, cAbs)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, "..") && rel != "")
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

func copyDirRecursive(src, dst string) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, srcInfo.Mode()); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if err := copyDirRecursive(srcPath, dstPath); err != nil {
				return err
			}
		} else if info.Mode()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(srcPath)
			if err != nil {
				return err
			}
			if err := os.Symlink(linkTarget, dstPath); err != nil {
				return err
			}
		} else {
			if err := copyFile(srcPath, dstPath, info.Mode()); err != nil {
				return err
			}
		}
	}
	return nil
}

// CopyPath copies a file or directory recursively into dstDir.
func CopyPath(src, dstDir string) (string, error) {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return "", fmt.Errorf("源文件不存在: %w", err)
	}
	if srcInfo.IsDir() && isSubpath(src, dstDir) {
		return "", fmt.Errorf("不能将文件夹复制到其自身内部")
	}
	dstPath := uniqueDestPath(dstDir, filepath.Base(src))
	if srcInfo.IsDir() {
		if err := copyDirRecursive(src, dstPath); err != nil {
			return "", err
		}
		return dstPath, nil
	}
	if err := copyFile(src, dstPath, srcInfo.Mode()); err != nil {
		return "", err
	}
	return dstPath, nil
}

// MovePath moves a file or directory into dstDir, automatically handling cross-filesystem moves (e.g. SSD <-> SD card).
func MovePath(src, dstDir string) (string, error) {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return "", fmt.Errorf("源文件不存在: %w", err)
	}
	if filepath.Clean(filepath.Dir(src)) == filepath.Clean(dstDir) {
		return src, fmt.Errorf("文件已在当前目录中")
	}
	if srcInfo.IsDir() && isSubpath(src, dstDir) {
		return "", fmt.Errorf("不能将文件夹移动到其自身内部")
	}

	dstPath := uniqueDestPath(dstDir, filepath.Base(src))
	if err := os.Rename(src, dstPath); err == nil {
		return dstPath, nil
	}

	// Cross-device fallback (EXDEV): copy then remove source
	copiedPath, err := CopyPath(src, dstDir)
	if err != nil {
		return "", fmt.Errorf("跨分区移动失败: %w", err)
	}
	if err := os.RemoveAll(src); err != nil {
		return copiedPath, fmt.Errorf("已复制到目标，但清理源文件失败: %w", err)
	}
	return copiedPath, nil
}

// DeletePath safely removes a file or directory, blocking critical system/home root paths.
func DeletePath(target string) error {
	clean := filepath.Clean(target)
	home, _ := os.UserHomeDir()
	protected := map[string]bool{
		"/":          true,
		"/home":      true,
		"/etc":       true,
		"/usr":       true,
		"/var":       true,
		"/run":       true,
		"/run/media": true,
	}
	if home != "" {
		protected[filepath.Clean(home)] = true
	}
	if protected[clean] {
		return fmt.Errorf("安全保护：禁止删除系统或主目录 %s", clean)
	}
	return os.RemoveAll(clean)
}

func archiveFolderName(archiveName string) string {
	lower := strings.ToLower(archiveName)
	for _, ext := range []string{".tar.gz", ".tar.xz", ".tar.zst", ".tgz", ".txz", ".zip", ".tar", ".7z", ".rar", ".gz"} {
		if strings.HasSuffix(lower, ext) {
			stem := archiveName[:len(archiveName)-len(ext)]
			if stem != "" {
				return stem
			}
		}
	}
	return archiveName + "_extracted"
}

// ExtractArchive extracts an archive into a new subfolder inside dstDir.
// Uses pure Go stdlib for .zip / .tar.gz / .tgz / .tar / .gz, and system bsdtar/7z fallback for .7z / .rar / .tar.xz / .tar.zst.
func ExtractArchive(archivePath, dstDir string) (string, error) {
	base := filepath.Base(archivePath)
	lower := strings.ToLower(base)
	outDir := uniqueDestPath(dstDir, archiveFolderName(base))

	switch {
	case strings.HasSuffix(lower, ".zip"):
		return outDir, extractZip(archivePath, outDir)
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz"):
		return outDir, extractTarGz(archivePath, outDir)
	case strings.HasSuffix(lower, ".tar"):
		return outDir, extractTar(archivePath, outDir)
	case strings.HasSuffix(lower, ".gz"):
		return outDir, extractSingleGz(archivePath, outDir)
	default:
		return outDir, extractWithSystemTool(archivePath, outDir)
	}
}

func safeJoin(root, rel string) (string, error) {
	cleanRel := filepath.Clean(rel)
	if strings.HasPrefix(cleanRel, "..") || filepath.IsAbs(cleanRel) {
		return "", fmt.Errorf("检测到不安全的压缩包路径: %s", rel)
	}
	target := filepath.Join(root, cleanRel)
	if !isSubpath(root, target) {
		return "", fmt.Errorf("压缩包路径越界: %s", rel)
	}
	return target, nil
}

func extractZip(archivePath, outDir string) error {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("打开 ZIP 失败: %w", err)
	}
	defer r.Close()

	if err := os.MkdirAll(outDir, 0755); err != nil {
		return err
	}
	for _, f := range r.File {
		target, err := safeJoin(outDir, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode())
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		rc.Close()
		out.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

func extractTarStream(tr *tar.Reader, outDir string) error {
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return err
	}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("读取 TAR 失败: %w", err)
		}
		target, err := safeJoin(outDir, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode)
			if mode == 0 {
				mode = 0644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, tr)
			out.Close()
			if copyErr != nil {
				return copyErr
			}
		}
	}
	return nil
}

func extractTarGz(archivePath, outDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("打开 GZIP 失败: %w", err)
	}
	defer gz.Close()
	return extractTarStream(tar.NewReader(gz), outDir)
}

func extractTar(archivePath, outDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	return extractTarStream(tar.NewReader(f), outDir)
}

func extractSingleGz(archivePath, outDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	if err := os.MkdirAll(outDir, 0755); err != nil {
		return err
	}
	outName := strings.TrimSuffix(filepath.Base(archivePath), ".gz")
	if outName == "" {
		outName = "extracted"
	}
	out, err := os.OpenFile(filepath.Join(outDir, outName), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, gz)
	return err
}

func extractWithSystemTool(archivePath, outDir string) error {
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return err
	}
	if _, err := exec.LookPath("bsdtar"); err == nil {
		if out, err := exec.Command("bsdtar", "-xf", archivePath, "-C", outDir).CombinedOutput(); err == nil {
			return nil
		} else {
			return fmt.Errorf("bsdtar 解压失败: %v (%s)", err, strings.TrimSpace(string(out)))
		}
	}
	if _, err := exec.LookPath("7z"); err == nil {
		if out, err := exec.Command("7z", "x", "-y", "-o"+outDir, archivePath).CombinedOutput(); err == nil {
			return nil
		} else {
			return fmt.Errorf("7z 解压失败: %v (%s)", err, strings.TrimSpace(string(out)))
		}
	}
	_ = os.RemoveAll(outDir)
	return fmt.Errorf("系统未安装 bsdtar 或 7z，暂不支持解压该格式")
}
