package clash

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// VersionResponse represents Clash /version response.
type VersionResponse struct {
	Version string `json:"version"`
	Premium bool   `json:"premium"`
	Meta    bool   `json:"meta"`
}

// ConfigResponse represents Clash /configs response.
type ConfigResponse struct {
	Port      int    `json:"port"`
	SocksPort int    `json:"socks-port"`
	MixedPort int    `json:"mixed-port"`
	Mode      string `json:"mode"`
	LogLevel  string `json:"log-level"`
}

// CheckController checks if the Clash External Controller API is accessible.
func CheckController(host string, port int, secret string) (*VersionResponse, bool) {
	if host == "" {
		host = "127.0.0.1"
	}
	if port <= 0 {
		port = 9090
	}

	url := fmt.Sprintf("http://%s:%d/version", host, port)
	client := http.Client{Timeout: 600 * time.Millisecond}

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, false
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}

	resp, err := client.Do(req)
	if err != nil || resp == nil {
		return nil, false
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		var ver VersionResponse
		if err := json.NewDecoder(resp.Body).Decode(&ver); err == nil {
			return &ver, true
		}
		return nil, true
	}

	// 401 Unauthorized also indicates the controller is active and listening
	if resp.StatusCode == http.StatusUnauthorized {
		return &VersionResponse{Version: "Protected (Secret Required)"}, true
	}

	return nil, false
}

// FetchRemoteSubscription downloads a remote YAML subscription.
func FetchRemoteSubscription(subURL string) (string, error) {
	client := http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequest(http.MethodGet, subURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "clash.meta/v1.18.0")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to fetch subscription: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("subscription server returned HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read subscription body: %w", err)
	}

	return string(data), nil
}

// MergeSubscriptionConfig normalizes a fetched Clash/Mihomo subscription YAML so it always
// preserves DeckHero's local controller, MetaCubeXD WebUI ("ui"), and SteamOS TUN settings.
func MergeSubscriptionConfig(rawYAML string) (string, error) {
	trimmed := strings.TrimSpace(rawYAML)
	if trimmed == "" {
		return "", fmt.Errorf("订阅内容为空")
	}
	if !strings.Contains(trimmed, "proxies:") && !strings.Contains(trimmed, "proxy-providers:") {
		return "", fmt.Errorf("订阅内容不是有效的 Clash/Mihomo YAML 配置")
	}

	lines := strings.Split(strings.ReplaceAll(rawYAML, "\r\n", "\n"), "\n")
	var filtered []string
	hasTun := false
	hasDNS := false

	for _, line := range lines {
		// Skip top-level keys that DeckHero manages directly
		if strings.HasPrefix(line, "mixed-port:") ||
			strings.HasPrefix(line, "external-controller:") ||
			strings.HasPrefix(line, "secret:") ||
			strings.HasPrefix(line, "external-ui:") {
			continue
		}
		if strings.HasPrefix(line, "tun:") {
			hasTun = true
		}
		if strings.HasPrefix(line, "dns:") {
			hasDNS = true
		}
		filtered = append(filtered, line)
	}

	var header strings.Builder
	header.WriteString("# Managed by DeckHero (merged with user subscription)\n")
	header.WriteString("mixed-port: 7890\n")
	header.WriteString("external-controller: 127.0.0.1:9090\n")
	header.WriteString("secret: \"\"\n")
	header.WriteString("external-ui: \"ui\"\n")

	if !hasDNS {
		header.WriteString(`
dns:
  enable: true
  listen: 127.0.0.1:1053
  enhanced-mode: fake-ip
  fake-ip-range: 198.18.0.1/16
  nameserver:
    - 223.5.5.5
    - 119.29.29.29
`)
	}
	if !hasTun {
		header.WriteString(`
tun:
  enable: true
  stack: mixed
  dns-hijack:
    - any:53
    - tcp://any:53
  auto-route: true
  auto-detect-interface: true
`)
	}
	header.WriteString("\n")
	header.WriteString(strings.Join(filtered, "\n"))
	return header.String(), nil
}

// ImportRawConfig merges, backs up, saves raw Clash/Mihomo YAML config, and restarts the service if active.
func ImportRawConfig(rawYAML string) error {
	merged, err := MergeSubscriptionConfig(rawYAML)
	if err != nil {
		return err
	}

	if err := EnsureDirectories(); err != nil {
		return err
	}

	cfgPath := GetConfigPath()
	if old, err := os.ReadFile(cfgPath); err == nil && len(old) > 0 {
		_ = os.WriteFile(cfgPath+".bak", old, 0644)
	}

	tmpPath := cfgPath + ".tmp"
	if err := os.WriteFile(tmpPath, []byte(merged), 0644); err != nil {
		return fmt.Errorf("写入配置文件失败: %w", err)
	}
	if err := os.Rename(tmpPath, cfgPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("替换配置文件失败: %w", err)
	}

	if IsServiceActive() {
		return RestartService()
	}
	return nil
}

// ImportSubscription downloads, merges, backs up, saves config.yaml, and restarts the service if active.
func ImportSubscription(subURL string) error {
	subURL = strings.TrimSpace(subURL)
	if subURL == "" {
		return fmt.Errorf("请输入订阅链接")
	}
	if !strings.HasPrefix(subURL, "http://") && !strings.HasPrefix(subURL, "https://") {
		return fmt.Errorf("订阅链接必须以 http:// 或 https:// 开头")
	}

	raw, err := FetchRemoteSubscription(subURL)
	if err != nil {
		return err
	}
	return ImportRawConfig(raw)
}
