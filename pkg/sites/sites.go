package sites

import (
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
)

// Site represents a curated website entry opened in Steam's built-in browser.
type Site struct {
	ID          string
	Name        string
	Badge       string
	Subtitle    string
	URL         string
	AccentColor string
}

// DefaultSites returns the built-in curated sites for Steam Deck handheld browsing.
func DefaultSites() []Site {
	return []Site{
		{
			ID:          "bilibili",
			Name:        "哔哩哔哩",
			Badge:       "B站",
			Subtitle:    "番剧 · 游戏实况 · 掌机攻略与评测",
			URL:         "https://www.bilibili.com",
			AccentColor: "#FB7299",
		},
	}
}

// HostDisplay returns a clean hostname for card display (e.g. "www.bilibili.com").
func (s Site) HostDisplay() string {
	u, err := url.Parse(s.URL)
	if err != nil || u.Host == "" {
		return s.URL
	}
	return u.Host
}

// ValidateURL ensures the target URL is a valid http/https address.
func ValidateURL(rawURL string) (string, error) {
	cleaned := strings.TrimSpace(rawURL)
	if cleaned == "" {
		return "", fmt.Errorf("empty URL")
	}
	u, err := url.Parse(cleaned)
	if err != nil {
		return "", fmt.Errorf("invalid URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("unsupported URL scheme: %q", u.Scheme)
	}
	if u.Host == "" {
		return "", fmt.Errorf("missing host in URL: %q", cleaned)
	}
	return cleaned, nil
}

// OpenInSteamBrowser opens a URL via Steam's built-in browser (`steam://openurl/<url>`)
// on Linux/SteamOS, regardless of Gaming Mode or Desktop Mode.
// On macOS/Windows (local dev preview), it falls back to the OS default opener.
func OpenInSteamBrowser(rawURL string) error {
	cleaned, err := ValidateURL(rawURL)
	if err != nil {
		return err
	}

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("steam"); err == nil {
			cmd = exec.Command("steam", "steam://openurl/"+cleaned)
		} else {
			cmd = exec.Command("xdg-open", cleaned)
		}
	case "darwin":
		cmd = exec.Command("open", cleaned)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", cleaned)
	default:
		cmd = exec.Command("xdg-open", cleaned)
	}

	return cmd.Start()
}
