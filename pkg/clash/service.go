package clash

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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
	return filepath.Join(GetDeckHeroDir(), "ui")
}

func GetConfigDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "clash")
}

func GetConfigPath() string {
	return filepath.Join(GetConfigDir(), "config.yaml")
}

func GetServiceDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "systemd", "user")
}

func GetServicePath() string {
	return filepath.Join(GetServiceDir(), "clash.service")
}

// EnsureDirectories creates required directories in ~/.local/share/deckhero and ~/.config/clash.
func EnsureDirectories() error {
	dirs := []string{
		filepath.Join(GetDeckHeroDir(), "bin"),
		GetWebUIDir(),
		GetConfigDir(),
		GetServiceDir(),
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
	uiDir := GetWebUIDir()
	return fmt.Sprintf(`mixed-port: 7890
allow-lan: false
mode: rule
log-level: info
external-controller: 127.0.0.1:9090
secret: "deckhero"
external-ui: "%s"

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
`, uiDir)
}

// EnsureDefaultConfig creates config.yaml if not already present.
func EnsureDefaultConfig() error {
	cfgPath := GetConfigPath()
	if _, err := os.Stat(cfgPath); err == nil {
		return nil // already exists
	}
	return os.WriteFile(cfgPath, []byte(GenerateDefaultConfig()), 0644)
}

// GenerateServiceUnitContent returns the systemd unit file content.
func GenerateServiceUnitContent() string {
	return `[Unit]
Description=Mihomo / Clash Daemon for Steam Deck (DeckHero Managed)
After=network.target

[Service]
Type=simple
WorkingDirectory=%h/.config/clash
ExecStart=%h/.local/share/deckhero/bin/mihomo -d %h/.config/clash
Restart=on-failure
RestartSec=5s
LimitNOFILE=65536

[Install]
WantedBy=default.target
`
}

// InstallService installs the systemd --user unit file and reloads systemd.
func InstallService() error {
	if err := EnsureDirectories(); err != nil {
		return err
	}
	if err := EnsureDefaultConfig(); err != nil {
		return err
	}

	servicePath := GetServicePath()
	if err := os.WriteFile(servicePath, []byte(GenerateServiceUnitContent()), 0644); err != nil {
		return fmt.Errorf("failed to write service unit file: %w", err)
	}

	if runtime.GOOS == "linux" {
		if err := exec.Command("systemctl", "--user", "daemon-reload").Run(); err != nil {
			return fmt.Errorf("systemctl --user daemon-reload failed: %w", err)
		}
	}
	return nil
}

// StartService starts the clash service.
func StartService() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("systemd is only supported on Linux/SteamOS")
	}
	return exec.Command("systemctl", "--user", "start", "clash.service").Run()
}

// StopService stops the clash service.
func StopService() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("systemd is only supported on Linux/SteamOS")
	}
	return exec.Command("systemctl", "--user", "stop", "clash.service").Run()
}

// RestartService restarts the clash service.
func RestartService() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("systemd is only supported on Linux/SteamOS")
	}
	return exec.Command("systemctl", "--user", "restart", "clash.service").Run()
}

// EnableService enables the clash service for auto-start.
func EnableService() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("systemd is only supported on Linux/SteamOS")
	}
	return exec.Command("systemctl", "--user", "enable", "clash.service").Run()
}

// DisableService disables the clash service auto-start.
func DisableService() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("systemd is only supported on Linux/SteamOS")
	}
	return exec.Command("systemctl", "--user", "disable", "clash.service").Run()
}

// IsServiceActive checks if the clash service is currently active.
func IsServiceActive() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	out, err := exec.Command("systemctl", "--user", "is-active", "clash.service").Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) == "active"
}

// IsServiceEnabled checks if the clash service is enabled for auto-start.
func IsServiceEnabled() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	out, err := exec.Command("systemctl", "--user", "is-enabled", "clash.service").Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) == "enabled"
}

// OpenWebUI launches the web dashboard using Steam OpenURL or default browser.
func OpenWebUI() error {
	url := "http://127.0.0.1:9090/ui"
	var cmd *exec.Cmd

	switch runtime.GOOS {
	case "linux":
		// On Steam Deck, try steam openurl first
		if _, err := exec.LookPath("steam"); err == nil {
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
