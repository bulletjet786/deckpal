package helper

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"deckhero/pkg/helper/verify"
)

// GetHelperPath returns the canonical SSD path for the SUID root helper binary.
// Must reside on /home (never on an SD card mounted with nosuid).
func GetHelperPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "deckhero", "bin", "deckhero-helper")
}

// IsInstalled reports whether deckhero-helper exists on disk.
func IsInstalled() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	st, err := os.Stat(GetHelperPath())
	return err == nil && !st.IsDir()
}

// IsAuthorized verifies at runtime that deckhero-helper has effective UID 0
// (confirming root ownership, SUID bit, and a non-nosuid mount).
func IsAuthorized() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	p := GetHelperPath()
	if _, err := os.Stat(p); err != nil {
		return false
	}
	out, err := exec.Command(p, "status").Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) == "authorized"
}

// gunzipEmbedded decompresses the embedded deckhero-helper binary into memory.
func gunzipEmbedded() ([]byte, error) {
	if !HasEmbeddedHelper || len(embeddedHelperGZ) == 0 {
		return nil, fmt.Errorf("当前构建未内嵌 deckhero-helper")
	}
	gr, err := gzip.NewReader(bytes.NewReader(embeddedHelperGZ))
	if err != nil {
		return nil, fmt.Errorf("解压 deckhero-helper 失败: %w", err)
	}
	defer gr.Close()
	data, err := io.ReadAll(gr)
	if err != nil {
		return nil, fmt.Errorf("读取解压后的 deckhero-helper 失败: %w", err)
	}
	return data, nil
}

// ExtractAndSync ensures deckhero-helper is extracted to ~/.local/share/deckhero/bin/deckhero-helper
// and kept up to date with the embedded signed binary.
//
// If an older authorized SUID helper is already installed, ExtractAndSync automatically
// invokes `deckhero-helper self-upgrade <tmp> <sig>` so SUID root privileges carry over
// across DeckHero upgrades with zero password prompts.
func ExtractAndSync() error {
	if runtime.GOOS != "linux" || !HasEmbeddedHelper {
		return nil
	}
	data, err := gunzipEmbedded()
	if err != nil {
		return err
	}
	sigHex := embeddedSigHex()
	if err := verify.VerifyBinarySignature(data, sigHex); err != nil {
		return fmt.Errorf("内嵌 deckhero-helper 签名校验失败: %w", err)
	}

	target := GetHelperPath()
	binDir := filepath.Dir(target)
	if err := os.MkdirAll(binDir, 0755); err != nil {
		return fmt.Errorf("创建目录 %s 失败: %w", binDir, err)
	}

	wantHash := verify.SHA256Hex(data)
	if existing, err := os.ReadFile(target); err == nil {
		if verify.SHA256Hex(existing) == wantHash {
			return nil // Already up to date
		}
		// Existing helper differs: if it is already SUID root, use verified self-upgrade!
		if IsAuthorized() {
			tmpPath := target + ".new"
			if err := os.WriteFile(tmpPath, data, 0755); err != nil {
				return fmt.Errorf("写入新版 helper 临时文件失败: %w", err)
			}
			defer os.Remove(tmpPath)

			out, err := exec.Command(target, "self-upgrade", tmpPath, sigHex).CombinedOutput()
			if err != nil {
				return fmt.Errorf("helper 验签自升级失败: %v (%s)", err, strings.TrimSpace(string(out)))
			}
			return nil
		}
	}

	// Fresh install or replacing an unauthorized binary.
	tmpPath := target + ".extracting"
	if err := os.WriteFile(tmpPath, data, 0755); err != nil {
		return fmt.Errorf("提取 deckhero-helper 失败: %w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("安装 deckhero-helper 失败: %w", err)
	}
	return nil
}

// Authorize performs the one-time Desktop Mode pkexec authorization:
// sets owner to root:root and mode to 4755 (SUID root) on deckhero-helper.
func Authorize() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("Root 权限助手仅在 Linux/SteamOS 上可用")
	}
	if err := ExtractAndSync(); err != nil {
		return err
	}
	if IsAuthorized() {
		return nil
	}

	target := GetHelperPath()
	if _, err := exec.LookPath("pkexec"); err != nil {
		return fmt.Errorf("未找到 pkexec 图形授权工具，请在桌面模式终端手动执行: sudo chown root:root %s && sudo chmod 4755 %s", target, target)
	}

	cmd := exec.Command("pkexec", "sh", "-c", `chown root:root "$1" && chmod 4755 "$1"`, "--", target)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("授权已取消或失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	if !IsAuthorized() {
		return fmt.Errorf("授权未生效：请确认 DeckHero 安装在内置 SSD（~/.local/share/deckhero），而非带有 nosuid 的 SD 卡")
	}
	return nil
}

// Run executes a whitelisted deckhero-helper subcommand and returns its combined output.
func Run(args ...string) (string, error) {
	if runtime.GOOS != "linux" {
		return "", fmt.Errorf("deckhero-helper 仅在 Linux/SteamOS 上可用")
	}
	if !IsAuthorized() {
		return "", fmt.Errorf("Root 权限助手尚未授权，请先在桌面模式完成一次授权")
	}
	out, err := exec.Command(GetHelperPath(), args...).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("helper %s 失败: %v (%s)", strings.Join(args, " "), err, text)
	}
	return text, nil
}
