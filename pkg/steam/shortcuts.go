package steam

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// GetDesktopEntryPath returns the path to DeckHero's .desktop launcher file.
func GetDesktopEntryPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "applications", "deckhero.desktop"), nil
}

// EnsureDesktopEntry writes ~/.local/share/applications/deckhero.desktop on Linux and returns its path.
func EnsureDesktopEntry(exePath string) (string, error) {
	desktopPath, err := GetDesktopEntryPath()
	if err != nil {
		return "", err
	}
	if runtime.GOOS != "linux" {
		return desktopPath, nil
	}
	if err := os.MkdirAll(filepath.Dir(desktopPath), 0755); err != nil {
		return "", err
	}
	content := fmt.Sprintf(`[Desktop Entry]
Name=DeckHero
Comment=Steam Deck Gaming Roulette & Network Acceleration Toolbox
Exec=%s
Icon=steam
Terminal=false
Type=Application
Categories=Game;Utility;
`, exePath)
	if err := os.WriteFile(desktopPath, []byte(content), 0755); err != nil {
		return "", err
	}
	return desktopPath, nil
}

// BuildAddNonSteamGameURL builds the official Steam protocol URL used by steamos-add-to-steam.
func BuildAddNonSteamGameURL(filePath string) string {
	return "steam://addnonsteamgame/" + url.PathEscape(filePath)
}

// AddFileToSteam registers an arbitrary file (such as a .exe or .desktop file) as a Non-Steam Game
// using SteamOS's official steamos-add-to-steam helper, falling back to the steam://addnonsteamgame/ protocol.
func AddFileToSteam(filePath string) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("添加到 Steam 仅在 Linux/SteamOS 上可用")
	}

	absPath, err := filepath.Abs(filePath)
	if err != nil {
		return fmt.Errorf("解析文件路径失败: %w", err)
	}
	if _, err := os.Stat(absPath); err != nil {
		return fmt.Errorf("目标文件不存在: %w", err)
	}

	// Prefer Valve's official steamos-add-to-steam command
	if _, err := exec.LookPath("steamos-add-to-steam"); err == nil {
		if out, err := exec.Command("steamos-add-to-steam", absPath).CombinedOutput(); err == nil {
			return nil
		} else if _, steamErr := exec.LookPath("steam"); steamErr != nil {
			return fmt.Errorf("steamos-add-to-steam 执行失败: %v (%s)", err, string(out))
		}
	}

	// Fallback: official protocol trigger used internally by steamos-add-to-steam
	if _, err := exec.LookPath("steam"); err != nil {
		return fmt.Errorf("未检测到 Steam 客户端")
	}
	_ = os.WriteFile("/tmp/addnonsteamgamefile", nil, 0644)
	cmd := exec.Command("steam", BuildAddNonSteamGameURL(absPath))
	return cmd.Start()
}

// AddToSteam registers DeckHero as a Non-Steam Game using SteamOS's official steamos-add-to-steam helper
// (falling back to the official steam://addnonsteamgame/ protocol).
func AddToSteam(exePath string) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("添加到 Steam 仅在 Linux/SteamOS 上可用")
	}

	desktopPath, err := EnsureDesktopEntry(exePath)
	if err != nil {
		return fmt.Errorf("生成桌面快捷方式失败: %w", err)
	}

	return AddFileToSteam(desktopPath)
}
