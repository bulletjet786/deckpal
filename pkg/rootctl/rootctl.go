package rootctl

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

	"deckhero/pkg/rootctl/verify"
)

// GetBinaryPath returns the canonical SSD path for the SUID root executor binary.
// Must reside on /home (never on an SD card mounted with nosuid).
func GetBinaryPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "deckhero", "bin", "deckhero-rootctl")
}

// IsInstalled reports whether deckhero-rootctl exists on disk.
func IsInstalled() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	st, err := os.Stat(GetBinaryPath())
	return err == nil && !st.IsDir()
}

// IsAuthorized verifies at runtime that deckhero-rootctl runs with effective UID 0
// (confirming root ownership, SUID bit, and a non-nosuid mount).
func IsAuthorized() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	p := GetBinaryPath()
	if _, err := os.Stat(p); err != nil {
		return false
	}
	out, err := exec.Command(p, "status").Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) == "authorized"
}

func gunzipEmbedded() ([]byte, error) {
	if !HasEmbeddedBinary || len(embeddedRootctlGZ) == 0 {
		return nil, fmt.Errorf("当前构建未内嵌 deckhero-rootctl")
	}
	gr, err := gzip.NewReader(bytes.NewReader(embeddedRootctlGZ))
	if err != nil {
		return nil, fmt.Errorf("解压 deckhero-rootctl 失败: %w", err)
	}
	defer gr.Close()
	data, err := io.ReadAll(gr)
	if err != nil {
		return nil, fmt.Errorf("读取解压后的 deckhero-rootctl 失败: %w", err)
	}
	return data, nil
}

// ExtractAndSync ensures deckhero-rootctl is extracted to ~/.local/share/deckhero/bin/deckhero-rootctl
// and kept up to date with the embedded signed binary.
//
// If an older authorized SUID deckhero-rootctl is already installed, ExtractAndSync
// automatically invokes `deckhero-rootctl self-upgrade <tmp> <sig>` so SUID root privileges
// carry over across DeckHero upgrades with zero password prompts.
func ExtractAndSync() error {
	if runtime.GOOS != "linux" || !HasEmbeddedBinary {
		return nil
	}
	data, err := gunzipEmbedded()
	if err != nil {
		return err
	}
	sigHex := embeddedSigHex()
	if err := verify.VerifyBinarySignature(data, sigHex); err != nil {
		return fmt.Errorf("内嵌 deckhero-rootctl 签名校验失败: %w", err)
	}

	target := GetBinaryPath()
	binDir := filepath.Dir(target)
	if err := os.MkdirAll(binDir, 0755); err != nil {
		return fmt.Errorf("创建目录 %s 失败: %w", binDir, err)
	}

	wantHash := verify.SHA256Hex(data)
	if existing, err := os.ReadFile(target); err == nil {
		if verify.SHA256Hex(existing) == wantHash {
			return nil // Already up to date
		}
		if IsAuthorized() {
			tmpPath := target + ".new"
			if err := os.WriteFile(tmpPath, data, 0755); err != nil {
				return fmt.Errorf("写入新版 deckhero-rootctl 临时文件失败: %w", err)
			}
			defer os.Remove(tmpPath)

			out, err := exec.Command(target, "self-upgrade", "--bin", tmpPath, "--sig", sigHex).CombinedOutput()
			if err != nil {
				return fmt.Errorf("deckhero-rootctl 验签自升级失败: %v (%s)", err, strings.TrimSpace(string(out)))
			}
			return nil
		}
	}

	// Fresh install or replacing an unauthorized binary.
	tmpPath := target + ".extracting"
	if err := os.WriteFile(tmpPath, data, 0755); err != nil {
		return fmt.Errorf("提取 deckhero-rootctl 失败: %w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("安装 deckhero-rootctl 失败: %w", err)
	}
	return nil
}

// Authorize performs the one-time Desktop Mode elevation prompt to grant SUID root
// (`chown root:root` + `chmod 4755`) to deckhero-rootctl.
func Authorize() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("Root 权限仅在 Linux/SteamOS 上可用")
	}
	if err := ExtractAndSync(); err != nil {
		return err
	}
	if IsAuthorized() {
		return nil
	}

	target := GetBinaryPath()
	if _, err := exec.LookPath("pkexec"); err != nil {
		return fmt.Errorf("未找到图形授权工具，请在桌面模式终端手动执行: sudo chown root:root %s && sudo chmod 4755 %s", target, target)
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

// Run executes a whitelisted deckhero-rootctl subcommand and returns its combined output.
func Run(args ...string) (string, error) {
	if runtime.GOOS != "linux" {
		return "", fmt.Errorf("deckhero-rootctl 仅在 Linux/SteamOS 上可用")
	}
	if !IsAuthorized() {
		return "", fmt.Errorf("Root 权限尚未授权，请先在桌面模式完成一次授权")
	}
	out, err := exec.Command(GetBinaryPath(), args...).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("rootctl %s 失败: %v (%s)", strings.Join(args, " "), err, text)
	}
	return text, nil
}
