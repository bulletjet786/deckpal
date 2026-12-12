package clash

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"

	"deckhero/pkg/helper"
)

const (
	ServiceName          = "deckhero-clash.service"
	SystemServicePath    = "/etc/systemd/system/deckhero-clash.service"
	PolkitRulePath       = "/etc/polkit-1/rules.d/50-deckhero-service.rules"
	AtomicUpdateKeepPath = "/etc/atomic-update.conf.d/deckhero.conf"
)

// Default paths for SteamOS / Linux.
func GetDeckHeroDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "deckhero")
}

func GetMihomoBinPath() string {
	return filepath.Join(GetDeckHeroDir(), "bin", "mihomo")
}

func GetWebUIDir() string {
	return filepath.Join(GetConfigDir(), "ui")
}

func GetDeckHeroConfigDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "deckhero")
}

func GetConfigDir() string {
	return filepath.Join(GetDeckHeroConfigDir(), "clash")
}

func GetConfigPath() string {
	return filepath.Join(GetConfigDir(), "config.yaml")
}

// EnsureDirectories creates required directories in ~/.local/share/deckhero and ~/.config/deckhero/clash.
func EnsureDirectories() error {
	dirs := []string{
		filepath.Join(GetDeckHeroDir(), "bin"),
		GetWebUIDir(),
		GetConfigDir(),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0755); err != nil {
			return fmt.Errorf("failed to create directory %s: %w", d, err)
		}
	}
	return nil
}

// GenerateDefaultConfig returns an optimized default config.yaml for SteamOS.
func GenerateDefaultConfig() string {
	return `mixed-port: 7890
allow-lan: false
mode: rule
log-level: info
external-controller: 127.0.0.1:9090
secret: ""
external-ui: "ui"

dns:
  enable: true
  listen: 127.0.0.1:1053
  enhanced-mode: fake-ip
  fake-ip-range: 198.18.0.1/16
  nameserver:
    - 223.5.5.5
    - 119.29.29.29

tun:
  enable: true
  stack: mixed
  dns-hijack:
    - any:53
    - tcp://any:53
  auto-route: true
  auto-detect-interface: true

proxies:
  # 预设直连与示例节点 (导入订阅后会自动覆盖)
  - name: "直连 (Direct)"
    type: direct
    udp: true

proxy-groups:
  - name: PROXY
    type: select
    proxies:
      - "直连 (Direct)"

rules:
  # Steam CDN 满速直连 (不耗代理流量)
  - DOMAIN-SUFFIX,steamcontent.com,DIRECT
  - DOMAIN-SUFFIX,steamstatic.com,DIRECT
  - DOMAIN-SUFFIX,cm.steampowered.com,DIRECT
  - DOMAIN-SUFFIX,steamserver.net,DIRECT
  # Steam 社区与商店分流走代理
  - DOMAIN-SUFFIX,steamcommunity.com,PROXY
  - DOMAIN-SUFFIX,steampowered.com,PROXY
  - MATCH,DIRECT
`
}

// EnsureDefaultConfig creates config.yaml if not already present.
func EnsureDefaultConfig() error {
	cfgPath := GetConfigPath()
	if _, err := os.Stat(cfgPath); err == nil {
		return nil // already exists
	}
	return os.WriteFile(cfgPath, []byte(GenerateDefaultConfig()), 0644)
}

// GenerateServiceUnitContent returns the system-level systemd unit file content.
// Uses explicit absolute paths because User=root would expand %h to /root.
func GenerateServiceUnitContent() string {
	return fmt.Sprintf(`[Unit]
Description=DeckHero Mihomo (Clash.Meta) Daemon
After=network-online.target
Wants=network-online.target

[Service]
Type=exec
User=root
WorkingDirectory=%s
ExecStart=%s -d %s
Restart=on-failure
RestartSec=3s
LimitNOFILE=65535

# 优雅停机保证：给予 10 秒关闭连接与释放 TUN 虚拟网卡
KillMode=control-group
TimeoutStopSec=10s
SendSIGKILL=yes

[Install]
WantedBy=multi-user.target
`, GetConfigDir(), GetMihomoBinPath(), GetConfigDir())
}

// GeneratePolkitRule returns the scoped polkit rule allowing wheel users to
// manage deckhero-clash.service without password prompts.
func GeneratePolkitRule() string {
	return `// Allow wheel group (deck) to manage deckhero-clash.service without password prompts
polkit.addRule(function(action, subject) {
    if (!subject.isInGroup("wheel")) {
        return;
    }
    if (action.id === "org.freedesktop.systemd1.manage-units" &&
        action.lookup("unit") === "deckhero-clash.service") {
        return polkit.Result.YES;
    }
    if (action.id === "org.freedesktop.systemd1.manage-unit-files") {
        return polkit.Result.YES;
    }
});
`
}

// GenerateAtomicUpdateKeep returns the SteamOS OTA keep-list entry preserving the polkit rule.
func GenerateAtomicUpdateKeep() string {
	return PolkitRulePath + "\n"
}

// IsSystemServiceConfigured checks whether the system service is installed and controllable
// either via the SUID deckhero-helper or via the legacy Polkit + OTA keep-list setup.
func IsSystemServiceConfigured() bool {
	if runtime.GOOS != "linux" {
		return true
	}
	if _, err := os.Stat(SystemServicePath); err != nil {
		return false
	}
	if helper.IsAuthorized() {
		return true
	}
	if _, err := os.Stat(AtomicUpdateKeepPath); err != nil {
		return false
	}
	return true
}

// IsDesktopMode detects whether the app is running inside a desktop session with a Polkit auth agent
// (e.g. KDE Plasma Desktop Mode) rather than SteamOS Gaming Mode (Gamescope).
func IsDesktopMode() bool {
	if runtime.GOOS != "linux" {
		return true
	}
	// Check if KDE polkit auth agent is running (reliable signal for SteamOS Desktop Mode)
	if err := exec.Command("pgrep", "-f", "polkit-kde-authentication-agent").Run(); err == nil {
		return true
	}
	desktop := strings.ToUpper(os.Getenv("XDG_CURRENT_DESKTOP"))
	if strings.Contains(desktop, "KDE") || strings.Contains(desktop, "GNOME") || strings.Contains(desktop, "XFCE") {
		return true
	}
	return false
}

// HasUserPassword checks whether the current Linux user has a password set (not NP/empty).
func HasUserPassword() bool {
	if runtime.GOOS != "linux" {
		return true
	}
	u, err := user.Current()
	if err != nil {
		return true
	}
	out, err := exec.Command("passwd", "-S", u.Username).Output()
	if err != nil {
		return true // fail-open if passwd -S is unavailable
	}
	fields := strings.Fields(string(out))
	if len(fields) >= 2 && (fields[1] == "NP" || fields[1] == "L") {
		return false
	}
	return true
}

// SetupSystemService ensures deckhero-clash.service is installed.
// Prefers the persistent SUID deckhero-helper (one-time Desktop Mode pkexec authorize if needed),
// eliminating /etc/polkit-1 and /etc/atomic-update.conf.d maintenance across SteamOS OTA updates.
func SetupSystemService() error {
	if runtime.GOOS != "linux" {
		return nil
	}
	if err := EnsureDirectories(); err != nil {
		return err
	}
	if err := EnsureDefaultConfig(); err != nil {
		return err
	}
	if err := ExtractAssets(); err != nil {
		return err
	}

	if IsSystemServiceConfigured() {
		return nil
	}

	if !helper.IsAuthorized() {
		if !IsDesktopMode() {
			return fmt.Errorf("首次开启网络加速需先切换到桌面模式完成一次 Root 助手授权")
		}
		if !HasUserPassword() {
			return fmt.Errorf("当前账户尚未设置密码，请先在桌面系统设置中设置密码后再授权")
		}
		if err := helper.Authorize(); err != nil {
			return err
		}
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("获取用户主目录失败: %w", err)
	}
	if _, err := helper.Run("clash-setup", home); err != nil {
		return err
	}
	return nil
}

// StartService starts the system-level deckhero-clash.service (passwordless once configured).
func StartService() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("systemd 仅在 Linux/SteamOS 上可用")
	}
	if helper.IsAuthorized() {
		if _, err := os.Stat(SystemServicePath); err != nil {
			if err := SetupSystemService(); err != nil {
				return err
			}
		}
		_, err := helper.Run("clash-start")
		return err
	}
	if !IsSystemServiceConfigured() {
		return fmt.Errorf("网络加速服务尚未完成首次授权")
	}
	if out, err := exec.Command("systemctl", "start", ServiceName).CombinedOutput(); err != nil {
		return fmt.Errorf("启动服务失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// StopService stops the system-level deckhero-clash.service.
func StopService() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("systemd 仅在 Linux/SteamOS 上可用")
	}
	if helper.IsAuthorized() {
		_, err := helper.Run("clash-stop")
		return err
	}
	if out, err := exec.Command("systemctl", "stop", ServiceName).CombinedOutput(); err != nil {
		return fmt.Errorf("停止服务失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// RestartService restarts the system-level deckhero-clash.service.
func RestartService() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("systemd 仅在 Linux/SteamOS 上可用")
	}
	if helper.IsAuthorized() {
		_, err := helper.Run("clash-restart")
		return err
	}
	if out, err := exec.Command("systemctl", "restart", ServiceName).CombinedOutput(); err != nil {
		return fmt.Errorf("重启服务失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// EnableService enables deckhero-clash.service for auto-start.
func EnableService() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("systemd 仅在 Linux/SteamOS 上可用")
	}
	if helper.IsAuthorized() {
		_, err := helper.Run("clash-enable")
		return err
	}
	if out, err := exec.Command("systemctl", "enable", ServiceName).CombinedOutput(); err != nil {
		return fmt.Errorf("开启自启失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// DisableService disables deckhero-clash.service auto-start.
func DisableService() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("systemd 仅在 Linux/SteamOS 上可用")
	}
	if helper.IsAuthorized() {
		_, err := helper.Run("clash-disable")
		return err
	}
	if out, err := exec.Command("systemctl", "disable", ServiceName).CombinedOutput(); err != nil {
		return fmt.Errorf("取消自启失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// UninstallSystemService removes the system-level systemd unit and any legacy polkit/OTA files.
// Uses deckhero-helper passwordlessly (even in Gaming Mode) when authorized; falls back to pkexec otherwise.
func UninstallSystemService() error {
	if runtime.GOOS != "linux" {
		return nil
	}
	if helper.IsAuthorized() {
		_, err := helper.Run("clash-uninstall")
		return err
	}
	if !IsSystemServiceConfigured() {
		return nil
	}
	if !IsDesktopMode() {
		return fmt.Errorf("已启用网络加速服务，请先切换到桌面模式再点击卸载，以便彻底清理系统服务")
	}

	script := fmt.Sprintf(`set -e
systemctl stop %s 2>/dev/null || true
systemctl disable %s 2>/dev/null || true
rm -f %s %s %s
systemctl daemon-reload
systemctl reset-failed 2>/dev/null || true
`, ServiceName, ServiceName, SystemServicePath, PolkitRulePath, AtomicUpdateKeepPath)

	if _, err := exec.LookPath("pkexec"); err != nil {
		return fmt.Errorf("未找到 pkexec，请在桌面模式终端中手动清理系统服务")
	}
	if out, err := exec.Command("pkexec", "sh", "-c", script).CombinedOutput(); err != nil {
		return fmt.Errorf("清理系统服务已取消或失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// UninstallAll performs a complete, zero-residue uninstall of DeckHero including configs and system service.
func UninstallAll(desktopEntryPath string) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("卸载功能仅在 Linux/SteamOS 上可用")
	}
	// 1. Remove system-level service & polkit rules first (aborts cleanly if user cancels pkexec)
	if err := UninstallSystemService(); err != nil {
		return err
	}
	// 2. Remove desktop entry, entire ~/.config/deckhero, and ~/.local/share/deckhero (including self binary)
	if desktopEntryPath != "" {
		_ = os.Remove(desktopEntryPath)
	}
	_ = os.RemoveAll(GetDeckHeroConfigDir())
	_ = os.RemoveAll(GetDeckHeroDir())
	return nil
}

// IsServiceActive checks if deckhero-clash.service is currently active.
func IsServiceActive() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	if out, err := exec.Command("systemctl", "is-active", ServiceName).Output(); err == nil {
		if strings.TrimSpace(string(out)) == "active" {
			return true
		}
	}
	// Fallback: check if external controller API is directly responding
	if _, ok := CheckController("127.0.0.1", 9090, ""); ok {
		return true
	}
	return false
}

// IsServiceEnabled checks if deckhero-clash.service is enabled for auto-start.
func IsServiceEnabled() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	if out, err := exec.Command("systemctl", "is-enabled", ServiceName).Output(); err == nil {
		return strings.TrimSpace(string(out)) == "enabled"
	}
	return false
}

// OpenPasswordSettings launches KDE Plasma User settings so new Steam Deck users can set a password.
func OpenPasswordSettings() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("仅在 SteamOS 桌面模式下可用")
	}
	if _, err := exec.LookPath("systemsettings"); err == nil {
		return exec.Command("systemsettings", "kcm_users").Start()
	}
	if _, err := exec.LookPath("systemsettings5"); err == nil {
		return exec.Command("systemsettings5", "kcm_users").Start()
	}
	return fmt.Errorf("未找到 KDE 系统设置，请在终端执行 passwd 设置密码")
}

// OpenWebUI launches the web dashboard:
// - In SteamOS Desktop Mode: opens in system default browser (xdg-open) for best UX.
// - In SteamOS Gaming Mode: opens via Steam Overlay Browser (steam://openurl).
func OpenWebUI() error {
	url := "http://127.0.0.1:9090/ui/"
	var cmd *exec.Cmd

	switch runtime.GOOS {
	case "linux":
		if IsDesktopMode() {
			cmd = exec.Command("xdg-open", url)
		} else if _, err := exec.LookPath("steam"); err == nil {
			cmd = exec.Command("steam", "steam://openurl/"+url)
		} else {
			cmd = exec.Command("xdg-open", url)
		}
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}

	return cmd.Start()
}
