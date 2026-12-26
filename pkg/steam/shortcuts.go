package steam

import (
	_ "embed"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
)

//go:embed assets/icon.png
var embeddedAppIcon []byte

// GetAppIconPath returns the installed path for DeckPal's 512x512 app icon.
func GetAppIconPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "deckpal", "icon.png"), nil
}

// EnsureAppIcon writes the embedded 512x512 icon to ~/.local/share/deckpal/icon.png.
func EnsureAppIcon() (string, error) {
	iconPath, err := GetAppIconPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(iconPath), 0755); err != nil {
		return "", err
	}
	if err := os.WriteFile(iconPath, embeddedAppIcon, 0644); err != nil {
		return "", err
	}
	return iconPath, nil
}

// GetDesktopEntryPath returns the path to DeckPal's application menu .desktop launcher file.
func GetDesktopEntryPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "applications", "deckpal.desktop"), nil
}

// GetDesktopShortcutPath returns the path to DeckPal's Desktop icon shortcut (~/Desktop/DeckPal.desktop).
func GetDesktopShortcutPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Desktop", "DeckPal.desktop"), nil
}

// EnsureDesktopEntry writes ~/.local/share/applications/deckpal.desktop and ~/Desktop/DeckPal.desktop
// (with the bundled app icon) and returns the application menu entry path.
func EnsureDesktopEntry(exePath string) (string, error) {
	desktopPath, err := GetDesktopEntryPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(desktopPath), 0755); err != nil {
		return "", err
	}

	iconField := "steam"
	if iconPath, err := EnsureAppIcon(); err == nil && iconPath != "" {
		iconField = iconPath
	}

	content := fmt.Sprintf(`[Desktop Entry]
Name=Deck 搭子
Comment=Steam Deck 掌机工具箱
Exec=%s
Icon=%s
Terminal=false
Type=Application
Categories=Game;Utility;
`, exePath, iconField)
	if err := os.WriteFile(desktopPath, []byte(content), 0755); err != nil {
		return "", err
	}

	// Also place an executable shortcut directly on ~/Desktop so users can reopen DeckPal anytime.
	if shortcutPath, err := GetDesktopShortcutPath(); err == nil {
		if info, statErr := os.Stat(filepath.Dir(shortcutPath)); statErr == nil && info.IsDir() {
			_ = os.WriteFile(shortcutPath, []byte(content), 0755)
		}
	}

	// Best-effort refresh of KDE/Freedesktop application menu cache.
	if _, err := exec.LookPath("update-desktop-database"); err == nil {
		_ = exec.Command("update-desktop-database", filepath.Dir(desktopPath)).Run()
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

// AddToSteam registers DeckPal as a Non-Steam Game using SteamOS's official steamos-add-to-steam helper
// (falling back to the official steam://addnonsteamgame/ protocol).
func AddToSteam(exePath string) error {
	desktopPath, err := EnsureDesktopEntry(exePath)
	if err != nil {
		return fmt.Errorf("生成桌面快捷方式失败: %w", err)
	}

	return AddFileToSteam(desktopPath)
}
